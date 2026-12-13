// The crypto the web vault shares with ../melaio-vault-extension/src/lib/crypto.ts,
// accountkey.ts and internal/vault/e2e.go, byte for byte. Only what the web vault
// needs (P114): open the account's keyring with its master password, check the
// MAC on a vault key wrapped for the account, open and seal the entries. Nothing
// here makes an identity, seals a keyring or wraps a key for anyone.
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

// A key's code is 26 characters: 128 bits, so a server can't search for another
// key with the same code (P114, US-P114.1.1; 8 characters, 40 bits, before).
const CODE = 26;

export async function hasX25519(): Promise<boolean> {
  try {
    await crypto.subtle.generateKey({ name: 'X25519' }, false, ['deriveBits']);
    return true;
  } catch {
    return false;
  }
}

// The first 26 characters of base32(SHA-256(public key)), RFC 4648: the code
// the user compares, shown in groups of 4. The extension computes the same.
export async function fingerprint(publicKey: string): Promise<string> {
  const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', unb64(publicKey)));
  let out = '';
  let bits = 0;
  let value = 0;
  for (const byte of digest) {
    value = ((value << 8) | byte) & 0xffff;
    bits += 8;
    while (bits >= 5 && out.length < CODE) {
      out += ALPHABET[(value >>> (bits - 5)) & 31];
      bits -= 5;
    }
    if (out.length === CODE) break;
  }
  return out;
}

const wrapAAD = (ephemeral: Uint8Array, recipient: Uint8Array): Bytes =>
  concat(new Uint8Array([VERSION]), ephemeral, recipient);

// Opens a vault key wrapped for the account's keyring (by the extension or Melaio One).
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

// ---------- The account's keyring (P106), opened here, never sealed ----------
// US-P114.2.4 AC1: the format ../melaio-vault-extension/src/lib/accountkey.ts
// and Go's internal/vault/accountkey.go seal, byte for byte:
//   KEK     = PBKDF2-SHA256(passphrase, salt [16 bytes], iterations) -> 32 bytes
//   check   = HMAC-SHA256(KEK, 'melaio/account-key/check/v1')[0:8]
//   AAD     = 'melaio/account-key/v1|' + accountId + '|' + publicKey
//   wrapped = base64(0x01 || check || nonce [12] || AES-256-GCM(KEK, private [32], AAD))
// The web vault has no way to make one: the extension does.
const RING_FORMAT = 1;
const RING_CHECK = 8;
const RING_SALT = 16;
const MIN_RING_ITERATIONS = 100_000;
const MAX_RING_ITERATIONS = 10_000_000;
const RING_AAD = 'melaio/account-key/v1|';
const RING_CHECK_INFO = 'melaio/account-key/check/v1';
// PKCS#8 of an X25519 private key up to its 32-byte scalar (RFC 8410).
const X25519_PKCS8 = Uint8Array.of(0x30, 0x2e, 0x02, 0x01, 0x00, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x6e, 0x04, 0x22, 0x04, 0x20);

/** The keyring the server keeps (GET /api/vault/keyring), as far as opening it goes. */
export interface Keyring {
  publicKey: string;
  wrappedPrivateKey: string;
  salt: string;
  iterations: number;
}

export type AccountKeyProblem = 'passphrase' | 'damaged';

// 'passphrase': the passphrase is wrong. 'damaged': the keyring can't be read,
// was changed, or belongs to another account.
export class AccountKeyError extends Error {
  readonly problem: AccountKeyProblem;
  constructor(problem: AccountKeyProblem) {
    super(problem === 'passphrase' ? 'wrong passphrase' : 'that keyring is damaged');
    this.name = 'AccountKeyError';
    this.problem = problem;
  }
}

/** An opened keyring, in memory only: none of its keys can be exported. */
export interface OpenedKeyring {
  /** The X25519 private key: opens the vault keys wrapped for the account. */
  key: CryptoKey;
  /** The keyring's public key, base64: the recipient of those wraps. */
  publicKey: string;
  /** The HMAC key that checks their MAC (US-P114.2.1). */
  macKey: CryptoKey;
}

const damaged = (): AccountKeyError => new AccountKeyError('damaged');

export const keyringAAD = (accountId: string, publicKey: string): string => RING_AAD + accountId + '|' + publicKey;

const okIterations = (n: number): boolean =>
  Number.isInteger(n) && n >= MIN_RING_ITERATIONS && n <= MAX_RING_ITERATIONS;

// The public key of an X25519 PKCS#8; WebCrypto gives it only through an extractable copy's JWK.
async function publicOf(pkcs8: Bytes): Promise<string> {
  const copy = await crypto.subtle.importKey('pkcs8', pkcs8, { name: 'X25519' }, true, ['deriveBits']);
  const { x } = await crypto.subtle.exportKey('jwk', copy);
  if (!x) throw damaged();
  return b64(unb64(x.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (x.length % 4)) % 4)));
}

