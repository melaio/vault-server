// SCR-ADMIN-USERS (US-SH3.2.2, US-SH3.3.2 AC4): the server's accounts by
// status, the seats, invite links, and each account's actions. Each part
// depends on its props, so a test renders it with a fake API.
// Calls API-SERVER-INFO, API-ADMIN-USERS, API-ADMIN-USER, API-ADMIN-USER-ROLE,
// API-ADMIN-USER-LOCK, API-ADMIN-USER-UNLOCK, API-ADMIN-USER-APPROVE,
// API-ADMIN-USER-REJECT, API-ADMIN-USER-DELETE, API-ADMIN-USER-SESSIONS-DELETE,
// API-ADMIN-USER-SESSION-DELETE, API-ADMIN-USER-DEVICE-DELETE,
// API-ADMIN-USERS-BULK, API-ADMIN-USERS-EXPORT, API-ADMIN-INVITES,
// API-ADMIN-INVITE, API-ADMIN-INVITE-REVOKE, API-ADMIN-TEAMS.
import { useCallback, useEffect, useRef, useState } from 'react';
import type { FormEvent, MouseEvent } from 'react';
import { askInApp } from './confirm.tsx';
import type { Ask } from './confirm.tsx';
import { Modal, Panel, Problem } from './console.tsx';
import { t } from './i18n.ts';
import type { Key } from './i18n.ts';
import type {
  AdminDevice, AdminSession, AdminTeam, AdminUser, AdminUserDetail, BulkAction, InviteRow, NewInvite,
  ServerInfo, SortDir, UserCounts, UserPage, UserQuery, UsersApi, UserSort, UserStatus,
} from './lib/admin.ts';

const said = (e: unknown): string => (e instanceof Error ? e.message : String(e));

/** A short browser and OS name from a User-Agent, for the detail table. */
export function browserName(ua: string): string {
  if (!ua) return '';
  const os = /iPhone|iPad|iPod/.test(ua) ? 'iOS'
    : /Android/.test(ua) ? 'Android'
    : /Windows NT/.test(ua) ? 'Windows'
    : /Mac OS X|Macintosh/.test(ua) ? 'macOS'
    : /Linux/.test(ua) ? 'Linux' : '';
  const m = ua.match(/(Edg|Chrome|Firefox|Version)\/(\d+)/);
  const browser = m ? `${m[1] === 'Edg' ? 'Edge' : m[1] === 'Version' ? 'Safari' : m[1]} ${m[2]}` : '';
  return [browser, os].filter(Boolean).join(' · ');
}

/** A private or loopback address is usually the reverse proxy's: TRUST_PROXY
 *  tells the server whose X-Forwarded-For and X-Real-IP to believe. */
export function isPrivateIP(ip: string): boolean {
  return /^(10\.|127\.|192\.168\.|169\.254\.|172\.(1[6-9]|2\d|3[01])\.|100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.)/.test(ip) ||
    ip === '::1' || /^(fc|fd|fe80)/i.test(ip);
}

const when = (s: string): string => (s ? s.slice(0, 16).replace('T', ' ') : '—');

export type UserAction = 'lock' | 'unlock' | 'makeAdmin' | 'removeAdmin' | 'approve' | 'reject';
export interface ActionButton { action: UserAction; disabled: boolean }
export interface ActionResult { user: AdminUser | null; problem: string; note: string }

const STATUSES: UserStatus[] = ['pending', 'active', 'locked'];
const TAB: Record<UserStatus, Key> = { pending: 'tabPending', active: 'tabActive', locked: 'tabLocked' };
const STATUS_PILL: Record<UserStatus, string> = { active: 'pill ok', pending: 'pill', locked: 'pill warn' };
const LABEL: Record<UserAction, Key> = {
  lock: 'actLock',
  unlock: 'actUnlock',
  makeAdmin: 'actMakeAdmin',
  removeAdmin: 'actRemoveAdmin',
  approve: 'actApprove',
  reject: 'actReject',
};
// AC4: these ask first; Approve doesn't.
const ASK: Partial<Record<UserAction, Key>> = {
  lock: 'askLock',
  unlock: 'askUnlock',
  makeAdmin: 'askMakeAdmin',
  removeAdmin: 'askRemoveAdmin',
  reject: 'askReject',
};
const DANGER = new Set<UserAction>(['lock', 'reject']);

const SORTS: UserSort[] = ['email', 'name', 'created', 'lastSeen', 'devices', 'teams'];

/** The list's filters beyond the tab and the search, also kept in the URL. */
export interface Filters { role: '' | 'admin' | 'user'; team: string; from: string; to: string; sort: UserSort; dir: SortDir; limit: number }
export const NO_FILTERS: Filters = { role: '', team: '', from: '', to: '', sort: 'email', dir: 'asc', limit: 50 };
const LIMITS = [20, 50, 100, 200];

/** The query API-ADMIN-USERS takes for these filters. */
export function filtersQuery(f: Filters, status: UserStatus, q: string, cursor?: string): UserQuery {
  return {
    status,
    q: q.trim() || undefined,
    cursor,
    role: f.role || undefined,
    team: f.team || undefined,
    from: f.from || undefined,
    to: f.to || undefined,
    sort: f.sort,
    dir: f.dir,
    limit: f.limit,
  };
}

