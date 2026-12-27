// US-SH3.1.1: the console's sidebar by role (AC1, AC2), its router (AC3), the
// License screen (AC5) and the language switch (AC7).
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, test } from 'vitest';
import { AdminsOnly, ConsoleShell, LicenseScreen, navFor } from '../src/console.tsx';
import { lang, setLang, t } from '../src/i18n.ts';
import { isAdmin } from '../src/lib/admin.ts';
import type { LicenseView } from '../src/lib/admin.ts';
import { authPath, authQuery, isAdminRoute, routeOf } from '../src/lib/route.ts';

const noop = () => undefined;
const esc = (s: string) => s.replace(/'/g, '&#x27;');
const never = (): Promise<LicenseView> => Promise.reject(new Error('not called'));

function shell(admin: boolean): string {
  return renderToStaticMarkup(
    <ConsoleShell route="vault" admin={admin} server="Melaio Vault · vault.example.com" account="me@example.com" onGo={noop} onLang={noop} onLock={noop} onSignOut={noop}>
      <p>body</p>
    </ConsoleShell>,
  );
}

describe('AC1, AC2 — the sidebar follows the role', () => {
  test('a user gets Vault and Teams; an admin also gets Users, Teams, Activity, Features and License', () => {
    expect(navFor(false)).toEqual(['vault', 'teams']);
    expect(navFor(true)).toEqual(['vault', 'teams', 'admin-users', 'admin-teams', 'admin-activity', 'admin-features', 'admin-license']);
    const user = shell(false);
    expect(user).toContain('href="/vault"');
    expect(user).toContain('href="/teams"');
    expect(user).not.toContain('href="/admin/');
    const admin = shell(true);
    for (const p of ['/admin/users', '/admin/teams', '/admin/activity', '/admin/features', '/admin/license']) expect(admin).toContain(`href="${p}"`);
    expect(admin).toContain(esc(t('navAdmin')));
  });

  test('the header shows the server, the account, the language, Lock and Sign out; the current page is marked', () => {
    const html = shell(false);
    expect(html).toContain('vault.example.com');
    expect(html).toContain('me@example.com');
    expect(html).toContain('<option value="vi"');
    expect(html).toContain(esc(t('lock')));
    expect(html).toContain(esc(t('signOut')));
    expect(html).toMatch(/href="\/vault" aria-current="page"/);
  });

  test('ORG_NAME shows in the header when it is set', () => {
    const html = renderToStaticMarkup(
      <ConsoleShell route="vault" admin={false} server="s" org="Acme Corp" account="" onGo={noop} onLang={noop} onLock={noop} onSignOut={noop}>
        <p />
      </ConsoleShell>,
    );
    expect(html).toContain('<span class="console-org">Acme Corp</span>');
    expect(shell(false)).not.toContain('console-org');
  });

  test('admins are known from the server info, which shows the seats to admins only', () => {
    expect(isAdmin({ selfHosted: true, signupMode: 'invite' })).toBe(false);
    expect(isAdmin({ selfHosted: true, plan: 'free', seats: 5, used: 1 })).toBe(true);
    expect(isAdmin(null)).toBe(false);
    expect(renderToStaticMarkup(<AdminsOnly onBack={noop} />)).toContain(esc(t('adminsOnlyTitle')));
  });
});

describe('AC3 — one URL per screen', () => {
  test('paths map to screens; / is the vault; others are unknown', () => {
    expect(routeOf('/')).toBe('vault');
    expect(routeOf('/vault')).toBe('vault');
    expect(routeOf('/teams/')).toBe('teams');
    expect(routeOf('/admin/users')).toBe('admin-users');
    expect(routeOf('/admin/teams')).toBe('admin-teams');
    expect(routeOf('/admin/activity')).toBe('admin-activity');
    expect(routeOf('/admin/features')).toBe('admin-features');
    expect(routeOf('/admin/license')).toBe('admin-license');
    expect(routeOf('/admin/nope')).toBe('unknown');
    expect(isAdminRoute('admin-activity')).toBe(true);
    expect(isAdminRoute('admin-license')).toBe(true);
    expect(isAdminRoute('teams')).toBe(false);
  });

  test('an invitation sends a browser with no session to sign up', () => {
    expect(authPath('/en/account/teams/invite')).toBe('/auth/sign-up');
    expect(authPath('/vi/account/teams/invite/')).toBe('/auth/sign-up');
    expect(authPath('/vault')).toBe('/auth/sign-in');
  });

  test('an invitation keeps its token through sign up', () => {
    expect(authQuery('/en/account/teams/invite', '?token=tok')).toBe(
      'next=%2Fen%2Faccount%2Fteams%2Finvite%3Ftoken%3Dtok&team=tok',
    );
    expect(authQuery('/vault', '')).toBe('next=%2Fvault');
  });
});

describe('AC5 — Admin › License', () => {
  const base: LicenseView = { plan: 'team', seats: 20, used: 3, customer: 'Example Co', licenseId: 'lic-1', expiresAt: '2027-03-01T00:00:00Z', grace: false, source: 'admin' };
  const render = (view: LicenseView) =>
    renderToStaticMarkup(<LicenseScreen initial={view} load={never} save={never} remove={never} ask={() => false} />);

  test('the plan, the seats used and the limit, the expiry and the source; a pasted key can be replaced or removed', () => {
    const html = render(base);
    expect(html).toContain('id="plan">team');
    expect(html).toContain(t('licenseSeatsOf', '3', '20'));
    expect(html).toContain('id="expires">2027-03-01');
    expect(html).toContain(esc(t('sourceAdmin')));
    expect(html).toContain('<textarea');
    expect(html).toContain(esc(t('licenseRemove')));
  });

  test('a key from LICENSE_KEY: no form, and a note says why', () => {
    const html = render({ ...base, source: 'env' });
    expect(html).toContain('id="env-note"');
    expect(html).toContain(esc(t('licenseEnvNote')));
    expect(html).not.toContain('<textarea');
  });

  test('no key: the free plan, a form, no Remove; full seats and grace are said', () => {
    const html = render({ plan: 'free', seats: 5, used: 5, grace: true, source: 'none' });
    expect(html).toContain('<textarea');
    expect(html).not.toContain(esc(t('licenseRemove')));
    expect(html).toContain(esc(t('licenseNever')));
    expect(html).toContain(esc(t('licenseFull')));
    expect(html).toContain(esc(t('licenseGrace')));
  });
});

describe('AC7 — English and Vietnamese, switched in the header', () => {
  const before = lang();
  afterEach(() => setLang(before));

  test('every console string has both; switching changes the words', () => {
    setLang('en');
    expect(t('navUsers')).toBe('Users');
    expect(t('adminsOnlyTitle')).toBe('Admins only');
    setLang('vi');
    expect(lang()).toBe('vi');
    expect(t('navUsers')).toBe('Người dùng');
    expect(t('adminsOnlyTitle')).toBe('Chỉ dành cho admin');
    expect(t('licenseSeatsOf', '1', '5')).toBe('Đang dùng 1 / 5');
  });
});
