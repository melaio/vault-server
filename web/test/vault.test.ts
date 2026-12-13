// US-P105.2.2, as US-P114.2.4 changed it: the web vault connects for a token
// only, opens the vaults the account's keyring opens, and never approves
// another browser (AC4). P108 (US-P108.3.2) still has it seal old plain meta.
import { createHash } from 'node:crypto';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, test } from 'vitest';
import { Api } from '../src/lib/api.ts';
import { unb64 } from '../src/lib/b64.ts';
import { fingerprint } from '../src/lib/crypto.ts';
import { memoryStore } from '../src/lib/store.ts';
import { ACCOUNT, accountWrap, fakeMelaio, makeVault, otherPublicKey, sealRow, sealedKeyring, wrapFor } from './helpers.ts';
import vectors from './vectors.json';

const PW = 'correct horse battery';
const REDIRECT = 'https://vault.melaio.com/';
const w = vectors.wrap;
const T0 = 1_790_000_000_000;
const SRC = fileURLToPath(new URL('../src', import.meta.url));

// melaio-web src/lib/extension.ts fingerprintOf: the code Melaio shows for a
// browser, 8 characters before US-P114.4.1 and 26 after.
function serverFingerprint(publicKey: string, length = 8): string {
  const digest = createHash('sha256').update(Buffer.from(publicKey, 'base64')).digest();
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  let bits = 0;
  let value = 0;
  let out = '';
  for (const byte of digest) {
    value = (value << 8) | byte;
    bits += 8;
    while (bits >= 5 && out.length < length) {
      out += alphabet[(value >>> (bits - 5)) & 31];
      bits -= 5;
    }
    if (out.length >= length) break;
  }
  return out;
}

// An account with a keyring, this browser connected: the personal key (the Go
// wrap's key) and team t1 wrapped for the account with their MAC, team t2
// wrapped for another key.
async function approvedRun() {
  const fake = fakeMelaio();
  fake.keyring = await sealedKeyring(PW);
  const store = memoryStore();
  store.set('token', fake.token);
  const vault = makeVault(fake, store);
  const personalKey = unb64(w.vaultKey);
  const teamKey = crypto.getRandomValues(new Uint8Array(32));
  fake.teams = [
    { id: 't1', name: 'Ops', role: 'member' },
    { id: 't2', name: 'Other', role: 'member' },
  ];
  fake.keys = [
    await accountWrap(personalKey, 'user', ACCOUNT.id),
    await accountWrap(teamKey, 'team', 't1'),
    { ownerKind: 'team', ownerId: 't2', keyVersion: 1, wrappedKey: await wrapFor(teamKey, await otherPublicKey()), wrappedFor: 'account' },
  ];
  fake.rows.set('personal', [
    await sealRow(personalKey, 'user', 'me', { id: 'p-login', name: 'GitHub', updated: T0 + 1000, sealed: true, secrets: { password: 'pw-1' } }),
    await sealRow(personalKey, 'user', 'me', { id: 'p-note', kind: 'note', name: 'Recovery', updated: T0 + 2000, used: T0 + 5000, sealed: true, secrets: { text: 'n-1' } }),
    await sealRow(personalKey, 'user', 'me', { id: 'p-folder', kind: 'folder', name: '', updated: T0 + 3000, sealed: true }),
    await sealRow(personalKey, 'user', 'me', { id: 'p-gone', name: 'Old', updated: T0 + 4000, sealed: true, deleted: true }),
  ]);
  fake.rows.set('team:t1', [
    await sealRow(teamKey, 'team', 't1', { id: 't1-login', name: 'Grafana', updated: T0 + 3000, sealed: true, secrets: { password: 'pw-t1' } }),
  ]);
  fake.rows.set('team:t2', [
    await sealRow(teamKey, 'team', 't2', { id: 't2-login', name: 'Hidden', updated: T0 + 9000, sealed: true, secrets: { password: 'pw-t2' } }),
  ]);
  return { vault, fake, store };
}

describe('AC1 — the 26-character fingerprint (US-P114.1.1)', () => {
  test('the fingerprint is the one Go, Melaio and the extension compute', async () => {
    expect(await fingerprint(w.devicePublic)).toBe(w.fingerprint);
    expect(w.fingerprint).toHaveLength(26);
    expect(serverFingerprint(w.devicePublic, 26)).toBe(w.fingerprint);
  });
});

