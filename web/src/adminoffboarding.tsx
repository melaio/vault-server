// SCR-ADMIN-OFFBOARDING (US-P133.1.1): what someone who was removed or locked
// could open in the teams' vaults, and what to do about it: take them out of
// the team, have its key rotated, change the passwords. The server sends ids
// and kinds only; the names come from the admin's own open vault.
// Calls API-ADMIN-USER-OFFBOARDING, API-ADMIN-TEAM-MEMBER-REMOVE.
import { useEffect, useState } from 'react';
import { askInApp } from './confirm.tsx';
import type { Ask } from './confirm.tsx';
import { Modal, Problem } from './console.tsx';
import { t } from './i18n.ts';
import type { Key } from './i18n.ts';
import type { Offboarding, OffboardingApi, OffboardItem, OffboardTeam, TeamRole } from './lib/admin.ts';

const DEV = import.meta.env.DEV;
const said = (e: unknown): string => (e instanceof Error ? e.message : String(e));

const ROLE: Record<TeamRole, Key> = { owner: 'roleOwner', admin: 'roleTeamAdmin', member: 'roleMember' };

/** The kinds that hold something to change: seen once, it works until then. */
const CREDENTIALS = new Set(['login', 'api', 'ssh', 'key', 'env', 'db', 'broker', 'passkey']);

/** An item's name in the admin's open vault; undefined when it doesn't open it. */
export type ItemName = (teamId: string, itemId: string) => string | undefined;

export interface NamedItem extends OffboardItem { name: string }

/** A team's credentials by name, how many have no name here, and how many
 *  other listed items there are. */
export function credentialsOf(team: OffboardTeam, itemName: ItemName): { named: NamedItem[]; unnamed: number; others: number } {
  const credentials = team.items.filter((i) => CREDENTIALS.has(i.kind));
  const named = credentials
    .map((i) => ({ ...i, name: itemName(team.id, i.id) ?? '' }))
    .filter((i) => i.name !== '')
    .sort((a, b) => a.name.localeCompare(b.name));
  return { named, unnamed: credentials.length - named.length, others: team.items.length - credentials.length };
}

export type Step = 'remove' | 'rotate' | 'done' | 'nothing';

/** What the team needs next. Remove comes before rotate: a key rotated while
 *  they are a member is wrapped for them too. */
export function stepOf(team: OffboardTeam): Step {
  if (team.access === 'member') return 'remove';
  if (team.keyState === 'rotate') return 'rotate';
  return team.keyState === 'none' ? 'nothing' : 'done';
}

const STEP: Record<Step, Key> = {
  remove: 'offboardStepRemove',
  rotate: 'offboardStepRotate',
  done: 'offboardKeyRotated',
  nothing: 'offboardKeyNone',
};

/** Takes the person out of a team, asked first; null when declined, else the
 *  server's words when it refused ('' when done). */
export async function removeFrom(api: OffboardingApi, who: Offboarding, team: OffboardTeam, ask: Ask): Promise<string | null> {
  if (!(await ask(t('askRemoveMember', who.email, team.name), { confirm: t('actRemove'), danger: true }))) return null;
  try {
    await api.removeMember(team.id, who.userId);
    return '';
  } catch (e) {
    return said(e);
  }
}

