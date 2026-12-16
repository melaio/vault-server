// Melaio's API as the web vault uses it: who this browser is, the account's
// keyring and the keys wrapped for it (P114), the vault rows, and (P108) writing
// an item back with its meta sealed. It has no call that lists, approves or
// denies other browsers, writes a keyring or wraps a key.
import { isSealedMeta } from './crypto.ts';
import type { Keyring, SealedMeta } from './crypto.ts';
import type { RemoteRow } from './entries.ts';
import type { Account, Kind, KeyWrap, Scope, Team } from './types.ts';

export type Fetch = (input: string, init?: RequestInit) => Promise<Response>;

const defaultFetch: Fetch = (input, init) => fetch(input, init);

export class ApiError extends Error {
  readonly status: number;
  /** The JSON Melaio answered with; undefined when it wasn't JSON (a page). */
  readonly body: unknown;

  constructor(status: number, message: string, body?: unknown) {
    super(message);
    this.status = status;
    this.body = body;
  }
}

// A 401 says the session or the token may be gone: App checks the Go pages'
// session again and sends the browser to sign in when it has ended.
export const UNAUTHORIZED = 'melaio:unauthorized';

function signalUnauthorized(status: number): void {
  if (status === 401 && typeof window !== 'undefined') window.dispatchEvent(new Event(UNAUTHORIZED));
}

export async function read<T>(res: Response): Promise<T> {
  if (!res.ok) {
    signalUnauthorized(res.status);
    const text = await res.text().catch(() => '');
    let said = '';
    let body: unknown;
    try {
      body = JSON.parse(text);
      const b = body as { error?: string; message?: string } | null;
      said = b?.error ?? b?.message ?? '';
    } catch {
      body = undefined; // Not JSON.
    }
    throw new ApiError(res.status, said || text.slice(0, 200) || res.statusText, body);
  }
  return (await res.json()) as T;
}

// sessionUser returns the id of the account the Go pages' session (the cookie)
// belongs to, or null without one: the console is the homepage, and a browser
// without it signs in first (US-SH3.4.1). No Authorization is sent, so the
// answer is the cookie's account, never the device token's.
export async function sessionUser(): Promise<string | null> {
  try {
    const res = await defaultFetch('/api/auth/get-session', { credentials: 'include' });
    if (!res.ok) return null;
    const body = (await res.json()) as { user?: { id?: string } } | null;
    return body?.user?.id || null;
  } catch {
    return null;
  }
}

export interface MeRes { account?: Account; teams?: Team[]; device?: { id: string; pending: boolean } }
export interface ChangesRes { entries?: RemoteRow[]; nextCursor?: string | null }
// GET /api/vault/keyring (P106): the account's keyring, sealed with its master password.
export interface KeyringRes extends Keyring { version?: number; signingKey?: string | null }

// PUT /api/vault/entries/:id, as the extension's api.ts putEntry sends it. The
// owner is a query, never a body field.
export interface PutBody {
  kind: Kind;
  meta: SealedMeta;
  ciphertext: string;
  nonce: string;
  keyVersion: number;
}

export interface PutOpts {
  version?: number;
  scope: Scope;
  teamId?: string;
}

const SEALED_KEYS = new Set(['v', 'enc', 'folderId']);

// P108 AC2: an item's meta leaves this browser only as {v: 2, enc: {c, n}, folderId?}.
export function sealedOnly(meta: unknown): meta is SealedMeta {
  if (!isSealedMeta(meta)) return false;
  const { enc, folderId } = meta;
  return Object.keys(meta).every((k) => SEALED_KEYS.has(k)) &&
    typeof enc?.c === 'string' && typeof enc?.n === 'string' &&
    (folderId === undefined || typeof folderId === 'string');
}

function scopeQuery(scope: Scope, teamId?: string): string {
  const q = new URLSearchParams({ scope });
  if (scope === 'team' && teamId) q.set('teamId', teamId);
  return q.toString();
}

export class Api {
  readonly base: string;
  readonly token: string;
  private readonly fetcher: Fetch;

  constructor(base: string, token: string, fetcher: Fetch = defaultFetch) {
    this.base = base;
    this.token = token;
    this.fetcher = fetcher;
  }

  private async call<T>(path: string, init: { method?: string; headers?: Record<string, string>; body?: string } = {}): Promise<T> {
    const res = await this.fetcher(this.base + path, {
      ...init,
      headers: {
        authorization: `Bearer ${this.token}`,
        ...(init.body ? { 'content-type': 'application/json' } : {}),
        ...init.headers,
      },
      credentials: 'omit',
    });
    return read<T>(res);
  }

  me(): Promise<MeRes> {
    return this.call('/api/extension/me');
  }

  async keys(): Promise<KeyWrap[]> {
    return (await this.call<{ keys?: KeyWrap[] }>('/api/vault/keys')).keys ?? [];
  }

  // US-P114.2.4 AC1, AC6: the account's keyring, or null while it has none (a
  // JSON 404). A 404 page (a server without the route), no network or a 5xx
  // stays an error: never read as "no keyring".
  async keyring(): Promise<KeyringRes | null> {
    try {
      return await this.call<KeyringRes>('/api/vault/keyring');
    } catch (e) {
      if (e instanceof ApiError && e.status === 404 && e.body !== undefined) return null;
      throw e;
    }
  }

