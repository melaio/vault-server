// SCR-ADMIN-USERS (US-SH3.2.2, US-SH3.3.2 AC4): the server's accounts by
// status, the seats, invite links, and each account's actions. Each part
// depends on its props, so a test renders it with a fake API.
// Calls API-SERVER-INFO, API-ADMIN-USERS, API-ADMIN-USER-ROLE,
// API-ADMIN-USER-LOCK, API-ADMIN-USER-UNLOCK, API-ADMIN-USER-APPROVE,
// API-ADMIN-USER-REJECT, API-ADMIN-INVITES, API-ADMIN-INVITE, API-ADMIN-INVITE-REVOKE.
import { useCallback, useEffect, useRef, useState } from 'react';
import type { FormEvent, MouseEvent } from 'react';
import { Panel, Problem } from './console.tsx';
import { t } from './i18n.ts';
import type { Key } from './i18n.ts';
import type { AdminUser, InviteRow, NewInvite, ServerInfo, UserCounts, UserPage, UsersApi, UserStatus } from './lib/admin.ts';

const said = (e: unknown): string => (e instanceof Error ? e.message : String(e));

export type UserAction = 'lock' | 'unlock' | 'makeAdmin' | 'removeAdmin' | 'approve' | 'reject';
export interface ActionButton { action: UserAction; disabled: boolean }
export interface ActionResult { user: AdminUser | null; problem: string; note: string }

const STATUSES: UserStatus[] = ['pending', 'active', 'locked'];
const TAB: Record<UserStatus, Key> = { pending: 'tabPending', active: 'tabActive', locked: 'tabLocked' };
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