function startFilters(): Filters {
  if (typeof window === 'undefined') return NO_FILTERS;
  const p = new URLSearchParams(window.location.search);
  const role = p.get('role');
  const sort = p.get('sort') as UserSort | null;
  const limit = Number(p.get('limit'));
  return {
    role: role === 'admin' || role === 'user' ? role : '',
    team: p.get('team') ?? '',
    from: p.get('from') ?? '',
    to: p.get('to') ?? '',
    sort: sort && SORTS.includes(sort) ? sort : 'email',
    dir: p.get('dir') === 'desc' ? 'desc' : 'asc',
    limit: LIMITS.includes(limit) ? limit : 50,
  };
}

const BULK_ASK: Record<string, Key> = {
  lock: 'askBulkLock',
  unlock: 'askBulkUnlock',
  approve: 'askBulkApprove',
  reject: 'askBulkReject',
  admin: 'askBulkMakeAdmin',
  user: 'askBulkRemoveAdmin',
};
const BULK_LABEL: Record<string, Key> = {
  lock: 'actLock',
  unlock: 'actUnlock',
  approve: 'actApprove',
  reject: 'actReject',
  admin: 'actMakeAdmin',
  user: 'actRemoveAdmin',
};
const BULK_DANGER = new Set(['lock', 'reject', 'user']);

const DO: Record<UserAction, (api: UsersApi, u: AdminUser) => Promise<{ user: AdminUser | null; mailed?: boolean }>> = {
  lock: async (api, u) => {
    await api.lock(u.id);
    return { user: { ...u, status: 'locked' } };
  },
  unlock: async (api, u) => {
    await api.unlock(u.id);
    return { user: { ...u, status: 'active' } };
  },
  makeAdmin: async (api, u) => {
    await api.setRole(u.id, 'admin');
    return { user: { ...u, role: 'admin' } };
  },
  removeAdmin: async (api, u) => {
    await api.setRole(u.id, 'user');
    return { user: { ...u, role: 'user' } };
  },
  approve: async (api, u) => {
    const r = await api.approve(u.id);
    return { user: { ...u, status: 'active' }, mailed: r.mailed === true };
  },
  reject: async (api, u) => {
    await api.reject(u.id);
    return { user: null };
  },
};

/** The buttons of an account, shown in its detail: a pending sign-up is
 *  approved or rejected, a locked account unlocked, an active one locked (not
 *  your own) or its role changed. With every seat taken, what takes a seat is
 *  off (AC2). */
export function actionsFor(u: AdminUser, meId: string, seatsFull: boolean): ActionButton[] {
  if (u.status === 'pending') return [{ action: 'approve', disabled: seatsFull }, { action: 'reject', disabled: false }];
  if (u.status === 'locked') return [{ action: 'unlock', disabled: seatsFull }];
  const out: ActionButton[] = [{ action: u.role === 'admin' ? 'removeAdmin' : 'makeAdmin', disabled: false }];
  if (u.id !== meId) out.push({ action: 'lock', disabled: false });
  return out;
}

/** One press of a row's button: asks first where AC4 says so (null when
 *  declined, nothing sent); the row as it is now (null: deleted), or the
 *  server's words when it refused. */
export async function runAction(api: UsersApi, u: AdminUser, action: UserAction, ask: Ask): Promise<ActionResult | null> {
  const q = ASK[action];
  const danger = DANGER.has(action) || action === 'removeAdmin';
  if (q && !(await ask(t(q, u.email), { confirm: t(LABEL[action]), danger }))) return null;
  try {
    const r = await DO[action](api, u);
    const note = action === 'approve' ? t(r.mailed ? 'approvedMailed' : 'approved', u.email) : '';
    return { user: r.user, problem: '', note };
  } catch (e) {
    return { user: u, problem: said(e), note: '' };
  }
}

/** The counts after an account moved from one status to another (to null: deleted). */
export function moveCount(c: UserCounts, from: UserStatus, to: UserStatus | null): UserCounts {
  if (from === to) return c;
  const out = { ...c, [from]: Math.max(0, c[from] - 1) };
  if (to) out[to] = c[to] + 1;
  return out;
}

export const seatsFull = (info: ServerInfo | null): boolean =>
  typeof info?.seats === 'number' && (info.used ?? 0) >= info.seats;

/** AC2: "N / M seats"; when full, a note with a link to Admin › License. */
export function SeatBar({ info, onLicense }: { info: ServerInfo | null; onLicense: () => void }) {
  if (typeof info?.seats !== 'number') return null;
  const used = info.used ?? 0;
  const full = used >= info.seats;
  const pct = Math.min(100, Math.round((used / Math.max(1, info.seats)) * 100));
  return (
    <div className={full ? 'seats full' : 'seats'} id="seat-bar">
      <div className="seats-line">
        <span>{t('seatsBar', String(used), String(info.seats))}</span>
        <span className="meter" aria-hidden="true">
          <span style={{ width: `${pct}%` }} />
        </span>
      </div>
      {full ? (
        <p className="note">
          {t('seatsFullNote')}{' '}
          <a
            href="/admin/license"
            onClick={(e: MouseEvent) => {
              e.preventDefault();
              onLicense();
            }}
          >
            {t('toLicense')}
          </a>
        </p>
      ) : null}
    </div>
  );
}

