// US-P105.2.2 — the web vault registers as a browser waiting for approval.
import { createHash } from 'node:crypto';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, test } from 'vitest';
import { Api } from '../src/lib/api.ts';
import { b64, unb64 } from '../src/lib/b64.ts';
import { deriveKek, fingerprint, wrapBytes } from '../src/lib/crypto.ts';
import { memoryStore } from '../src/lib/store.ts';
import { WebVault } from '../src/lib/vault.ts';
import { fakeMelaio, otherPublicKey, sealRow, wrapFor } from './helpers.ts';
import type { Fake } from './helpers.ts';
import vectors from './vectors.json';

const PW = 'correct horse battery';
const REDIRECT = 'https://vault.melaio.com/';
const w = vectors.wrap;
const T0 = 1_790_000_000_000;

// iterations: null keeps WebVault's own default (600 000 PBKDF2 rounds).
function make(fake: Fake = fakeMelaio(), store = memoryStore(), iterations: number | null = 1000) {
  const vault = new WebVault({
    apiBase: '',
    melaioBase: 'https://melaio.com',
    redirect: REDIRECT,
    store,
    scratch: memoryStore(),
    fetch: fake.fetch,
    iterations: iterations ?? undefined,
  });
  return { vault, fake, store };
}

// melaio-web src/lib/extension.ts fingerprintOf: the code Melaio and the
// approving extension show for this browser.
function serverFingerprint(publicKey: string): string {
  const digest = createHash('sha256').update(Buffer.from(publicKey, 'base64')).digest();
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  let bits = 0;
  let value = 0;
  let out = '';
  for (const byte of digest) {
    value = (value << 8) | byte;
    bits += 8;
    while (bits >= 5 && out.length < 8) {
      out += alphabet[(value >>> (bits - 5)) & 31];
      bits -= 5;
    }
    if (out.length >= 8) break;
  }
  return out;
}

// The vector's device as this browser, already connected, then approved by an
// extension: personal key (the Go wrap), team t1 wrapped for us, team t2
// wrapped for another browser.
async function approvedRun() {
  const fake = fakeMelaio();
  const store = memoryStore();
  const salt = b64(crypto.getRandomValues(new Uint8Array(16)));
  const kek = await deriveKek(PW, salt, 1000);
  store.set('device', JSON.stringify({
    publicKey: w.devicePublic,
    fingerprint: w.fingerprint,
    salt,
    iterations: 1000,
    wrappedPrivate: await wrapBytes(kek, unb64(w.devicePrivatePkcs8)),
  }));
  store.set('token', fake.token);
  const { vault } = make(fake, store);

  const personalKey = unb64(w.vaultKey);
  const teamKey = crypto.getRandomValues(new Uint8Array(32));
  fake.teams = [
    { id: 't1', name: 'Ops', role: 'member' },
    { id: 't2', name: 'Other', role: 'member' },
  ];
  fake.keys = [
    { ownerKind: 'user', ownerId: 'acct-1', keyVersion: 1, wrappedKey: w.wrapped },
    { ownerKind: 'team', ownerId: 't1', keyVersion: 1, wrappedKey: await wrapFor(teamKey, w.devicePublic) },
    { ownerKind: 'team', ownerId: 't2', keyVersion: 1, wrappedKey: await wrapFor(teamKey, await otherPublicKey()) },
  ];
  fake.rows.set('personal', [
    await sealRow(personalKey, 'user', 'me', { id: 'p-login', name: 'GitHub', updated: T0 + 1000, secrets: { password: 'pw-1' } }),
    await sealRow(personalKey, 'user', 'me', { id: 'p-note', kind: 'note', name: 'Recovery', updated: T0 + 2000, used: T0 + 5000, secrets: { text: 'n-1' } }),
    await sealRow(personalKey, 'user', 'me', { id: 'p-folder', kind: 'folder', name: '', updated: T0 + 3000 }),
    await sealRow(personalKey, 'user', 'me', { id: 'p-gone', name: 'Old', updated: T0 + 4000, deleted: true }),
  ]);
  fake.rows.set('team:t1', [
    await sealRow(teamKey, 'team', 't1', { id: 't1-login', name: 'Grafana', updated: T0 + 3000, secrets: { password: 'pw-t1' } }),
  ]);
  fake.rows.set('team:t2', [
    await sealRow(teamKey, 'team', 't2', { id: 't2-login', name: 'Hidden', updated: T0 + 9000, secrets: { password: 'pw-t2' } }),
  ]);
  return { vault, fake, store };
}

