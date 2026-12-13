// Vault keys by owner ("user:me", "team:<id>") and key version, copied from
// ../melaio-vault-extension/src/lib/keyring.ts.
export class Keyring<K> {
  private readonly byOwner = new Map<string, Map<number, K>>();

  set(owner: string, version: number, key: K): void {
    let versions = this.byOwner.get(owner);
    if (!versions) {
      versions = new Map();
      this.byOwner.set(owner, versions);
    }
    versions.set(version, key);
  }

  get(owner: string, version: number): K | undefined {
    return this.byOwner.get(owner)?.get(version);
  }

  has(owner: string): boolean {
    return (this.byOwner.get(owner)?.size ?? 0) > 0;
  }

  get size(): number {
    return this.byOwner.size;
  }

  newest(owner: string): { key: K; version: number } | undefined {
    const versions = this.byOwner.get(owner);
    if (!versions?.size) return undefined;
    const version = Math.max(...versions.keys());
    return { key: versions.get(version)!, version };
  }

  clear(): void {
    this.byOwner.clear();
  }
}

// The key that opens an entry sealed at keyVersion (0 or missing counts as 1).
export function keyFor<K>(ring: Keyring<K>, owner: string, keyVersion: number | undefined): K {
  const version = Math.max(Number(keyVersion) || 1, 1);
  const key = ring.get(owner, version);
  if (key) return key;
  const newest = ring.newest(owner);
  if (!newest) throw new Error("That vault isn't unlocked.");
  if (version > newest.version) {
    throw new Error('This item uses a newer vault key than this browser has. Open the vault once in the extension or Melaio One.');
  }
  throw new Error("This item's older vault key isn't in this browser. Open it once in Melaio One to re-seal it.");
}