/** AC3: an invite link for an email or for anyone; Copy, and Email sent when it went. */
export function InviteBox({ make, onMade, onClose, initial = null }: {
  make: (email: string) => Promise<NewInvite>;
  onMade: (inv: NewInvite) => void;
  onClose: () => void;
  initial?: NewInvite | null;
}) {
  const [email, setEmail] = useState('');
  const [made, setMade] = useState<NewInvite | null>(initial);
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const [problem, setProblem] = useState('');
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setProblem('');
    try {
      const inv = await make(email.trim());
      setMade(inv);
      onMade(inv);
    } catch (err) {
      setProblem(said(err));
    } finally {
      setBusy(false);
    }
  };
  const copy = async () => {
    if (!made) return;
    try {
      await navigator.clipboard.writeText(made.url);
      setCopied(true);
    } catch (err) {
      setProblem(said(err));
    }
  };
  return (
    <div className="invite-box">
      <h2 id="invite-title">{t('inviteTitle')}</h2>
      {made ? (
        <div className="form">
          <label>
            {t('inviteLink')}
            <input readOnly value={made.url} onFocus={(e) => e.target.select()} />
          </label>
          <div className="actions">
            <button type="button" className="primary" onClick={() => void copy()}>{copied ? t('copied') : t('copy')}</button>
            {made.mailed ? <span className="pill ok" id="email-sent">{t('emailSent')}</span> : null}
            <button type="button" onClick={onClose}>{t('close')}</button>
          </div>
        </div>
      ) : (
        <form className="form" onSubmit={(e) => void submit(e)}>
          <label>
            {t('inviteEmail')}
            <input type="email" value={email} autoComplete="off" onChange={(e) => setEmail(e.target.value)} />
          </label>
          <p className="help">{t('inviteHelp')}</p>
          <div className="actions">
            <button type="submit" className="primary" disabled={busy}>{t('inviteCreate')}</button>
            <button type="button" onClick={onClose}>{t('close')}</button>
          </div>
        </form>
      )}
      <Problem text={problem} />
    </div>
  );
}

/** AC3: the live invite links, each with Revoke. */
export function InviteList({ invites, onRevoke }: { invites: InviteRow[]; onRevoke: (inv: InviteRow) => void }) {
  if (!invites.length) return null;
  return (
    <section className="invites" aria-labelledby="invites-title">
      <h2 id="invites-title">{t('invitesTitle')}</h2>
      <ul className="entries">
        {invites.map((inv) => (
          <li key={inv.id} className="invite-row" data-invite={inv.id}>
            <span className="entry-name">{inv.email || t('inviteAnyone')}</span>
            <span className="muted">{t('inviteExpires', inv.expiresAt.slice(0, 10))}</span>
            <button type="button" onClick={() => onRevoke(inv)}>{t('revoke')}</button>
          </li>
        ))}
      </ul>
    </section>
  );
}

function SortHeader({ k, label, sort, dir, onSort }: { k: UserSort; label: Key; sort: UserSort; dir: SortDir; onSort: (k: UserSort) => void }) {
  const on = sort === k;
  return (
    <th scope="col" aria-sort={on ? (dir === 'asc' ? 'ascending' : 'descending') : 'none'}>
      <button type="button" className="sort" onClick={() => onSort(k)}>
        {t(label)}
        {on ? <span aria-hidden="true">{dir === 'asc' ? ' ▲' : ' ▼'}</span> : null}
      </button>
    </th>
  );
}

function UserRow({ u, meId, checked, onCheck, onOpen }: {
  u: AdminUser;
  meId: string;
  checked: boolean;
  onCheck: (id: string) => void;
  onOpen: (u: AdminUser) => void;
}) {
  return (
    <tr data-user={u.id} className={checked ? 'picked' : undefined}>
      <td className="pick">
        <input type="checkbox" checked={checked} aria-label={t('selectUser', u.email)} onChange={() => onCheck(u.id)} />
      </td>
      <td data-label={t('colEmail')}>
        <button type="button" className="link strong" onClick={() => onOpen(u)}>{u.email}</button>
        {u.id === meId ? <span className="muted"> {t('you')}</span> : null}
      </td>
      <td data-label={t('colName')}>{u.name}</td>
      <td data-label={t('colRole')}>
        <span className="pill">{t(u.role === 'admin' ? 'roleAdmin' : 'roleUser')}</span>
      </td>
      <td data-label={t('colLastSeen')}>{u.lastSeenAt ? u.lastSeenAt.slice(0, 10) : t('neverSeen')}</td>
      <td data-label={t('colIp')}>{u.lastIp || t('neverSeen')}</td>
      <td data-label={t('colDevices')}>{u.devices}</td>
      <td data-label={t('colTeams')}>{u.teams}</td>
    </tr>
  );
}

function startTab(): UserStatus {
  if (typeof window === 'undefined') return 'active';
  const s = new URLSearchParams(window.location.search).get('status');
  return s === 'pending' || s === 'locked' ? s : 'active';
}

