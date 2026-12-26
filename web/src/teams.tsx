// SCR-TEAMS-LIST and SCR-TEAMS-DETAIL (US-SH3.4.1): my teams, the
// invitations sent to me, a team's members, invitations and settings. What
// needs the account's signing key (Confirm, a first key, rotation, a role's
// endorsement) is the extension's or Melaio One's: here a waiting member shows
// their 26-character fingerprint and where to Confirm (spec SH3, Decisions).
// Each part depends on its props, so a test renders it with a fake API.
// Calls API-TEAM-LIST, API-TEAM-INVITES-MINE, API-TEAM-INVITE-ACCEPT,
// API-TEAM-CREATE, API-TEAM-RENAME, API-TEAM-DELETE, API-TEAM-MEMBERS,
// API-TEAM-MEMBER-ROLE, API-TEAM-MEMBER-REMOVE, API-TEAM-INVITES,
// API-TEAM-INVITE-CREATE, API-TEAM-INVITE-REVOKE, API-VAULT-TEAM-PENDING,
// API-VAULT-TEAM-AUTOCONFIRM.
import { useCallback, useEffect, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { askInApp } from './confirm.tsx';
import type { Ask } from './confirm.tsx';
import { Modal, Panel, Problem } from './console.tsx';
import { t } from './i18n.ts';
import type { Key } from './i18n.ts';
import type { TeamInviteRow, TeamRole } from './lib/admin.ts';
import { INVITE_PATH } from './lib/route.ts';
import type { InvitePreview, MyInvite, MyTeam, NewTeamInvite, PendingList, TeamMemberRow, TeamsApi } from './lib/teamsapi.ts';
import { switchTeamAuto } from './screens.tsx';

const said = (e: unknown): string => (e instanceof Error ? e.message : String(e));

const RANK: Record<TeamRole, number> = { member: 1, admin: 2, owner: 3 };
const ROLE: Record<TeamRole, Key> = { owner: 'roleOwner', admin: 'roleTeamAdmin', member: 'roleMember' };

export type MemberState = 'confirmed' | 'pending' | 'noKeyring';
const STATE: Record<MemberState, Key> = { confirmed: 'stConfirmed', pending: 'stPending', noKeyring: 'stNoKeyring' };

export type TeamTab = 'members' | 'invites' | 'settings';
const TAB: Record<TeamTab, Key> = { members: 'tabMembers', invites: 'tabInvites', settings: 'tabSettings' };

/** Admins and owners manage a team; members only look. */
export const canManage = (role: TeamRole): boolean => RANK[role] >= 2;

/** As the server allows it (teams.Remove): someone below you, not yourself. */
export const canRemove = (me: TeamRole, target: TeamRole, self: boolean): boolean =>
  !self && canManage(me) && RANK[me] > RANK[target];

/** Owners change anyone else's role; the endorsement is the app's (server: teams.ChangeRole). */
export const canSetRole = (me: TeamRole, self: boolean): boolean => !self && me === 'owner';

/** A member's state from API-VAULT-TEAM-PENDING; null when the caller can't read it. */
export function memberState(userId: string, pending: PendingList | null): MemberState | null {
  if (!pending) return null;
  if (pending.pending.some((p) => p.userId === userId)) return 'pending';
  if (pending.noKeyring.some((p) => p.userId === userId)) return 'noKeyring';
  return 'confirmed';
}

/** AC4: nobody holds the key at the team's version: a removal moved it on
 *  (rotate), or the team never had one (first key). */
export function keyNotice(pending: PendingList | null): 'rotate' | 'firstKey' | null {
  if (!pending || pending.keyed) return null;
  return pending.keyVersion > 1 ? 'rotate' : 'firstKey';
}

/** 26 characters in groups of 4, easy to read out. */
export const groupFingerprint = (fp: string): string => (fp.match(/.{1,4}/g) ?? []).join(' ');

/** AC4: a team is deleted only once its name is typed again. */
export const deleteAllowed = (typed: string, name: string): boolean => typed.trim() === name;

function linkToken(): string {
  if (typeof window === 'undefined' || !INVITE_PATH.test(window.location.pathname)) return '';
  return new URLSearchParams(window.location.search).get('token') ?? '';
}

/** AC1: invitations for me, a new team, and my teams with their waiting count. */
export function TeamsList({ teams, waiting, invites, busy, canCreate, onOpen, onAccept, onCreate }: {
  teams: MyTeam[];
  waiting: Record<string, number>;
  invites: MyInvite[];
  busy: boolean;
  /** API-TEAM-PERMISSIONS: an admin may have turned creation off. */
  canCreate: boolean;
  onOpen: (team: MyTeam) => void;
  onAccept: (inv: MyInvite) => void;
  onCreate: (name: string) => void;
}) {
  const [name, setName] = useState('');
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const n = name.trim();
    if (n.length < 2) return;
    onCreate(n);
    setName('');
  };
  return (
    <>
      {invites.length ? (
        <section className="invites" aria-labelledby="my-invites">
          <h2 id="my-invites">{t('invitesForYou')}</h2>
          <ul className="entries">
            {invites.map((inv) => (
              <li key={inv.id} className="invite-row" data-invite={inv.id}>
                <span className="entry-name">{inv.teamName}</span>
                <span className="pill">{t(ROLE[inv.role])}</span>
                <span className="muted">{t('inviteExpires', inv.expiresAt.slice(0, 10))}</span>
                <button type="button" className="primary" disabled={busy} onClick={() => onAccept(inv)}>{t('accept')}</button>
              </li>
            ))}
          </ul>
        </section>
      ) : null}
      {canCreate ? (
        <form className="toolbar" onSubmit={submit}>
          <input className="search" aria-label={t('teamName')} placeholder={t('teamName')} maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
          <button type="submit" className="primary" id="new-team" disabled={busy || name.trim().length < 2}>{t('newTeam')}</button>
        </form>
      ) : (
        <p className="help">{t('teamCreateDenied')}</p>
      )}
      {teams.length ? (
        <ul className="entries team-list">
          {teams.map((team) => (
            <li key={team.id} className="entry" data-team={team.id}>
              <button type="button" className="entry-head" onClick={() => onOpen(team)}>
                <span className="entry-name">
                  {team.name}
                  {waiting[team.id] ? (
                    <span className="count">
                      <span aria-hidden="true">{waiting[team.id]}</span>
                      <span className="sr-only">{t('waitingCount', String(waiting[team.id]))}</span>
                    </span>
                  ) : null}
                </span>
                <span className="entry-sub">{t('membersCount', String(team.members))}</span>
                <span className="badge">{t(ROLE[team.role])}</span>
              </button>
            </li>
          ))}
        </ul>
      ) : (
        <p className="help">{t('teamsNone')}</p>
      )}
    </>
  );
}

