// Base64 in the wire format both sides share: standard alphabet, padded.
// base64url is only for URL parameters (PKCE), never for a stored value.
// Copied from ../melaio-vault-extension/src/lib/b64.ts.

// Bytes is a Uint8Array the WebCrypto calls accept: a view over a plain
// ArrayBuffer. Every helper here returns a fresh, plain buffer.
export type Bytes = Uint8Array<ArrayBuffer>;

export function b64(b: ArrayBuffer | Uint8Array): string {
  const bytes = b instanceof Uint8Array ? b : new Uint8Array(b);
  let s = '';
  for (let i = 0; i < bytes.length; i += 0x8000) {
    s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(s);
}

export function unb64(s: string): Bytes {
  const raw = atob(s);
  const out = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

export const b64url = (b: ArrayBuffer | Uint8Array): string =>
  b64(b).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');

export const utf8 = (s: string): Bytes => new Uint8Array(new TextEncoder().encode(s));

export function concat(...parts: Uint8Array[]): Bytes {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) {
    out.set(p, at);
    at += p.length;
  }
  return out;
}