const NO_COUNTS: UserCounts = { active: 0, pending: 0, locked: 0 };

/** The selected accounts and the actions on all of them. */
export function BulkBar({ count, busy, onAct, onClear }: {
  count: number;
  busy: boolean;
  onAct: (action: BulkAction, role?: 'admin' | 'user') => void;
  onClear: () => void;
}) {
  if (count === 0) return null;
  return (
    <div className="bulk" role="region" aria-label={t('bulkTitle')}>
      <strong>{t('bulkCount', String(count))}</strong>
      <button type="button" disabled={busy} onClick={() => onAct('lock')}>{t('actLock')}</button>
      <button type="button" disabled={busy} onClick={() => onAct('unlock')}>{t('actUnlock')}</button>
      <button type="button" disabled={busy} onClick={() => onAct('approve')}>{t('actApprove')}</button>
      <button type="button" disabled={busy} onClick={() => onAct('reject')}>{t('actReject')}</button>
      <button type="button" disabled={busy} onClick={() => onAct('role', 'admin')}>{t('actMakeAdmin')}</button>
      <button type="button" disabled={busy} onClick={() => onAct('role', 'user')}>{t('actRemoveAdmin')}</button>
      <button type="button" disabled={busy} onClick={onClear}>{t('clearSelection')}</button>
    </div>
  );
}

/** One account's metadata, browsers, live sessions and teams, with the remote
 *  actions and the delete confirmation (API-ADMIN-USER). */
