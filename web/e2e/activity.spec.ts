// SCR-ADMIN-ACTIVITY / API-ADMIN-ACTIVITY: server admins view and filter
// read-only activity; non-admins get Admins only with zero /api/admin calls.
import { expect, test } from '@playwright/test';
import { ADMIN, api, go, MEMBER_PASSWORD, openConsole, startServer } from './harness.ts';

test('admin views and filters vault and team activity on /admin/activity', async ({ page }) => {
  const server = await startServer();
  try {
    const created = await api(server.base, 'POST', '/api/teams', { name: 'Activity Ops' }, server.admin);
    expect(created.status).toBe(201);

    await openConsole(page, server, ADMIN.email, ADMIN.password, server.admin);
    await go(page, '/admin/activity');
    await expect(page.getByRole('heading', { level: 1, name: 'Activity' })).toBeVisible();
    await expect(page.locator('tr[data-activity]', { hasText: 'team.create' })).toBeVisible();
    await expect(page.locator('tr[data-activity]', { hasText: 'Activity Ops' })).toBeVisible();
    await expect(page.locator('tr[data-activity^="vault:"]').first()).toBeVisible();

    // Filter to Team source only.
    await page.getByLabel('Source').selectOption('team');
    await expect(page.locator('tr[data-activity^="vault:"]')).toHaveCount(0);
    await expect(page.locator('tr[data-activity]', { hasText: 'team.create' })).toBeVisible();

    // Search for a non-matching query shows filtered empty state.
    await page.getByRole('searchbox', { name: 'Search action, actor, target or team' }).fill('no-such-event-xyz');
    await expect(page.getByText('No activity matches these filters.')).toBeVisible();
  } finally {
    server.stop();
  }
});

test('non-admin opening /admin/activity gets Admins only and makes no /api/admin call', async ({ page }) => {
  const server = await startServer();
  try {
    const email = 'plain-activity@example.com';
    const user = await server.addUser(email);
    await openConsole(page, server, email, MEMBER_PASSWORD, user.token);
    const adminCalls: string[] = [];
    page.on('request', (r) => {
      if (r.url().includes('/api/admin/')) adminCalls.push(r.url());
    });
    await page.goto(server.base + '/admin/activity');
    await expect(page.getByRole('heading', { level: 1, name: 'Admins only' })).toBeVisible();
    expect(adminCalls).toEqual([]);
  } finally {
    server.stop();
  }
});
