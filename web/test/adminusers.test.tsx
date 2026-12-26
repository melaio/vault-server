// US-SH3.2.2 AC1-AC4 and US-SH3.3.2 AC4: SCR-ADMIN-USERS with a fake API.
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, test } from 'vitest';
import { actionsFor, browserName, InviteBox, InviteList, isPrivateIP, moveCount, runAction, SeatBar, seatsFull, UserDetailPanel, UsersScreen } from '../src/adminusers.tsx';
import { ConsoleShell } from '../src/console.tsx';
import { t } from '../src/i18n.ts';
import { ApiError } from '../src/lib/api.ts';
import type { AdminUser, UserPage, UsersApi } from '../src/lib/admin.ts';

const noop = () => undefined;
// React writes ' as &#x27; in HTML.
const esc = (s: string) => s.replace(/'/g, '&#x27;');

const ME: AdminUser = { id: 'u-me', email: 'admin@example.com', name: 'Admin', role: 'admin', status: 'active', createdAt: '', lastSeenAt: '2026-12-10T08:00:00Z', devices: 2, teams: 1 };
const ANA: AdminUser = { id: 'u-ana', email: 'ana@example.com', name: 'Ana', role: 'user', status: 'active', createdAt: '', lastSeenAt: null, devices: 0, teams: 0 };
const PEN: AdminUser = { ...ANA, id: 'u-pen', email: 'pen@example.com', name: 'Pen', status: 'pending' };
const LOCKED: AdminUser = { ...ANA, id: 'u-lock', email: 'lock@example.com', status: 'locked' };

/** A user's detail as the dialog renders it. */
function renderDetail(u: AdminUser, full = false) {
  return renderToStaticMarkup(
    <UserDetailPanel
      detail={{ user: u, devices: [], sessions: [], teams: [] }}
      loading={false}
      meId={ME.id}
      full={full}
      busy={false}
      problem=""
      onClose={noop}
      onAct={noop}
      onEndSession={noop}
      onEndSessions={noop}
      onRevokeDevice={noop}
      onDelete={noop}
    />,
  );
}

/** A fake API that records its calls; fail makes the next call throw. */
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
  const api: UsersApi = {
    serverInfo: () => step('info', { seats: 5, used: 2 }),
    users: (q) => step(`users:${q.status}`, { users: [], counts: { active: 0, pending: 0, locked: 0 } } as UserPage),
    user: (id) => step(`user:${id}`, { user: ANA, devices: [], sessions: [], teams: [] }),
    setRole: (id, role) => step(`role:${id}:${role}`, {}),
    deleteUser: (id) => step(`delete:${id}`, {}),
    endSessions: (id) => step(`endSessions:${id}`, { ended: 0 }),
    endSession: (id, sid) => step(`endSession:${id}:${sid}`, {}),
    revokeDevice: (id, did) => step(`revokeDevice:${id}:${did}`, {}),
    bulk: (action, ids) => step(`bulk:${action}:${ids.join(',')}`, { ok: true, done: ids.length, failed: [] }),
    exportCsv: () => step('exportCsv', new Blob()),
    lock: (id) => step(`lock:${id}`, {}),
    unlock: (id) => step(`unlock:${id}`, {}),
    approve: (id) => step(`approve:${id}`, { mailed: true }),
    reject: (id) => step(`reject:${id}`, {}),
    invites: () => step('invites', []),
    invite: (email) => step(`invite:${email}`, { id: 'i1', email, expiresAt: '2026-12-19T00:00:00Z', url: 'https://vault.example.com/auth/sign-up?invite=tok', mailed: email !== '' }),
    revokeInvite: (id) => step(`revoke:${id}`, {}),
  };
  return { api, calls, failNext: (e: Error) => (fail = e) };
}

