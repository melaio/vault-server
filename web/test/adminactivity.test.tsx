// SCR-ADMIN-ACTIVITY: rendering rows, filter queries, empty/loading/error states and pagination.
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, test } from 'vitest';
import {
  activityDetails,
  activityFiltersQuery,
  ActivityScreen,
  actorLabel,
  formatActivityTime,
  loadActivityPage,
  NO_ACTIVITY_FILTERS,
} from '../src/adminactivity.tsx';
import { lang, setLang, t } from '../src/i18n.ts';
import { AdminApi, activityQueryString } from '../src/lib/admin.ts';
import type { ActivityAdminApi, ActivityEvent, ActivityPage, ActivityQuery } from '../src/lib/admin.ts';
import { ApiError } from '../src/lib/api.ts';
import type { Fetch } from '../src/lib/api.ts';

const esc = (s: string) => s.replace(/'/g, '&#x27;');

const VAULT_EV: ActivityEvent = {
  id: 'v-1',
  source: 'vault',
  at: '2026-12-10T14:30:00.000Z',
  action: 'entry.create',
  actorId: 'u-ana',
  actorEmail: 'ana@example.com',
  actorName: 'Ana',
  ownerKind: 'user',
  ownerId: 'u-ana',
  entryId: 'ent-42',
  ip: '203.0.113.10',
  actorDeviceId: 'dev-1',
};

const TEAM_EV: ActivityEvent = {
  id: 't-1',
  source: 'team',
  at: '2026-12-10T12:00:00.000Z',
  action: 'member.invite',
  actorId: 'u-admin',
  actorEmail: 'admin@example.com',
  teamId: 'team-1',
  teamName: 'Ops',
  target: 'bob@example.com',
};

const SYSTEM_EV: ActivityEvent = {
  id: 'v-2',
  source: 'vault',
  at: '2026-12-09T08:00:00.000Z',
  action: 'entry.purge',
  ownerKind: 'user',
  ownerId: 'u-gone',
  entryId: 'ent-99',
};

const ID_ONLY_EV: ActivityEvent = {
  id: 'v-3',
  source: 'vault',
  at: '2026-12-08T08:00:00.000Z',
  action: 'device.approve',
  actorId: 'u-raw-id',
  targetDeviceId: 'dev-target-2',
};

function fakeApi(pages: ActivityPage[] = [{ events: [], next: null, total: 0 }]) {
  const calls: ActivityQuery[] = [];
  let fail: Error | null = null;
  let idx = 0;
  const api: ActivityAdminApi = {
    activity: async (q = {}) => {
      calls.push(q);
      if (fail) {
        const err = fail;
        fail = null;
        throw err;
      }
      const p = pages[Math.min(idx, pages.length - 1)];
      idx++;
      return p;
    },
  };
  return { api, calls, failNext: (e: Error) => (fail = e) };
}

describe('SCR-ADMIN-ACTIVITY — rendering rows and metadata', () => {
  test('renders vault and team rows, actor fallbacks, details, total and screen id', () => {
    const { api } = fakeApi();
    const page: ActivityPage = {
      events: [VAULT_EV, TEAM_EV, SYSTEM_EV, ID_ONLY_EV],
      next: 'cur-2',
      total: 10,
    };
    const html = renderToStaticMarkup(<ActivityScreen api={api} initial={{ page }} />);
    expect(html).toContain('data-screen-id="SCR-ADMIN-ACTIVITY"');
    for (const k of ['colTime', 'colActor', 'colAction', 'colSource', 'colDetails'] as const) {
      expect(html).toContain(esc(t(k)));
    }
    expect(html).toContain('dateTime="2026-12-10T14:30:00.000Z"');
    expect(html).toContain('ana@example.com');
    expect(html).toContain('Ana');
    expect(html).toContain('entry.create');
    expect(html).toContain('ent-42');
    expect(html).toContain('203.0.113.10');
    expect(html).toContain('dev-1');
    expect(html).toContain('member.invite');
    expect(html).toContain('Ops');
    expect(html).toContain('bob@example.com');
    expect(html).toContain(esc(t('activityActorSystem')));
    expect(html).toContain('u-raw-id');
    expect(html).toContain('dev-target-2');
    expect(html).toContain(t('activityTotal', '10', '4'));
    expect(html).toContain(esc(t('loadMore')));
  });

  test('actorLabel and activityDetails handle fallbacks cleanly', () => {
    expect(actorLabel(VAULT_EV)).toEqual({ primary: 'ana@example.com', secondary: 'Ana' });
    expect(actorLabel(TEAM_EV)).toEqual({ primary: 'admin@example.com' });
    expect(actorLabel(ID_ONLY_EV)).toEqual({ primary: 'u-raw-id', mono: true });
    expect(actorLabel(SYSTEM_EV)).toEqual({ primary: t('activityActorSystem'), muted: true });
    expect(activityDetails(SYSTEM_EV).some((d) => d.value === 'u-gone')).toBe(true);
    expect(formatActivityTime('')).toBe('—');
    expect(formatActivityTime('not-a-date')).toBe('not-a-date');
    expect(formatActivityTime('2026-12-10T14:30:00.000Z')).toContain('2026');
  });
});

describe('SCR-ADMIN-ACTIVITY — filters and API queries', () => {
  test('filters produce the exact ActivityQuery and URL query string', async () => {
    const filters = {
      source: 'vault' as const,
      actor: ' ana ',
      action: ' entry.create,entry.update ',
      q: ' ops ',
      from: '2026-12-01',
      to: '2026-12-10',
    };
    const query = activityFiltersQuery(filters, 'cur-1');
    expect(query).toEqual({
      source: 'vault',
      actor: 'ana',
      action: 'entry.create,entry.update',
      q: 'ops',
      from: '2026-12-01',
      to: '2026-12-10',
      cursor: 'cur-1',
    });
    expect(activityQueryString(query)).toBe(
      '?source=vault&actor=ana&action=entry.create%2Centry.update&q=ops&from=2026-12-01&to=2026-12-10&cursor=cur-1',
    );
    expect(activityQueryString({ source: 'all' })).toBe('');

    // AdminApi.activity calls GET /api/admin/activity with the serialized query.
    const seen: { url: string; method: string }[] = [];
    const fetcher: Fetch = async (input, init) => {
      seen.push({ url: input, method: init?.method ?? 'GET' });
      return new Response(JSON.stringify({ events: [VAULT_EV], next: null, total: 1 }), {
        status: 200,
        headers: { 'content-type': 'application/json' },
      });
    };
    const client = new AdminApi('', 'mld_admin', fetcher);
    const res = await client.activity({ ...query, limit: 25 });
    expect(res.events).toEqual([VAULT_EV]);
    expect(seen).toEqual([
      {
        method: 'GET',
        url: '/api/admin/activity?source=vault&actor=ana&action=entry.create%2Centry.update&q=ops&from=2026-12-01&to=2026-12-10&limit=25&cursor=cur-1',
      },
    ]);
  });

  test('loadActivityPage sends filters and appends when cursor is provided (load more)', async () => {
    const { api, calls } = fakeApi([
      { events: [VAULT_EV], next: 'cur-next', total: 2 },
      { events: [TEAM_EV], next: null, total: 2 },
    ]);
    const filters = { ...NO_ACTIVITY_FILTERS, source: 'all' as const, q: 'ops' };
    const first = await loadActivityPage(api, filters);
    expect(first).toEqual({ events: [VAULT_EV], next: 'cur-next', total: 2, problem: '' });
    const second = await loadActivityPage(api, filters, first.events, first.next ?? undefined);
    expect(second).toEqual({ events: [VAULT_EV, TEAM_EV], next: null, total: 2, problem: '' });
    expect(calls).toEqual([
      { source: undefined, actor: undefined, action: undefined, q: 'ops', from: undefined, to: undefined, cursor: undefined },
      { source: undefined, actor: undefined, action: undefined, q: 'ops', from: undefined, to: undefined, cursor: 'cur-next' },
    ]);
  });
});

describe('SCR-ADMIN-ACTIVITY — empty, loading, error and pagination states', () => {
  test('empty state distinguishes no activity yet from no results for active filters', () => {
    const { api } = fakeApi();
    const empty = renderToStaticMarkup(
      <ActivityScreen api={api} initial={{ page: { events: [], next: null, total: 0 } }} />,
    );
    expect(empty).toContain(esc(t('activityEmpty')));
    expect(empty).not.toContain(esc(t('loadMore')));

    const filteredEmpty = renderToStaticMarkup(
      <ActivityScreen
        api={api}
        initial={{ page: { events: [], next: null, total: 0 }, filters: { ...NO_ACTIVITY_FILTERS, source: 'team' } }}
      />,
    );
    expect(filteredEmpty).toContain(esc(t('activityEmptyFiltered')));
  });

  test('loading state shows Loading and hides empty state', () => {
    const { api } = fakeApi();
    const html = renderToStaticMarkup(
      <ActivityScreen api={api} initial={{ page: { events: [], next: null }, loading: true }} />,
    );
    expect(html).toContain(esc(t('loading')));
    expect(html).not.toContain(esc(t('activityEmpty')));
  });

  test('error state renders problem alert with retry and loadActivityPage preserves existing rows', async () => {
    const { api, failNext } = fakeApi();
    const html = renderToStaticMarkup(
      <ActivityScreen api={api} initial={{ page: { events: [], next: null }, problem: 'server unreachable' }} />,
    );
    expect(html).toContain('role="alert"');
    expect(html).toContain('Server unreachable');
    expect(html).toContain(esc(t('retry')));
    expect(html).not.toContain(esc(t('activityEmpty')));

    failNext(new ApiError(500, 'something went wrong'));
    const res = await loadActivityPage(api, NO_ACTIVITY_FILTERS, [VAULT_EV], 'cur-2');
    expect(res).toEqual({ events: [VAULT_EV], next: 'cur-2', total: null, problem: 'something went wrong' });
  });
});

describe('SCR-ADMIN-ACTIVITY — English and Vietnamese i18n', () => {
  const before = lang();
  afterEach(() => setLang(before));

  test('activity strings switch cleanly to Vietnamese', () => {
    setLang('vi');
    expect(t('navActivity')).toBe('Hoạt động');
    expect(t('activityTitle')).toBe('Hoạt động');
    expect(t('activityEmpty')).toBe('Chưa có hoạt động nào.');
    expect(t('activityEmptyFiltered')).toBe('Không có hoạt động nào khớp bộ lọc.');
  });
});