  changes(scope: Scope, teamId?: string, since?: string): Promise<ChangesRes> {
    const q = scopeQuery(scope, teamId);
    return this.call(`/api/vault?${q}${since ? `&since=${encodeURIComponent(since)}` : ''}`);
  }

  // The web vault's only write (P108 AC2): If-Match on the version read, or
  // If-None-Match: * for a new item. A meta that isn't sealed never leaves.
  putEntry(id: string, body: PutBody, opts: PutOpts): Promise<{ id?: string; version?: number; updatedAt?: string }> {
    if (!sealedOnly(body.meta)) {
      return Promise.reject(new Error("Refusing to send an item whose details are not sealed."));
    }
    return this.call(`/api/vault/entries/${encodeURIComponent(id)}?${scopeQuery(opts.scope, opts.teamId)}`, {
      method: 'PUT',
      headers: opts.version ? { 'if-match': String(opts.version) } : { 'if-none-match': '*' },
      body: JSON.stringify(body),
    });
  }

  // US-P106.6.1: a team's auto-confirm, the owner only (melaio-web PATCH
  // /api/vault/teams/{id}; anyone else gets 403).
  setTeamAutoConfirm(teamId: string, on: boolean): Promise<{ id?: string; autoConfirm?: boolean }> {
    return this.call(`/api/vault/teams/${encodeURIComponent(teamId)}`, { method: 'PATCH', body: JSON.stringify({ autoConfirm: on }) });
  }
}

/** US-SH3: the console's calls to the server's own routes (/api/server,
 *  /api/admin, /api/teams, sign-out), with this browser's device token. They
 *  carry names, emails, roles and settings, never an item, a key or a wrap:
 *  the one item write stays Api.putEntry. Every request of the web vault
 *  still leaves from this file (P108). */
export class ConsoleHttp {
  private readonly base: string;
  private readonly token: string;
  private readonly fetcher: Fetch;

  constructor(base: string, token: string, fetcher: Fetch = defaultFetch) {
    this.base = base;
    this.token = token;
    this.fetcher = fetcher;
  }

  private async go<T>(path: string, method: string, body: string | undefined, withCookie: boolean): Promise<T> {
    const res = await this.fetcher(this.base + path, {
      method,
      headers: {
        ...(this.token ? { authorization: `Bearer ${this.token}` } : {}),
        ...(body ? { 'content-type': 'application/json' } : {}),
      },
      body,
      // Carry the Go pages' session cookie on this origin, so the console
      // opens before this browser is paired.
      credentials: withCookie ? 'include' : 'same-origin',
    });
    return read<T>(res);
  }

  /** A JSON call; withCookie only for sign-out, which ends the Go pages' session. */
  send<T>(path: string, method: 'GET' | 'POST' | 'PATCH' | 'PUT' | 'DELETE', body?: string, withCookie = false): Promise<T> {
    return this.go<T>(path, method, body, withCookie);
  }

  /** The license key only (API-ADMIN-LICENSE-PUT). */
  putLicense<T>(body: string): Promise<T> {
    return this.go<T>('/api/admin/license', 'PUT', body, false);
  }

  /** A GET whose body is a file, such as the CSV export
   *  (API-ADMIN-USERS-EXPORT); a refusal is still the server's JSON. */
  async download(path: string): Promise<Blob> {
    const res = await this.fetcher(this.base + path, {
      method: 'GET',
      headers: this.token ? { authorization: `Bearer ${this.token}` } : {},
      credentials: 'same-origin',
    });
    if (!res.ok) {
      signalUnauthorized(res.status);
      const text = await res.text().catch(() => '');
      let said = '';
      try {
        const body = JSON.parse(text) as { error?: string; message?: string };
        said = body.error ?? body.message ?? '';
      } catch {
        // Not JSON.
      }
      throw new ApiError(res.status, said || text.slice(0, 200) || res.statusText);
    }
    return res.blob();
  }
}

export interface PairPayload {
  code: string;
  verifier: string;
  publicKey: string;
  redirect: string;
}

// The connect page's one-time code and its PKCE verifier become a device token.
export async function exchangePairing(
  base: string,
  p: PairPayload,
  fetcher: Fetch = defaultFetch,
): Promise<{ token: string; account?: Account; deviceId?: string }> {
  const res = await fetcher(`${base}/api/extension/token`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(p),
    credentials: 'omit',
  });
  return read(res);
}

export interface OpenedShare {
  ciphertext: string;
  nonce: string;
  expiresAt?: string;
  viewsLeft?: number;
}

// API-VAULT-SHARE-OPEN (P126, US-P126.2.1): anyone with the link, no token,
// no cookie, no referrer. Only the link's id and its access code leave this
// page, never the key after `#`. Every link that can't be opened is a 404.
export async function openShareLink(
  base: string,
  id: string,
  access: string,
  fetcher: Fetch = defaultFetch,
): Promise<OpenedShare> {
  const res = await fetcher(`${base}/api/vault/shares/${encodeURIComponent(id)}/open`, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ access }),
    credentials: 'omit',
    cache: 'no-store',
    referrerPolicy: 'no-referrer',
  });
  return read(res);
}