/** AC1: what an invitation link carries before Accept: the team, the role,
 *  the expiry and who invited (API-TEAM-INVITE-PREVIEW). Until the answer
 *  comes, or if it fails, the link still accepts by its token. */
export function InviteLink({ invite, problem, busy, onAccept }: {
  invite: InvitePreview | null;
  problem: string;
  busy: boolean;
  onAccept: () => void;
}) {
  if (!invite) {
    return (
      <p className="note" id="invite-link">
        {t('inviteLinkOpen')}{' '}
        {problem ? (
          <span className="help">{problem}</span>
        ) : (
          <button type="button" className="primary" disabled={busy} onClick={onAccept}>{t('accept')}</button>
        )}
      </p>
    );
  }
  return (
    <p className="note" id="invite-link">
      <strong>{t('inviteTeam', invite.teamName, t(ROLE[invite.role]))}</strong>{' '}
      <span className="muted">{t('membersCount', String(invite.members))} · {t('inviteExpires', invite.expiresAt.slice(0, 10))}</span>
      {invite.invitedBy ? <span className="muted"> · {t('invitedBy', invite.invitedBy)}</span> : null}{' '}
      {invite.forYou ? (
        <button type="button" className="primary" disabled={busy} onClick={onAccept}>{t('accept')}</button>
      ) : (
        <span className="help">{t('inviteOtherEmail')}</span>
      )}
    </p>
  );
}

