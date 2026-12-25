// The web vault's screens (P105, US-P105.2.2; P114, US-P114.2.4). Each depends
// on its props only, so a test renders it to HTML; App.tsx holds the flow. None
// of them approves or denies another browser: the web vault never does.
// SCR-VAULTWEB-CONNECT, SCR-VAULTWEB-KEYRING, SCR-VAULTWEB-UNLOCK,
// SCR-VAULTWEB-LIST (SCR-VAULTWEB-SETUP and SCR-VAULTWEB-WAITING are retired:
// since P114 the web vault has no master password of its own and waits for no
// approval.)
import { useState } from 'react';
import type { FormEvent, InputHTMLAttributes, ReactNode } from 'react';
import { askInApp } from './confirm.tsx';
import type { Ask } from './confirm.tsx';
import { t } from './i18n.ts';
import type { Key } from './i18n.ts';
import { ALL_VAULTS, inVault, matches } from './lib/entries.ts';
import type { RemoteEntry, SecretsBundle, Team } from './lib/types.ts';
import type { Blocked, TeamAuto } from './lib/vault.ts';

const DEV = import.meta.env.DEV;

function Screen({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <section className="screen" {...(DEV ? { 'data-screen-id': id } : {})}>
      <p className="brand">Melaio Vault</p>
      <h1>{title}</h1>
      {children}
      {DEV ? <span className="screen-id">{id}</span> : null}
    </section>
  );
}

// Errors from the API or the browser may start lowercase ("failed to fetch").
function Problem({ text }: { text: string }) {
  return text ? <p className="problem" role="alert">{text.charAt(0).toUpperCase() + text.slice(1)}</p> : null;
}

interface Busy { busy: boolean; problem: string }

/** Sign in on the server's connect page for a token: nothing to compare, no key made (US-P114.2.4 AC1). */
export function ConnectScreen({ busy, problem, onConnect }: Busy & { onConnect: () => void }) {
  return (
    <Screen id="SCR-VAULTWEB-CONNECT" title={t('connectTitle')}>
      <p className="help">{t('connectHelp')}</p>
      <div className="actions">
        <button className="primary" type="button" disabled={busy} onClick={onConnect}>{t('connect')}</button>
      </div>
      <Problem text={problem} />
    </Screen>
  );
}

/** AC1, AC6: the account's keyring is being fetched; the account has none yet
 *  (set it up in the extension); or Melaio couldn't be reached, with Try again.
 *  No keyring is ever made here. */
export function KeyringScreen({ state, busy, problem, onRetry, onStartOver }: Busy & {
  state: 'loading' | 'none' | 'error';
  onRetry: () => void;
  onStartOver: () => void;
}) {
  const help: Key = state === 'none' ? 'noKeyringHelp' : state === 'error' ? 'keyringFailed' : 'keyringLoading';
  return (
    <Screen id="SCR-VAULTWEB-KEYRING" title={t(state === 'none' ? 'noKeyringTitle' : 'keyringTitle')}>
      <p className="help" aria-live="polite">{t(help)}</p>
      {state === 'loading' ? null : (
        <div className="actions">
          <button className="primary" type="button" disabled={busy} onClick={onRetry}>{t('retry')}</button>
          <button className="link" type="button" onClick={onStartOver}>{t('startOver')}</button>
        </div>
      )}
      <Problem text={state === 'error' ? problem : ''} />
    </Screen>
  );
}

