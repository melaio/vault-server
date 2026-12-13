// The web vault's flow (P105, US-P105.2.2): master password → connect to
// Melaio → unlock → wait until an approved browser wraps the key → the vault.
import { useCallback, useEffect, useMemo, useState } from 'react';
import type { ReactNode } from 'react';
import { AdminTeamsScreen } from './adminteams.tsx';
import { UsersScreen } from './adminusers.tsx';
import { AdminsOnly, ConsoleShell, LicenseScreen, NotFound } from './console.tsx';
import { setLang, t } from './i18n.ts';
import type { Lang } from './i18n.ts';
import { isAdmin } from './lib/admin.ts';
import type { ServerInfo, UserCounts } from './lib/admin.ts';
import { isAdminRoute, useRoute } from './lib/route.ts';
import type { Phase, WebVault } from './lib/vault.ts';
import { ConnectScreen, SetupScreen, UnlockScreen, VaultScreen, WaitingScreen } from './screens.tsx';
import { TeamsScreen } from './teams.tsx';

const POLL_MS = 5_000;
// Locks after this long without a click or a key press.
const IDLE_MS = 10 * 60_000;
const said = (e: unknown): string => (e instanceof Error ? e.message : String(e));

export function App({ vault }: { vault: WebVault }) {
  const [phase, setPhase] = useState<Phase>(() => vault.phase());
  const [problem, setProblem] = useState('');
  const [busy, setBusy] = useState(false);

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

  // AC2: ask Melaio every few seconds until the wrapped key is there.
  useEffect(() => {
    if (phase !== 'waiting') return;
    let live = true;
    const tick = async () => {
      try {
        await vault.refresh();
        if (live) setProblem('');
      } catch (e) {
        if (live) setProblem(said(e));
      }
      if (live) setPhase(vault.phase());
    };
    void tick();
    const timer = window.setInterval(() => void tick(), POLL_MS);
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [phase, vault]);

  // Lock on idle: the clear keys only ever live in memory.
  useEffect(() => {
    if (phase !== 'waiting' && phase !== 'open') return;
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

  const startOver = () => {
    if (!window.confirm(t('startOverAsk'))) return;
    vault.reset();
    setProblem('');
    setPhase(vault.phase());
  };

  if (phase === 'setup') {
    return <SetupScreen busy={busy} problem={problem} onSetup={(pw) => void run(() => vault.setup(pw))} />;
  }
  if (phase === 'connect') {
    return (
      <ConnectScreen
        fingerprint={vault.fingerprint}
        busy={busy}
        problem={problem}
        onConnect={() => void run(async () => window.location.assign(await vault.connectUrl()))}
        onStartOver={startOver}
      />
    );
  }
  if (phase === 'unlock') {
    return (
      <UnlockScreen
        busy={busy}
        problem={problem}
        onUnlock={(pw) =>
          void run(async () => {
            await vault.unlock(pw);
            await vault.refresh();
          })
        }
        onStartOver={startOver}
      />
    );
  }
  if (phase === 'waiting') {
    return <WaitingScreen fingerprint={vault.fingerprint} problem={problem} />;
  }
  return (
    <Console
      vault={vault}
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
function Console({ vault, onLock, onSignOut }: { vault: WebVault; onLock: () => void; onSignOut: () => void }) {
  const [route, go] = useRoute();
  const [, setShown] = useState<Lang | null>(null);
  const [info, setInfo] = useState<ServerInfo | null>(null);
  const [pending, setPending] = useState(0);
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
    body = <LicenseScreen load={() => api.license()} save={(key) => api.setLicense(key)} remove={() => api.clearLicense()} />;
  } else if (route === 'admin-users') {
    body = <UsersScreen api={api} meId={vault.account?.id ?? ''} onLicense={() => go('admin-license')} onCounts={onCounts} />;
  } else if (route === 'admin-teams') {
    body = <AdminTeamsScreen api={api} />;
  } else {
    body = (
      <VaultScreen
        entries={vault.entries}
        account={vault.account?.email ?? ''}
        teams={vault.teams}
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
      account={vault.account?.email ?? ''}
      badges={admin && pending ? { 'admin-users': pending } : {}}
      onGo={go}
      onLang={changeLang}
      onLock={onLock}
      onSignOut={onSignOut}
    >
      {body}
    </ConsoleShell>
  );
}