describe('AC1 — first open: master password, X25519 key pair, 8-character fingerprint', () => {
  test('setup makes an X25519 identity that only the master password opens', async () => {
    const { vault, store } = make();
    expect(vault.phase()).toBe('setup');
    const rec = await vault.setup(PW);
    expect(unb64(rec.publicKey).length).toBe(32);
    await crypto.subtle.importKey('raw', unb64(rec.publicKey), { name: 'X25519' }, false, []);
    expect(rec.fingerprint).toMatch(/^[A-Z2-7]{8}$/);
    expect(rec.fingerprint).toBe(serverFingerprint(rec.publicKey));
    expect(vault.fingerprint).toBe(rec.fingerprint);
    // Only the wrapped identity is kept, never the clear key.
    expect(Object.keys(JSON.parse(store.get('device')!)).sort()).toEqual(
      ['fingerprint', 'iterations', 'publicKey', 'salt', 'wrappedPrivate'],
    );
    vault.lock();
    await expect(vault.unlock('wrong password')).rejects.toThrow(/master password/);
    expect(vault.unlocked).toBe(false);
    await vault.unlock(PW);
    expect(vault.unlocked).toBe(true);
  });

  test('the fingerprint is the one Go, Melaio and the extension compute', async () => {
    expect(await fingerprint(w.devicePublic)).toBe(w.fingerprint);
    expect(serverFingerprint(w.devicePublic)).toBe(w.fingerprint);
  });

  test('a short password and a second setup are refused; 600 000 PBKDF2 rounds by default', async () => {
    const { vault } = make(fakeMelaio(), memoryStore(), null);
    await expect(vault.setup('short')).rejects.toThrow(/8 characters/);
    const rec = await vault.setup(PW);
    expect(rec.iterations).toBe(600_000);
    await expect(vault.setup(PW)).rejects.toThrow(/already/);
  });
});

describe('AC2 — registers with Melaio and waits until a wrapped key arrives', () => {
  test('the connect link carries the key, fingerprint and an S256 challenge; the code becomes a device token', async () => {
    const { vault, fake, store } = make();
    const rec = await vault.setup(PW);
    expect(vault.phase()).toBe('connect');
    const link = new URL(await vault.connectUrl());
    expect(link.origin + link.pathname).toBe('https://melaio.com/extension/connect');
    expect(link.searchParams.get('publicKey')).toBe(rec.publicKey);
    expect(link.searchParams.get('fingerprint')).toBe(rec.fingerprint);
    expect(link.searchParams.get('redirect')).toBe(REDIRECT);

    await vault.finishConnect('one-time-code');
    const sent = fake.calls.find((c) => c.path === '/api/extension/token');
    const verifier = (sent?.body as { verifier: string }).verifier;
    expect(link.searchParams.get('challenge')).toBe(createHash('sha256').update(verifier).digest('base64url'));
    expect(sent?.body).toEqual({ code: 'one-time-code', verifier, publicKey: rec.publicKey, redirect: REDIRECT });
    expect(store.get('token')).toBe(fake.token);
    expect(vault.phase()).toBe('waiting');
    // The verifier works once.
    await expect(vault.finishConnect('again')).rejects.toThrow(/Connect again/);
  });

  test('stays waiting while Melaio says pending, and opens once the key is wrapped for it', async () => {
    const { vault, fake } = make();
    const rec = await vault.setup(PW);
    await vault.connectUrl();
    await vault.finishConnect('code');

    expect(await vault.refresh()).toBe('waiting');
    expect(fake.calls.some((c) => c.path === '/api/vault/keys')).toBe(false);
    expect(await vault.refresh()).toBe('waiting');

    // Approved, but no key for this browser yet: still waiting.
    fake.pending = false;
    expect(await vault.refresh()).toBe('waiting');

    const key = crypto.getRandomValues(new Uint8Array(32));
    fake.keys = [{ ownerKind: 'user', ownerId: 'acct-1', keyVersion: 1, wrappedKey: await wrapFor(key, rec.publicKey) }];
    fake.rows.set('personal', [await sealRow(key, 'user', 'me', { id: 'a', name: 'A', updated: T0, secrets: { password: 'x' } })]);
    expect(await vault.refresh()).toBe('open');
    expect(vault.entries.map((e) => e.id)).toEqual(['a']);
  });

  test('a denied browser loses its token and goes back to connect', async () => {
    const { vault, fake, store } = make();
    await vault.setup(PW);
    await vault.connectUrl();
    await vault.finishConnect('code');
    fake.revoked = true;
    await expect(vault.refresh()).rejects.toThrow(/Connect it again/);
    expect(store.get('token')).toBeNull();
    expect(vault.phase()).toBe('connect');
  });
});

