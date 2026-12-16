// A fake server for the web vault's tests, and the other side's crypto: what
// the extension does (seal the account's keyring, wrap a vault key for it with
// its MAC) and what a server could try instead.
import type { Fetch, KeyringRes } from '../src/lib/api.ts';
import { b64, concat, unb64, utf8 } from '../src/lib/b64.ts';
import { entryAAD, sealMeta, wrapMac, wrapMacKey } from '../src/lib/crypto.ts';
import type { RemoteRow } from '../src/lib/entries.ts';
import { memoryStore } from '../src/lib/store.ts';
import type { KV } from '../src/lib/store.ts';
import type { KeyWrap, Team } from '../src/lib/types.ts';
import { WebVault } from '../src/lib/vault.ts';
import vectors from './vectors.json' with { type: 'json' };

export const ACCOUNT = { id: 'acct-1', email: 'me@example.com' };

// internal/vault/e2e.go WrapKey, as the extension's devices.ts calls it.
export async function wrapFor(raw: Uint8Array, recipient: string): Promise<string> {
  const member = unb64(recipient);
  const pair = (await crypto.subtle.generateKey({ name: 'X25519' }, true, ['deriveBits'])) as CryptoKeyPair;
  const eph = new Uint8Array(await crypto.subtle.exportKey('raw', pair.publicKey));
  const peer = await crypto.subtle.importKey('raw', member, { name: 'X25519' }, false, []);
  const shared = await crypto.subtle.deriveBits({ name: 'X25519', public: peer } as EcdhKeyDeriveParams, pair.privateKey, 256);
  const aad = concat(new Uint8Array([1]), eph, member);
  const hkdf = await crypto.subtle.importKey('raw', shared, 'HKDF', false, ['deriveBits']);
  const bits = await crypto.subtle.deriveBits(
    { name: 'HKDF', hash: 'SHA-256', salt: aad, info: utf8('melaio/vault-key/v1') } as HkdfParams,
    hkdf,
    256,
  );
  const aes = await crypto.subtle.importKey('raw', bits, { name: 'AES-GCM' }, false, ['encrypt']);
  const nonce = crypto.getRandomValues(new Uint8Array(12));
  const body = new Uint8Array(
    await crypto.subtle.encrypt({ name: 'AES-GCM', iv: nonce, additionalData: aad }, aes, new Uint8Array(raw)),
  );
  return b64(concat(new Uint8Array([1]), eph, nonce, body));
}

export async function otherPublicKey(): Promise<string> {
  const pair = (await crypto.subtle.generateKey({ name: 'X25519' }, true, ['deriveBits'])) as CryptoKeyPair;
  return b64(new Uint8Array(await crypto.subtle.exportKey('raw', pair.publicKey)));
}

// The account keyring of test/vectors.json 'keyring': its key pair is also the
// one 'wrap' and 'wrapMac' use.
export const RING = vectors.keyring;

// The keyring sealed for accountId as the extension's accountkey.ts sealKeyring
// does, at the fewest PBKDF2 rounds the web vault opens.
export async function sealedKeyring(passphrase: string, accountId = ACCOUNT.id, iterations = 100_000): Promise<KeyringRes> {
  const salt = crypto.getRandomValues(new Uint8Array(16));
  const base = await crypto.subtle.importKey('raw', utf8(passphrase), 'PBKDF2', false, ['deriveBits']);
  const bits = await crypto.subtle.deriveBits({ name: 'PBKDF2', salt, iterations, hash: 'SHA-256' }, base, 256);
  const hmac = await crypto.subtle.importKey('raw', bits, { name: 'HMAC', hash: 'SHA-256' }, false, ['sign']);
  const check = new Uint8Array(await crypto.subtle.sign('HMAC', hmac, utf8('melaio/account-key/check/v1'))).slice(0, 8);
  const kek = await crypto.subtle.importKey('raw', bits, { name: 'AES-GCM' }, false, ['encrypt']);
  const nonce = crypto.getRandomValues(new Uint8Array(12));
  const body = new Uint8Array(
    await crypto.subtle.encrypt(
      { name: 'AES-GCM', iv: nonce, additionalData: utf8(`melaio/account-key/v1|${accountId}|${RING.publicKey}`) },
      kek,
      unb64(RING.privateKey),
    ),
  );
  return {
    publicKey: RING.publicKey,
    wrappedPrivateKey: b64(concat(new Uint8Array([1]), check, nonce, body)),
    salt: b64(salt),
    iterations,
    version: 1,
  };
}