function InviteForm({ busy, onInvite }: { busy: boolean; onInvite: (email: string, role: 'member' | 'admin') => void }) {
  const [email, setEmail] = useState('');
  const [role, setRole] = useState<'member' | 'admin'>('member');
  return (
    <form
      className="toolbar"
      onSubmit={(e) => {
        e.preventDefault();
        if (!email.trim()) return;
        onInvite(email.trim(), role);
        setEmail('');
      }}
    >
      <input type="email" className="search" required aria-label={t('colEmail')} placeholder={t('colEmail')} value={email} onChange={(e) => setEmail(e.target.value)} />
      <label>
        <span className="sr-only">{t('inviteRole')}</span>
        <select value={role} onChange={(e) => setRole(e.target.value as 'member' | 'admin')}>
          <option value="member">{t('roleMember')}</option>
          <option value="admin">{t('roleTeamAdmin')}</option>
        </select>
      </label>
      <button type="submit" className="primary" disabled={busy}>{t('invite')}</button>
    </form>
  );
}

function RenameForm({ name, busy, onRename }: { name: string; busy: boolean; onRename: (name: string) => void }) {
  const [value, setValue] = useState(name);
  return (
    <form
      className="toolbar"
      onSubmit={(e) => {
        e.preventDefault();
        if (value.trim().length >= 2) onRename(value.trim());
      }}
    >
      <input className="search" aria-label={t('teamName')} maxLength={80} value={value} onChange={(e) => setValue(e.target.value)} />
      <button type="submit" disabled={busy || value.trim() === name || value.trim().length < 2}>{t('renameTeam')}</button>
    </form>
  );
}

/** AC4: the dialog that deletes a team, once its name is typed again. */
export function DeleteForm({ name, busy, onClose, onDelete }: { name: string; busy: boolean; onClose: () => void; onDelete: () => void }) {
  const [typed, setTyped] = useState('');
  return (
    <form
      className="form danger-zone"
      onSubmit={(e) => {
        e.preventDefault();
        if (deleteAllowed(typed, name)) onDelete();
      }}
    >
      <h3 id="delete-team-title">{t('deleteTeam')}</h3>
      <p className="help">{t('deleteTeamHelp')}</p>
      <label>
        {t('teamName')}
        <input value={typed} autoComplete="off" onChange={(e) => setTyped(e.target.value)} />
      </label>
      <div className="actions">
        <button type="submit" className="danger" id="delete-team" disabled={busy || !deleteAllowed(typed, name)}>{t('deleteTeam')}</button>
        <button type="button" disabled={busy} onClick={onClose}>{t('close')}</button>
      </div>
    </form>
  );
}

export interface DetailProps {
  team: MyTeam;
  meId: string;
  members: TeamMemberRow[];
  pending: PendingList | null;
  invites: TeamInviteRow[];
  made: NewTeamInvite | null;
  tab: TeamTab;
  busy: boolean;
  onTab: (tab: TeamTab) => void;
  onBack: () => void;
  onRemove: (m: TeamMemberRow) => void;
  onRole: (m: TeamMemberRow, role: TeamRole) => void;
  onInvite: (email: string, role: 'member' | 'admin') => void;
  onRevoke: (inv: TeamInviteRow) => void;
  onRename: (name: string) => void;
  onAutoConfirm: (on: boolean) => void;
  onDelete: () => void;
}

