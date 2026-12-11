// US-P106.6.1 — the owner turns a team's auto-confirm on or off in the web vault
// (AC1); a server without the route says it doesn't support it (AC5).
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, test } from 'vitest';
import { t } from '../src/i18n.ts';
import { memoryStore } from '../src/lib/store.ts';
import type { Team } from '../src/lib/types.ts';
import { WebVault } from '../src/lib/vault.ts';
import type { TeamAuto } from '../src/lib/vault.ts';
import { switchTeamAuto, TeamsSection, VaultScreen } from '../src/screens.tsx';
import { fakeMelaio } from './helpers.ts';

const noop = () => undefined;
const OPS: Team = { id: 't1', name: 'Ops', role: 'owner', autoConfirm: false };
// React writes ' as &#x27; in HTML.
const esc = (s: string) => s.replace(/'/g, '&#x27;');

// A browser already connected: its token, and the teams /api/extension/me gave it.
function connected(teams: Team[]) {
  const fake = fakeMelaio();
  fake.pending = false;
  fake.teams = teams;
  const store = memoryStore();
  store.set('token', fake.token);
  const vault = new WebVault({
    apiBase: '',
    melaioBase: 'https://melaio.com',
    redirect: 'https://vault.melaio.com/',
    store,
    scratch: memoryStore(),
    fetch: fake.fetch,
  });
  vault.teams = structuredClone(teams);
  return { vault, fake };
}

const patches = (fake: ReturnType<typeof fakeMelaio>) => fake.calls.filter((c) => c.method === 'PATCH');

describe('AC1 — a Teams section; the owner has the switch, everyone else sees the state', () => {
  test("the owner's switch sends PATCH /api/vault/teams/{id} with { autoConfirm }; the flag shown is Melaio's, read back", async () => {
    const { vault, fake } = connected([{ ...OPS }]);
    expect(await vault.setTeamAutoConfirm('t1', true)).toEqual({ autoConfirm: true });
    expect(patches(fake)).toEqual([expect.objectContaining({ path: '/api/vault/teams/t1', body: { autoConfirm: true } })]);
    expect(vault.teams[0].autoConfirm).toBe(true);
    // Melaio answers 200 but keeps its flag: what shows is Melaio's.
    fake.ignorePatch = true;
    expect(await vault.setTeamAutoConfirm('t1', false)).toEqual({ autoConfirm: true });
  });

  test('the section lists every team; only the owner gets a switch, the others see on or off', () => {
    const html = renderToStaticMarkup(
      <TeamsSection
        teams={[OPS, { id: 't2', name: 'Design', role: 'member', autoConfirm: true }, { id: 't3', name: 'Infra', role: 'admin', autoConfirm: false }]}
        onSet={async () => ({ autoConfirm: true })}
      />,
    );
    expect(html).toContain(esc(t('teamsTitle')));
    for (const name of ['Ops', 'Design', 'Infra']) expect(html).toContain(name);
    expect(html.match(/type="checkbox"/g)).toHaveLength(1);
    expect(html).toContain(esc(t('autoConfirmOn')));
    expect(html).toContain(esc(t('autoConfirmOff')));
    expect(html).toContain(esc(t('autoConfirmServerOff')));
    // The opened vault shows it.
    const page = renderToStaticMarkup(
      <VaultScreen entries={[]} account="me@example.com" teams={[OPS]} onTeamAutoConfirm={async () => ({ autoConfirm: true })} onSecrets={async () => ({})} onLock={noop} />,
    );
    expect(page).toContain(esc(t('teamsTitle')));
    expect(page).toContain('type="checkbox"');
  });

  test("a member who isn't the owner can't turn it; nothing is sent", async () => {
    const { vault, fake } = connected([{ id: 't2', name: 'Design', role: 'admin', autoConfirm: false }]);
    await expect(vault.setTeamAutoConfirm('t2', true)).rejects.toThrow(/owner/);
    expect(patches(fake)).toEqual([]);
  });

  test('turning it on asks first with the warning; declined, nothing is sent; off asks nothing', async () => {
    const sent: boolean[] = [];
    const set = async (_id: string, on: boolean): Promise<TeamAuto> => {
      sent.push(on);
      return { autoConfirm: on };
    };
    let asked = '';
    const no = (text: string) => {
      asked = text;
      return false;
    };
    expect(await switchTeamAuto(OPS, true, false, no, set)).toEqual({ autoConfirm: false, problem: '', unsupported: false });
    expect(sent).toEqual([]);
    expect(asked).toContain(t('autoConfirmWarn', 'Ops'));
    expect(t('autoConfirmWarn', 'Ops')).toMatch(/trusts the server.*public keys.*nobody checks a code|tin server.*public key.*không ai đối chiếu/);
    expect(await switchTeamAuto(OPS, true, false, () => true, set)).toEqual({ autoConfirm: true, problem: '', unsupported: false });
    const never = (): boolean => {
      throw new Error('asked');
    };
    expect(await switchTeamAuto(OPS, false, true, never, set)).toEqual({ autoConfirm: false, problem: '', unsupported: false });
    expect(sent).toEqual([true, false]);
  });

  test('a refusal (403) or no network shows the error and keeps the old state', async () => {
    const { vault, fake } = connected([{ ...OPS }]);
    fake.patchStatus = 403;
    const set = (id: string, on: boolean) => vault.setTeamAutoConfirm(id, on);
    expect(await switchTeamAuto(OPS, true, false, () => true, set)).toEqual({ autoConfirm: false, problem: 'only the owner can do that', unsupported: false });
    const offline = async (): Promise<TeamAuto> => {
      throw new TypeError('Failed to fetch');
    };
    expect(await switchTeamAuto(OPS, false, true, () => true, offline)).toEqual({ autoConfirm: true, problem: 'Failed to fetch', unsupported: false });
  });
});

describe('AC5 — a server without PATCH /api/vault/teams/{id}', () => {
  test('404 or 405: the server does not support auto-confirm yet, not an error; the state stays', async () => {
    const { vault, fake } = connected([{ ...OPS }]);
    for (const status of [404, 405]) {
      fake.patchStatus = status;
      expect(await vault.setTeamAutoConfirm('t1', true)).toEqual({ unsupported: true });
    }
    const set = (id: string, on: boolean) => vault.setTeamAutoConfirm(id, on);
    expect(await switchTeamAuto(OPS, true, false, () => true, set)).toEqual({ autoConfirm: false, problem: '', unsupported: true });
    expect(t('teamAutoUnsupported')).toMatch(/server doesn't support auto-confirm yet|Server này chưa hỗ trợ auto-confirm/);
    expect(fake.teams[0].autoConfirm).toBe(false);
  });
});
