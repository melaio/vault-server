// US-P133.1.1 AC2-AC5: SCR-ADMIN-OFFBOARDING with a fake API.
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, test } from 'vitest';
import { credentialsOf, OffboardingPanel, removeFrom, stepOf } from '../src/adminoffboarding.tsx';
import { t } from '../src/i18n.ts';
import { AdminApi } from '../src/lib/admin.ts';
import type { Offboarding, OffboardingApi, OffboardTeam } from '../src/lib/admin.ts';

const noop = () => undefined;
const esc = (s: string) => s.replace(/'/g, '&#x27;');

const OPS: OffboardTeam = {
  id: 't1', name: 'Ops', owner: 'owner@example.com', access: 'removed', role: '', endedAt: '2026-12-20T10:00:00.000Z',
  keyVersion: 2, keyState: 'rotate', itemCount: 4,
  items: [
    { id: 'e1', kind: 'login', updatedAt: '' },
    { id: 'e2', kind: 'env', updatedAt: '' },
    { id: 'e3', kind: 'note', updatedAt: '' },
    { id: 'e4', kind: 'ssh', updatedAt: '' },
  ],
};
const WHO: Offboarding = { userId: 'u-ana', email: 'ana@example.com', name: 'Ana', locked: true, teams: [OPS] };
const NAMES: Record<string, string> = { e1: 'GitHub', e4: 'Bastion' };
const itemName = (_team: string, id: string): string | undefined => NAMES[id];

const render = (data: Offboarding | null, problem = '', names = itemName) =>
  renderToStaticMarkup(<OffboardingPanel data={data} busy={false} problem={problem} itemName={names} onRemove={noop} onClose={noop} />);

describe('what a team needs next', () => {
  test('remove comes before rotate, even when the key is current', () => {
    expect(stepOf({ ...OPS, access: 'member', keyState: 'current' })).toBe('remove');
    expect(stepOf(OPS)).toBe('rotate');
    expect(stepOf({ ...OPS, keyState: 'current' })).toBe('done');
    expect(stepOf({ ...OPS, keyState: 'none' })).toBe('nothing');
  });

  test('credentials are named from the open vault, in order; the rest are counted', () => {
    const got = credentialsOf(OPS, itemName);
    expect(got.named.map((i) => i.name)).toEqual(['Bastion', 'GitHub']);
    expect(got.unnamed).toBe(1);
    expect(got.others).toBe(1);
  });
});

describe('the wizard', () => {
  test('a removed member: the date, who rotates and the passwords to change; no Remove', () => {
    const html = render(WHO);
    expect(html).toContain('ana@example.com');
    expect(html).toContain(esc(t('offboardRemoved', '2026-12-20')));
    expect(html).toContain(esc(t('offboardStepRotate', 'owner@example.com')));
    expect(html).toContain(esc(t('offboardChange', '3')));
    expect(html).toContain('GitHub');
    expect(html).toContain(esc(t('offboardUnnamed', '1', 'owner@example.com')));
    expect(html).toContain(esc(t('offboardOthers', '1')));
    expect(html).not.toContain(`>${esc(t('actRemove'))}</button>`);
    expect(html).not.toContain(esc(t('offboardActive')));
  });

  test('a vault that opens none of it shows counts, never an id', () => {
    const html = render({ ...WHO, teams: [{ ...OPS, owner: null }] }, '', () => undefined);
    expect(html).toContain(esc(t('offboardUnnamed', '3', t('offboardSomeAdmin'))));
    expect(html).not.toContain('data-offboard-item');
  });

  test('still a member: Remove, but not for an owner; an unlocked account is pointed out', () => {
    const member: OffboardTeam = { ...OPS, access: 'member', role: 'member', endedAt: null, keyState: 'current' };
    const html = render({ ...WHO, locked: false, teams: [member] });
    expect(html).toContain(esc(t('offboardStepRemove')));
    expect(html).toContain(`>${esc(t('actRemove'))}</button>`);
    expect(html).toContain(esc(t('offboardActive')));
    const owner = render({ ...WHO, teams: [{ ...member, role: 'owner' }] });
    expect(owner).toContain(esc(t('ownerStays')));
    expect(owner).not.toContain(`>${esc(t('actRemove'))}</button>`);
  });

  test('no team, a cut list, loading and a problem', () => {
    expect(render({ ...WHO, teams: [] })).toContain(esc(t('offboardNoTeams')));
    expect(render({ ...WHO, teams: [{ ...OPS, itemCount: 1200 }] })).toContain(esc(t('offboardCut', '4', '1200')));
    expect(render(null)).toContain(esc(t('loading')));
    expect(render(null, 'no network')).toContain('No network');
  });
});

describe('removing from the wizard', () => {
  test('asks first, then calls the server; a refusal keeps its words', async () => {
    const calls: string[] = [];
    const api: OffboardingApi = {
      offboarding: async () => WHO,
      removeMember: async (teamId, userId) => {
        calls.push(`${teamId}:${userId}`);
      },
    };
    expect(await removeFrom(api, WHO, OPS, () => false)).toBeNull();
    expect(calls).toEqual([]);
    expect(await removeFrom(api, WHO, OPS, () => true)).toBe('');
    expect(calls).toEqual(['t1:u-ana']);
    const refusing: OffboardingApi = { ...api, removeMember: async () => Promise.reject(new Error('transfer ownership first')) };
    expect(await removeFrom(refusing, WHO, OPS, () => true)).toBe('transfer ownership first');
  });
});

test('AdminApi reads API-ADMIN-USER-OFFBOARDING', async () => {
  let asked = '';
  const api = new AdminApi('', 'token', async (input) => {
    asked = input;
    return new Response(JSON.stringify(WHO), { status: 200, headers: { 'content-type': 'application/json' } });
  });
  expect((await api.offboarding('u/ana')).email).toBe('ana@example.com');
  expect(asked).toBe('/api/admin/users/u%2Fana/offboarding');
});
