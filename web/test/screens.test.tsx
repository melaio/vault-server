// US-P105.2.2 — what the screens show (rendered to HTML, no browser).
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, test } from 'vitest';
import { t } from '../src/i18n.ts';
import { ALL_VAULTS, inVault } from '../src/lib/entries.ts';
import type { RemoteEntry } from '../src/lib/types.ts';
import { ConnectScreen, SetupScreen, UnlockScreen, VaultScreen, WaitingScreen } from '../src/screens.tsx';

const noop = () => undefined;
// react-dom escapes ' as &#x27; in the text it renders.
const esc = (s: string) => s.replace(/'/g, '&#x27;');
const entry = (id: string, name: string, scope: 'personal' | 'team'): RemoteEntry => ({
  id,
  kind: 'login',
  name,
  scope,
  ownerKind: scope === 'team' ? 'team' : 'user',
  ownerId: scope === 'team' ? 't1' : 'me',
  teamId: scope === 'team' ? 't1' : undefined,
  user: 'me@example.com',
  updated: 1,
  ciphertext: '',
  nonce: '',
  version: 1,
  keyVersion: 1,
});

const all = () => [
  renderToStaticMarkup(<SetupScreen busy={false} problem="" onSetup={noop} />),
  renderToStaticMarkup(<ConnectScreen fingerprint="5RRFQ4ZR" busy={false} problem="" onConnect={noop} onStartOver={noop} />),
  renderToStaticMarkup(<UnlockScreen busy={false} problem="" onUnlock={noop} onStartOver={noop} />),
  renderToStaticMarkup(<WaitingScreen fingerprint="5RRFQ4ZR" problem="" />),
  renderToStaticMarkup(
    <VaultScreen entries={[entry('a', 'GitHub', 'personal')]} account="me@example.com" onSecrets={async () => ({})} onLock={noop} />,
  ),
];

describe('AC1 — the master password and the 8-character fingerprint on screen', () => {
  test('setup asks for the master password twice', () => {
    const html = renderToStaticMarkup(<SetupScreen busy={false} problem="" onSetup={noop} />);
    expect(html).toContain('data-screen-id="SCR-VAULTWEB-SETUP"');
    expect(html.match(/type="password"/g)).toHaveLength(2);
  });

  test('after setup the connect screen shows the fingerprint', () => {
    const html = renderToStaticMarkup(
      <ConnectScreen fingerprint="5RRFQ4ZR" busy={false} problem="" onConnect={noop} onStartOver={noop} />,
    );
    expect(html).toContain('data-screen-id="SCR-VAULTWEB-CONNECT"');
    expect(html).toContain('<code>5RRFQ4ZR</code>');
  });
});

describe('AC2 — the waiting state', () => {
  test('shows that it is waiting, with the code to compare', () => {
    const html = renderToStaticMarkup(<WaitingScreen fingerprint="5RRFQ4ZR" problem="" />);
    expect(html).toContain('data-screen-id="SCR-VAULTWEB-WAITING"');
    expect(html).toContain(t('waitingTitle'));
    expect(html).toContain('<code>5RRFQ4ZR</code>');
  });
});

describe('AC3 — the opened vault', () => {
  test('lists each item with its vault', () => {
    const html = renderToStaticMarkup(
      <VaultScreen
        entries={[entry('a', 'GitHub', 'personal'), entry('b', 'Grafana', 'team')]}
        account="me@example.com"
        onSecrets={async () => ({})}
        onLock={noop}
      />,
    );
    expect(html).toContain('data-screen-id="SCR-VAULTWEB-LIST"');
    expect(html).toContain('GitHub');
    expect(html).toContain('Grafana');
    expect(html).toContain(t('team'));
  });
});

describe('AC4 — no screen to approve other browsers', () => {
  test('no button approves or denies a browser', () => {
    for (const html of all()) {
      expect(html).not.toMatch(/<button[^>]*>[^<]*(approve|deny|duyệt|từ chối)/i);
      expect(html).not.toMatch(/SCR-VAULTWEB-DEVICES/);
    }
  });
});

describe('AC3 — each team is a vault of its own', () => {
  const teams = [
    { id: 't1', name: 'Ops', role: 'owner' },
    { id: 't2', name: 'Design', role: 'member' },
  ];
  const page = renderToStaticMarkup(
    <VaultScreen
      entries={[entry('a', 'GitHub', 'personal'), entry('b', 'Grafana', 'team')]}
      account="me@example.com"
      teams={teams}
      onSecrets={async () => ({})}
      onLock={noop}
    />,
  );

  test('the picker names every vault, and a team item shows its team', () => {
    expect(page).toContain(esc(t('allVaults')));
    expect(page).toContain('data-vault="personal"');
    expect(page).toContain('data-vault="t1"');
    expect(page).toContain('data-vault="t2"');
    expect(page).toContain('>Ops</button>');
    expect(page).toContain('>Design</button>');
    expect(page).toContain('class="badge">Ops</span>');
  });

  test('a row is in its own vault only', () => {
    const team = entry('b', 'Grafana', 'team');
    expect(inVault(team, ALL_VAULTS)).toBe(true);
    expect(inVault(team, 't1')).toBe(true);
    expect(inVault(team, 't2')).toBe(false);
    expect(inVault(team, 'personal')).toBe(false);
    const personal = entry('a', 'GitHub', 'personal');
    expect(inVault(personal, 'personal')).toBe(true);
    expect(inVault(personal, 't1')).toBe(false);
  });
});
