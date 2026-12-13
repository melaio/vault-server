// US-SH3.2.2: invite, lock and unlock someone on a real server; US-SH3.3.2
// AC5: after Approve the person signs in and opens their vault.
import { expect, test } from '@playwright/test';
import { ADMIN, api, go, MEMBER_PASSWORD, openConsole, startServer } from './harness.ts';

test('invite through the dialog, then lock and unlock the new account', async ({ page }) => {
  const server = await startServer();
  try {
    page.on('dialog', (d) => void d.accept());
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

    // The new account is active; Lock asks, then its token stops working.
    await page.getByRole('searchbox', { name: 'Search by email or name' }).fill('new@example.com');
    const row = page.locator('tr[data-user]', { hasText: 'new@example.com' });
    await row.getByRole('button', { name: 'Lock' }).click();
    await expect(row).toHaveCount(0);
    expect((await api(server.base, 'GET', '/api/teams', undefined, String(joined.json.token))).status).toBe(401);

    // Locked tab: Unlock gives the seat back and the account comes back.
    await page.getByRole('tab', { name: /Locked/ }).click();
    await page.locator('tr[data-user]', { hasText: 'new@example.com' }).getByRole('button', { name: 'Unlock' }).click();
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
    await page.locator('tr[data-user]', { hasText: email }).getByRole('button', { name: 'Approve' }).click();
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