describe('AC2 — connects for a token: no key of its own, no wait', () => {
  test('the connect link carries a random key and an S256 challenge; the code becomes a token', async () => {
    const fake = fakeMelaio();
    const store = memoryStore();
    const vault = makeVault(fake, store);
    expect(vault.phase()).toBe('connect');
    const link = new URL(await vault.connectUrl());
    expect(link.origin + link.pathname).toBe('https://melaio.com/extension/connect');
    expect(link.searchParams.get('redirect')).toBe(REDIRECT);
    const key = link.searchParams.get('publicKey')!;
    expect(unb64(key).length).toBe(32);
    expect(link.searchParams.get('fingerprint')).toBe(serverFingerprint(key, 26));
    await vault.finishConnect('one-time-code');
    const sent = fake.calls.find((c) => c.path === '/api/extension/token');
    const verifier = (sent?.body as { verifier: string }).verifier;
    expect(link.searchParams.get('challenge')).toBe(createHash('sha256').update(verifier).digest('base64url'));
    expect(sent?.body).toEqual({ code: 'one-time-code', verifier, publicKey: key, redirect: REDIRECT });
    expect(store.get('token')).toBe(fake.token);
    expect(vault.phase()).toBe('check');
    await expect(vault.finishConnect('again')).rejects.toThrow(/Connect again/);
  });

  test('a revoked browser loses its token and goes back to connect', async () => {
    const { vault, fake, store } = await approvedRun();
    fake.revoked = true;
    await expect(vault.loadKeyring()).rejects.toThrow(/Connect it again/);
    expect(store.get('token')).toBeNull();
    expect(vault.phase()).toBe('connect');
  });

  test('an account without a keyring is told to set it up in the extension; a failure is not "no keyring"', async () => {
    const fake = fakeMelaio();
    const store = memoryStore();
    store.set('token', fake.token);
    const vault = makeVault(fake, store);
    expect(await vault.loadKeyring()).toBe('nokeyring');
    fake.keyring = await sealedKeyring(PW);
    fake.offline = true;
    await expect(vault.loadKeyring()).rejects.toThrow(/Failed to fetch/);
    expect(vault.phase()).toBe('check');
  });
});

describe('AC3 — it shows the items the extension sees', () => {
  test('opens the Go-made key and lists personal and held-team items as the extension does', async () => {
    const { vault, fake, store } = await approvedRun();
    expect(vault.phase()).toBe('check');
    expect(await vault.loadKeyring()).toBe('unlock');
    await vault.unlock(PW);
    expect(await vault.refresh()).toBe('open');
    expect(vault.entries.map((e) => e.id)).toEqual(['p-note', 't1-login', 'p-login']);
    expect(await vault.secrets('p-login')).toEqual({ password: 'pw-1' });
    expect(await vault.secrets('t1-login')).toEqual({ password: 'pw-t1' });
    expect(fake.calls.some((c) => c.path.includes('teamId=t2'))).toBe(false);
    expect(store.keys().sort()).toEqual(['token']);
    vault.lock();
    expect(vault.entries).toEqual([]);
    expect(vault.phase()).toBe('check');
  });

  test('a wrong master password says so and keeps nothing', async () => {
    const { vault, store } = await approvedRun();
    await vault.loadKeyring();
    await expect(vault.unlock('wrong password')).rejects.toThrow(/master password/);
    expect(vault.unlocked).toBe(false);
    expect(vault.phase()).toBe('unlock');
    expect(store.keys()).toEqual(['token']);
  });

  test('a wrap without its MAC, a wrong one, or one for a browser is left and named', async () => {
    const { vault, fake } = await approvedRun();
    fake.teams = [{ id: 't1', name: 'Ops', role: 'member' }, { id: 't2', name: 'Other', role: 'member' }];
    fake.keys = [
      await accountWrap(unb64(w.vaultKey), 'user', ACCOUNT.id),
      await accountWrap(new Uint8Array(32).fill(7), 'team', 't1', 1, 'bad'),
      { ownerKind: 'team', ownerId: 't2', keyVersion: 1, wrappedKey: await wrapFor(new Uint8Array(32).fill(7), vectors.keyring.publicKey), wrappedFor: 'device' },
    ];
    await vault.loadKeyring();
    await vault.unlock(PW);
    await vault.refresh();
    expect(vault.blocked).toEqual([
      { ownerKind: 'team', ownerId: 't1', name: 'Ops', reason: 'mac' },
      { ownerKind: 'team', ownerId: 't2', name: 'Other', reason: 'nomac' },
    ]);
  });
});

describe('AC4 — no approval, and only the writes P108 needs', () => {
  test('no source approves a browser or wraps a key; its API client has no approval call', () => {
    const files = readdirSync(SRC, { recursive: true }).map(String).filter((f) => /\.(ts|tsx)$/.test(f));
    expect(files.length).toBeGreaterThan(5);
    for (const f of files) {
      const text = readFileSync(join(SRC, f), 'utf8');
      expect(text, f).not.toMatch(/\/api\/extension\/devices|\bwrapKey\b|approveDevice|pendingDevices|denyDevice/);
    }
    expect(Object.getOwnPropertyNames(Api.prototype).sort()).toEqual(['call', 'changes', 'constructor', 'keyring', 'keys', 'me', 'putEntry', 'setTeamAutoConfirm']);
  });

  test('a whole run reads, and writes only sealed items of a vault whose key it holds', async () => {
    const { vault, fake } = await approvedRun();
    await vault.loadKeyring();
    await vault.unlock(PW);
    await vault.refresh();
    await vault.sealOldMeta();
    for (const c of fake.calls) {
      if (c.method === 'PUT') {
        expect(c.path).toMatch(/^\/api\/vault\/entries\/[^/?]+\?scope=personal$/);
        continue;
      }
      expect(c.method).toBe('GET');
      expect(c.path).toMatch(/^\/api\/(extension\/me|vault\/keyring|vault\/keys|vault\?)/);
    }
  });
});
