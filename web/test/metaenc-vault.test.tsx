// US-P108.3.2 — the web vault reads, writes and moves sealed meta.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, test } from 'vitest';
import { Api } from '../src/lib/api.ts';
import { b64, unb64 } from '../src/lib/b64.ts';
import { deriveKek, entryAAD, isSealedMeta, openMeta, openSecrets, wrapBytes } from '../src/lib/crypto.ts';
import type { Meta } from '../src/lib/crypto.ts';
import { matches } from '../src/lib/entries.ts';
import type { RemoteRow } from '../src/lib/entries.ts';
import { memoryStore } from '../src/lib/store.ts';
import type { KV } from '../src/lib/store.ts';
import { WebVault } from '../src/lib/vault.ts';
import { VaultScreen } from '../src/screens.tsx';
import { fakeMelaio, sealRow, wrapFor } from './helpers.ts';
import type { Fake } from './helpers.ts';
import vectors from './vectors.json';

const PW = 'correct horse battery';
const w = vectors.wrap;
const T0 = 1_790_000_000_000;
const PERSONAL = unb64(w.vaultKey);
const TEAM = new Uint8Array(32).fill(7);
const SRC = fileURLToPath(new URL('../src', import.meta.url));

const sources = (): [string, string][] =>
  readdirSync(SRC, { recursive: true })
    .map(String)
    .filter((f) => /\.(ts|tsx)$/.test(f))
    .map((f) => [f, readFileSync(join(SRC, f), 'utf8')]);

