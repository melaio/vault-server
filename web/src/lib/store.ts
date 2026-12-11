// Small key-value stores: localStorage for what survives a reload (the wrapped
// identity, the device token), sessionStorage for this tab's PKCE verifier.
// Never a clear key: those live in WebVault's memory only.
export interface KV {
  get(key: string): string | null;
  set(key: string, value: string): void;
  remove(key: string): void;
}

const PREFIX = 'melaio-vault:';

export const browserStore = (s: Storage): KV => ({
  get: (key) => s.getItem(PREFIX + key),
  set: (key, value) => s.setItem(PREFIX + key, value),
  remove: (key) => s.removeItem(PREFIX + key),
});

export function memoryStore(): KV & { keys(): string[] } {
  const m = new Map<string, string>();
  return {
    get: (key) => m.get(key) ?? null,
    set: (key, value) => {
      m.set(key, value);
    },
    remove: (key) => {
      m.delete(key);
    },
    keys: () => [...m.keys()],
  };
}
