// Vault rows as the extension lists them, copied from ../melaio-vault-extension
// (api.ts entryOf, syncplan.ts pullTargets, folders.ts itemsOf, session.ts
// entries) so the web vault shows the items the extension shows (US-P105.2.2 AC3).
import type { Kind, OwnerKind, RemoteEntry, Scope, Team } from './types.ts';

export type RemoteRow = Record<string, unknown>;

// Epoch seconds or milliseconds, or an ISO date: one clock in milliseconds.
function timeOf(...values: unknown[]): number {
  for (const value of values) {
    if (typeof value === 'number' || (typeof value === 'string' && /^\d+$/.test(value.trim()))) {
      const n = Number(value);
      if (Number.isFinite(n) && n > 0) return n < 1e12 ? n * 1000 : n;
      continue;
    }
    if (typeof value === 'string') {
      const at = Date.parse(value);
      if (Number.isFinite(at)) return at;
    }
  }
  return 0;
}

// A row from GET /api/vault, merged with its meta (opened first when sealed, P108).
export function entryOf(
  row: RemoteRow,
  scope: Scope,
  teamId: string | undefined,
  ownerKind: OwnerKind,
  ownerId: string,
): RemoteEntry {
  const meta = row.meta && typeof row.meta === 'object' ? (row.meta as Record<string, unknown>) : {};
  const pick = <T>(key: string, fallback: T): T => (row[key] ?? meta[key] ?? fallback) as T;
  return {
    ...(meta as object),
    id: String(pick('id', '')),
    kind: pick<Kind>('kind', 'login'),
    name: String(pick('name', '')),
    scope,
    teamId,
    ownerKind,
    ownerId,
    ciphertext: String(pick('ciphertext', '')),
    nonce: String(pick('nonce', '')),
    version: Number(pick('version', 0)),
    keyVersion: Number(row.keyVersion ?? row.key_version ?? 1),
    updated: timeOf(row.updatedAt, row.updated_at, meta.updated) || Date.now(),
    deleted: Boolean(row.deleted),
  } as RemoteEntry;
}

export interface PullTarget {
  owner: string;
  scope: Scope;
  teamId?: string;
  ownerKind: OwnerKind;
  ownerId: string;
}

// Personal plus every team whose key is in hand: a vault without a key would
// only list rows that never open.
export function pullTargets(
  personalOwner: string,
  teams: readonly Team[],
  hasKey: (owner: string) => boolean,
): PullTarget[] {
  const out: PullTarget[] = [];
  const personal = `user:${personalOwner}`;
  if (hasKey(personal)) {
    out.push({ owner: personal, scope: 'personal', ownerKind: 'user', ownerId: personalOwner });
  }
  for (const team of teams) {
    const owner = `team:${team.id}`;
    if (hasKey(owner)) {
      out.push({ owner, scope: 'team', teamId: team.id, ownerKind: 'team', ownerId: team.id });
    }
  }
  return out;
}

// Who may write a team's items, copied from the extension's syncplan.ts.
export const canWriteTeam = (role: string): boolean => role === 'admin' || role === 'owner';

// Where this browser may write: personal once signed in, plus every team this
// account administers or owns whose key is in hand (syncplan.ts writeTargets).
export function writeTargets(
  personalOwner: string,
  signedIn: boolean,
  teams: readonly Team[],
  hasKey: (owner: string) => boolean,
): PullTarget[] {
  return pullTargets(personalOwner, teams.filter((t) => canWriteTeam(t.role)), hasKey)
    .filter((t) => signedIn || t.scope !== 'personal');
}

const ownerOf = (e: RemoteEntry): string => `${e.ownerKind}:${e.ownerId}`;

// A folder entry is never an item; a folderId naming no live folder of the
// item's own owner reads as none.
export function itemsOf(list: readonly RemoteEntry[]): RemoteEntry[] {
  const folders = new Set(
    list.filter((e) => e.kind === 'folder' && !e.deleted).map((e) => `${ownerOf(e)}/${e.id}`),
  );
  return list
    .filter((e) => e.kind !== 'folder')
    .map((e) => (!e.folderId || folders.has(`${ownerOf(e)}/${e.folderId}`) ? e : { ...e, folderId: undefined }));
}

// What the list shows: the last copy of each row, live items only, most
// recently used first.
export function visible(rows: readonly RemoteEntry[]): RemoteEntry[] {
  const byId = new Map<string, RemoteEntry>();
  for (const row of rows) byId.set(row.id, row);
  return itemsOf([...byId.values()].filter((e) => !e.deleted)).sort(
    (a, b) => (b.used ?? b.updated) - (a.used ?? a.updated),
  );
}

export function matches(e: RemoteEntry, q: string): boolean {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return true;
  const hay = [e.name, e.user, e.url, e.host, e.kind, ...(e.tags ?? [])].filter(Boolean).join(' ').toLowerCase();
  return words.every((w) => hay.includes(w));
}

// The vault picker's choices: everything, the personal vault, or one team's.
export const ALL_VAULTS = 'all';

export function inVault(e: RemoteEntry, vault: string): boolean {
  if (vault === ALL_VAULTS) return true;
  if (vault === 'personal') return e.scope === 'personal';
  return e.scope === 'team' && e.teamId === vault;
}
