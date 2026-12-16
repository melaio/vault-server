// US-SH3.4.1, two people on a real server: the owner makes a team and invites
// B, B accepts from their own console, the owner sees B waiting, removes B and
// is asked to rotate the key. Confirm (and B reading the team's items) is the
// extension's or Melaio One's (spec SH3, Decisions), so it isn't here.
import { expect, test } from '@playwright/test';
import { ADMIN, go, MEMBER_PASSWORD, openConsole, startServer } from './harness.ts';

test('create, invite, accept, see the member waiting, remove and the rotation notice', async ({ page, browser }) => {
  const server = await startServer();
  try {
    page.on('dialog', (d) => void d.accept());
    const bEmail = 'b@example.com';
    const b = await server.addUser(bEmail);

    // The owner makes Ops: no key yet, so the first-key notice shows.
    await openConsole(page, server, ADMIN.email, ADMIN.password, server.admin);
    await go(page, '/teams');
    await page.getByRole('textbox', { name: 'Team name' }).fill('Ops');
    await page.locator('#new-team').click();
    await expect(page.getByRole('status')).toContainText('Ops is ready');
    await page.locator('[data-team] button', { hasText: 'Ops' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Ops' })).toBeVisible();
    await expect(page.locator('#key-notice')).toContainText('no key yet');

    // Invite B.
    await page.getByRole('tab', { name: 'Invites' }).click();
    await page.getByRole('textbox', { name: 'Email' }).fill(bEmail);
    await page.getByRole('tabpanel').getByRole('button', { name: 'Invite' }).click();
    await expect(page.locator('[data-invite]', { hasText: bEmail })).toBeVisible();

    // B accepts from their own console.
    const context = await browser.newContext({ locale: 'en-US' });
    const bPage = await context.newPage();
    await openConsole(bPage, server, bEmail, MEMBER_PASSWORD, b.token);
    await go(bPage, '/teams');
    const invitation = bPage.locator('[data-invite]', { hasText: 'Ops' });
    await invitation.getByRole('button', { name: 'Accept' }).click();
    await expect(bPage.getByRole('status')).toContainText('You joined Ops');
    await expect(bPage.locator('[data-team]', { hasText: 'Ops' })).toContainText('Member');
    await context.close();

    // The owner sees B waiting for Confirm (B's console made B a vault), removes
    // B, and is asked to rotate.
    await page.getByRole('button', { name: /Back to the list/ }).click();
    await page.locator('[data-team] button', { hasText: 'Ops' }).click();
    const row = page.locator('tr[data-member]', { hasText: bEmail });
    await expect(row).toContainText('Waiting for Confirm');
    await row.getByRole('button', { name: 'Remove' }).click();
    await expect(page.getByRole('status')).toContainText(`${bEmail} was removed`);
    await expect(page.locator('tr[data-member]', { hasText: bEmail })).toHaveCount(0);
    await expect(page.locator('#key-notice')).toContainText('rotate its key');
  } finally {
    server.stop();
  }
});