describe('AC4 — the actions of a row', () => {
  test('pending: Approve and Reject; locked: Unlock; active: role and Lock, but no Lock on your own row', () => {
    expect(actionsFor(PEN, ME.id, false)).toEqual([{ action: 'approve', disabled: false }, { action: 'reject', disabled: false }]);
    expect(actionsFor(LOCKED, ME.id, false)).toEqual([{ action: 'unlock', disabled: false }]);
    expect(actionsFor(ANA, ME.id, false)).toEqual([{ action: 'makeAdmin', disabled: false }, { action: 'lock', disabled: false }]);
    expect(actionsFor(ME, ME.id, false)).toEqual([{ action: 'removeAdmin', disabled: false }]);
  });

  test('AC2: with every seat taken, Approve and Unlock are off', () => {
    expect(actionsFor(PEN, ME.id, true)[0]).toEqual({ action: 'approve', disabled: true });
    expect(actionsFor(LOCKED, ME.id, true)[0]).toEqual({ action: 'unlock', disabled: true });
    expect(seatsFull({ seats: 5, used: 5 })).toBe(true);
    expect(seatsFull({ seats: 5, used: 4 })).toBe(false);
    expect(seatsFull(null)).toBe(false);
  });

  test('Lock, Unlock, Make admin, Remove admin and Reject ask first; declined, nothing is sent', async () => {
    const { api, calls } = fakeApi();
    let asked = '';
    const no = (text: string) => {
      asked = text;
      return false;
    };
    for (const [u, action] of [[ANA, 'lock'], [LOCKED, 'unlock'], [ANA, 'makeAdmin'], [ME, 'removeAdmin'], [PEN, 'reject']] as const) {
      expect(await runAction(api, u, action, no)).toBeNull();
      expect(asked).toContain(u.email);
    }
    expect(calls).toEqual([]);
  });

  test('a success gives the row as it is now; Approve asks nothing and says the email went; Reject removes the row', async () => {
    const { api, calls } = fakeApi();
    const yes = () => true;
    expect((await runAction(api, ANA, 'lock', yes))?.user?.status).toBe('locked');
    expect((await runAction(api, LOCKED, 'unlock', yes))?.user?.status).toBe('active');
    expect((await runAction(api, ANA, 'makeAdmin', yes))?.user?.role).toBe('admin');
    const never = () => {
      throw new Error('asked');
    };
    const approved = await runAction(api, PEN, 'approve', never);
    expect(approved?.user?.status).toBe('active');
    expect(approved?.note).toBe(t('approvedMailed', PEN.email));
    expect(await runAction(api, PEN, 'reject', yes)).toEqual({ user: null, problem: '', note: '' });
    expect(calls).toEqual(['lock:u-ana', 'unlock:u-lock', 'role:u-ana:admin', 'approve:u-pen', 'reject:u-pen']);
  });

  test("a refusal shows the server's own words (402, 409) and keeps the row", async () => {
    const { api, failNext } = fakeApi();
    failNext(new ApiError(402, 'this server has reached its user limit: ask your admin to add seats'));
    expect(await runAction(api, PEN, 'approve', () => true)).toEqual({ user: PEN, problem: 'this server has reached its user limit: ask your admin to add seats', note: '' });
    failNext(new ApiError(409, 'the server needs at least one admin'));
    expect((await runAction(api, ME, 'removeAdmin', () => true))?.problem).toBe('the server needs at least one admin');
  });

  test('the counts follow a row that moves or goes', () => {
    const c = { active: 3, pending: 2, locked: 0 };
    expect(moveCount(c, 'pending', 'active')).toEqual({ active: 4, pending: 1, locked: 0 });
    expect(moveCount(c, 'pending', null)).toEqual({ active: 3, pending: 1, locked: 0 });
    expect(moveCount(c, 'active', 'active')).toBe(c);
  });
});

describe('AC1, AC2 — tabs, table and seats', () => {
  const page: UserPage = { users: [ME, ANA], next: 'YW5h', counts: { active: 2, pending: 1, locked: 0 } };

  test('Pending, Active, Locked with counts, the search, the columns, the rows of the tab and Load more', () => {
    const { api } = fakeApi();
    const html = renderToStaticMarkup(
      <UsersScreen api={api} meId={ME.id} onLicense={noop} initial={{ tab: 'active', page, info: { seats: 5, used: 2 }, invites: [] }} />,
    );
    for (const k of ['tabPending', 'tabActive', 'tabLocked', 'colEmail', 'colName', 'colRole', 'colLastSeen', 'colDevices', 'colTeams'] as const) {
      expect(html).toContain(esc(t(k)));
    }
    expect(html).toContain('type="search"');
    expect(html).toContain('ana@example.com');
    expect(html).toContain(esc(t('you')));
    expect(html).toContain('aria-selected="true"');
    expect(html).toContain(esc(t('loadMore')));
    expect(html).toContain(t('seatsBar', '2', '5'));
    // The rows hold no actions: they wait in the account's detail.
    expect(html).not.toContain(`>${t('actLock')}</button>`);
    expect(html).not.toContain(esc(t('colActions')));
  });

  test('the filters stay folded until asked for', () => {
    const { api } = fakeApi();
    const html = renderToStaticMarkup(
      <UsersScreen api={api} meId={ME.id} onLicense={noop} initial={{ tab: 'active', page, info: { seats: 5, used: 2 } }} />,
    );
    expect(html).toContain('id="filters-toggle"');
    expect(html).toContain('aria-expanded="false"');
    expect(html).not.toContain('id="user-filters"');
    // The export is on the toolbar, not in the folded panel.
    expect(html).toContain(esc(t('exportCsv')));
  });

  test('every seat taken: Invite is off and a link leads to License', () => {
    const { api } = fakeApi();
    const html = renderToStaticMarkup(
      <UsersScreen api={api} meId={ME.id} onLicense={noop} initial={{ tab: 'pending', page: { users: [PEN], counts: { active: 5, pending: 1, locked: 0 } }, info: { seats: 5, used: 5 } }} />,
    );
    expect(html).toMatch(/id="invite" disabled=""/);
    expect(html).toContain('href="/admin/license"');
    expect(html).toContain(esc(t('pendingNote')));
    // With every seat taken, the detail's Approve is off (AC2).
    expect(renderDetail(PEN, true)).toMatch(new RegExp(`disabled="">${t('actApprove')}</button>`));
    expect(renderToStaticMarkup(<SeatBar info={{ selfHosted: true }} onLicense={noop} />)).toBe('');
  });
});

