// P126 share links: a copy of one item, sealed in the extension with a key
// that lives only after the `#` of the link, so the server never sees it.
// Format: ../melaio-vault-extension/specs/P126-link-chia-se-co-han/design.md.
// Same as the extension's src/lib/sharelink.ts and melaio-vault-web's, without
// sharePlain: the web vault opens links, it doesn't make them. The extension's
// testdata/vectors.json `share` vector is checked in test/sharelink.test.ts.
import { b64, b64url, unb64, utf8 } from './b64.ts';
import type { Bytes } from './b64.ts';

export const SHARE_VERSION = 1;
export const SHARE_AAD = 'melaio/share/v1';
const ENC_INFO = 'melaio/share/enc/v1';
const ACCESS_INFO = 'melaio/share/access/v1';
const KEY_BYTES = 32;
const NONCE_BYTES = 12;

export const SHARE_KINDS = ['login', 'note', 'api'] as const;
export type ShareKind = (typeof SHARE_KINDS)[number];
export const isShareKind = (k: unknown): k is ShareKind => (SHARE_KINDS as readonly unknown[]).includes(k);

// The plaintext of a link: these fields only, never a TOTP key, recovery
// codes or custom fields.
export interface SharePlain {
  v: typeof SHARE_VERSION;
  kind: ShareKind;
  name: string;
  url?: string;
  user?: string;
  password?: string;
  text?: string;
  clientId?: string;
}
const OPTIONAL = ['url', 'user', 'password', 'text', 'clientId'] as const;

export type ShareErrorCode = 'key' | 'decrypt' | 'version' | 'content' | 'kind';
export class ShareError extends Error {
  readonly code: ShareErrorCode;
  constructor(code: ShareErrorCode, message: string) {
    super(message);
    this.code = code;
    this.name = 'ShareError';
  }
}

export type ShareLinkErrorCode = 'invalid' | 'incomplete';
export class ShareLinkError extends Error {
  readonly code: ShareLinkErrorCode;
  constructor(code: ShareLinkErrorCode, message: string) {
    super(message);
    this.code = code;
    this.name = 'ShareLinkError';
  }
}

function unb64url(s: string): Bytes | null {
  if (!/^[A-Za-z0-9_-]*$/.test(s) || s.length % 4 === 1) return null;
  try {
    return unb64(s.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (s.length % 4)) % 4));
  } catch {
    return null;
  }
}

const rootOf = (key: string): Bytes | null => {
  const raw = unb64url(key);
  return raw && raw.length === KEY_BYTES ? raw : null;
};

/** A new link's root key: 32 random bytes, base64url. */
export const newShareKey = (): string => b64url(crypto.getRandomValues(new Uint8Array(KEY_BYTES)));

export interface ShareSecrets {
  /** The AES-256-GCM key, raw. */
  encKey: Bytes;
  /** What the server is shown to open the link (it keeps only its SHA-256), base64. */
  access: string;
}

// HKDF-SHA256 over the root key, empty salt: two independent 32-byte values.
export async function shareSecrets(key: string): Promise<ShareSecrets> {
  const root = rootOf(key);
  if (!root) throw new ShareError('key', 'that share key is not 32 bytes of base64url');
  const ikm = await crypto.subtle.importKey('raw', root, 'HKDF', false, ['deriveBits']);
  const derive = async (info: string): Promise<Bytes> =>
    new Uint8Array(
      await crypto.subtle.deriveBits(
        { name: 'HKDF', hash: 'SHA-256', salt: new Uint8Array(0), info: utf8(info) },
        ikm,
        KEY_BYTES * 8,
      ),
    );
  const [encKey, access] = await Promise.all([derive(ENC_INFO), derive(ACCESS_INFO)]);
  return { encKey, access: b64(access) };
}

const aesKey = (raw: Bytes): Promise<CryptoKey> =>
  crypto.subtle.importKey('raw', raw, { name: 'AES-GCM' }, false, ['encrypt', 'decrypt']);

