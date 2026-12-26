// US-P133.1.1 AC2, AC3: locking someone who is in a team opens
// SCR-ADMIN-OFFBOARDING, which takes them out of the team.
import { expect, test } from '@playwright/test';
import { ADMIN, agree, api, go, openConsole, startServer } from './harness.ts';

test('lock a team member, then remove them from the offboarding dialog', async ({ page }) => {
  const server = await startServer();
  try {
    const email = 'ana@example.com';
    const ana = await server.addUser(email);
    const team = await api(server.base, 'POST', '/api/teams', { name: 'Ops' }, server.admin);
    expect(team.status).toBe(201);
    const teamId = String(team.json.id);
    const invited = await api(server.base, 'POST', `/api/teams/${teamId}/invites`, { email }, server.admin);
    expect(invited.status).toBe(201);
    const token = new URL(String(invited.json.link)).searchParams.get('token') ?? '';
    expect((await api(server.base, 'POST', `/api/teams/invites/${encodeURIComponent(token)}`, undefined, ana.token)).status).toBe(200);

    await openConsole(page, server, ADMIN.email, ADMIN.password, server.admin);
    await go(page, '/admin/users');
    await page.getByRole('button', { name: email }).click();
    await page.locator('.user-detail').getByRole('button', { name: 'Lock', exact: true }).click();
    await agree(page, 'Lock');

    const dialog = page.getByRole('dialog', { name: `Offboarding ${email}` });
    const ops = dialog.locator(`[data-offboard-team="${teamId}"]`);
    await expect(ops).toContainText('Still in the team (Member)');
    await ops.getByRole('button', { name: 'Remove', exact: true }).click();
    await agree(page, 'Remove');
    await expect(ops).toContainText('Removed on');
    const detail = await api(server.base, 'GET', `/api/admin/teams/${teamId}`, undefined, server.admin);
    expect(detail.json.members).toHaveLength(1);

    await dialog.getByRole('button', { name: 'Close' }).click();
    await expect(dialog).toHaveCount(0);
  } finally {
    server.stop();
  }
});
