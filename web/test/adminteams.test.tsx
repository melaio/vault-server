// US-SH3.4.2 AC4, AC5: SCR-ADMIN-TEAMS with a fake API.
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, test } from 'vitest';
import { AdminTeamsScreen, removeMember, revokeTeamInvite, TeamDetail, TeamList } from '../src/adminteams.tsx';
import { t } from '../src/i18n.ts';
import { ApiError } from '../src/lib/api.ts';
import type { AdminTeam, AdminTeamDetail, TeamsAdminApi } from '../src/lib/admin.ts';

const noop = () => undefined;
const esc = (s: string) => s.replace(/'/g, '&#x27;');

const OPS: AdminTeam = { id: 't1', name: 'Ops', owner: 'owner@example.com', members: 2, pending: 1, invites: 1, keyVersion: 3, createdAt: '2026-12-01T00:00:00Z' };
const DETAIL: AdminTeamDetail = {
  team: OPS,
  members: [
    { userId: 'u-own', name: 'Owner', email: 'owner@example.com', role: 'owner', joinedAt: '', status: 'confirmed' },
    { userId: 'u-ana', name: 'Ana', email: 'ana@example.com', role: 'member', joinedAt: '', status: 'pending' },
  ],
  invites: [{ id: 'i1', email: 'new@example.com', role: 'member', expiresAt: '2026-12-19T00:00:00Z', invitedBy: null, createdAt: '' }],
};

function fakeApi() {
  const calls: string[] = [];
  let fail: Error | null = null;
  const step = async <T,>(name: string, value: T): Promise<T> => {
    calls.push(name);
    if (fail) {
      const e = fail;
      fail = null;
      throw e;
    }
    return value;
  };
  const api: TeamsAdminApi = {
    teams: (q) => step(`teams:${q ?? ''}`, [OPS]),
    team: (id) => step(`team:${id}`, DETAIL),
    removeMember: (teamId, userId) => step(`remove:${teamId}:${userId}`, {}),
    revokeTeamInvite: (teamId, inviteId) => step(`revoke:${teamId}:${inviteId}`, {}),
  };
  return { api, calls, failNext: (e: Error) => (fail = e) };
}

describe('AC4 — Remove and Revoke ask first; Remove says the key will rotate', () => {
  test('the question names the person and the team and warns about the key; declined, nothing is sent', async () => {
    const { api, calls } = fakeApi();
    let asked = '';
    const no = (text: string) => {
      asked = text;
      return false;
    };
    expect(await removeMember(api, OPS, DETAIL.members[1], no)).toBeNull();
    expect(asked).toContain('ana@example.com');
    expect(asked).toContain('Ops');
    expect(t('askRemoveMember', 'a', 'b')).toMatch(/the team's admins will be asked to rotate the key|admin của team sẽ được nhắc xoay khoá/);
    expect(await revokeTeamInvite(api, OPS, DETAIL.invites[0], no)).toBeNull();
    expect(asked).toContain('new@example.com');
    expect(calls).toEqual([]);
  });

  test('confirmed: the calls go out and Remove says the admins will rotate', async () => {
    const { api, calls } = fakeApi();
    expect(await removeMember(api, OPS, DETAIL.members[1], () => true)).toEqual({ problem: '', note: t('removedRotate', 'ana@example.com') });
    expect(await revokeTeamInvite(api, OPS, DETAIL.invites[0], () => true)).toEqual({ problem: '', note: '' });
    expect(calls).toEqual(['remove:t1:u-ana', 'revoke:t1:i1']);
  });

  test("a refusal shows the server's own words", async () => {
    const { api, failNext } = fakeApi();
    failNext(new ApiError(409, 'transfer ownership before removing the owner'));
    expect(await removeMember(api, OPS, DETAIL.members[0], () => true)).toEqual({ problem: 'transfer ownership before removing the owner', note: '' });
  });
});

describe('AC4 — the list and a team', () => {
  test('the list shows each team with its owner and counts, and opens it', () => {
    const html = renderToStaticMarkup(<TeamList teams={[OPS, { ...OPS, id: 't2', name: 'Lonely', owner: null }]} busy="" onOpen={noop} />);
    for (const k of ['colTeam', 'colOwner', 'colMembers', 'colPending', 'colInvites', 'colCreated'] as const) expect(html).toContain(esc(t(k)));
    expect(html).toContain('Ops');
    expect(html).toContain('owner@example.com');
    expect(html).toContain(esc(t('noOwner')));
    expect(html.split(`>${esc(t('open'))}</button>`).length - 1).toBe(2);
  });

  test('a team: Remove for everyone but the owner, Revoke for each open invitation; no way to add or confirm (AC5)', () => {
    const html = renderToStaticMarkup(<TeamDetail detail={DETAIL} busy={false} onRemove={noop} onRevoke={noop} onBack={noop} />);
    expect(html).toContain('ana@example.com');
    expect(html).toContain(esc(t('stPending')));
    expect(html).toContain(esc(t('ownerStays')));
    expect(html.split(`>${esc(t('actRemove'))}</button>`).length - 1).toBe(1);
    expect(html.split(`>${esc(t('revoke'))}</button>`).length - 1).toBe(1);
    expect(html).toContain(t('teamKeyVersion', '3'));
    expect(html).not.toMatch(/<button[^>]*>(Add|Invite|Confirm|Thêm|Mời|Duyệt)/);
  });

  test('the screen shows the list, or the team when one is open', () => {
    const { api } = fakeApi();
    const list = renderToStaticMarkup(<AdminTeamsScreen api={api} initial={{ teams: [OPS] }} />);
    expect(list).toContain('type="search"');
    expect(list).toContain('Ops');
    const one = renderToStaticMarkup(<AdminTeamsScreen api={api} initial={{ teams: [OPS], detail: DETAIL }} />);
    expect(one).toContain(esc(t('back')));
    expect(one).toContain('new@example.com');
    const none = renderToStaticMarkup(<AdminTeamsScreen api={api} initial={{ teams: [] }} />);
    expect(none).toContain(esc(t('adminTeamsEmpty')));
  });
});