// The format's fields only, in its order, empty ones left out.
function clean(p: Record<string, unknown>): SharePlain {
  if (p.v !== SHARE_VERSION) throw new ShareError('version', `share format version ${String(p.v)} is not known`);
  if (!isShareKind(p.kind)) throw new ShareError('kind', `a ${String(p.kind)} item can't be shared by link`);
  if (typeof p.name !== 'string') throw new ShareError('content', 'the shared item has no name');
  const out: SharePlain = { v: SHARE_VERSION, kind: p.kind, name: p.name };
  for (const f of OPTIONAL) {
    const x = p[f];
    if (x === undefined || x === null || x === '') continue;
    if (typeof x !== 'string') throw new ShareError('content', `the shared ${f} is not text`);
    out[f] = x;
  }
  return out;
}

export interface SealedShare {
  ciphertext: string;
  nonce: string;
  access: string;
}

// `nonce` is for the vectors only; leave it out.
export async function sealShare(
  key: string,
  plain: SharePlain,
  nonce: Bytes = crypto.getRandomValues(new Uint8Array(NONCE_BYTES)),
): Promise<SealedShare> {
  const body = clean(plain as unknown as Record<string, unknown>);
  if (nonce.length !== NONCE_BYTES) throw new ShareError('key', 'a share nonce is 12 bytes');
  const { encKey, access } = await shareSecrets(key);
  const ct = await crypto.subtle.encrypt(
    { name: 'AES-GCM', iv: nonce, additionalData: utf8(SHARE_AAD) },
    await aesKey(encKey),
    utf8(JSON.stringify(body)),
  );
  return { ciphertext: b64(ct), nonce: b64(nonce), access };
}

// Opens what OPEN returned. A wrong key, a changed ciphertext or nonce, or an
// unknown version throws a ShareError and gives back nothing.
export async function openShare(key: string, ciphertext: string, nonce: string): Promise<SharePlain> {
  const { encKey } = await shareSecrets(key);
  const damaged = () => new ShareError('decrypt', 'that link could not be opened: wrong key or changed content');
  let iv: Bytes;
  let body: Bytes;
  try {
    iv = unb64(nonce);
    body = unb64(ciphertext);
  } catch {
    throw damaged();
  }
  if (iv.length !== NONCE_BYTES) throw damaged();
  let raw: ArrayBuffer;
  try {
    raw = await crypto.subtle.decrypt({ name: 'AES-GCM', iv, additionalData: utf8(SHARE_AAD) }, await aesKey(encKey), body);
  } catch {
    throw damaged();
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(raw));
  } catch {
    throw new ShareError('content', 'the shared content is not JSON');
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new ShareError('content', 'the shared content is not an object');
  }
  return clean(parsed as Record<string, unknown>);
}

/** `<web vault>/s/<id>#<root key>`. */
export const shareUrl = (base: string, id: string, key: string): string =>
  `${base.replace(/\/+$/, '')}/s/${encodeURIComponent(id)}#${key}`;

export interface ShareLink {
  id: string;
  key: string;
}

// Reads a link back. Without the part after `#` (or with it cut short) the
// link is incomplete: the key is not there to open it.
export function parseShareUrl(input: string): ShareLink {
  let u: URL;
  try {
    u = new URL(input.trim());
  } catch {
    throw new ShareLinkError('invalid', 'that is not a link');
  }
  const m = /\/s\/([A-Za-z0-9_-]+)\/?$/.exec(u.pathname);
  if (!m) throw new ShareLinkError('invalid', 'that is not a share link');
  const key = u.hash.replace(/^#/, '');
  if (!key) throw new ShareLinkError('incomplete', 'the link is missing the part after #');
  if (!rootOf(key)) throw new ShareLinkError('incomplete', 'the part after # is cut short or damaged');
  return { id: m[1], key };
}