const ICON = { width: 18, height: 18, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', strokeWidth: 2, strokeLinecap: 'round', strokeLinejoin: 'round', 'aria-hidden': true } as const;

/** A password field with an eye button that shows or hides what is typed. */
export function PasswordInput(props: Omit<InputHTMLAttributes<HTMLInputElement>, 'type'>) {
  const [shown, setShown] = useState(false);
  const label = t(shown ? 'hidePassword' : 'showPassword');
  return (
    <span className="pw-field">
      <input {...props} type={shown ? 'text' : 'password'} />
      <button type="button" className="pw-eye" aria-label={label} aria-pressed={shown} title={label} onClick={() => setShown(!shown)}>
        {shown ? (
          <svg {...ICON}><path d="M9.9 4.24A9.1 9.1 0 0 1 12 4c6.5 0 10 8 10 8a18.5 18.5 0 0 1-2.16 3.19" /><path d="M6.61 6.61A13.5 13.5 0 0 0 2 12s3.5 8 10 8a9.7 9.7 0 0 0 5.39-1.61" /><path d="M14.12 14.12a3 3 0 1 1-4.24-4.24" /><path d="M2 2l20 20" /></svg>
        ) : (
          <svg {...ICON}><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z" /><circle cx="12" cy="12" r="3" /></svg>
        )}
      </button>
    </span>
  );
}

export function UnlockScreen({ busy, problem, onUnlock, onStartOver }: Busy & {
  onUnlock: (password: string) => void;
  onStartOver: () => void;
}) {
  const [password, setPassword] = useState('');
  const submit = (e: FormEvent) => {
    e.preventDefault();
    onUnlock(password);
  };
  return (
    <Screen id="SCR-VAULTWEB-UNLOCK" title={t('unlockTitle')}>
      <p className="help">{t('unlockHelp')}</p>
      <form className="form" onSubmit={submit}>
        <label>
          {t('password')}
          <PasswordInput autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />
        </label>
        <button className="primary" type="submit" disabled={busy}>{t('unlock')}</button>
      </form>
      <button className="link" type="button" onClick={onStartOver}>{t('startOver')}</button>
      <Problem text={problem} />
    </Screen>
  );
}

/** US-P114.2.4 AC2, AC3: each vault the account's keyring doesn't open here,
 *  and why: a key Melaio sent that the account didn't seal, or a key not sealed
 *  for the account yet (open the extension or desktop once). */
export function BlockedNotice({ blocked }: { blocked: Blocked[] }) {
  if (!blocked.length) return null;
  return (
    <section className="blocked">
      {blocked.map((b) => {
        const name = b.ownerKind === 'user' ? t('personal') : b.name || b.ownerId;
        const key = `${b.ownerKind}:${b.ownerId}`;
        return b.reason === 'mac'
          ? <p key={key} className="problem" role="alert">{t('blockedMac', name)}</p>
          : <p key={key} className="help" role="status">{t('blockedNoMac', name)}</p>;
      })}
    </section>
  );
}

const FIELDS: (keyof SecretsBundle)[] = ['password', 'passphrase', 'key', 'env', 'number', 'cvv', 'pin', 'text', 'idnumber', 'totp'];

function Secrets({ bundle }: { bundle: SecretsBundle }) {
  const [shown, setShown] = useState(false);
  const fields = FIELDS.filter((f) => bundle[f]);
  if (!fields.length) return <p className="help">{t('noSecrets')}</p>;
  return (
    <div className="secrets">
      <dl>
        {fields.map((f) => (
          <div key={f} className="secret">
            <dt>{t(`f_${f}` as Key)}</dt>
            <dd>
              <code>{shown ? bundle[f] : '••••••••'}</code>
              <button type="button" onClick={() => void navigator.clipboard.writeText(bundle[f] ?? '')}>{t('copy')}</button>
            </dd>
          </div>
        ))}
      </dl>
      <button type="button" className="link" onClick={() => setShown(!shown)}>{shown ? t('hide') : t('show')}</button>
    </div>
  );
}

/** US-P106.6.1: one press of a team's auto-confirm switch, shared by the screen
 *  and the tests. Turning it on asks first with the warning (AC1); a refusal
 *  or no network keeps the old state and says why; a server without the route
 *  says it doesn't support it, which is not the owner's error (AC5). */
export interface TeamAutoState { autoConfirm: boolean; problem: string; unsupported: boolean }

export async function switchTeamAuto(
  team: Team,
  on: boolean,
  now: boolean,
  ask: Ask,
  set: (teamId: string, on: boolean) => Promise<TeamAuto>,
): Promise<TeamAutoState> {
  const keep: TeamAutoState = { autoConfirm: now, problem: '', unsupported: false };
  if (on && !(await ask(`${t('autoConfirmWarn', team.name || team.id)}\n\n${t('autoConfirmAsk')}`))) return keep;
  try {
    const res = await set(team.id, on);
    if (res.unsupported) return { ...keep, unsupported: true };
    return { autoConfirm: res.autoConfirm, problem: '', unsupported: false };
  } catch (e) {
    return { ...keep, problem: e instanceof Error ? e.message : String(e) };
  }
}

type SetTeamAuto = (teamId: string, on: boolean) => Promise<TeamAuto>;

function TeamRow({ team, onSet }: { team: Team; onSet?: SetTeamAuto }) {
  const [state, setState] = useState<TeamAutoState>({ autoConfirm: team.autoConfirm === true, problem: '', unsupported: false });
  const [busy, setBusy] = useState(false);
  const owner = team.role === 'owner' && onSet !== undefined;
  const change = async (on: boolean) => {
    if (!onSet) return;
    setBusy(true);
    setState(await switchTeamAuto(team, on, state.autoConfirm, askInApp, onSet));
    setBusy(false);
  };
  return (
    <li className="entry" data-team={team.id}>
      <div className="entry-head">
        <span className="entry-name">{team.name || team.id}</span>
        {owner ? null : <span className="badge">{state.autoConfirm ? t('autoConfirmOn') : t('autoConfirmOff')}</span>}
      </div>
      {owner ? (
        <>
          <label className="check">
            <input type="checkbox" checked={state.autoConfirm} disabled={busy} onChange={(e) => void change(e.target.checked)} />
            {t('teamAutoConfirm')}
          </label>
          <p className="help">{t('teamAutoNote')}</p>
        </>
      ) : null}
      {!owner && !state.autoConfirm ? <p className="help">{t('autoConfirmServerOff')}</p> : null}
      {state.unsupported ? <p className="help">{t('teamAutoUnsupported')}</p> : null}
      <Problem text={state.problem} />
    </li>
  );
}

/** US-P106.6.1 AC1: the account's teams and each one's auto-confirm. */
export function TeamsSection({ teams, onSet }: { teams: Team[]; onSet?: SetTeamAuto }) {
  if (!teams.length) return null;
  return (
    <section className="teams">
      <h2>{t('teamsTitle')}</h2>
      <ul className="entries">
        {teams.map((team) => <TeamRow key={team.id} team={team} onSet={onSet} />)}
      </ul>
    </section>
  );
}

/** Which vault the list shows: all of them, the personal one, or one team. */
function VaultPicker({ teams, current, onPick }: { teams: Team[]; current: string; onPick: (vault: string) => void }) {
  if (!teams.length) return null;
  const one = (vault: string, label: string) => (
    <button
      key={vault}
      type="button"
      className={current === vault ? 'chip on' : 'chip'}
      aria-pressed={current === vault}
      data-vault={vault}
      onClick={() => onPick(vault)}
    >
      {label}
    </button>
  );
  return (
    <div className="vaults" role="group" aria-label={t('vaultsLabel')}>
      {one(ALL_VAULTS, t('allVaults'))}
      {one('personal', t('personal'))}
      {teams.map((team) => one(team.id, team.name || team.id))}
    </div>
  );
}

export function VaultScreen({ entries, account, teams = [], blocked = [], problem: outer = '', onTeamAutoConfirm, onSecrets, onLock }: {
  entries: RemoteEntry[];
  account: string;
  teams?: Team[];
  /** US-P114.2.4: the vaults the account's keyring doesn't open here. */
  blocked?: Blocked[];
  /** What went wrong fetching the vault, if anything. */
  problem?: string;
  onTeamAutoConfirm?: SetTeamAuto;
  onSecrets: (id: string) => Promise<SecretsBundle>;
  onLock: () => void;
}) {
  const [q, setQ] = useState('');
  const [vault, setVault] = useState<string>(ALL_VAULTS);
  const [openId, setOpenId] = useState<string | null>(null);
  const [bundle, setBundle] = useState<SecretsBundle | null>(null);
  const [problem, setProblem] = useState('');
  const list = entries.filter((e) => inVault(e, vault) && matches(e, q));
  const toggle = async (id: string) => {
    setProblem('');
    setBundle(null);
    if (openId === id) {
      setOpenId(null);
      return;
    }
    setOpenId(id);
    try {
      setBundle(await onSecrets(id));
    } catch (e) {
      setProblem(e instanceof Error ? e.message : String(e));
    }
  };
  return (
    <Screen id="SCR-VAULTWEB-LIST" title={t('vaultTitle')}>
      <div className="bar">
        {account ? <span className="who">{t('signedInAs', account)}</span> : null}
        <button type="button" onClick={onLock}>{t('lock')}</button>
      </div>
      <BlockedNotice blocked={blocked} />
      <VaultPicker teams={teams} current={vault} onPick={setVault} />
      <input className="search" type="search" placeholder={t('search')} value={q} onChange={(e) => setQ(e.target.value)} />
      {list.length === 0 ? <p className="help">{t('empty')}</p> : null}
      <ul className="entries">
        {list.map((e) => (
          <li key={`${e.ownerKind}:${e.ownerId}/${e.id}`} className="entry">
            <button type="button" className="entry-head" onClick={() => void toggle(e.id)}>
              <span className="entry-name">{e.name || t('untitled')}</span>
              <span className="entry-sub">{e.user || e.url || ''}</span>
              {vault === ALL_VAULTS ? (
                <span className="badge">
                  {e.scope === 'team' ? teams.find((x) => x.id === e.teamId)?.name || t('team') : t('personal')}
                </span>
              ) : null}
            </button>
            {openId === e.id && bundle ? <Secrets bundle={bundle} /> : null}
          </li>
        ))}
      </ul>
      <TeamsSection teams={teams} onSet={onTeamAutoConfirm} />
      <Problem text={problem || outer} />
    </Screen>
  );
}
