// US-P126.1.1: the self-hosted web vault opens share links in the format the
// extension makes, checked against the same `share` vector (copied here from
// the extension's testdata/vectors.json, and compared with it when it's beside).
import { existsSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, test } from 'vitest';
import { b64, unb64, utf8 } from '../src/lib/b64.ts';
import { SHARE_AAD, newShareKey, openShare, parseShareUrl, sealShare, shareSecrets, shareUrl } from '../src/lib/sharelink.ts';
import type { SharePlain } from '../src/lib/sharelink.ts';

const v = {
  rootKey: 'AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8',
  encKey: 'mkrVgfXJHG0NpzB3Sk1f5XWZPjA70V/RkcjJlS++rEA=',
  access: '6wpHTuqUpEi0nrl4lfX7pOR5gv5u0qONYPv0aj8gnV0=',
  nonce: 'oKGio6Slpqeoqaqr',
  ciphertext:
    'uesDbptQ87FoF32EZdbOl3C2HJnReMMwSKXW/tnEqBkAGql0hx5eFtO18KTZjjb3/Q0uj/CvfRGKMRPe4+Yrme0RXlSkKiln3M+6O2IL8HKbLkw5r55jS74zMwF4pPvEt5ipVj9t9Kv3ZKGjIfFHcSTyx8WEO9bIctC+OXaFq5A6N0s2OTSjjkquvA80EaHNH1fhMF/DRtVFJt7kcKEngZyqjMt18Q==',
  plain: {
    v: 1,
    kind: 'login',
    name: 'Máy chủ khách hàng',
    url: 'https://example.com/login',
    user: 'alice@example.com',
    password: 'p@ss "word"\nline2',
  },
  base: 'https://vault.melaio.com',
  id: 'AAECAwQFBgcICQoLDA0ODw',
  url: 'https://vault.melaio.com/s/AAECAwQFBgcICQoLDA0ODw#AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8',
};
const plain = v.plain as SharePlain;
const here = dirname(fileURLToPath(import.meta.url));
const extVectors = join(here, '../../../melaio-vault-extension/testdata/vectors.json');

async function sealRaw(key: string, body: unknown): Promise<{ ciphertext: string; nonce: string }> {
  const { encKey } = await shareSecrets(key);
  const k = await crypto.subtle.importKey('raw', encKey, { name: 'AES-GCM' }, false, ['encrypt']);
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const ct = await crypto.subtle.encrypt({ name: 'AES-GCM', iv, additionalData: utf8(SHARE_AAD) }, k, utf8(JSON.stringify(body)));
  return { ciphertext: b64(ct), nonce: b64(iv) };
}

describe('AC1 — the same encryption key, access code and plaintext as the extension', () => {
  test('derives and opens the vector', async () => {
    const s = await shareSecrets(v.rootKey);
    expect(b64(s.encKey)).toBe(v.encKey);
    expect(s.access).toBe(v.access);
    expect(await openShare(v.rootKey, v.ciphertext, v.nonce)).toEqual(v.plain);
    expect(await sealShare(v.rootKey, plain, unb64(v.nonce))).toEqual({ ciphertext: v.ciphertext, nonce: v.nonce, access: v.access });
  });

  test.skipIf(!existsSync(extVectors))("is the extension's own vector", () => {
    const { note: _note, ...theirs } = JSON.parse(readFileSync(extVectors, 'utf8')).share;
    expect(theirs).toEqual(v);
  });
});

describe('AC2 — a wrong key, changed content or unknown version fails', () => {
  test('wrong key', async () => {
    await expect(openShare(newShareKey(), v.ciphertext, v.nonce)).rejects.toMatchObject({ code: 'decrypt' });
  });

  test('changed ciphertext or nonce', async () => {
    const ct = unb64(v.ciphertext);
    ct[3] ^= 1;
    await expect(openShare(v.rootKey, b64(ct), v.nonce)).rejects.toMatchObject({ code: 'decrypt' });
    const iv = unb64(v.nonce);
    iv[0] ^= 1;
    await expect(openShare(v.rootKey, v.ciphertext, b64(iv))).rejects.toMatchObject({ code: 'decrypt' });
  });

  test('unknown version', async () => {
    const key = newShareKey();
    const s = await sealRaw(key, { ...v.plain, v: 2 });
    await expect(openShare(key, s.ciphertext, s.nonce)).rejects.toMatchObject({ code: 'version' });
  });
});

test('AC3 — opening keeps only the format fields', async () => {
  const key = newShareKey();
  const s = await sealRaw(key, { ...v.plain, totp: 'JBSWY3DPEHPK3PXP', recovery: 'a', fields: '[]' });
  expect(await openShare(key, s.ciphertext, s.nonce)).toEqual(v.plain);
});

describe('AC4 — reading a link', () => {
  test('gives back its id and key', () => {
    expect(shareUrl(v.base, v.id, v.rootKey)).toBe(v.url);
    expect(parseShareUrl(v.url)).toEqual({ id: v.id, key: v.rootKey });
  });

  test('without the part after # it is incomplete', () => {
    const bare = v.url.split('#')[0];
    expect(() => parseShareUrl(bare)).toThrow(expect.objectContaining({ code: 'incomplete' }));
    expect(() => parseShareUrl(`${bare}#`)).toThrow(expect.objectContaining({ code: 'incomplete' }));
  });
});
