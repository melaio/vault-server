// SCR-ADMIN-FEATURES / API-ADMIN-FEATURES-GET, API-ADMIN-FEATURES-PUT: an
// admin switches features in the console and the server enforces them.
import { expect, test } from '@playwright/test';
import { ADMIN, api, go, MEMBER_PASSWORD, openConsole, startServer } from './harness.ts';

test('admin turns features off on /admin/features and the server enforces them', async ({ page }) => {
  const server = await startServer();
  try {
    await openConsole(page, server, ADMIN.email, ADMIN.password, server.admin);
    await go(page, '/admin/features');
    await expect(page.getByRole('heading', { level: 1, name: 'Features' })).toBeVisible();
    await expect(page.getByRole('switch')).toHaveCount(5);
    const teams = page.getByRole('switch', { name: 'Teams', exact: true });
    await expect(teams).toBeChecked();
    await teams.click();
    await expect(page.getByText('Saved.')).toBeVisible();
    await expect(teams).not.toBeChecked();

    const refused = await api(server.base, 'POST', '/api/teams', { name: 'Ops' }, server.admin);
    expect(refused.status).toBe(403);
    expect(refused.json).toMatchObject({ code: 'feature_disabled', feature: 'teams' });
    const info = await api(server.base, 'GET', '/api/server/info');
    expect(info.json.features).toEqual({ sshSync: true, dbSync: true, teams: false, shareLinks: true, extensionPairing: true });

    // It stays after a reload, and can be turned back on.
    await page.reload();
    await expect(teams).not.toBeChecked();
    await teams.click();
    await expect(page.getByText('Saved.')).toBeVisible();
    expect((await api(server.base, 'POST', '/api/teams', { name: 'Ops' }, server.admin)).status).toBe(201);
  } finally {
    server.stop();
  }
});

test('with extension pairing off the connect page says so, and the web vault still connects', async ({ page }) => {
  const server = await startServer({ FEATURE_EXTENSION_PAIRING: 'false' });
  try {
    const redirect = encodeURIComponent('https://abcdefghijklmnop.chromiumapp.org/cb');
    await page.goto(`${server.base}/extension/connect?redirect=${redirect}&challenge=c`);
    await expect(page.getByRole('alert')).toContainText('turned off on this server');
    await expect(page.getByRole('button', { name: 'Allow', exact: true })).toHaveCount(0);

    const email = 'plain-features@example.com';
    const user = await server.addUser(email);
    await openConsole(page, server, email, MEMBER_PASSWORD, user.token);
    expect((await api(server.base, 'GET', '/api/admin/features', undefined, user.token)).status).toBe(403);
    await page.goto(server.base + '/admin/features');
    await expect(page.getByRole('heading', { level: 1, name: 'Admins only' })).toBeVisible();
  } finally {
    server.stop();
  }
});