// A vault key wrapped for the account's keyring, as GET /api/vault/keys lists
// it. mac 'ok': the MAC the extension puts (US-P114.2.2); 'none': no MAC;
// 'bad': a MAC made over another key version. Personal: ownerId is the account id.
export async function accountWrap(
  raw: Uint8Array,
  ownerKind: 'user' | 'team',
  ownerId: string,
  keyVersion = 1,
  mac: 'ok' | 'none' | 'bad' = 'ok',
): Promise<KeyWrap> {
  const wrappedKey = await wrapFor(raw, RING.publicKey);
  const w: KeyWrap = { ownerKind, ownerId, keyVersion, wrappedKey, wrappedFor: 'account' };
  if (mac === 'none') return w;
  const key = await wrapMacKey(unb64(RING.privateKey));
  const signed = mac === 'bad' ? keyVersion + 1 : keyVersion;
  return {
    ...w,
    mac: await wrapMac(key, { ownerKind, ownerId, keyVersion: signed, wrappedFor: 'account', recipient: RING.publicKey, wrappedKey }),
  };
}

// A WebVault on the fake, wired as main.tsx wires it.
export function makeVault(fake: Fake, store: KV = memoryStore(), scratch: KV = memoryStore()): WebVault {
  return new WebVault({
    apiBase: '',
    melaioBase: 'https://melaio.com',
    redirect: 'https://vault.melaio.com/',
    store,
    scratch,
    fetch: fake.fetch,
  });
}

export interface RowSpec {
  id: string;
  kind?: string;
  name: string;
  updated: number;
  used?: number;
  deleted?: boolean;
  secrets?: Record<string, string>;
  /** More meta beside name and used. */
  meta?: Record<string, unknown>;
  /** P108: the meta sealed as {v: 2, enc, folderId?}; otherwise plain, as before P108. */
  sealed?: boolean;
  version?: number;
}

// A row as GET /api/vault returns it, sealed the way Melaio One seals it.
export async function sealRow(rawKey: Uint8Array, ownerKind: 'user' | 'team', ownerId: string, row: RowSpec): Promise<RemoteRow> {
  const key = await crypto.subtle.importKey('raw', new Uint8Array(rawKey), { name: 'AES-GCM' }, false, ['encrypt']);
  const version = row.version ?? 1;
  const plain = { name: row.name, ...(row.used ? { used: row.used } : {}), ...row.meta };
  const meta = row.sealed ? { ...(await sealMeta(key, ownerKind, ownerId, row.id, version, plain)) } : plain;
  const nonce = crypto.getRandomValues(new Uint8Array(12));
  const ciphertext = new Uint8Array(
    await crypto.subtle.encrypt(
      { name: 'AES-GCM', iv: nonce, additionalData: utf8(entryAAD(ownerKind, ownerId, row.id, version)) },
      key,
      utf8(JSON.stringify(row.secrets ?? {})),
    ),
  );
  return {
    id: row.id,
    kind: row.kind ?? 'login',
    meta,
    ciphertext: b64(ciphertext),
    nonce: b64(nonce),
    version,
    keyVersion: 1,
    updatedAt: row.updated,
    deleted: row.deleted ?? false,
  };
}

export interface Call { method: string; path: string; body?: unknown; auth?: string }

export interface Fake {
  fetch: Fetch;
  calls: Call[];
  token: string;
  pending: boolean;
  revoked: boolean;
  keys: KeyWrap[];
  teams: Team[];
  /** 'personal' or 'team:<id>' → rows. */
  rows: Map<string, RemoteRow[]>;
  /** US-P106.6.1: PATCH /api/vault/teams/{id} answers this status (403, or 404/405 for a server without the route). */
  patchStatus?: number;
  /** US-P106.6.1: PATCH answers 200 but the team's flag doesn't move. */
  ignorePatch?: boolean;
  /** Runs before a PUT is answered: another client writing meanwhile, or the network going (throw). */
  beforePut?: (id: string, owner: string) => void | Promise<void>;
  /** GET /api/vault/keyring: the account's keyring; null answers a JSON 404. */
  keyring: KeyringRes | null;
  /** GET /api/vault/keyring answers this instead: a 5xx, or 404 as an HTML page (no such route). */
  keyringStatus?: number;
  /** Every request fails as fetch does without a network. */
  offline?: boolean;
}