// Opens the account's keyring with its master password. Throws AccountKeyError:
// 'passphrase' when the passphrase is wrong, 'damaged' for anything else, a
// private key that doesn't give the keyring's public key included (a server
// can't swap in its own). The clear scalar is wiped before this returns.
export async function openKeyring(passphrase: string, accountId: string, ring: Keyring): Promise<OpenedKeyring> {
  let raw: Bytes;
  let salt: Bytes;
  try {
    raw = unb64(ring.wrappedPrivateKey);
    salt = unb64(ring.salt);
    if (unb64(ring.publicKey).length !== PUBLIC) throw damaged();
  } catch {
    throw damaged();
  }
  if (!accountId || raw.length !== 1 + RING_CHECK + NONCE + KEY + TAG || raw[0] !== RING_FORMAT) throw damaged();
  if (salt.length !== RING_SALT || !okIterations(ring.iterations)) throw damaged();
  const base = await crypto.subtle.importKey('raw', utf8(passphrase), 'PBKDF2', false, ['deriveBits']);
  const bits = new Uint8Array(
    await crypto.subtle.deriveBits(
      { name: 'PBKDF2', salt, iterations: ring.iterations, hash: 'SHA-256' } as Pbkdf2Params,
      base,
      256,
    ),
  );
  const hmac = await crypto.subtle.importKey('raw', bits, { name: 'HMAC', hash: 'SHA-256' }, false, ['sign']);
  const check = new Uint8Array(await crypto.subtle.sign('HMAC', hmac, utf8(RING_CHECK_INFO))).slice(0, RING_CHECK);
  let diff = 0;
  for (let i = 0; i < RING_CHECK; i++) diff |= check[i] ^ raw[1 + i];
  if (diff !== 0) {
    bits.fill(0);
    throw new AccountKeyError('passphrase');
  }
  const kek = await crypto.subtle.importKey('raw', bits, { name: 'AES-GCM' }, false, ['decrypt']);
  bits.fill(0);
  let scalar: Bytes;
  try {
    scalar = new Uint8Array(
      await crypto.subtle.decrypt(
        {
          name: 'AES-GCM',
          iv: raw.slice(1 + RING_CHECK, 1 + RING_CHECK + NONCE),
          additionalData: utf8(keyringAAD(accountId, ring.publicKey)),
        },
        kek,
        raw.slice(1 + RING_CHECK + NONCE),
      ),
    );
  } catch {
    throw damaged();
  }
  const pkcs8 = concat(X25519_PKCS8, scalar);
  try {
    if (scalar.length !== KEY || (await publicOf(pkcs8)) !== ring.publicKey) throw damaged();
    return {
      key: await crypto.subtle.importKey('pkcs8', pkcs8, { name: 'X25519' }, false, ['deriveBits']),
      publicKey: ring.publicKey,
      macKey: await wrapMacKey(scalar),
    };
  } catch (e) {
    throw e instanceof AccountKeyError ? e : damaged();
  } finally {
    scalar.fill(0);
    pkcs8.fill(0);
  }
}

// ---------- The MAC on a wrap made for the account (P114, US-P114.2.1) ----------
// As the extension's crypto.ts (docs/wrap-mac.md there): HMAC-SHA256 under a key
// HKDF-SHA256 takes from the keyring's private key, so only someone who opened
// the keyring with its master password can make it, and a server can't slip in
// a vault key of its own.
const MAC_INFO = 'melaio wrap mac v1';
const MAC = 32;

// What the MAC covers. recipient (the public key the wrap is for) and wrappedKey
// are base64 and MACed as their bytes; the others as UTF-8, keyVersion in decimal.
export interface WrapFields {
  ownerKind: string;
  ownerId: string;
  keyVersion: number;
  wrappedFor: string;
  recipient: string;
  wrappedKey: string;
}

// The HMAC key of the keyring whose raw 32-byte X25519 private key is given.
export async function wrapMacKey(keyringPrivate: Bytes): Promise<CryptoKey> {
  if (keyringPrivate.length !== KEY) throw new Error('that keyring key is damaged');
  const ikm = await crypto.subtle.importKey('raw', keyringPrivate, 'HKDF', false, ['deriveKey']);
  return crypto.subtle.deriveKey(
    { name: 'HKDF', hash: 'SHA-256', salt: new Uint8Array(), info: utf8(MAC_INFO) } as HkdfParams,
    ikm,
    { name: 'HMAC', hash: 'SHA-256', length: 256 },
    false,
    ['sign', 'verify'],
  );
}

// Each part with its length (4 bytes, big-endian) in front, so no two sets of
// fields give the same bytes ("use" + "rX" is not "user" + "X").
function macInput(f: WrapFields): Bytes {
  if (!Number.isSafeInteger(f.keyVersion) || f.keyVersion < 1) throw new Error('that key version is damaged');
  const recipient = unb64(f.recipient);
  if (recipient.length !== PUBLIC) throw new Error("that recipient's public key is damaged");
  const parts = [utf8(f.ownerKind), utf8(f.ownerId), utf8(String(f.keyVersion)), utf8(f.wrappedFor), recipient, unb64(f.wrappedKey)];
  const out: Uint8Array[] = [];
  for (const p of parts) {
    const n = new Uint8Array(4);
    new DataView(n.buffer).setUint32(0, p.length);
    out.push(n, p);
  }
  return concat(...out);
}

// The MAC, base64.
export async function wrapMac(macKey: CryptoKey, fields: WrapFields): Promise<string> {
  return b64(await crypto.subtle.sign('HMAC', macKey, macInput(fields)));
}

// False when the MAC is missing, malformed or was made over any other field;
// HMAC verify compares in constant time.
export async function checkWrapMac(macKey: CryptoKey, fields: WrapFields, mac: string | undefined): Promise<boolean> {
  try {
    const tag = unb64(mac ?? '');
    if (tag.length !== MAC) return false;
    return await crypto.subtle.verify('HMAC', macKey, tag, macInput(fields));
  } catch {
    return false;
  }
}