// Code only: comments may name what the code must not use.
const code = (text: string): string => text.replace(/\/\*[\s\S]*?\*\//g, '').replace(/\/\/.*$/gm, '');

// A store that remembers every value ever written, as localStorage or sessionStorage would hold it.
function watched(): KV & { keys(): string[]; written: string[] } {
  const inner = memoryStore();
  const written: string[] = [];
  return {
    get: inner.get,
    remove: inner.remove,
    keys: inner.keys,
    set: (k, v) => {
      written.push(`${k}=${v}`);
      inner.set(k, v);
    },
    written,
  };
}

// This browser connected and approved: the vector's device holds the personal
// key and the keys of team t1 (admin) and team t2 (member, read only). The
// stores are wired as main.tsx wires localStorage and sessionStorage.
async function opened(fill: (fake: Fake) => Promise<void>) {
  const fake = fakeMelaio();
  fake.pending = false;
  const store = watched();
  const scratch = watched();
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
  fake.teams = [
    { id: 't1', name: 'Ops', role: 'admin' },
    { id: 't2', name: 'Readers', role: 'member' },
  ];
  fake.keys = [
    { ownerKind: 'user', ownerId: 'acct-1', keyVersion: 1, wrappedKey: w.wrapped },
    { ownerKind: 'team', ownerId: 't1', keyVersion: 1, wrappedKey: await wrapFor(TEAM, w.devicePublic) },
    { ownerKind: 'team', ownerId: 't2', keyVersion: 1, wrappedKey: await wrapFor(TEAM, w.devicePublic) },
  ];
  await fill(fake);
  const vault = new WebVault({
    apiBase: '',
    melaioBase: 'https://melaio.com',
    redirect: 'https://vault.melaio.com/',
    store,
    scratch,
    fetch: fake.fetch,
    iterations: 1000,
  });
  await vault.unlock(PW);
  expect(await vault.refresh()).toBe('open');
  return { vault, fake, store, scratch };
}

const aes = (raw: Uint8Array) =>
  crypto.subtle.importKey('raw', new Uint8Array(raw), { name: 'AES-GCM' }, false, ['decrypt']);

// What a row in Melaio opens to, read with the raw vault key.
async function readBack(raw: Uint8Array, ownerKind: string, ownerId: string, row: RemoteRow) {
  const key = await aes(raw);
  const id = String(row.id);
  const version = Number(row.version);
  return {
    meta: await openMeta(key, ownerKind, ownerId, id, version, row.meta as Meta),
    secrets: await openSecrets(key, entryAAD(ownerKind, ownerId, id, version), String(row.ciphertext), String(row.nonce)),
  };
}

const putsOf = (fake: Fake) => fake.calls.filter((c) => c.method === 'PUT');

describe('AC1 — lists, finds and opens items with sealed (v: 2) and old meta', () => {
  test('sealed and plain items list with their details, are found by them and open', async () => {
    let github!: RemoteRow;
    const { vault } = await opened(async (fake) => {
      github = await sealRow(PERSONAL, 'user', 'me', {
        id: 'p-gh', name: 'GitHub', updated: T0 + 3000, sealed: true,
        meta: { user: 'octo', url: 'https://github.com', tags: ['work'], folderId: 'f-1' },
        secrets: { password: 'pw-gh' },
      });
      fake.rows.set('personal', [
        github,
        await sealRow(PERSONAL, 'user', 'me', { id: 'f-1', kind: 'folder', name: 'Folder', updated: T0, sealed: true }),
        await sealRow(PERSONAL, 'user', 'me', { id: 'p-old', name: 'Legacy', updated: T0 + 2000, meta: { user: 'old-user' }, secrets: { password: 'pw-old' } }),
        // Another item's sealed meta pasted onto this row: it won't open here.
        { ...(await sealRow(PERSONAL, 'user', 'me', { id: 'p-swap', name: 'Swap', updated: T0 + 4000 })), meta: github.meta },
      ]);
      fake.rows.set('team:t2', [
        await sealRow(TEAM, 'team', 't2', { id: 't2-db', name: 'Grafana', updated: T0 + 1000, sealed: true, meta: { user: 'ops' }, secrets: { password: 'pw-t2' } }),
      ]);
    });
    expect(isSealedMeta(github.meta)).toBe(true);
    const check = async () => {
      expect(vault.entries.map((e) => [e.id, e.name, e.user ?? null])).toEqual([
        ['p-gh', 'GitHub', 'octo'],
        ['p-old', 'Legacy', 'old-user'],
        ['t2-db', 'Grafana', 'ops'],
      ]);
      expect(vault.entries.find((e) => e.id === 'p-gh')).toMatchObject({ url: 'https://github.com', tags: ['work'], folderId: 'f-1' });
      for (const e of vault.entries) {
        expect(e).not.toHaveProperty('enc');
        expect(e).not.toHaveProperty('v');
      }
      const found = (q: string) => vault.entries.filter((e) => matches(e, q)).map((e) => e.id);
      expect(found('octo')).toEqual(['p-gh']);
      expect(found('github.com')).toEqual(['p-gh']);
      expect(found('work')).toEqual(['p-gh']);
      expect(found('legacy')).toEqual(['p-old']);
      expect(found('ops')).toEqual(['t2-db']);
      expect(await vault.secrets('p-gh')).toEqual({ password: 'pw-gh' });
      expect(await vault.secrets('p-old')).toEqual({ password: 'pw-old' });
      expect(await vault.secrets('t2-db')).toEqual({ password: 'pw-t2' });
      const html = renderToStaticMarkup(
        <VaultScreen entries={vault.entries} account="me@example.com" onSecrets={async () => ({})} onLock={() => undefined} />,
      );
      for (const shown of ['GitHub', 'octo', 'Legacy', 'old-user', 'Grafana', 'ops']) expect(html).toContain(shown);
    };
    await check();
    // The same once the old item has been written back sealed.
    await vault.sealOldMeta();
    await check();
  });
});

describe('AC2 — every write sends v: 2 meta; plain meta is stopped', () => {
  test('putEntry refuses plain meta, or a plain field beside sealed meta, before anything is sent', async () => {
    const fake = fakeMelaio();
    const api = new Api('', fake.token, fake.fetch);
    const base = { kind: 'login' as const, ciphertext: 'c', nonce: 'n', keyVersion: 1 };
    const bad: unknown[] = [
      { name: 'GitHub', user: 'octo' },
      { v: 1, name: 'GitHub' },
      { v: 2, enc: { c: 'c', n: 'n' }, name: 'GitHub' },
      { v: 2, enc: { c: 'c', n: 'n' }, folderId: 3 },
      { v: 2 },
    ];
    for (const meta of bad) {
      await expect(api.putEntry('x', { ...base, meta } as never, { scope: 'personal' })).rejects.toThrow(/not sealed/);
    }
    expect(fake.calls).toEqual([]);
    await api.putEntry('x', { ...base, meta: { v: 2, enc: { c: 'c', n: 'n' }, folderId: 'f' } }, { scope: 'personal' });
    expect(fake.calls.map((c) => [c.method, c.path])).toEqual([['PUT', '/api/vault/entries/x?scope=personal']]);
  });

  test('a whole run writes only {v: 2, enc, folderId?}, no clear detail in any body', async () => {
    const { vault, fake } = await opened(async (fake) => {
      fake.rows.set('personal', [
        await sealRow(PERSONAL, 'user', 'me', { id: 'p-a', name: 'Plain name', updated: T0, meta: { user: 'plain-user', url: 'https://plain.example', folderId: 'f-1' }, secrets: { password: 'pw' } }),
        await sealRow(PERSONAL, 'user', 'me', { id: 'f-1', kind: 'folder', name: 'Plain folder', updated: T0 }),
      ]);
      fake.rows.set('team:t1', [
        await sealRow(TEAM, 'team', 't1', { id: 't1-a', name: 'Team plain', updated: T0, meta: { user: 'team-user' }, secrets: { password: 'pw' } }),
      ]);
    });
    await vault.sealOldMeta();
    const puts = putsOf(fake);
    expect(puts).toHaveLength(3);
    for (const c of puts) {
      const meta = (c.body as { meta: Record<string, unknown> }).meta;
      expect(meta.v).toBe(2);
      expect(Object.keys(meta).every((k) => ['enc', 'folderId', 'v'].includes(k))).toBe(true);
      const sent = JSON.stringify(c.body);
      for (const clear of ['Plain name', 'plain-user', 'plain.example', 'Plain folder', 'Team plain', 'team-user']) {
        expect(sent).not.toContain(clear);
      }
    }
  });

  test('no other source sends a request: only api.ts calls fetch, and only putEntry writes an item', () => {
    const all = sources();
    expect(all.length).toBeGreaterThan(5);
    expect(all.filter(([, t]) => /\bfetch\(/.test(code(t))).map(([f]) => f)).toEqual([join('lib', 'api.ts')]);
    // The console's own PUTs (license key, team policy) are in admin.ts; only
    // putEntry in api.ts writes a vault item.
    expect(all.filter(([, t]) => /'PUT'/.test(code(t))).map(([f]) => f)).toEqual([join('lib', 'admin.ts'), join('lib', 'api.ts')]);
    expect(code(readFileSync(join(SRC, 'lib', 'api.ts'), 'utf8'))).toMatch(/if \(!sealedOnly\(body\.meta\)\)/);
  });
});

describe('AC3 — on unlock it writes back sealed the old items it may write, as US-P108.2.2', () => {
  test('personal and admin-team items go sealed, content the same; a read-only team is never written', async () => {
    const before = new Map<string, RemoteRow>();
    const { vault, fake } = await opened(async (fake) => {
      fake.rows.set('personal', [
        await sealRow(PERSONAL, 'user', 'me', { id: 'f-1', kind: 'folder', name: 'Work', updated: T0 }),
        await sealRow(PERSONAL, 'user', 'me', { id: 'p-a', name: 'Alpha', updated: T0 + 1, meta: { user: 'alice', folderId: 'f-1', tags: ['x'] }, secrets: { password: 'pw-a' } }),
        await sealRow(PERSONAL, 'user', 'me', { id: 'p-b', kind: 'note', name: 'Beta', updated: T0 + 2, secrets: { text: 'note-b' } }),
        await sealRow(PERSONAL, 'user', 'me', { id: 'p-s', name: 'Sealed', updated: T0 + 3, sealed: true, secrets: { password: 'pw-s' } }),
      ]);
      fake.rows.set('team:t1', [
        await sealRow(TEAM, 'team', 't1', { id: 't1-a', name: 'Grafana', updated: T0 + 4, meta: { user: 'ops' }, secrets: { password: 'pw-t1' } }),
      ]);
      fake.rows.set('team:t2', [
        await sealRow(TEAM, 'team', 't2', { id: 't2-a', name: 'Readonly', updated: T0 + 5, secrets: { password: 'pw-t2' } }),
      ]);
      for (const list of fake.rows.values()) for (const r of list) before.set(String(r.id), structuredClone(r));
    });
    await vault.sealOldMeta();

    const puts = putsOf(fake);
    expect(puts.map((c) => c.path.split('?')[0]).sort()).toEqual([
      '/api/vault/entries/f-1', '/api/vault/entries/p-a', '/api/vault/entries/p-b', '/api/vault/entries/t1-a',
    ]);
    expect(puts.find((c) => c.path.includes('t1-a'))!.path).toContain('scope=team&teamId=t1');
    expect(puts.every((c) => c.path.includes('scope=personal') || c.path.includes('teamId=t1'))).toBe(true);

    const written = [
      ['personal', 'user', 'me', PERSONAL, ['f-1', 'p-a', 'p-b']],
      ['team:t1', 'team', 't1', TEAM, ['t1-a']],
    ] as const;
    for (const [owner, ownerKind, ownerId, raw, ids] of written) {
      for (const id of ids) {
        const now = fake.rows.get(owner)!.find((r) => r.id === id)!;
        const was = before.get(id)!;
        expect(now.version).toBe(2);
        expect(Object.keys(now.meta as object).sort()).toEqual(id === 'p-a' ? ['enc', 'folderId', 'v'] : ['enc', 'v']);
        const back = await readBack(raw, ownerKind, ownerId, now);
        const old = await readBack(raw, ownerKind, ownerId, was);
        expect(back.meta).toEqual(was.meta);
        expect(back.secrets).toEqual(old.secrets);
      }
    }
    // Already sealed, or a team this account only reads: untouched.
    expect(fake.rows.get('personal')!.find((r) => r.id === 'p-s')).toEqual(before.get('p-s'));
    expect(fake.rows.get('team:t2')).toEqual([before.get('t2-a')]);

    // Still listed and opened here, at the new version.
    expect(vault.entries.find((e) => e.id === 'p-a')).toMatchObject({ name: 'Alpha', user: 'alice', folderId: 'f-1', version: 2 });
    expect(await vault.secrets('p-a')).toEqual({ password: 'pw-a' });
    expect(await vault.secrets('t1-a')).toEqual({ password: 'pw-t1' });
    expect(await vault.secrets('t2-a')).toEqual({ password: 'pw-t2' });

    // Nothing left to move: another run sends nothing, a new pull reads the same.
    expect(await vault.sealOldMeta()).toBe(0);
    expect(putsOf(fake)).toHaveLength(4);
    const names = () => Object.fromEntries(vault.entries.map((e) => [e.id, [e.name, e.user ?? null]]));
    const shown = names();
    await vault.refresh();
    await vault.sealOldMeta();
    expect(names()).toEqual(shown);
    expect(putsOf(fake)).toHaveLength(4);
  });

  test('an item changed in Melaio meanwhile (409) is skipped, never written over, and sealed after the next pull', async () => {
    let raced = false;
    const { vault, fake } = await opened(async (fake) => {
      fake.rows.set('personal', [
        await sealRow(PERSONAL, 'user', 'me', { id: 'p-race', name: 'Race', updated: T0, secrets: { password: 'pw-1' } }),
      ]);
      fake.beforePut = async (id, owner) => {
        if (raced) return;
        raced = true;
        // An older client renames it and changes the password first.
        fake.rows.set(owner, [
          await sealRow(PERSONAL, 'user', 'me', { id, name: 'Race renamed', updated: T0 + 1, version: 2, secrets: { password: 'pw-2' } }),
        ]);
      };
    });
    await vault.sealOldMeta();
    expect(putsOf(fake)).toHaveLength(1);
    const held = fake.rows.get('personal')![0];
    expect(held.version).toBe(2);
    expect(held.meta).toEqual({ name: 'Race renamed' });

    await vault.refresh();
    await vault.sealOldMeta();
    expect(putsOf(fake)).toHaveLength(2);
    const now = fake.rows.get('personal')![0];
    expect(now.version).toBe(3);
    const back = await readBack(PERSONAL, 'user', 'me', now);
    expect(back.meta).toEqual({ name: 'Race renamed' });
    expect(back.secrets).toEqual({ password: 'pw-2' });
    expect(await vault.secrets('p-race')).toEqual({ password: 'pw-2' });
  });

  test('offline halfway: what was written stays sealed, the rest goes on the next unlock, nothing is lost', async () => {
    let offline = false;
    let n = 0;
    const ids = ['a', 'b', 'c'];
    const { vault, fake } = await opened(async (fake) => {
      fake.rows.set('personal', await Promise.all(ids.map((x, i) =>
        sealRow(PERSONAL, 'user', 'me', { id: `p-${x}`, name: `Item ${x}`, updated: T0 + i, secrets: { password: `pw-${x}` } }))));
      fake.beforePut = () => {
        if (++n >= 2 && offline) throw new TypeError('Failed to fetch');
      };
      offline = true;
    });
    await vault.sealOldMeta();
    const rows = () => fake.rows.get('personal')!;
    expect(rows().filter((r) => isSealedMeta(r.meta))).toHaveLength(1);
    expect(rows().filter((r) => r.version === 1 && !isSealedMeta(r.meta))).toHaveLength(2);
    expect(vault.entries.map((e) => e.name).sort()).toEqual(['Item a', 'Item b', 'Item c']);
    for (const x of ids) expect(await vault.secrets(`p-${x}`)).toEqual({ password: `pw-${x}` });

    offline = false;
    vault.lock();
    await vault.unlock(PW);
    await vault.refresh();
    await vault.sealOldMeta();
    for (const r of rows()) {
      expect(isSealedMeta(r.meta)).toBe(true);
      const x = String(r.id).slice(2);
      const back = await readBack(PERSONAL, 'user', 'me', r);
      expect(back.meta).toEqual({ name: `Item ${x}` });
      expect(back.secrets).toEqual({ password: `pw-${x}` });
    }
  });
});

describe('AC4 — no opened meta in localStorage, sessionStorage or IndexedDB after a sync', () => {
  test('after a pull and the sealing run, the stores hold only the wrapped identity and the token', async () => {
    const clear = ['GitHub', 'octo', 'github.com', 'Legacy', 'old-user', 'Grafana', 'team-ops', 'Work'];
    const { vault, store, scratch } = await opened(async (fake) => {
      fake.rows.set('personal', [
        await sealRow(PERSONAL, 'user', 'me', { id: 'p-gh', name: 'GitHub', updated: T0, sealed: true, meta: { user: 'octo', url: 'https://github.com', folderId: 'f-1' }, secrets: { password: 'pw' } }),
        await sealRow(PERSONAL, 'user', 'me', { id: 'f-1', kind: 'folder', name: 'Work', updated: T0 }),
        await sealRow(PERSONAL, 'user', 'me', { id: 'p-old', name: 'Legacy', updated: T0, meta: { user: 'old-user' }, secrets: { password: 'pw' } }),
      ]);
      fake.rows.set('team:t1', [
        await sealRow(TEAM, 'team', 't1', { id: 't1-a', name: 'Grafana', updated: T0, meta: { user: 'team-ops' }, secrets: { password: 'pw' } }),
      ]);
    });
    await vault.sealOldMeta();
    expect(vault.entries.map((e) => e.name).sort()).toEqual(['GitHub', 'Grafana', 'Legacy']);
    expect(store.keys().sort()).toEqual(['device', 'token']);
    expect(scratch.keys()).toEqual([]);
    const kept = [...store.written, ...scratch.written].join('\n');
    for (const word of clear) expect(kept).not.toContain(word);
    vault.lock();
    expect(vault.entries).toEqual([]);
  });

  test('the app keeps nothing else: no IndexedDB, Cache or cookie; the stores take only the identity, token and verifier', () => {
    for (const [f, text] of sources()) {
      const c = code(text);
      expect(c, f).not.toMatch(/\bindexedDB\b|\bIDB[A-Z]\w*|\bcaches\b|openDatabase|document\.cookie|navigator\.storage/);
      if (f !== 'main.tsx') expect(c, f).not.toMatch(/\b(localStorage|sessionStorage)\b/);
      if (f !== join('lib', 'vault.ts')) expect(c, f).not.toMatch(/cfg\.(store|scratch)/);
    }
    const vault = code(readFileSync(join(SRC, 'lib', 'vault.ts'), 'utf8'));
    const keys = [...vault.matchAll(/cfg\.(?:store|scratch)\.set\((\w+)/g)].map((m) => m[1]);
    expect(keys.length).toBeGreaterThan(0);
    expect(new Set(keys)).toEqual(new Set(['DEVICE', 'TOKEN', 'DEVICE_ID', 'VERIFIER']));
  });
});
