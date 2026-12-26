// SCR-ADMIN-TEAMS (US-SH3.4.2 AC4): every team on the server for its admin,
// a team's members and open invitations, Remove and Revoke. Nothing here adds
// anyone or confirms (AC5). Each part depends on its props, so a test renders
// it with a fake API.
// Calls API-ADMIN-TEAMS, API-ADMIN-TEAM, API-ADMIN-TEAM-MEMBER-REMOVE,
// API-ADMIN-TEAM-INVITE-REVOKE.
import { useCallback, useEffect, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { askInApp } from './confirm.tsx';
import type { Ask } from './confirm.tsx';
import { Panel, Problem } from './console.tsx';
import { t } from './i18n.ts';
import type { Key } from './i18n.ts';
import type {
  AdminTeam, AdminTeamDetail, AdminTeamMember, AdminUser, MemberStatus, TeamInviteRow, TeamPolicy,
  TeamPolicyMode, TeamPolicyUser, TeamRole, TeamsAdminApi,
} from './lib/admin.ts';

const said = (e: unknown): string => (e instanceof Error ? e.message : String(e));

const ROLE: Record<TeamRole, Key> = { owner: 'roleOwner', admin: 'roleTeamAdmin', member: 'roleMember' };
const STATUS: Record<MemberStatus, Key> = { confirmed: 'stConfirmed', pending: 'stPending', noKeyring: 'stNoKeyring' };

export interface ChangeResult { problem: string; note: string }

/** Remove, asked first with the rotation warning (AC4); null when declined,
 *  nothing sent. The server's words when it refuses (an owner: 409). */
export async function removeMember(
  api: TeamsAdminApi,
  team: AdminTeam,
  m: AdminTeamMember,
  ask: Ask,
): Promise<ChangeResult | null> {
  if (!(await ask(t('askRemoveMember', m.email, team.name), { confirm: t('actRemove'), danger: true }))) return null;
  try {
    await api.removeMember(team.id, m.userId);
    return { problem: '', note: t('removedRotate', m.email) };
  } catch (e) {
    return { problem: said(e), note: '' };
  }
}

/** Revoke an open invitation, asked first. */
export async function revokeTeamInvite(
  api: TeamsAdminApi,
  team: AdminTeam,
  inv: TeamInviteRow,
  ask: Ask,
): Promise<ChangeResult | null> {
  if (!(await ask(t('askRevokeTeamInvite', inv.email, team.name), { confirm: t('revoke'), danger: true }))) return null;
  try {
    await api.revokeTeamInvite(team.id, inv.id);
    return { problem: '', note: '' };
  } catch (e) {
    return { problem: said(e), note: '' };
  }
}

/** AC4: the teams, each opening its detail. */
export function TeamList({ teams, busy, onOpen }: { teams: AdminTeam[]; busy: string; onOpen: (id: string) => void }) {
  if (!teams.length) return null;
  return (
    <table className="users">
      <thead>
        <tr>
          <th scope="col">{t('colTeam')}</th>
          <th scope="col">{t('colOwner')}</th>
          <th scope="col">{t('colMembers')}</th>
          <th scope="col">{t('colPending')}</th>
          <th scope="col">{t('colInvites')}</th>
          <th scope="col">{t('colCreated')}</th>
          <th scope="col">{t('colActions')}</th>
        </tr>
      </thead>
      <tbody>
        {teams.map((team) => (
          <tr key={team.id} data-team={team.id}>
            <td data-label={t('colTeam')}>
              <button type="button" className="link strong" disabled={busy === team.id} onClick={() => onOpen(team.id)}>{team.name}</button>
            </td>
            <td data-label={t('colOwner')}>{team.owner ?? <span className="muted">{t('noOwner')}</span>}</td>
            <td data-label={t('colMembers')}>{team.members}</td>
            <td data-label={t('colPending')}>{team.pending}</td>
            <td data-label={t('colInvites')}>{team.invites}</td>
            <td data-label={t('colCreated')}>{team.createdAt.slice(0, 10)}</td>
            <td data-label={t('colActions')}>
              <button type="button" disabled={busy === team.id} onClick={() => onOpen(team.id)}>{t('open')}</button>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/** AC4: a team's members with Remove (not an owner) and its open
 *  invitations with Revoke. */
export function TeamDetail({ detail, busy, onRemove, onRevoke, onBack }: {
  detail: AdminTeamDetail;
  busy: boolean;
  onRemove: (m: AdminTeamMember) => void;
  onRevoke: (inv: TeamInviteRow) => void;
  onBack: () => void;
}) {
  const { team, members, invites } = detail;
  return (
    <div className="team-detail" data-team={team.id}>
      <button type="button" className="link" onClick={onBack}>← {t('back')}</button>
      <h2>{team.name}</h2>
      <p className="help">{t('teamKeyVersion', String(team.keyVersion))}</p>
      <h3>{t('membersTitle')}</h3>
      <table className="users">
        <thead>
          <tr>
            <th scope="col">{t('colEmail')}</th>
            <th scope="col">{t('colName')}</th>
            <th scope="col">{t('colRole')}</th>
            <th scope="col">{t('colStatus')}</th>
            <th scope="col">{t('colActions')}</th>
          </tr>
        </thead>
        <tbody>
          {members.map((m) => (
            <tr key={m.userId} data-member={m.userId}>
              <td data-label={t('colEmail')}>{m.email}</td>
              <td data-label={t('colName')}>{m.name}</td>
              <td data-label={t('colRole')}><span className="pill">{t(ROLE[m.role])}</span></td>
              <td data-label={t('colStatus')}>{t(STATUS[m.status])}</td>
              <td data-label={t('colActions')}>
                {m.role === 'owner' ? (
                  <span className="muted">{t('ownerStays')}</span>
                ) : (
                  <button type="button" className="danger" disabled={busy} onClick={() => onRemove(m)}>{t('actRemove')}</button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <h3>{t('invitesOpen')}</h3>
      {invites.length ? (
        <ul className="entries">
          {invites.map((inv) => (
            <li key={inv.id} className="invite-row" data-invite={inv.id}>
              <span className="entry-name">{inv.email}</span>
              <span className="pill">{t(ROLE[inv.role])}</span>
              <span className="muted">{t('inviteExpires', inv.expiresAt.slice(0, 10))}</span>
              <button type="button" disabled={busy} onClick={() => onRevoke(inv)}>{t('revoke')}</button>
            </li>
          ))}
        </ul>
      ) : (
        <p className="help">{t('noInvitesOpen')}</p>
      )}
    </div>
  );
}

/** The host's policy for team creation (API-ADMIN-TEAM-POLICY-GET and -PUT):
 *  everyone, or the accounts an admin adds. Admins may always create one. */
export function TeamPolicyPanel({ api, initial }: { api: TeamsAdminApi; initial?: TeamPolicy }) {
  const [policy, setPolicy] = useState<TeamPolicy | null>(initial ?? null);
  const [q, setQ] = useState('');
  const [found, setFound] = useState<AdminUser[]>([]);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [note, setNote] = useState('');

  useEffect(() => {
    if (initial || !api.teamPolicy) return;
    let live = true;
    api.teamPolicy().then(
      (p) => live && setPolicy(p),
      (e) => live && setProblem(said(e)),
    );
    return () => {
      live = false;
    };
  }, [api, initial]);

  if (!api.teamPolicy || !api.setTeamPolicy) return null;

  const save = (mode: TeamPolicyMode, users: TeamPolicyUser[]) => {
    setBusy(true);
    setProblem('');
    setNote('');
    api
      .setTeamPolicy!(mode, users.map((u) => u.id))
      .then(
        (p) => {
          setPolicy(p);
          setNote(t('teamPolicySaved'));
        },
        (e) => setProblem(said(e)),
      )
      .finally(() => setBusy(false));
  };

  const search = (e: FormEvent) => {
    e.preventDefault();
    if (!api.users || !q.trim()) return;
    setBusy(true);
    setProblem('');
    api
      .users({ q: q.trim(), status: 'active', limit: 8 })
      .then(
        (page) => setFound(page.users.filter((u) => !policy?.users.some((x) => x.id === u.id))),
        (e) => setProblem(said(e)),
      )
      .finally(() => setBusy(false));
  };

  const add = (u: AdminUser) => {
    if (!policy) return;
    setFound(found.filter((x) => x.id !== u.id));
    save('list', [...policy.users, { id: u.id, email: u.email, name: u.name }]);
  };

  return (
    <section className="policy" aria-labelledby="team-policy-title">
      <h2 id="team-policy-title">{t('teamPolicyTitle')}</h2>
      <p className="help">{t('teamPolicyHelp')}</p>
      {policy ? (
        <>
          <label className="check">
            <input type="radio" name="team-policy" checked={policy.mode === 'all'} disabled={busy} onChange={() => save('all', policy.users)} />
            {t('teamPolicyAll')}
          </label>
          <label className="check">
            <input type="radio" name="team-policy" checked={policy.mode === 'list'} disabled={busy} onChange={() => save('list', policy.users)} />
            {t('teamPolicyList')}
          </label>
          {policy.mode === 'list' ? (
            <>
              {policy.users.length ? (
                <ul className="entries">
                  {policy.users.map((u) => (
                    <li key={u.id} className="invite-row" data-policy-user={u.id}>
                      <span className="entry-name">{u.name || u.email}</span>
                      <span className="muted">{u.email}</span>
                      <button type="button" disabled={busy} onClick={() => save('list', policy.users.filter((x) => x.id !== u.id))}>{t('teamPolicyRemove')}</button>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="help">{t('teamPolicyEmpty')}</p>
              )}
              {api.users ? (
                <form className="toolbar" onSubmit={search}>
                  <input type="search" className="search" aria-label={t('teamPolicySearch')} placeholder={t('teamPolicySearch')} value={q} onChange={(e) => setQ(e.target.value)} />
                  <button type="submit" disabled={busy || !q.trim()}>{t('teamPolicyFind')}</button>
                </form>
              ) : null}
              {found.length ? (
                <ul className="entries">
                  {found.map((u) => (
                    <li key={u.id} className="invite-row" data-found={u.id}>
                      <span className="entry-name">{u.name || u.email}</span>
                      <span className="muted">{u.email}</span>
                      <button type="button" className="primary" disabled={busy} onClick={() => add(u)}>{t('teamPolicyAdd')}</button>
                    </li>
                  ))}
                </ul>
              ) : null}
            </>
          ) : null}
        </>
      ) : problem ? null : (
        <p className="help">{t('loading')}</p>
      )}
      <p className="help" role="status">{note}</p>
      <Problem text={problem} />
    </section>
  );
}

export function AdminTeamsScreen({ api, ask = askInApp, onOffboard, initial }: {
  api: TeamsAdminApi;
  ask?: Ask;
  /** US-P133.1.1: opens SCR-ADMIN-OFFBOARDING for someone just removed. */
  onOffboard?: (userId: string) => void;
  /** Tests: what the screen shows without calling the API. */
  initial?: { teams?: AdminTeam[]; detail?: AdminTeamDetail; policy?: TeamPolicy };
}) {
  const seeded = useRef(initial !== undefined);
  const apiRef = useRef(api);
  apiRef.current = api;
  const [q, setQ] = useState('');
  const [teams, setTeams] = useState<AdminTeam[]>(initial?.teams ?? []);
  const [detail, setDetail] = useState<AdminTeamDetail | null>(initial?.detail ?? null);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState('');
  const [problem, setProblem] = useState('');
  const [note, setNote] = useState('');

  const loadList = useCallback(async () => {
    setLoading(true);
    try {
      setTeams(await apiRef.current.teams(q.trim()));
    } catch (e) {
      setProblem(said(e));
    } finally {
      setLoading(false);
    }
  }, [q]);

  const first = useRef(true);
  useEffect(() => {
    if (first.current && seeded.current) {
      first.current = false;
      return;
    }
    first.current = false;
    const timer = window.setTimeout(() => void loadList(), q ? 250 : 0);
    return () => window.clearTimeout(timer);
  }, [loadList, q]);

  const reload = async (id: string) => {
    setBusy(id);
    try {
      setDetail(await apiRef.current.team(id));
    } catch (e) {
      setProblem(said(e));
    } finally {
      setBusy('');
    }
  };
  const open = (id: string) => {
    setProblem('');
    setNote('');
    void reload(id);
  };
  const back = () => {
    setDetail(null);
    setNote('');
    setProblem('');
    void loadList();
  };
  const apply = async (res: ChangeResult | null, teamID: string) => {
    if (!res) return;
    if (res.problem) {
      setProblem(res.problem);
      return;
    }
    setNote(res.note);
    await reload(teamID);
  };

  return (
    <Panel id="SCR-ADMIN-TEAMS" title={t('adminTeamsTitle')} wide>
      <p className="help">{t('adminTeamsHelp')}</p>
      {detail ? null : <TeamPolicyPanel api={api} initial={initial?.policy} />}
      {detail ? (
        <TeamDetail
          detail={detail}
          busy={busy !== ''}
          onBack={back}
          onRemove={(m) => {
            setProblem('');
            void removeMember(apiRef.current, detail.team, m, ask).then((r) => {
              if (r && !r.problem) onOffboard?.(m.userId);
              return apply(r, detail.team.id);
            });
          }}
          onRevoke={(inv) => {
            setProblem('');
            void revokeTeamInvite(apiRef.current, detail.team, inv, ask).then((r) => apply(r, detail.team.id));
          }}
        />
      ) : (
        <>
          <div className="toolbar">
            <input
              type="search"
              className="search"
              aria-label={t('teamsSearch')}
              placeholder={t('teamsSearch')}
              value={q}
              onChange={(e) => setQ(e.target.value)}
            />
          </div>
          <TeamList teams={teams} busy={busy} onOpen={open} />
          {!teams.length && !loading ? <p className="help">{t('adminTeamsEmpty')}</p> : null}
          {loading ? <p className="help">{t('loading')}</p> : null}
        </>
      )}
      <p className="help" role="status">{note}</p>
      <Problem text={problem} />
    </Panel>
  );
}
