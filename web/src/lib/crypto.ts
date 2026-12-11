// The crypto the web vault shares with ../melaio-vault-extension/src/lib/crypto.ts
// and internal/vault/e2e.go, byte for byte. Only what an approved browser needs:
// its own identity, the vault keys wrapped for it, the entries. Nothing here
// wraps a key for another browser (P105: the web vault is only approved).
import { b64, concat, unb64, utf8 } from './b64.ts';
import type { Bytes } from './b64.ts';
import type { SecretsBundle } from './types.ts';

const INFO = 'melaio/vault-key/v1';
const VERSION = 1;
const NONCE = 12;
const PUBLIC = 32;
const TAG = 16;
const KEY = 32;
const ALPHABET = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';

export const DEFAULT_ITERATIONS = 600_000;

export async function hasX25519(): Promise<boolean> {
  try {
    await crypto.subtle.generateKey({ name: 'X25519' }, false, ['deriveBits']);
    return true;
  } catch {
    return false;
  }
}

export interface Identity {
  key: CryptoKey;
  publicKey: string; // base64, raw 32 bytes
  privatePkcs8: string; // base64 PKCS#8; wrapped by the master password before it is stored
}

export async function newIdentity(): Promise<Identity> {
  const pair = (await crypto.subtle.generateKey({ name: 'X25519' }, true, ['deriveBits'])) as CryptoKeyPair;
  const pub = new Uint8Array(await crypto.subtle.exportKey('raw', pair.publicKey));
  const pkcs8 = new Uint8Array(await crypto.subtle.exportKey('pkcs8', pair.privateKey));
  return { key: await importIdentity(b64(pkcs8)), publicKey: b64(pub), privatePkcs8: b64(pkcs8) };
}

export async function importIdentity(pkcs8: string): Promise<CryptoKey> {
  return crypto.subtle.importKey('pkcs8', unb64(pkcs8), { name: 'X25519' }, false, ['deriveBits']);
}

// Eight characters of base32(SHA-256(public key)): the code the user compares
// in the browser that approves this one.
export async function fingerprint(publicKey: string): Promise<string> {
  const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', unb64(publicKey)));
  let out = '';
  let bits = 0;
  let value = 0;
  for (const byte of digest) {
    value = ((value << 8) | byte) & 0xffff;
    bits += 8;
    while (bits >= 5 && out.length < 8) {
      out += ALPHABET[(value >>> (bits - 5)) & 31];
      bits -= 5;
    }
    if (out.length === 8) break;
  }
  return out;
}

const wrapAAD = (ephemeral: Uint8Array, recipient: Uint8Array): Bytes =>
  concat(new Uint8Array([VERSION]), ephemeral, recipient);

// Opens a vault key wrapped for this browser (by Melaio One or an extension).
export async function unwrapKey(wrapped: string, key: CryptoKey, recipient: string): Promise<Bytes> {
  const raw = unb64(wrapped);
  if (raw.length < 1 + PUBLIC + NONCE + TAG || raw[0] !== VERSION) throw new Error('that wrapped key is damaged');
  const ephemeral = raw.slice(1, 1 + PUBLIC);
  const nonce = raw.slice(1 + PUBLIC, 1 + PUBLIC + NONCE);
  const body = new Uint8Array(raw.slice(1 + PUBLIC + NONCE)) as Bytes;
  const aad = wrapAAD(ephemeral, unb64(recipient));
  const peer = await crypto.subtle.importKey('raw', ephemeral, { name: 'X25519' }, false, []);
  const shared = new Uint8Array(
    await crypto.subtle.deriveBits({ name: 'X25519', public: peer } as EcdhKeyDeriveParams, key, 256),
  );
  const hkdf = await crypto.subtle.importKey('raw', shared, 'HKDF', false, ['deriveBits']);
  shared.fill(0);
  const bits = await crypto.subtle.deriveBits(
    { name: 'HKDF', hash: 'SHA-256', salt: aad, info: utf8(INFO) } as HkdfParams,
    hkdf,
    256,
  );
  const aes = await crypto.subtle.importKey('raw', bits, { name: 'AES-GCM' }, false, ['decrypt']);
  return new Uint8Array(await crypto.subtle.decrypt({ name: 'AES-GCM', iv: nonce, additionalData: aad }, aes, body));
}

// A clear vault key as a non-extractable AES key; it also seals, as P108
// writes items back with their meta sealed.
export async function vaultKey(raw: Bytes): Promise<CryptoKey> {
  if (raw.length !== KEY) throw new Error('that vault key is damaged');
  return crypto.subtle.importKey('raw', raw, { name: 'AES-GCM' }, false, ['encrypt', 'decrypt']);
}

export async function open(key: CryptoKey, aad: string, ciphertext: string, nonce: string): Promise<Bytes> {
  const body = unb64(ciphertext);
  const iv = unb64(nonce);
  if (iv.length !== NONCE) throw new Error('that nonce is damaged');
  return new Uint8Array(
    await crypto.subtle.decrypt({ name: 'AES-GCM', iv, additionalData: utf8(aad) }, key, body),
  );
}

