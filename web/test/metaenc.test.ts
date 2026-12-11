// US-P108.1.1/AC5: the web vault seals and opens meta in the format the
// extension and Melaio One share, checked against the same vectors.
import { describe, expect, test } from 'vitest';
import { unb64, utf8 } from '../src/lib/b64.ts';
import { entryAAD, isSealedMeta, metaAAD, open, openMeta, seal, sealMeta } from '../src/lib/crypto.ts';
import type { Meta } from '../src/lib/crypto.ts';
import vectors from './vectors.json';

type V = (typeof vectors.meta)[number];
const keyOf = (v: V) => crypto.subtle.importKey('raw', unb64(v.vaultKey), { name: 'AES-GCM' }, false, ['encrypt', 'decrypt']);
const ids = (v: V) => [v.ownerKind, v.ownerId, v.entryId, v.version] as const;

describe('AC5 — the web vault seals and opens the shared meta vectors', () => {
  test('has a personal and a team vector, and opens both to their meta', async () => {
    expect(vectors.meta.map((v) => v.ownerKind).sort()).toEqual(['team', 'user']);
    for (const v of vectors.meta) {
      expect(metaAAD(...ids(v))).toBe(v.aad);
      expect(await openMeta(await keyOf(v), ...ids(v), v.sealed as Meta)).toEqual(v.meta);
    }
  });

  test('seals to {v: 2, enc, folderId?} and opens back', async () => {
    for (const v of vectors.meta) {
      const key = await keyOf(v);
      const sealed = await sealMeta(key, ...ids(v), v.meta as Meta);
      expect(isSealedMeta(sealed)).toBe(true);
      expect(Object.keys(sealed).sort()).toEqual(Object.keys(v.sealed).sort());
      expect(sealed.folderId).toBe((v.sealed as Meta).folderId);
      expect(await openMeta(key, ...ids(v), sealed as unknown as Meta)).toEqual(v.meta);
    }
  });

  test('refuses another entry, another version and the bundle AAD; old meta passes through', async () => {
    const v = vectors.meta[0];
    const key = await keyOf(v);
    const [kind, owner, entry, version] = ids(v);
    const sealed = v.sealed as Meta;
    await expect(openMeta(key, kind, owner, 'another-entry', version, sealed)).rejects.toThrow("can't be opened");
    await expect(openMeta(key, kind, owner, entry, version + 1, sealed)).rejects.toThrow("can't be opened");
    await expect(open(key, entryAAD(...ids(v)), v.sealed.enc.c, v.sealed.enc.n)).rejects.toThrow();
    const bundle = await seal(key, entryAAD(...ids(v)), utf8('{"name":"x"}'));
    await expect(openMeta(key, ...ids(v), { v: 2, enc: { c: bundle.ciphertext, n: bundle.nonce } })).rejects.toThrow("can't be opened");
    const old: Meta = { name: 'GitHub', folderId: 'f1' };
    expect(await openMeta(key, ...ids(v), old)).toBe(old);
  });
});