export function UserDetailPanel({ detail, loading, meId, full, busy, problem, onClose, onAct, onEndSession, onEndSessions, onRevokeDevice, onDelete, onOffboard }: {
  detail: AdminUserDetail | null;
  loading: boolean;
  meId: string;
  full: boolean;
  busy: boolean;
  problem: string;
  onClose: () => void;
  onAct: (u: AdminUser, action: UserAction) => void;
  onEndSession: (s: AdminSession) => void;
  onEndSessions: () => void;
  onRevokeDevice: (d: AdminDevice) => void;
  onDelete: (u: AdminUser) => void;
  /** Opens SCR-ADMIN-OFFBOARDING. */
  onOffboard?: (u: AdminUser) => void;
}) {
  const [typed, setTyped] = useState('');
  useEffect(() => setTyped(''), [detail?.user.id]);
  if (loading) return <section className="user-detail"><h2 id="user-detail-title" className="sr-only">{t('loading')}</h2><p className="help">{t('loading')}</p></section>;
  if (!detail) return null;
  const u = detail.user;
  return (
    <section className="user-detail" aria-labelledby="user-detail-title">
      <div className="bar">
        <h2 id="user-detail-title">{u.email}</h2>
        <button type="button" onClick={onClose}>{t('close')}</button>
      </div>
      <div className="row-actions detail-actions">
        {actionsFor(u, meId, full).map((b) => (
          <button
            key={b.action}
            type="button"
            className={b.action === 'approve' ? 'primary' : DANGER.has(b.action) ? 'danger' : undefined}
            disabled={busy || b.disabled}
            onClick={() => onAct(u, b.action)}
          >
            {t(LABEL[b.action])}
          </button>
        ))}
      </div>
      <Problem text={problem} />
      <h3 id="user-detail-info">{t('detailInfo')}</h3>
      <table className="detail-table info" aria-labelledby="user-detail-info">
        <tbody>
          <tr>
            <th scope="row">{t('colName')}</th>
            <td>{u.name || '—'}</td>
          </tr>
          <tr>
            <th scope="row">{t('colRole')}</th>
            <td><span className="pill">{t(u.role === 'admin' ? 'roleAdmin' : 'roleUser')}</span></td>
          </tr>
          <tr>
            <th scope="row">{t('colStatus')}</th>
            <td><span className={STATUS_PILL[u.status]}>{t(TAB[u.status])}</span></td>
          </tr>
          <tr>
            <th scope="row">{t('colCreated')}</th>
            <td>{u.createdAt ? u.createdAt.slice(0, 10) : '—'}</td>
          </tr>
          <tr>
            <th scope="row">{t('colLastSeen')}</th>
            <td>{u.lastSeenAt ? u.lastSeenAt.slice(0, 16).replace('T', ' ') : t('neverSeen')}</td>
          </tr>
          <tr>
            <th scope="row">{t('colIp')}</th>
            <td>{u.lastIp || t('neverSeen')}</td>
          </tr>
          <tr>
            <th scope="row">{t('accountId')}</th>
            <td><code>{u.id}</code></td>
          </tr>
        </tbody>
      </table>
      {isPrivateIP(u.lastIp ?? '') || detail.sessions.some((s) => isPrivateIP(s.ip)) ? (
        <p className="note">{t('proxyIPNote')}</p>
      ) : null}

      <h3>{t('detailSessions')} <span className="count">{detail.sessions.length}</span></h3>
      {detail.sessions.length ? (
        <>
          <div className="detail-scroll">
            <table className="detail-table">
              <thead>
                <tr>
                  <th scope="col">{t('colIp')}</th>
                  <th scope="col">{t('colBrowser')}</th>
                  <th scope="col">{t('colLastUsed')}</th>
                  <th scope="col">{t('colExpires')}</th>
                  <th scope="col"><span className="sr-only">{t('colActions')}</span></th>
                </tr>
              </thead>
              <tbody>
                {detail.sessions.map((s) => (
                  <tr key={s.id}>
                    <td>
                      <code>{s.ip || '—'}</code>
                      {isPrivateIP(s.ip) ? <span className="pill warn" title={t('proxyIPNote')}>{t('proxyIP')}</span> : null}
                    </td>
                    <td title={s.userAgent}>{browserName(s.userAgent) || t('unknownBrowser')}</td>
                    <td className="num">{when(s.updatedAt)}</td>
                    <td className="num">{when(s.expiresAt)}</td>
                    <td className="row-actions"><button type="button" disabled={busy} onClick={() => onEndSession(s)}>{t('endSession')}</button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="actions">
            <button type="button" className="danger" disabled={busy} onClick={onEndSessions}>{t('endSessions')}</button>
          </div>
        </>
      ) : <p className="help">{t('noSessions')}</p>}

      <h3>{t('detailDevices')} <span className="count">{detail.devices.length}</span></h3>
      {detail.devices.length ? (
        <div className="detail-scroll">
          <table className="detail-table">
            <thead>
              <tr>
                <th scope="col">{t('colBrowser')}</th>
                <th scope="col">{t('colKind')}</th>
                <th scope="col">{t('colFingerprint')}</th>
                <th scope="col">{t('colLastUsed')}</th>
                <th scope="col"><span className="sr-only">{t('colActions')}</span></th>
              </tr>
            </thead>
            <tbody>
              {detail.devices.map((d) => (
                <tr key={d.id}>
                  <td>{d.name}</td>
                  <td>{t(d.kind === 'web' ? 'kindWeb' : 'kindExtension')}</td>
                  <td><code>{d.fingerprint}</code></td>
                  <td className="num">{d.lastUsedAt ? when(d.lastUsedAt) : t('neverSeen')}</td>
                  <td className="row-actions"><button type="button" className="danger" disabled={busy} onClick={() => onRevokeDevice(d)}>{t('revoke')}</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : <p className="help">{t('noDevices')}</p>}

      <h3>{t('detailTeams')} <span className="count">{detail.teams.length}</span></h3>
      {onOffboard && u.status !== 'pending' && u.id !== meId ? (
        <div className="actions">
          <button type="button" disabled={busy} onClick={() => onOffboard(u)}>{t('offboardOpen')}</button>
        </div>
      ) : null}
      {detail.teams.length ? (
        <div className="detail-scroll">
          <table className="detail-table">
            <thead>
              <tr>
                <th scope="col">{t('filterTeam')}</th>
                <th scope="col">{t('colRole')}</th>
              </tr>
            </thead>
            <tbody>
              {detail.teams.map((tm) => (
                <tr key={tm.id}>
                  <td>{tm.name}</td>
                  <td><span className="pill">{tm.role}</span></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : <p className="help">{t('noTeams')}</p>}

      <div className="danger-zone">
        <h3>{t('deleteUser')}</h3>
        {u.id === meId ? <p className="note">{t('cannotDeleteSelf')}</p> : (
          <>
            <p className="help">{t('deleteUserHelp', u.email)}</p>
            <div className="form">
              <label>
                {t('typeToConfirm', u.email)}
                <input value={typed} autoComplete="off" onChange={(e) => setTyped(e.target.value)} />
              </label>
              <button type="button" className="danger" disabled={busy || typed !== u.email} onClick={() => onDelete(u)}>
                {t('deleteUser')}
              </button>
            </div>
          </>
        )}
      </div>
    </section>
  );
}

export function UsersScreen({ api, meId, onLicense, onCounts, onOffboard, ask = askInApp, initial }: {
  api: UsersApi;
  meId: string;
  onLicense: () => void;
  onCounts?: (c: UserCounts) => void;
  /** US-P133.1.1: opens SCR-ADMIN-OFFBOARDING for an account. */
  onOffboard?: (userId: string) => void;
  ask?: Ask;
  /** Tests: what the screen shows without calling the API. */
  initial?: { tab?: UserStatus; page?: UserPage; info?: ServerInfo; invites?: InviteRow[]; filters?: Filters; teams?: AdminTeam[] };
}) {
  const seeded = useRef(initial !== undefined);
  const apiRef = useRef(api);
  apiRef.current = api;
  const countsRef = useRef(onCounts);
  countsRef.current = onCounts;
  const [tab, setTab] = useState<UserStatus>(initial?.tab ?? startTab);
  const [q, setQ] = useState('');
  const [filters, setFilters] = useState<Filters>(initial?.filters ?? startFilters);
  const [teams, setTeams] = useState<AdminTeam[]>(initial?.teams ?? []);
  const [rows, setRows] = useState<AdminUser[]>(initial?.page?.users ?? []);
  const [next, setNext] = useState(initial?.page?.next ?? '');
  const [counts, setCounts] = useState<UserCounts>(initial?.page?.counts ?? NO_COUNTS);
  const [total, setTotal] = useState(initial?.page?.total ?? 0);
  const [info, setInfo] = useState<ServerInfo | null>(initial?.info ?? null);
  const [invites, setInvites] = useState<InviteRow[]>(initial?.invites ?? []);
  const [inviting, setInviting] = useState(false);
  const [showFilters, setShowFilters] = useState(false);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState('');
  const [problem, setProblem] = useState('');
  const [note, setNote] = useState('');
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [detailId, setDetailId] = useState('');
  const [detail, setDetail] = useState<AdminUserDetail | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailBusy, setDetailBusy] = useState(false);
  const [bulkBusy, setBulkBusy] = useState(false);
  const end = useRef<HTMLDivElement>(null);

  const refreshInfo = useCallback(() => {
    apiRef.current.serverInfo().then(setInfo, () => undefined);
  }, []);

  const load = useCallback(
    async (cursor?: string) => {
      setLoading(true);
      try {
        const page = await apiRef.current.users(filtersQuery(filters, tab, q, cursor));
        setRows((old) => (cursor ? [...old, ...page.users] : page.users));
        setNext(page.next ?? '');
        setCounts(page.counts);
        setTotal(page.total ?? 0);
        countsRef.current?.(page.counts);
      } catch (e) {
        setProblem(said(e));
      } finally {
        setLoading(false);
      }
    },
    [filters, tab, q],
  );

  // The seats, the live links and the teams of the filter, once.
  useEffect(() => {
    if (seeded.current) return;
    refreshInfo();
    apiRef.current.invites().then(setInvites, (e) => setProblem(said(e)));
    apiRef.current.teams?.().then(setTeams, () => undefined);
  }, [refreshInfo]);

  // AC1: the first page again when the tab, the search or a filter changes.
  const first = useRef(true);
  useEffect(() => {
    if (first.current && seeded.current) {
      first.current = false;
      return;
    }
    first.current = false;
    const timer = window.setTimeout(() => void load(), q ? 250 : 0);
    return () => window.clearTimeout(timer);
  }, [load, q]);

  // Keep the tab and the filters in the URL, so the view can be shared.
  useEffect(() => {
    if (typeof window === 'undefined') return;
    const p = new URLSearchParams(window.location.search);
    p.set('status', tab);
    const put = (k: string, v: string) => (v ? p.set(k, v) : p.delete(k));
    put('role', filters.role);
    put('team', filters.team);
    put('from', filters.from);
    put('to', filters.to);
    if (filters.sort !== 'email' || filters.dir !== 'asc') {
      p.set('sort', filters.sort);
      p.set('dir', filters.dir);
    } else {
      p.delete('sort');
      p.delete('dir');
    }
    if (filters.limit !== 50) p.set('limit', String(filters.limit)); else p.delete('limit');
    const search = p.toString();
    window.history.replaceState(null, '', `${window.location.pathname}${search ? `?${search}` : ''}`);
  }, [tab, filters]);

  // AC1: scrolled to the end, the next page.
  useEffect(() => {
    const el = end.current;
    if (!el || !next || loading || typeof IntersectionObserver === 'undefined') return;
    const io = new IntersectionObserver((seen) => {
      if (seen.some((x) => x.isIntersecting)) void load(next);
    });
    io.observe(el);
    return () => io.disconnect();
  }, [next, loading, load]);

  const full = seatsFull(info);
  const shown = rows.filter((u) => u.status === tab);
  const allShown = shown.length > 0 && shown.every((u) => selected.has(u.id));
  const activeFilters = [filters.role, filters.team, filters.from, filters.to].filter(Boolean).length;

  const act = async (u: AdminUser, action: UserAction) => {
    setProblem('');
    setNote('');
    setBusy(u.id);
    const res = await runAction(apiRef.current, u, action, ask);
    setBusy('');
    if (!res) return;
    if (res.problem) {
      setProblem(res.problem);
      return;
    }
    setNote(res.note);
    setRows((old) => (res.user ? old.map((r) => (r.id === u.id ? (res.user as AdminUser) : r)) : old.filter((r) => r.id !== u.id)));
    const moved = moveCount(counts, u.status, res.user ? res.user.status : null);
    setCounts(moved);
    countsRef.current?.(moved);
    if (action !== 'makeAdmin' && action !== 'removeAdmin') refreshInfo();
    // US-P133.1.1 AC2: someone locked who is still in a team.
    if (action === 'lock' && u.teams > 0) onOffboard?.(u.id);
    // Done from the account's detail: that dialog has said its part.
    if (detailId === u.id) {
      setDetailId('');
      setDetail(null);
    }
  };

  const bulk = async (action: BulkAction, role?: 'admin' | 'user') => {
    const ids = [...selected];
    if (!ids.length) return;
    const what = action === 'role' ? role ?? 'user' : action;
    if (!(await ask(t(BULK_ASK[what], String(ids.length)), { confirm: t(BULK_LABEL[what]), danger: BULK_DANGER.has(what) }))) return;
    setProblem('');
    setNote('');
    setBulkBusy(true);
    try {
      const r = await apiRef.current.bulk(action, ids, role);
      setNote(t(r.failed.length ? 'bulkPartial' : 'bulkDone', String(r.done), String(r.failed.length)));
      setProblem(r.failed.map((f) => `${f.id}: ${f.error}`).join('; '));
      setSelected(new Set<string>());
      await load();
      refreshInfo();
    } catch (e) {
      setProblem(said(e));
    } finally {
      setBulkBusy(false);
    }
  };

  const open = async (u: AdminUser) => {
    setDetailId(u.id);
    setDetail(null);
    setProblem('');
    setDetailLoading(true);
    try {
      setDetail(await apiRef.current.user(u.id));
    } catch (e) {
      setProblem(said(e));
      setDetailId('');
    } finally {
      setDetailLoading(false);
    }
  };

  const reloadDetail = async (id: string) => {
    try {
      setDetail(await apiRef.current.user(id));
    } catch (e) {
      setProblem(said(e));
    }
  };

  const endSession = async (s: AdminSession) => {
    if (!detail || !(await ask(t('askEndSession'), { confirm: t('endSession'), danger: true }))) return;
    setDetailBusy(true);
    try {
      await apiRef.current.endSession(detail.user.id, s.id);
      setNote(t('sessionEnded'));
      await reloadDetail(detail.user.id);
    } catch (e) {
      setProblem(said(e));
    } finally {
      setDetailBusy(false);
    }
  };

  const endSessions = async () => {
    if (!detail || !(await ask(t('askEndSessions', detail.user.email), { confirm: t('endSessions'), danger: true }))) return;
    setDetailBusy(true);
    try {
      const r = await apiRef.current.endSessions(detail.user.id);
      setNote(t('sessionsEnded', String(r.ended)));
      await reloadDetail(detail.user.id);
      refreshInfo();
    } catch (e) {
      setProblem(said(e));
    } finally {
      setDetailBusy(false);
    }
  };

  const revokeDevice = async (d: AdminDevice) => {
    if (!detail || !(await ask(t('askRevokeDevice', d.name), { confirm: t('revoke'), danger: true }))) return;
    setDetailBusy(true);
    try {
      await apiRef.current.revokeDevice(detail.user.id, d.id);
      setNote(t('deviceRevoked'));
      await reloadDetail(detail.user.id);
      refreshInfo();
    } catch (e) {
      setProblem(said(e));
    } finally {
      setDetailBusy(false);
    }
  };

  const deleteUser = async (u: AdminUser) => {
    setDetailBusy(true);
    try {
      await apiRef.current.deleteUser(u.id);
      setNote(t('userDeleted', u.email));
      setRows((old) => old.filter((r) => r.id !== u.id));
      const moved = moveCount(counts, u.status, null);
      setCounts(moved);
      countsRef.current?.(moved);
      setDetail(null);
      setDetailId('');
      setSelected((old) => {
        const nextSel = new Set(old);
        nextSel.delete(u.id);
        return nextSel;
      });
      refreshInfo();
    } catch (e) {
      setProblem(said(e));
    } finally {
      setDetailBusy(false);
    }
  };

  const exportCsv = async () => {
    setProblem('');
    try {
      const blob = await apiRef.current.exportCsv(filtersQuery(filters, tab, q));
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `users-${new Date().toISOString().slice(0, 10)}.csv`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
    } catch (e) {
      setProblem(said(e));
    }
  };

  const sortBy = (k: UserSort) =>
    setFilters((f) => ({ ...f, sort: k, dir: f.sort === k && f.dir === 'asc' ? 'desc' : 'asc' }));

  const revoke = async (inv: InviteRow) => {
    if (!(await ask(t('askRevoke'), { confirm: t('revoke'), danger: true }))) return;
    setProblem('');
    try {
      await apiRef.current.revokeInvite(inv.id);
      setInvites((old) => old.filter((x) => x.id !== inv.id));
      refreshInfo();
    } catch (e) {
      setProblem(said(e));
    }
  };

  const pick = (s: UserStatus) => {
    if (s === tab) return;
    setTab(s);
    setRows([]);
    setNext('');
    setNote('');
    setSelected(new Set<string>());
  };

  const closeDetail = () => {
    setDetailId('');
    setDetail(null);
  };

  return (
    <Panel id="SCR-ADMIN-USERS" title={t('usersTitle')} wide>
      <p className="help">{t('usersHelp')}</p>
      <SeatBar info={info} onLicense={onLicense} />
      <div className="toolbar">
        <div className="tabs" role="tablist" aria-label={t('usersTitle')}>
          {STATUSES.map((s) => (
            <button key={s} type="button" role="tab" aria-selected={tab === s} className={tab === s ? 'tab on' : 'tab'} onClick={() => pick(s)}>
              {t(TAB[s])} <span className="count">{counts[s]}</span>
            </button>
          ))}
        </div>
        <input
          type="search"
          className="search"
          aria-label={t('usersSearch')}
          placeholder={t('usersSearch')}
          value={q}
          onChange={(e) => setQ(e.target.value)}
        />
        <button
          type="button"
          className="filter-toggle"
          id="filters-toggle"
          aria-expanded={showFilters}
          aria-controls="user-filters"
          onClick={() => setShowFilters((v) => !v)}
        >
          {t('filters')}
          {activeFilters ? <span className="count">{activeFilters}</span> : null}
        </button>
        <button type="button" id="export-csv" onClick={() => void exportCsv()}>{t('exportCsv')}</button>
        <button type="button" className="primary" id="invite" disabled={full} onClick={() => setInviting(true)}>
          {t('invite')}
        </button>
      </div>
      {showFilters ? (
        <div className="filters" id="user-filters">
        <label>
          {t('filterRole')}
          <select value={filters.role} onChange={(e) => setFilters({ ...filters, role: e.target.value as Filters['role'] })}>
            <option value="">{t('allRoles')}</option>
            <option value="admin">{t('roleAdmin')}</option>
            <option value="user">{t('roleUser')}</option>
          </select>
        </label>
        <label>
          {t('filterTeam')}
          <select value={filters.team} onChange={(e) => setFilters({ ...filters, team: e.target.value })}>
            <option value="">{t('allTeams')}</option>
            {teams.map((tm) => (
              <option key={tm.id} value={tm.id}>{tm.name}</option>
            ))}
          </select>
        </label>
        <label>
          {t('filterFrom')}
          <input type="date" value={filters.from} onChange={(e) => setFilters({ ...filters, from: e.target.value })} />
        </label>
        <label>
          {t('filterTo')}
          <input type="date" value={filters.to} onChange={(e) => setFilters({ ...filters, to: e.target.value })} />
        </label>
        <label>
          {t('perPage')}
          <select value={filters.limit} onChange={(e) => setFilters({ ...filters, limit: Number(e.target.value) })}>
            {LIMITS.map((n) => (
              <option key={n} value={n}>{n}</option>
            ))}
          </select>
        </label>
          <button type="button" onClick={() => setFilters(NO_FILTERS)}>{t('clearFilters')}</button>
        </div>
      ) : null}
      {tab === 'pending' ? <p className="note">{t('pendingNote')}</p> : null}
      <BulkBar count={selected.size} busy={bulkBusy} onAct={(a, r) => void bulk(a, r)} onClear={() => setSelected(new Set<string>())} />
      {inviting ? (
        <Modal labelledBy="invite-title" onClose={() => setInviting(false)}>
          <InviteBox
            make={(email) => apiRef.current.invite(email)}
            onMade={(inv) => {
              setInvites((old) => [{ id: inv.id, email: inv.email, expiresAt: inv.expiresAt, createdAt: '' }, ...old]);
              refreshInfo();
            }}
            onClose={() => setInviting(false)}
          />
        </Modal>
      ) : null}
      <table className="users">
        <thead>
          <tr>
            <th scope="col" className="pick">
              <input type="checkbox" aria-label={t('selectAll')} checked={allShown} onChange={() => setSelected(allShown ? new Set<string>() : new Set(shown.map((u) => u.id)))} />
            </th>
            <SortHeader k="email" label="colEmail" sort={filters.sort} dir={filters.dir} onSort={sortBy} />
            <SortHeader k="name" label="colName" sort={filters.sort} dir={filters.dir} onSort={sortBy} />
            <th scope="col">{t('colRole')}</th>
            <SortHeader k="lastSeen" label="colLastSeen" sort={filters.sort} dir={filters.dir} onSort={sortBy} />
            <th scope="col">{t('colIp')}</th>
            <SortHeader k="devices" label="colDevices" sort={filters.sort} dir={filters.dir} onSort={sortBy} />
            <SortHeader k="teams" label="colTeams" sort={filters.sort} dir={filters.dir} onSort={sortBy} />
          </tr>
        </thead>
        <tbody>
          {shown.map((u) => (
            <UserRow
              key={u.id}
              u={u}
              meId={meId}
              checked={selected.has(u.id)}
              onCheck={(id) =>
                setSelected((old) => {
                  const nextSel = new Set(old);
                  if (nextSel.has(id)) nextSel.delete(id); else nextSel.add(id);
                  return nextSel;
                })
              }
              onOpen={(x) => void open(x)}
            />
          ))}
        </tbody>
      </table>
      {shown.length === 0 && !loading ? <p className="help">{t('usersEmpty')}</p> : null}
      {loading ? <p className="help">{t('loading')}</p> : null}
      <p className="help">{t('usersTotal', String(total), String(shown.length))}</p>
      {next ? (
        <div ref={end} className="more">
          <button type="button" disabled={loading} onClick={() => void load(next)}>{t('loadMore')}</button>
        </div>
      ) : null}
      <p className="help" role="status">{note}</p>
      {detailId || detailLoading ? null : <Problem text={problem} />}
      {detailId || detailLoading ? (
        <Modal labelledBy="user-detail-title" onClose={closeDetail}>
          <UserDetailPanel
            detail={detail}
            loading={detailLoading}
            meId={meId}
            full={full}
            busy={detailBusy || busy === detailId}
            problem={problem}
            onClose={closeDetail}
            onAct={(u, a) => void act(u, a)}
            onEndSession={(s) => void endSession(s)}
            onEndSessions={() => void endSessions()}
            onRevokeDevice={(d) => void revokeDevice(d)}
            onDelete={(u) => void deleteUser(u)}
            onOffboard={onOffboard ? (u) => {
              closeDetail();
              onOffboard(u.id);
            } : undefined}
          />
        </Modal>
      ) : null}
      <InviteList invites={invites} onRevoke={(inv) => void revoke(inv)} />
    </Panel>
  );
}
