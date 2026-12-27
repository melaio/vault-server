// The web vault's flow (P114, as US-SH3.1.1's console): sign in on the server's
// pages → connect for a device token → the account's keyring → the account's
// master password → the vault. The web vault makes no key of its own and waits
// for no approval.
import { useCallback, useEffect, useMemo, useState } from 'react';
import type { ReactNode } from 'react';
import { ActivityScreen } from './adminactivity.tsx';
import { OffboardingDialog } from './adminoffboarding.tsx';
import { FeaturesScreen } from './adminfeatures.tsx';
import { AdminTeamsScreen } from './adminteams.tsx';
import { UsersScreen } from './adminusers.tsx';
import { askInApp, ConfirmHost } from './confirm.tsx';
import { AdminsOnly, ConsoleShell, LicenseScreen, NotFound } from './console.tsx';
import { setLang, t } from './i18n.ts';
import type { Lang } from './i18n.ts';
import { isAdmin } from './lib/admin.ts';
import type { ServerInfo, UserCounts } from './lib/admin.ts';
import { sessionUser, UNAUTHORIZED } from './lib/api.ts';
import { authPath, authQuery, isAdminRoute, useRoute } from './lib/route.ts';
import type { Phase, WebVault } from './lib/vault.ts';
import { ConnectScreen, KeyringScreen, UnlockScreen, VaultScreen } from './screens.tsx';
import { TeamsScreen } from './teams.tsx';

// Locks after this long without a click or a key press.
const IDLE_MS = 10 * 60_000;
const said = (e: unknown): string => (e instanceof Error ? e.message : String(e));

export function App({ vault }: { vault: WebVault }) {
  const [phase, setPhase] = useState<Phase>(() => vault.phase());
  const [problem, setProblem] = useState('');
  const [busy, setBusy] = useState(false);
  const [session, setSession] = useState<'checking' | 'in' | 'out'>('checking');

  // The homepage is the console. A browser without the Go pages' session is
  // sent to sign in first; a team invitation goes to sign up, since the person
  // it was sent to has no account yet. Pairing lives in the console now.
  useEffect(() => {
    let live = true;
    sessionUser().then((userId) => {
      if (!live) return;
      // A device token paired for another account goes before any call uses it.
      if (userId) {
        vault.bindSession(userId);
        setPhase(vault.phase());
      }
      setSession(userId ? 'in' : 'out');
    });
    return () => {
      live = false;
    };
  }, [vault]);

  // A 401 from any call: the session may have expired or been signed out
  // elsewhere. Check it again; when it has ended, lock and go to sign in
  // instead of showing "sign in first". A live session with a dead device
  // token stays here (dropDeadToken handles that).
  useEffect(() => {
    if (session !== 'in') return;
    let live = true;
    let checking = false;
    const recheck = () => {
      if (checking) return;
      checking = true;
      void sessionUser().then((userId) => {
        checking = false;
        if (!live || userId) return;
        vault.lock();
        setSession('out');
      });
    };
    window.addEventListener(UNAUTHORIZED, recheck);
    return () => {
      live = false;
      window.removeEventListener(UNAUTHORIZED, recheck);
    };
  }, [session, vault]);

  useEffect(() => {
    if (session !== 'out') return;
    const path = window.location.pathname;
    window.location.replace(`${authPath(path)}?${authQuery(path, window.location.search)}`);
  }, [session]);

  const run = useCallback(
    async (work: () => Promise<unknown>) => {
      setBusy(true);
      setProblem('');
      try {
        await work();
      } catch (e) {
        setProblem(said(e));
      } finally {
        setBusy(false);
        setPhase(vault.phase());
      }
    },
    [vault],
  );

  // Back from melaio.com's connect page with ?code= (or ?error=).
  useEffect(() => {
    const url = new URL(window.location.href);
    const code = url.searchParams.get('code');
    const error = url.searchParams.get('error');
    if (!code && !error) return;
    window.history.replaceState(null, '', url.pathname);
    if (code) void run(() => vault.finishConnect(code));
    else setProblem(t('refused', error ?? ''));
  }, [run, vault]);

  // AC1, AC6: with a token, fetch the account and its keyring. No network or a
  // server fault stays on this step, with a Try again button.
  const check = useCallback(() => void run(() => vault.loadKeyring()), [run, vault]);
  useEffect(() => {
    if (session === 'in' && phase === 'check') check();
  }, [session, phase, check]);

  // Lock on idle: the clear keys only ever live in memory.
  useEffect(() => {
    if (phase !== 'open') return;
    const lockNow = () => {
      vault.lock();
      setPhase(vault.phase());
    };
    let timer = window.setTimeout(lockNow, IDLE_MS);
    const again = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(lockNow, IDLE_MS);
    };
    window.addEventListener('pointerdown', again);
    window.addEventListener('keydown', again);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener('pointerdown', again);
      window.removeEventListener('keydown', again);
    };
  }, [phase, vault]);

  const startOver = async () => {
    if (!(await askInApp(t('startOverAsk'), { confirm: t('startOver') }))) return;
    vault.reset();
    setProblem('');
    setPhase(vault.phase());
  };

  // The Go pages' session decides the door: no session, no console.
  if (session === 'checking') {
    return <p className="help">{t('loading')}</p>;
  }
  if (session === 'out') {
    return null;
  }
  return (
    <Console
      vault={vault}
      phase={phase}
      busy={busy}
      problem={problem}
      onConnect={() => void run(async () => window.location.assign(await vault.connectUrl()))}
      onRetry={check}
      onUnlock={(pw) =>
        void run(async () => {
          await vault.unlock(pw);
          await vault.refresh();
        })
      }
      onStartOver={() => void startOver()}
      onLock={() => {
        vault.lock();
        setPhase(vault.phase());
      }}
      onSignOut={() =>
        void vault.signOut().then(() => {
          setPhase(vault.phase());
          window.location.assign('/auth/sign-in');
        })
      }
    />
  );
}

