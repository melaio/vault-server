// US-SH3.2.2: invite, lock and unlock someone on a real server; US-SH3.3.2
// AC5: after Approve the person signs in and opens their vault.
import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import { ADMIN, agree, api, go, MEMBER_PASSWORD, openConsole, startServer } from './harness.ts';

test('invite through the dialog, then lock and unlock the new account', async ({ page }) => {
  const server = await startServer();
  try {
    await openConsole(page, server, ADMIN.email, ADMIN.password, server.admin);
    await go(page, '/admin/users');
    await expect(page.locator('#seat-bar')).toContainText('/ 5 seats');

    // Invite: the dialog gives the link.
    await page.locator('#invite').click();
    const dialog = page.getByRole('dialog');
    await dialog.locator('input[type="email"]').fill('new@example.com');
    await dialog.getByRole('button', { name: 'Create the link' }).click();
    const link = await dialog.getByLabel('Invite link').inputValue();
    expect(link).toContain('/auth/sign-up?invite=');
    await expect(page.locator('[data-invite]', { hasText: 'new@example.com' })).toBeVisible();
    const invite = new URL(link).searchParams.get('invite');
    const joined = await api(server.base, 'POST', '/auth/sign-up', { invite, password: MEMBER_PASSWORD });
    expect(joined.status).toBe(201);
    await dialog.getByRole('button', { name: 'Close' }).click();

    // The new account is active; its detail asks first, then Lock stops its token.
    await page.getByRole('searchbox', { name: 'Search by email or name' }).fill('new@example.com');
    const row = page.locator('tr[data-user]', { hasText: 'new@example.com' });
    await row.getByRole('button', { name: 'new@example.com' }).click();
    await page.locator('.user-detail').getByRole('button', { name: 'Lock' }).click();
    // The confirm dialog: Cancel has the focus, Tab stays inside, and Escape
    // cancels it alone, leaving the detail open.
    const asked = page.getByRole('alertdialog');
    await expect(asked).toContainText('Lock new@example.com?');
    await expect(asked.getByRole('button', { name: 'Cancel' })).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(asked.getByRole('button', { name: 'Lock' })).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(asked.getByRole('button', { name: 'Cancel' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(asked).toHaveCount(0);
    await expect(page.locator('.user-detail')).toBeVisible();
    await page.locator('.user-detail').getByRole('button', { name: 'Lock' }).click();
    await agree(page, 'Lock');
    await expect(row).toHaveCount(0);
    expect((await api(server.base, 'GET', '/api/teams', undefined, String(joined.json.token))).status).toBe(401);

    // Locked tab: Unlock in the detail gives the seat back and the account comes back.
    await page.getByRole('tab', { name: /Locked/ }).click();
    await page.locator('tr[data-user]', { hasText: 'new@example.com' }).getByRole('button', { name: 'new@example.com' }).click();
    await page.locator('.user-detail').getByRole('button', { name: 'Unlock' }).click();
    await agree(page, 'Unlock');
    await expect(page.locator('tr[data-user]', { hasText: 'new@example.com' })).toHaveCount(0);
    const active = await api(server.base, 'GET', '/api/admin/users?status=active&q=new%40example.com', undefined, server.admin);
    expect(active.json.users).toHaveLength(1);
  } finally {
    server.stop();
  }
});

test('US-SH3.3.2 AC5: approved from the Pending tab, the person signs in and opens their vault', async ({ page, browser }) => {
  const server = await startServer({ SIGNUP_MODE: 'approve' });
  try {
    const email = 'waiting@example.com';
    const signedUp = await api(server.base, 'POST', '/auth/sign-up', { email, password: MEMBER_PASSWORD });
    expect(signedUp.status).toBe(202);

    await openConsole(page, server, ADMIN.email, ADMIN.password, server.admin);
    await expect(page.locator('nav a[href="/admin/users"] .count')).toHaveText('1');
    await go(page, '/admin/users');
    await page.getByRole('tab', { name: /Pending/ }).click();
    await page.locator('tr[data-user]', { hasText: email }).getByRole('button', { name: email }).click();
    await page.locator('.user-detail').getByRole('button', { name: 'Approve' }).click();
    await expect(page.getByRole('status')).toContainText(`Approved ${email}`);

    const signIn = await api(server.base, 'POST', '/auth/sign-in', { email, password: MEMBER_PASSWORD });
    expect(signIn.status).toBe(200);
    const context = await browser.newContext({ locale: 'en-US' });
    const theirs = await context.newPage();
    await openConsole(theirs, server, email, MEMBER_PASSWORD, String(signIn.json.token));
    await expect(theirs.getByRole('heading', { level: 1, name: 'Vault' })).toBeVisible();
    await context.close();
  } finally {
    server.stop();
  }
});

test('advanced filters, the detail panel, a remote sign-out and a delete', async ({ page }) => {
  const server = await startServer();
  try {
    const ana = await server.addUser('ana@example.com');
    await server.addUser('bob@example.com');
    await openConsole(page, server, ADMIN.email, ADMIN.password, server.admin);
    await go(page, '/admin/users');

    // API-ADMIN-USERS: the filters fold away until asked for.
    await page.locator('#filters-toggle').click();
    const filters = page.locator('.filters');
    await filters.getByLabel('Role').selectOption('user');
    await expect(page.locator('tr[data-user]', { hasText: 'ana@example.com' })).toBeVisible();
    await expect(page.locator('tr[data-user]', { hasText: 'bob@example.com' })).toBeVisible();
    await expect(page.locator('tr[data-user]', { hasText: ADMIN.email })).toHaveCount(0);

    // API-ADMIN-USER: the account, its session and its id.
    await page.getByRole('searchbox', { name: 'Search by email or name' }).fill('ana@example.com');
    await page.getByRole('button', { name: 'ana@example.com' }).click();
    const panel = page.locator('.user-detail');
    await expect(panel).toContainText('ana@example.com');
    await expect(panel).toContainText('Sessions');
    await expect(panel).toContainText(ana.id);

    // API-ADMIN-USER-SESSIONS-DELETE: the sign-up session stops at once.
    await panel.getByRole('button', { name: 'Sign out everywhere' }).click();
    await agree(page, 'Sign out everywhere');
    await expect(page.getByRole('status')).toContainText('Ended');
    expect((await api(server.base, 'GET', '/api/teams', undefined, ana.token)).status).toBe(401);

    // API-ADMIN-USER-DELETE: type the email, then the account is gone.
    await panel.locator('.danger-zone input').fill('ana@example.com');
    await panel.getByRole('button', { name: 'Delete account' }).click();
    await expect(page.getByRole('status')).toContainText('Deleted ana@example.com');
    expect((await api(server.base, 'GET', '/api/admin/users/' + ana.id, undefined, server.admin)).status).toBe(404);
  } finally {
    server.stop();
  }
});

test('bulk lock and the CSV export', async ({ page }) => {
  const server = await startServer();
  try {
    const ana = await server.addUser('ana@example.com');
    await server.addUser('bob@example.com');
    await openConsole(page, server, ADMIN.email, ADMIN.password, server.admin);
    await go(page, '/admin/users');

    // API-ADMIN-USERS-BULK: select two accounts, then lock both.
    await page.getByRole('checkbox', { name: 'Select ana@example.com' }).check();
    await page.getByRole('checkbox', { name: 'Select bob@example.com' }).check();
    await expect(page.locator('.bulk')).toContainText('2 selected');
    await page.locator('.bulk').getByRole('button', { name: 'Lock', exact: true }).click();
    await agree(page, 'Lock');
    await expect(page.getByRole('status')).toContainText('Done: 2');
    expect((await api(server.base, 'GET', '/api/teams', undefined, ana.token)).status).toBe(401);

    // Both moved to Locked.
    await page.getByRole('tab', { name: /Locked/ }).click();
    await expect(page.locator('tr[data-user]')).toHaveCount(2);

    // API-ADMIN-USERS-EXPORT: the locked accounts as CSV, from the toolbar,
    // with the filters still folded.
    const downloadPromise = page.waitForEvent('download');
    await page.getByRole('button', { name: 'Export CSV' }).click();
    const download = await downloadPromise;
    expect(download.suggestedFilename()).toMatch(/^users-\d{4}-\d{2}-\d{2}\.csv$/);
    const file = await download.path();
    expect(file).not.toBeNull();
    const csv = readFileSync(file as string, 'utf8');
    expect(csv).toContain('email,name,role,status');
    expect(csv).toContain('ana@example.com');
  } finally {
    server.stop();
  }
});