export function fakeMelaio(): Fake {
  const fake: Fake = {
    fetch: async () => new Response(null),
    calls: [],
    token: 'mld_web',
    pending: true,
    revoked: false,
    keys: [],
    teams: [],
    rows: new Map(),
    keyring: null,
  };
  fake.fetch = async (input, init = {}) => {
    const url = new URL(input, 'https://vault.test');
    const method = init.method ?? 'GET';
    const auth = new Headers(init.headers).get('authorization') ?? undefined;
    const body = typeof init.body === 'string' ? JSON.parse(init.body) : undefined;
    fake.calls.push({ method, path: url.pathname + url.search, body, auth });
    if (fake.offline) throw new TypeError('Failed to fetch');
    const reply = (status: number, value: unknown) =>
      new Response(JSON.stringify(value), { status, headers: { 'content-type': 'application/json' } });
    if (url.pathname === '/api/extension/token' && method === 'POST') {
      return reply(200, { token: fake.token, deviceId: 'dev-web', account: ACCOUNT });
    }
    if (fake.revoked || auth !== `Bearer ${fake.token}`) return reply(401, { error: 'unauthorized' });
    // As the server's callerOf: with an account keyring a browser no longer waits (P106).
    const pending = fake.pending && !fake.keyring;
    if (url.pathname === '/api/extension/me') {
      return reply(200, { account: ACCOUNT, teams: fake.teams, device: { id: 'dev-web', pending } });
    }
    if (url.pathname === '/api/vault/keys') return reply(200, { keys: pending ? [] : fake.keys });
    if (url.pathname === '/api/vault/keyring' && method === 'GET') {
      if (fake.keyringStatus === 404) return new Response('<!DOCTYPE html><title>Not here</title>', { status: 404 });
      if (fake.keyringStatus) return reply(fake.keyringStatus, { error: 'something broke' });
      return fake.keyring ? reply(200, fake.keyring) : reply(404, { error: 'this account has no keyring yet' });
    }
    const owner = url.searchParams.get('scope') === 'team' ? `team:${url.searchParams.get('teamId')}` : 'personal';
    if (url.pathname === '/api/vault') {
      return reply(200, { entries: fake.rows.get(owner) ?? [] });
    }
    // PUT /api/vault/entries/:id: If-Match on the version held, else 409 with Melaio's copy.
    const put = url.pathname.match(/^\/api\/vault\/entries\/([^/]+)$/);
    if (put && method === 'PUT') {
      const id = decodeURIComponent(put[1]);
      await fake.beforePut?.(id, owner);
      const list = fake.rows.get(owner) ?? [];
      const at = list.findIndex((r) => r.id === id);
      const current = at >= 0 ? list[at] : undefined;
      const ifMatch = new Headers(init.headers).get('if-match');
      if (current ? String(current.version) !== ifMatch : ifMatch !== null) {
        return reply(409, { error: 'version_conflict', current });
      }
      const next: RemoteRow = {
        id,
        ...(body as object),
        version: Number(current?.version ?? 0) + 1,
        updatedAt: Date.now(),
        deleted: false,
      };
      if (at >= 0) list[at] = next;
      else list.push(next);
      fake.rows.set(owner, list);
      return reply(200, { id, version: next.version, updatedAt: next.updatedAt });
    }
    // melaio-web PATCH /api/vault/teams/{id} (US-P106.6.1): the owner only.
    const flag = url.pathname.match(/^\/api\/vault\/teams\/([^/]+)$/);
    if (flag && method === 'PATCH') {
      if (fake.patchStatus === 403) return reply(403, { error: 'only the owner can do that' });
      if (fake.patchStatus) return new Response('<!DOCTYPE html><title>Not here</title>', { status: fake.patchStatus });
      const team = fake.teams.find((x) => x.id === decodeURIComponent(flag[1]));
      if (!team || team.role !== 'owner') return reply(403, { error: 'only the owner can do that' });
      if (!fake.ignorePatch) team.autoConfirm = body.autoConfirm;
      return reply(200, { id: team.id, autoConfirm: body.autoConfirm });
    }
    return reply(404, { error: 'not found' });
  };
  return fake;
}