// US-SH3.1.1: the open vault in the console frame, one screen per URL. The
// Admin group shows when /api/server/info shows the seats (admins only), so
// someone who isn't an admin never calls /api/admin (AC2).
interface ConsoleProps {
  vault: WebVault;
  phase: Phase;
  busy: boolean;
  problem: string;
  onConnect: () => void;
  onRetry: () => void;
  onUnlock: (password: string) => void;
  onStartOver: () => void;
  onLock: () => void;
  onSignOut: () => void;
}

function Console({ vault, phase, busy, problem, onConnect, onRetry, onUnlock, onStartOver, onLock, onSignOut }: ConsoleProps) {
  const [route, go] = useRoute();
  const [, setShown] = useState<Lang | null>(null);
  const [info, setInfo] = useState<ServerInfo | null>(null);
  const [pending, setPending] = useState(0);
  // US-P133.1.1: the account SCR-ADMIN-OFFBOARDING is open for.
  const [offboard, setOffboard] = useState('');
  // One client for the console's calls: a new one each render would reload
  // the screens that depend on it.
  const api = useMemo(() => vault.admin(), [vault]);
  const teamsApi = useMemo(() => vault.teamsApi(), [vault]);
  useEffect(() => {
    let live = true;
    api.serverInfo().then(
      (i) => live && setInfo(i),
      () => live && setInfo({}),
    );
    return () => {
      live = false;
    };
  }, [api]);
  const admin = isAdmin(info);
  // US-SH3.3.2 AC4: the pending sign-ups beside Users, for admins.
  useEffect(() => {
    if (!admin) return;
    let live = true;
    api.users({ status: 'pending' }).then(
      (p) => live && setPending(p.counts.pending),
      () => undefined,
    );
    return () => {
      live = false;
    };
  }, [admin, api]);
  const onCounts = useCallback((c: UserCounts) => setPending(c.pending), []);
  const changeLang = (to: Lang) => {
    setLang(to);
    setShown(to);
  };
  const toVault = () => go('vault');
  const setAuto = (id: string, on: boolean) => vault.setTeamAutoConfirm(id, on);

  let body: ReactNode;
  if (route === 'unknown') {
    body = <NotFound onBack={toVault} />;
  } else if (isAdminRoute(route) && info === null) {
    body = <p className="help">{t('loading')}</p>;
  } else if (isAdminRoute(route) && !admin) {
    body = <AdminsOnly onBack={toVault} />;
  } else if (route === 'teams') {
    body = <TeamsScreen api={teamsApi} meId={vault.account?.id ?? ''} />;
  } else if (route === 'admin-license') {
    body = (
      <LicenseScreen
        load={() => api.license()}
        save={(key) => api.setLicense(key)}
        remove={() => api.clearLicense()}
        edition={info?.edition}
      />
    );
  } else if (route === 'admin-users') {
    body = <UsersScreen api={api} meId={vault.account?.id ?? ''} onLicense={() => go('admin-license')} onCounts={onCounts} onOffboard={setOffboard} />;
  } else if (route === 'admin-teams') {
    body = <AdminTeamsScreen api={api} onOffboard={setOffboard} />;
  } else if (route === 'admin-activity') {
    body = <ActivityScreen api={api} />;
  } else if (route === 'admin-features') {
    body = <FeaturesScreen api={api} />;
  } else if (phase === 'connect') {
    body = <ConnectScreen busy={busy} problem={problem} onConnect={onConnect} />;
  } else if (phase === 'check' || phase === 'nokeyring') {
    body = (
      <KeyringScreen
        state={phase === 'nokeyring' ? 'none' : busy || !problem ? 'loading' : 'error'}
        busy={busy}
        problem={phase === 'nokeyring' ? '' : problem}
        onRetry={onRetry}
        onStartOver={onStartOver}
      />
    );
  } else if (phase === 'unlock') {
    body = <UnlockScreen busy={busy} problem={problem} onUnlock={onUnlock} onStartOver={onStartOver} />;
  } else {
    body = (
      <VaultScreen
        entries={vault.entries}
        account={vault.account?.email ?? ''}
        teams={vault.teams}
        blocked={vault.blocked}
        problem={problem}
        onTeamAutoConfirm={setAuto}
        onSecrets={(id) => vault.secrets(id)}
        onLock={onLock}
      />
    );
  }
  return (
    <ConsoleShell
      route={route}
      admin={admin}
      server={`Melaio Vault · ${window.location.host}`}
      org={info?.orgName}
      account={vault.account?.email ?? ''}
      badges={admin && pending ? { 'admin-users': pending } : {}}
      onGo={go}
      onLang={changeLang}
      onLock={onLock}
      onSignOut={onSignOut}
    >
      {body}
      {admin && offboard ? (
        <OffboardingDialog
          key={offboard}
          api={api}
          userId={offboard}
          itemName={(teamId, id) => vault.entries.find((e) => e.teamId === teamId && e.id === id)?.name}
          onClose={() => setOffboard('')}
        />
      ) : null}
      <ConfirmHost />
    </ConsoleShell>
  );
}
