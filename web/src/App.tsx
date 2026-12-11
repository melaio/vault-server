// The web vault's flow (P105, US-P105.2.2): master password → connect to
// Melaio → unlock → wait until an approved browser wraps the key → the vault.
import { useCallback, useEffect, useState } from 'react';
import { t } from './i18n.ts';
import type { Phase, WebVault } from './lib/vault.ts';
import { ConnectScreen, SetupScreen, UnlockScreen, VaultScreen, WaitingScreen } from './screens.tsx';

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
    <VaultScreen
      entries={vault.entries}
      account={vault.account?.email ?? ''}
      teams={vault.teams}
      onTeamAutoConfirm={(id, on) => vault.setTeamAutoConfirm(id, on)}
      onSecrets={(id) => vault.secrets(id)}
      onLock={() => {
        vault.lock();
        setPhase(vault.phase());
      }}
    />
  );
}