export async function openSecrets(key: CryptoKey, aad: string, ciphertext: string, nonce: string): Promise<SecretsBundle> {
  try {
    return JSON.parse(new TextDecoder().decode(await open(key, aad, ciphertext, nonce))) as SecretsBundle;
  } catch {
    throw new Error("the saved secrets can't be opened");
  }
}

// ownerKind|ownerID|entryID|version, as internal/vault/e2e.go builds it.
export const entryAAD = (ownerKind: string, ownerId: string, entryId: string, version: number): string =>
  [ownerKind, ownerId, entryId, String(version)].join('|');

// An entry's meta sealed with its vault key (P108), as the extension's
// src/lib/metaenc.ts and internal/vault/e2e.go SealMeta build it:
// {v: 2, enc: {c, n}, folderId?}, AAD = entryAAD + "|meta", only folderId plain.
export const metaAAD = (ownerKind: string, ownerId: string, entryId: string, version: number): string =>
  `${entryAAD(ownerKind, ownerId, entryId, version)}|meta`;

export const META_VERSION = 2;

export type Meta = Record<string, unknown>;

export interface SealedMeta {
  v: typeof META_VERSION;
  enc: { c: string; n: string };
  folderId?: string;
}

export const isSealedMeta = (meta: unknown): meta is SealedMeta =>
  !!meta && typeof meta === 'object' && (meta as Meta).v === META_VERSION;

export async function seal(key: CryptoKey, aad: string, plain: Bytes): Promise<{ ciphertext: string; nonce: string }> {
  const nonce = crypto.getRandomValues(new Uint8Array(NONCE));
  const body = new Uint8Array(
    await crypto.subtle.encrypt({ name: 'AES-GCM', iv: nonce, additionalData: utf8(aad) }, key, plain),
  );
  return { ciphertext: b64(body), nonce: b64(nonce) };
}

export async function sealMeta(
  key: CryptoKey,
  ownerKind: string,
  ownerId: string,
  entryId: string,
  version: number,
  meta: Meta,
): Promise<SealedMeta> {
  const { folderId, ...rest } = meta;
  const { ciphertext, nonce } = await seal(key, metaAAD(ownerKind, ownerId, entryId, version), utf8(JSON.stringify(rest)));
  const out: SealedMeta = { v: META_VERSION, enc: { c: ciphertext, n: nonce } };
  if (typeof folderId === 'string' && folderId) out.folderId = folderId;
  return out;
}

// Sealed meta opens back to what sealMeta was given, folderId included; old
// plain meta comes back as it is. A wrong key, AAD or damaged blob throws.
export async function openMeta(
  key: CryptoKey,
  ownerKind: string,
  ownerId: string,
  entryId: string,
  version: number,
  meta: Meta,
): Promise<Meta> {
  if (!isSealedMeta(meta)) return meta;
  const { enc, folderId } = meta;
  let out: unknown;
  try {
    if (typeof enc?.c !== 'string' || typeof enc?.n !== 'string') throw new Error('no blob');
    out = JSON.parse(new TextDecoder().decode(await open(key, metaAAD(ownerKind, ownerId, entryId, version), enc.c, enc.n)));
  } catch {
    throw new Error("the item's details can't be opened");
  }
  if (!out || typeof out !== 'object' || Array.isArray(out)) throw new Error("the item's details are damaged");
  return typeof folderId === 'string' && folderId ? { ...(out as Meta), folderId } : (out as Meta);
}

export const newSalt = (): string => b64(crypto.getRandomValues(new Uint8Array(16)));

// The key that opens this browser's identity, derived from its master password.
export async function deriveKek(passphrase: string, salt: string, iterations = DEFAULT_ITERATIONS): Promise<CryptoKey> {
  const base = await crypto.subtle.importKey('raw', utf8(passphrase), 'PBKDF2', false, ['deriveKey']);
  return crypto.subtle.deriveKey(
    { name: 'PBKDF2', salt: unb64(salt), iterations, hash: 'SHA-256' } as Pbkdf2Params,
    base,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt'],
  );
}

export async function wrapBytes(kek: CryptoKey, raw: Bytes): Promise<string> {
  const nonce = crypto.getRandomValues(new Uint8Array(NONCE));
  const body = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv: nonce }, kek, raw));
  return b64(concat(nonce, body));
}

export async function unwrapBytes(kek: CryptoKey, wrapped: string): Promise<Bytes> {
  const raw = unb64(wrapped);
  if (raw.length <= NONCE) throw new Error('that key is damaged');
  return new Uint8Array(
    await crypto.subtle.decrypt({ name: 'AES-GCM', iv: raw.slice(0, NONCE) }, kek, raw.slice(NONCE)),
  );
}