/** The buttons of a row: a pending sign-up is approved or rejected, a locked
 *  account unlocked, an active one locked (not your own) or its role changed.
 *  With every seat taken, what takes a seat is off (AC2). */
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
export async function runAction(api: UsersApi, u: AdminUser, action: UserAction, ask: (text: string) => boolean): Promise<ActionResult | null> {
  const q = ASK[action];
  if (q && !ask(t(q, u.email))) return null;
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
    <div className="invite-box" role="dialog" aria-labelledby="invite-title">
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

function UserRow({ u, meId, full, busy, onAct }: {
  u: AdminUser;
  meId: string;
  full: boolean;
  busy: boolean;
  onAct: (u: AdminUser, action: UserAction) => void;
}) {
  return (
    <tr data-user={u.id}>
      <td data-label={t('colEmail')}>
        {u.email}
        {u.id === meId ? <span className="muted"> {t('you')}</span> : null}
      </td>
      <td data-label={t('colName')}>{u.name}</td>
      <td data-label={t('colRole')}>
        <span className="pill">{t(u.role === 'admin' ? 'roleAdmin' : 'roleUser')}</span>
      </td>
      <td data-label={t('colLastSeen')}>{u.lastSeenAt ? u.lastSeenAt.slice(0, 10) : t('neverSeen')}</td>
      <td data-label={t('colDevices')}>{u.devices}</td>
      <td data-label={t('colTeams')}>{u.teams}</td>
      <td data-label={t('colActions')}>
        <div className="row-actions">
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
      </td>
    </tr>
  );
}

function startTab(): UserStatus {
  if (typeof window === 'undefined') return 'active';
  const s = new URLSearchParams(window.location.search).get('status');
  return s === 'pending' || s === 'locked' ? s : 'active';
}

const NO_COUNTS: UserCounts = { active: 0, pending: 0, locked: 0 };

export function UsersScreen({ api, meId, onLicense, onCounts, ask = (text) => window.confirm(text), initial }: {
  api: UsersApi;
  meId: string;
  onLicense: () => void;
  onCounts?: (c: UserCounts) => void;
  ask?: (text: string) => boolean;
  /** Tests: what the screen shows without calling the API. */
  initial?: { tab?: UserStatus; page?: UserPage; info?: ServerInfo; invites?: InviteRow[] };
}) {
  const seeded = useRef(initial !== undefined);
  const apiRef = useRef(api);
  apiRef.current = api;
  const countsRef = useRef(onCounts);
  countsRef.current = onCounts;
  const [tab, setTab] = useState<UserStatus>(initial?.tab ?? startTab);
  const [q, setQ] = useState('');
  const [rows, setRows] = useState<AdminUser[]>(initial?.page?.users ?? []);
  const [next, setNext] = useState(initial?.page?.next ?? '');
  const [counts, setCounts] = useState<UserCounts>(initial?.page?.counts ?? NO_COUNTS);
  const [info, setInfo] = useState<ServerInfo | null>(initial?.info ?? null);
  const [invites, setInvites] = useState<InviteRow[]>(initial?.invites ?? []);
  const [inviting, setInviting] = useState(false);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState('');
  const [problem, setProblem] = useState('');
  const [note, setNote] = useState('');
  const end = useRef<HTMLDivElement>(null);

  const refreshInfo = useCallback(() => {
    apiRef.current.serverInfo().then(setInfo, () => undefined);
  }, []);

  const load = useCallback(
    async (cursor?: string) => {
      setLoading(true);
      try {
        const page = await apiRef.current.users({ status: tab, q: q.trim() || undefined, cursor });
        setRows((old) => (cursor ? [...old, ...page.users] : page.users));
        setNext(page.next ?? '');
        setCounts(page.counts);
        countsRef.current?.(page.counts);
      } catch (e) {
        setProblem(said(e));
      } finally {
        setLoading(false);
      }
    },
    [tab, q],
  );

  // The seats and the live links, once.
  useEffect(() => {
    if (seeded.current) return;
    refreshInfo();
    apiRef.current.invites().then(setInvites, (e) => setProblem(said(e)));
  }, [refreshInfo]);

  // AC1: the tab's first page, again when the tab or the search changes.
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
  };

  const revoke = async (inv: InviteRow) => {
    if (!ask(t('askRevoke'))) return;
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
        <button type="button" className="primary" id="invite" disabled={full} onClick={() => setInviting(true)}>
          {t('invite')}
        </button>
      </div>
      {tab === 'pending' ? <p className="note">{t('pendingNote')}</p> : null}
      {inviting ? (
        <InviteBox
          make={(email) => apiRef.current.invite(email)}
          onMade={(inv) => {
            setInvites((old) => [{ id: inv.id, email: inv.email, expiresAt: inv.expiresAt, createdAt: '' }, ...old]);
            refreshInfo();
          }}
          onClose={() => setInviting(false)}
        />
      ) : null}
      <table className="users">
        <thead>
          <tr>
            <th scope="col">{t('colEmail')}</th>
            <th scope="col">{t('colName')}</th>
            <th scope="col">{t('colRole')}</th>
            <th scope="col">{t('colLastSeen')}</th>
            <th scope="col">{t('colDevices')}</th>
            <th scope="col">{t('colTeams')}</th>
            <th scope="col">{t('colActions')}</th>
          </tr>
        </thead>
        <tbody>
          {shown.map((u) => (
            <UserRow key={u.id} u={u} meId={meId} full={full} busy={busy === u.id} onAct={(x, a) => void act(x, a)} />
          ))}
        </tbody>
      </table>
      {shown.length === 0 && !loading ? <p className="help">{t('usersEmpty')}</p> : null}
      {loading ? <p className="help">{t('loading')}</p> : null}
      {next ? (
        <div ref={end} className="more">
          <button type="button" disabled={loading} onClick={() => void load(next)}>{t('loadMore')}</button>
        </div>
      ) : null}
      <p className="help" role="status">{note}</p>
      <Problem text={problem} />
      <InviteList invites={invites} onRevoke={(inv) => void revoke(inv)} />
    </Panel>
  );
}
