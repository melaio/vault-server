// US-SH3.1.1: the console's frame, its routes, Admins only, and AC6 (axe in
// both themes, nothing scrolls sideways at 360 px).
import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { ADMIN, go, MEMBER_PASSWORD, openConsole, startServer, unlock } from './harness.ts';
import type { Server } from './harness.ts';

let server: Server;
test.beforeAll(async () => {
  server = await startServer();
});
test.afterAll(() => server?.stop());

const SCREENS: [string, string][] = [
  ['/vault', 'Vault'],
  ['/teams', 'Teams'],
  ['/admin/users', 'Users'],
  ['/admin/teams', 'Teams'],
  ['/admin/license', 'License'],
];

async function seriousOrWorse(page: Page): Promise<string[]> {
  const r = await new AxeBuilder({ page }).analyze();
  return r.violations
    .filter((v) => v.impact === 'serious' || v.impact === 'critical')
    .map((v) => `${v.id} (${v.impact}): ${v.nodes.map((n) => n.target.join(' ')).join(' | ')}`);
}

test('AC1, AC3: the admin gets every screen, each at its own URL, and a reload comes back to it', async ({ page }) => {
  await openConsole(page, server, ADMIN.email, ADMIN.password, server.admin);
  const nav = page.getByRole('navigation', { name: 'Console' });
  for (const [href] of SCREENS) await expect(nav.locator(`a[href="${href}"]`)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Lock' }).first()).toBeVisible();
  await expect(page.getByRole('button', { name: 'Sign out' })).toBeVisible();
  for (const [href, title] of SCREENS) {
    await go(page, href);
    await expect(page.getByRole('heading', { level: 1, name: title })).toBeVisible();
  }
  await page.reload();
  await unlock(page);
  await expect(page).toHaveURL(/\/admin\/license$/);
  await expect(page.getByRole('heading', { level: 1, name: 'License' })).toBeVisible();
});

test('AC2: someone who is not an admin opens /admin/users: Admins only, no /api/admin call', async ({ page }) => {
  const email = 'plain@example.com';
  const user = await server.addUser(email);
  await openConsole(page, server, email, MEMBER_PASSWORD, user.token);
  await expect(page.locator('nav a[href^="/admin/"]')).toHaveCount(0);
  const adminCalls: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/admin/')) adminCalls.push(r.url());
  });
  await page.goto(server.base + '/admin/users');
  await unlock(page);
  await expect(page.getByRole('heading', { level: 1, name: 'Admins only' })).toBeVisible();
  expect(adminCalls).toEqual([]);
});

for (const scheme of ['light', 'dark'] as const) {
  test(`AC6: axe finds nothing serious on any screen (${scheme})`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme });
    await openConsole(page, server, ADMIN.email, ADMIN.password, server.admin);
    for (const [href] of SCREENS) {
      await go(page, href);
      await page.waitForLoadState('networkidle');
      expect(await seriousOrWorse(page), `${href} (${scheme})`).toEqual([]);
    }
  });
}

test('AC6: nothing scrolls sideways at 360 px', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await openConsole(page, server, ADMIN.email, ADMIN.password, server.admin);
  for (const [href] of SCREENS) {
    await go(page, href);
    await page.waitForLoadState('networkidle');
    const width = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(width, href).toBeLessThanOrEqual(360);
  }
});