/** AC2-AC4: a team's Members, Invites (admins and owners) and Settings. */
export function TeamDetailView(p: DetailProps) {
  const { team, meId, members, pending, invites, made, tab, busy } = p;
  const manage = canManage(team.role);
  const owner = team.role === 'owner';
  const notice = keyNotice(pending);
  const tabs: TeamTab[] = manage ? ['members', 'invites', 'settings'] : ['members', 'settings'];
  const shown = tabs.includes(tab) ? tab : 'members';
  const [confirming, setConfirming] = useState(false);
  return (
    <div className="team-detail" data-team={team.id}>
      <button type="button" className="link" onClick={p.onBack}>← {t('back')}</button>
      <p className="help">
        <span className="pill">{t(ROLE[team.role])}</span> {t('membersCount', String(team.members))} · {t('teamKeyVersion', String(team.keyVersion))}
      </p>
      {notice ? <p className="note" id="key-notice">{t(notice === 'rotate' ? 'rotateNeeded' : 'firstKeyNeeded')}</p> : null}
      <div className="tabs" role="tablist" aria-label={team.name}>
        {tabs.map((x) => (
          <button key={x} type="button" role="tab" aria-selected={shown === x} className={shown === x ? 'tab on' : 'tab'} onClick={() => p.onTab(x)}>
            {t(TAB[x])}
            {x === 'members' && pending?.pending.length ? <span className="count">{pending.pending.length}</span> : null}
          </button>
        ))}
      </div>

      {shown === 'members' ? (
        <div role="tabpanel" aria-label={t('tabMembers')}>
          <table className="users">
            <thead>
              <tr>
                <th scope="col">{t('colEmail')}</th>
                <th scope="col">{t('colName')}</th>
                <th scope="col">{t('colRole')}</th>
                {pending ? <th scope="col">{t('colStatus')}</th> : null}
                {manage ? <th scope="col">{t('colActions')}</th> : null}
              </tr>
            </thead>
            <tbody>
              {members.map((m) => {
                const self = m.userId === meId;
                const state = memberState(m.userId, pending);
                const waiting = pending?.pending.find((x) => x.userId === m.userId);
                return (
                  <tr key={m.userId} data-member={m.userId}>
                    <td data-label={t('colEmail')}>
                      {m.email}
                      {self ? <span className="muted"> {t('you')}</span> : null}
                    </td>
                    <td data-label={t('colName')}>{m.name}</td>
                    <td data-label={t('colRole')}><span className="pill">{t(ROLE[m.role])}</span></td>
                    {pending ? (
                      <td data-label={t('colStatus')}>
                        {state ? t(STATE[state]) : ''}
                        {waiting?.fingerprint ? (
                          <div className="fp">
                            <span className="sr-only">{t('fingerprint')}</span>
                            <code>{groupFingerprint(waiting.fingerprint)}</code>
                            <p className="help">{t('confirmInApp')}</p>
                          </div>
                        ) : null}
                      </td>
                    ) : null}
                    {manage ? (
                      <td data-label={t('colActions')}>
                        <div className="row-actions">
                          {canSetRole(team.role, self) ? (
                            <select
                              aria-label={`${t('colRole')} — ${m.email}`}
                              value={m.role}
                              disabled={busy}
                              onChange={(e) => p.onRole(m, e.target.value as TeamRole)}
                            >
                              <option value="member">{t('roleMember')}</option>
                              <option value="admin">{t('roleTeamAdmin')}</option>
                              <option value="owner">{t('roleOwner')}</option>
                            </select>
                          ) : null}
                          {canRemove(team.role, m.role, self) ? (
                            <button type="button" className="danger" disabled={busy} onClick={() => p.onRemove(m)}>{t('actRemove')}</button>
                          ) : null}
                        </div>
                      </td>
                    ) : null}
                  </tr>
                );
              })}
            </tbody>
          </table>
          {owner ? <p className="help">{t('roleNote')}</p> : null}
        </div>
      ) : null}

      {shown === 'invites' ? (
        <div role="tabpanel" aria-label={t('tabInvites')}>
          <InviteForm busy={busy} onInvite={p.onInvite} />
          {made ? (
            <div className="invite-box">
              <label>
                {t('inviteLink')}
                <input readOnly value={made.link} onFocus={(e) => e.target.select()} />
              </label>
              {made.mailed ? <p><span className="pill ok">{t('emailSent')}</span></p> : null}
            </div>
          ) : null}
          {invites.length ? (
            <ul className="entries">
              {invites.map((inv) => (
                <li key={inv.id} className="invite-row" data-invite={inv.id}>
                  <span className="entry-name">{inv.email}</span>
                  <span className="pill">{t(ROLE[inv.role])}</span>
                  <span className="muted">{t('inviteExpires', inv.expiresAt.slice(0, 10))}</span>
                  <button type="button" disabled={busy} onClick={() => p.onRevoke(inv)}>{t('revoke')}</button>
                </li>
              ))}
            </ul>
          ) : (
            <p className="help">{t('noInvitesOpen')}</p>
          )}
        </div>
      ) : null}

      {shown === 'settings' ? (
        <div role="tabpanel" aria-label={t('tabSettings')}>
          {owner ? (
            <>
              <RenameForm name={team.name} busy={busy} onRename={p.onRename} />
              <label className="check">
                <input type="checkbox" checked={team.autoConfirm === true} disabled={busy} onChange={(e) => p.onAutoConfirm(e.target.checked)} />
                {t('teamAutoConfirm')}
              </label>
              <p className="help">{t('teamAutoNote')}</p>
              <div className="danger-zone">
                <h3>{t('deleteTeam')}</h3>
                <p className="help">{t('deleteTeamHelp')}</p>
                <div className="actions">
                  <button type="button" className="danger" id="delete-team-open" disabled={busy} onClick={() => setConfirming(true)}>
                    {t('deleteTeam')}
                  </button>
                </div>
              </div>
              {confirming ? (
                <Modal labelledBy="delete-team-title" onClose={() => setConfirming(false)}>
                  <DeleteForm
                    name={team.name}
                    busy={busy}
                    onClose={() => setConfirming(false)}
                    onDelete={() => {
                      setConfirming(false);
                      p.onDelete();
                    }}
                  />
                </Modal>
              ) : null}
            </>
          ) : (
            <>
              <p className="help">{t('ownerOnlySettings')}</p>
              <p><span className="pill">{team.autoConfirm ? t('autoConfirmOn') : t('autoConfirmOff')}</span></p>
            </>
          )}
        </div>
      ) : null}
    </div>
  );
}