describe('AC3 — invite links', () => {
  test('a made link shows with Copy, and Email sent when the server sent it', () => {
    const url = 'https://vault.example.com/auth/sign-up?invite=tok';
    const sent = renderToStaticMarkup(
      <InviteBox make={async () => ({ id: 'i', email: 'a@example.com', expiresAt: '', url, mailed: true })} onMade={noop} onClose={noop} initial={{ id: 'i', email: 'a@example.com', expiresAt: '', url, mailed: true }} />,
    );
    expect(sent).toContain(url.replace(/&/g, '&amp;'));
    expect(sent).toContain(esc(t('copy')));
    expect(sent).toContain(esc(t('emailSent')));
    const notSent = renderToStaticMarkup(
      <InviteBox make={async () => ({ id: 'i', email: '', expiresAt: '', url, mailed: false })} onMade={noop} onClose={noop} initial={{ id: 'i', email: '', expiresAt: '', url, mailed: false }} />,
    );
    expect(notSent).not.toContain(esc(t('emailSent')));
    const blank = renderToStaticMarkup(<InviteBox make={async () => { throw new Error('x'); }} onMade={noop} onClose={noop} />);
    expect(blank).toContain('type="email"');
    expect(blank).toContain(esc(t('inviteHelp')));
  });

  test('the live links, each with Revoke; a link for anyone says so', () => {
    const html = renderToStaticMarkup(
      <InviteList
        invites={[
          { id: 'i1', email: 'a@example.com', expiresAt: '2026-12-19T00:00:00Z', createdAt: '' },
          { id: 'i2', email: '', expiresAt: '2026-12-18T00:00:00Z', createdAt: '' },
        ]}
        onRevoke={noop}
      />,
    );
    expect(html).toContain('a@example.com');
    expect(html).toContain(esc(t('inviteAnyone')));
    expect(html).toContain(t('inviteExpires', '2026-12-19'));
    expect(html.split(`>${t('revoke')}</button>`).length - 1).toBe(2);
  });
});

describe('US-SH3.3.2 AC4 — the pending count beside Users', () => {
  test('the sidebar shows the badge', () => {
    const html = renderToStaticMarkup(
      <ConsoleShell route="vault" admin server="s" account="" badges={{ 'admin-users': 3 }} onGo={noop} onLang={noop} onLock={noop} onSignOut={noop}>
        <p />
      </ConsoleShell>,
    );
    expect(html).toMatch(/href="\/admin\/users"[^>]*>(?:(?!<\/a>)[\s\S])*<span class="count">3<\/span>/);
  });
});

describe('the detail tables', () => {
  test('a User-Agent becomes a short name; a private address is flagged', () => {
    expect(browserName('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36')).toBe('Chrome 158 · macOS');
    expect(browserName('Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:128.0) Gecko/20100101 Firefox/128.0')).toBe('Firefox 128 · Windows');
    expect(browserName('')).toBe('');
    expect(isPrivateIP('172.20.0.38')).toBe(true);
    expect(isPrivateIP('192.168.1.2')).toBe(true);
    expect(isPrivateIP('8.8.8.8')).toBe(false);
  });

  test('the account actions live in the detail', () => {
    expect(renderDetail(ANA)).toContain(`>${t('actMakeAdmin')}</button>`);
    expect(renderDetail(ANA)).toContain(`>${t('actLock')}</button>`);
    expect(renderDetail(ME)).not.toContain(`>${t('actLock')}</button>`);
    const pending = renderDetail(PEN);
    expect(pending).toContain(`>${t('actApprove')}</button>`);
    expect(pending).toContain(`>${t('actReject')}</button>`);
  });
});