function TeamSection({ team, busy, itemName, onRemove }: {
  team: OffboardTeam;
  busy: boolean;
  itemName: ItemName;
  onRemove: (team: OffboardTeam) => void;
}) {
  const step = stepOf(team);
  const { named, unnamed, others } = credentialsOf(team, itemName);
  const contact = team.owner ?? t('offboardSomeAdmin');
  const day = (team.endedAt ?? '').slice(0, 10);
  return (
    <section data-offboard-team={team.id} data-step={step}>
      <h3>{team.name}</h3>
      <p className="help">
        {team.access === 'member'
          ? t('offboardMember', team.role ? t(ROLE[team.role]) : '')
          : t(team.access === 'left' ? 'offboardLeft' : 'offboardRemoved', day)}
      </p>
      <p className={step === 'remove' || step === 'rotate' ? 'note' : 'help'}>{t(STEP[step], contact)}</p>
      {step === 'remove' ? (
        <div className="actions">
          {team.role === 'owner' ? (
            <span className="muted">{t('ownerStays')}</span>
          ) : (
            <button type="button" className="danger" disabled={busy} onClick={() => onRemove(team)}>{t('actRemove')}</button>
          )}
        </div>
      ) : null}
      {named.length + unnamed > 0 ? (
        <>
          <p><strong>{t('offboardChange', String(named.length + unnamed))}</strong></p>
          {named.length ? (
            <ul className="entries">
              {named.map((i) => (
                <li key={i.id} className="invite-row" data-offboard-item={i.id}>
                  <span className="entry-name">{i.name}</span>
                  <span className="pill">{i.kind}</span>
                </li>
              ))}
            </ul>
          ) : null}
          {unnamed ? <p className="help">{t('offboardUnnamed', String(unnamed), contact)}</p> : null}
        </>
      ) : null}
      {others ? <p className="help">{t('offboardOthers', String(others))}</p> : null}
      {team.itemCount > team.items.length ? (
        <p className="note">{t('offboardCut', String(team.items.length), String(team.itemCount))}</p>
      ) : null}
    </section>
  );
}

/** The wizard's content; it depends on its props only, so a test renders it. */
export function OffboardingPanel({ data, busy, problem, itemName, onRemove, onClose }: {
  data: Offboarding | null;
  busy: boolean;
  problem: string;
  itemName: ItemName;
  onRemove: (team: OffboardTeam) => void;
  onClose: () => void;
}) {
  return (
    <section className="user-detail" aria-labelledby="offboard-title" {...(DEV ? { 'data-screen-id': 'SCR-ADMIN-OFFBOARDING' } : {})}>
      <div className="bar">
        <h2 id="offboard-title">{t('offboardTitle', data?.email ?? '')}</h2>
        <button type="button" onClick={onClose}>{t('close')}</button>
      </div>
      {data ? (
        <>
          <p className="help">{t('offboardHelp')}</p>
          {data.locked ? null : <p className="note">{t('offboardActive')}</p>}
          {data.teams.length ? null : <p className="help">{t('offboardNoTeams')}</p>}
          {data.teams.map((team) => (
            <TeamSection key={team.id} team={team} busy={busy} itemName={itemName} onRemove={onRemove} />
          ))}
        </>
      ) : problem ? null : (
        <p className="help">{t('loading')}</p>
      )}
      <Problem text={problem} />
      {DEV ? <span className="screen-id">SCR-ADMIN-OFFBOARDING</span> : null}
    </section>
  );
}

export function OffboardingDialog({ api, userId, itemName, ask = askInApp, onClose }: {
  api: OffboardingApi;
  userId: string;
  itemName: ItemName;
  ask?: Ask;
  onClose: () => void;
}) {
  const [data, setData] = useState<Offboarding | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  useEffect(() => {
    let live = true;
    api.offboarding(userId).then(
      (d) => live && setData(d),
      (e) => live && setProblem(said(e)),
    );
    return () => {
      live = false;
    };
  }, [api, userId]);

  const remove = async (team: OffboardTeam) => {
    if (!data) return;
    setProblem('');
    setBusy(true);
    try {
      const refused = await removeFrom(api, data, team, ask);
      if (refused) setProblem(refused);
      else if (refused === '') setData(await api.offboarding(userId));
    } catch (e) {
      setProblem(said(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal labelledBy="offboard-title" onClose={onClose}>
      <OffboardingPanel data={data} busy={busy} problem={problem} itemName={itemName} onRemove={(team) => void remove(team)} onClose={onClose} />
    </Modal>
  );
}