interface Opened { team: MyTeam; members: TeamMemberRow[]; pending: PendingList | null; invites: TeamInviteRow[] }

export function TeamsScreen({ api, meId, ask = askInApp, initial }: {
  api: TeamsApi;
  meId: string;
  ask?: Ask;
  /** Tests: what the screen shows without calling the API. */
  initial?: { teams?: MyTeam[]; invites?: MyInvite[]; waiting?: Record<string, number>; open?: Opened; tab?: TeamTab };
}) {
  const seeded = useRef(initial !== undefined);
  const apiRef = useRef(api);
  apiRef.current = api;
  const [teams, setTeams] = useState<MyTeam[]>(initial?.teams ?? []);
  const [mine, setMine] = useState<MyInvite[]>(initial?.invites ?? []);
  const [waiting, setWaiting] = useState<Record<string, number>>(initial?.waiting ?? {});
  const [open, setOpen] = useState<Opened | null>(initial?.open ?? null);
  const [tab, setTab] = useState<TeamTab>(initial?.tab ?? 'members');
  const [token, setToken] = useState(linkToken);
  const [invite, setInvite] = useState<InvitePreview | null>(null);
  const [inviteProblem, setInviteProblem] = useState('');
  const [made, setMade] = useState<NewTeamInvite | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [note, setNote] = useState('');
  const [canCreate, setCanCreate] = useState(true);

  const loadList = useCallback(async () => {
    const a = apiRef.current;
    const [list, inv] = await Promise.all([a.list(), a.mine()]);
    setTeams(list);
    setMine(inv);
    if (a.permissions) {
      try {
        setCanCreate((await a.permissions()).canCreate !== false);
      } catch {
        // A server without the route lets the caller try; Create enforces it.
      }
    }
    const counts: Record<string, number> = {};
    await Promise.all(
      list.filter((x) => canManage(x.role)).map(async (x) => {
        try {
          counts[x.id] = (await a.pending(x.id)).pending.length;
        } catch {
          // No count for this one; the rest still show.
        }
      }),
    );
    setWaiting(counts);
  }, []);

  const loadTeam = useCallback(async (team: MyTeam): Promise<Opened> => {
    const a = apiRef.current;
    const members = await a.members(team.id);
    if (!canManage(team.role)) return { team, members, pending: null, invites: [] };
    const [pending, invites] = await Promise.all([
      a.pending(team.id).catch(() => null),
      a.invites(team.id).catch(() => [] as TeamInviteRow[]),
    ]);
    return { team: { ...team, members: members.length }, members, pending, invites };
  }, []);

  const run = async (work: () => Promise<void>) => {
    setBusy(true);
    setProblem('');
    try {
      await work();
    } catch (e) {
      setProblem(said(e));
    } finally {
      setBusy(false);
    }
  };

  useEffect(() => {
    if (seeded.current) return;
    setBusy(true);
    loadList()
      .catch((e) => setProblem(said(e)))
      .finally(() => setBusy(false));
  }, [loadList]);

  // AC1: a link names its team before Accept (API-TEAM-INVITE-PREVIEW).
  useEffect(() => {
    if (seeded.current || !token) return;
    let live = true;
    apiRef.current.preview(token)
      .then((p) => { if (live) setInvite(p); })
      .catch((e) => { if (live) setInviteProblem(said(e)); });
    return () => { live = false; };
  }, [token]);

  const accept = (idOrToken: string, fromLink: boolean) =>
    void run(async () => {
      const res = await apiRef.current.accept(idOrToken);
      if (fromLink) {
        setToken('');
        setInvite(null);
        setInviteProblem('');
        window.history.replaceState(null, '', '/teams');
      }
      setNote(t('joined', res.name));
      await loadList();
    });

  const create = (name: string) =>
    void run(async () => {
      await apiRef.current.create(name);
      setNote(t('teamCreated', name));
      await loadList();
    });

  const openTeam = (team: MyTeam) =>
    void run(async () => {
      setNote('');
      setMade(null);
      setTab('members');
      setOpen(await loadTeam(team));
    });

  const back = () => {
    setOpen(null);
    setNote('');
    setMade(null);
    void run(loadList);
  };

  let body;
  if (open) {
    const team = open.team;
    const reopen = async (next: MyTeam = team) => setOpen(await loadTeam(next));
    body = (
      <TeamDetailView
        team={team}
        meId={meId}
        members={open.members}
        pending={open.pending}
        invites={open.invites}
        made={made}
        tab={tab}
        busy={busy}
        onTab={setTab}
        onBack={back}
        onRemove={async (m) => {
          if (!(await ask(t('askRemoveMember', m.email, team.name), { confirm: t('actRemove'), danger: true }))) return;
          void run(async () => {
            await apiRef.current.removeMember(team.id, m.userId);
            setNote(t('removedRotate', m.email));
            await reopen();
          });
        }}
        onRole={async (m, role) => {
          if (!(await ask(t('askChangeRole', m.email, t(ROLE[role]), team.name)))) return;
          void run(async () => {
            await apiRef.current.setRole(team.id, m.userId, role);
            setNote(t('roleChanged', m.email, t(ROLE[role])));
            await reopen();
          });
        }}
        onInvite={(email, role) =>
          void run(async () => {
            const res = await apiRef.current.invite(team.id, email, role);
            setMade(res);
            setNote(t('teamInviteMade', email));
            await reopen();
          })
        }
        onRevoke={async (inv) => {
          if (!(await ask(t('askRevokeTeamInvite', inv.email, team.name), { confirm: t('revoke'), danger: true }))) return;
          void run(async () => {
            await apiRef.current.revokeInvite(team.id, inv.id);
            await reopen();
          });
        }}
        onRename={(name) =>
          void run(async () => {
            const res = await apiRef.current.rename(team.id, name);
            setNote(t('saved'));
            await reopen({ ...team, name: res.name || name });
          })
        }
        onAutoConfirm={(on) =>
          void run(async () => {
            const st = await switchTeamAuto(team, on, team.autoConfirm === true, ask, (id, v) => apiRef.current.setAutoConfirm(id, v));
            if (st.problem) setProblem(st.problem);
            setOpen((o) => (o ? { ...o, team: { ...o.team, autoConfirm: st.autoConfirm } } : o));
          })
        }
        onDelete={() =>
          void run(async () => {
            await apiRef.current.remove(team.id);
            setOpen(null);
            setNote(t('saved'));
            await loadList();
          })
        }
      />
    );
  } else {
    body = (
      <>
        <p className="help">{t('teamsHelp')}</p>
        {token ? (
          <InviteLink invite={invite} problem={inviteProblem} busy={busy} onAccept={() => accept(token, true)} />
        ) : null}
        <TeamsList teams={teams} waiting={waiting} invites={mine} busy={busy} canCreate={canCreate} onOpen={openTeam} onAccept={(inv) => accept(inv.id, false)} onCreate={create} />
      </>
    );
  }

  return (
    <Panel id={open ? 'SCR-TEAMS-DETAIL' : 'SCR-TEAMS-LIST'} title={open ? open.team.name : t('teamsTitle')} wide>
      {body}
      <p className="help" role="status">{note}</p>
      <Problem text={problem} />
    </Panel>
  );
}