describe('AC3 — once approved it shows the items the approving extension sees', () => {
  test('opens the Go-made wrap and lists personal and held-team items as the extension does', async () => {
    const { vault, fake, store } = await approvedRun();
    expect(vault.phase()).toBe('unlock');
    await vault.unlock(PW);
    fake.pending = false;
    expect(await vault.refresh()).toBe('open');
    // No folder entry, no deleted row, no team whose key is wrapped for
    // another browser; most recently used first.
    expect(vault.entries.map((e) => e.id)).toEqual(['p-note', 't1-login', 'p-login']);
    expect(vault.entries.map((e) => [e.name, e.scope])).toEqual([
      ['Recovery', 'personal'],
      ['Grafana', 'team'],
      ['GitHub', 'personal'],
    ]);
    expect(await vault.secrets('p-login')).toEqual({ password: 'pw-1' });
    expect(await vault.secrets('t1-login')).toEqual({ password: 'pw-t1' });
    expect(fake.calls.some((c) => c.path.includes('teamId=t2'))).toBe(false);

    // Nothing clear is kept: the store holds the wrapped identity and the token.
    expect(store.keys().sort()).toEqual(['device', 'token']);
    for (const k of store.keys()) expect(store.get(k)).not.toContain(w.vaultKey);
    vault.lock();
    expect(vault.entries).toEqual([]);
    expect(vault.phase()).toBe('unlock');
  });
});

describe('AC4 — the web vault has no way to approve other browsers', () => {
  test('no source file calls the approval API or wraps a key for another browser', () => {
    const dir = fileURLToPath(new URL('../src', import.meta.url));
    const files = readdirSync(dir, { recursive: true }).map(String).filter((f) => /\.(ts|tsx)$/.test(f));
    expect(files.length).toBeGreaterThan(5);
    for (const f of files) {
      const text = readFileSync(join(dir, f), 'utf8');
      expect(text, f).not.toMatch(/\/api\/extension\/devices|\bwrapKey\b|approveDevice|pendingDevices|denyDevice/);
    }
  });

  // P108 (US-P108.3.2 AC3) adds one write: an item put back with its meta sealed.
  // US-P106.6.1 adds the owner's team auto-confirm switch.
  test('its API client has no call that approves a browser: it reads, and writes sealed items', () => {
    expect(Object.getOwnPropertyNames(Api.prototype).sort()).toEqual(['call', 'changes', 'constructor', 'keys', 'me', 'putEntry', 'setTeamAutoConfirm']);
  });

  test('a whole run sends only the token exchange, reads, and sealed item writes', async () => {
    const { vault, fake } = await approvedRun();
    await vault.unlock(PW);
    await vault.refresh();
    fake.pending = false;
    await vault.refresh();
    expect(vault.phase()).toBe('open');
    await vault.sealOldMeta();
    for (const c of fake.calls) {
      if (c.method === 'PUT') {
        expect(c.path).toMatch(/^\/api\/vault\/entries\/[^/?]+\?scope=personal$/);
        continue;
      }
      expect(c.method).toBe('GET');
      expect(c.path).toMatch(/^\/api\/(extension\/me|vault\/keys|vault\?)/);
    }
  });
});
