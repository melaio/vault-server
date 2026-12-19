// Accounts on a real server, through the Go pages a person uses
// (SCR-AUTH-SIGNUP, -VERIFY, -SIGNIN, -SIGNIN-CODE, -PASSWORD, -TWO-FACTOR,
// -FORGOT, -RESET): sign-up in each SIGNUP_MODE, the emailed code, the
// admin's approval, a password reset by email, a password change, two-step verification with an app code and a backup code,
// and sign-out.
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { api, MEMBER_PASSWORD, startServer } from './harness.ts';
import { startSmtp } from './mail.ts';
import { nextWindow, totp } from './totp.ts';

const NEW_PASSWORD = 'a new member password 9';

const session = async (page: Page) => (await page.context().cookies()).find((c) => c.name === 'melaio_session');

/** Signed in: the Go page sent the browser on, with a session cookie. */
async function expectSignedIn(page: Page): Promise<void> {
  await page.waitForURL((u) => !u.pathname.startsWith('/auth/'));
  expect(await session(page), 'the session cookie').toBeTruthy();
}

async function signIn(page: Page, base: string, email: string, password: string): Promise<void> {
  await page.goto(base + '/auth/sign-in');
  await page.locator('#email').fill(email);
  await page.locator('#password').fill(password);
  await page.getByRole('button', { name: 'Sign in' }).click();
}

async function signOut(page: Page, base: string): Promise<void> {
  await page.goto(base + '/auth/password');
  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page).toHaveURL(/\/auth\/sign-in/);
  expect(await session(page), 'the session cookie is gone').toBeFalsy();
}

test('invite mode: no sign-up without an invite; the invite link makes the account once', async ({ page, browser }) => {
  const server = await startServer();
  try {
    await page.goto(server.base + '/auth/sign-up');
    await expect(page.locator('main')).toContainText('Sign-up needs an invite from your admin.');
    await expect(page.locator('#password')).toHaveCount(0);

    const inv = await api(server.base, 'POST', '/api/admin/invites', { email: 'invited@example.com' }, server.admin);
    expect(inv.status).toBe(201);
    const link = String(inv.json.url);
    await page.goto(link);
    await expect(page.locator('main')).toContainText("You're invited as invited@example.com");
    // The invite fixes the email: there is no box for it.
    await expect(page.locator('#email')).toHaveCount(0);
    await page.locator('#name').fill('Invited Person');
    await page.locator('#password').fill(MEMBER_PASSWORD);
    await page.getByRole('button', { name: 'Create the account' }).click();
    await expectSignedIn(page);

    // The link works once.
    const other = await browser.newContext({ locale: 'en-US' });
    const again = await other.newPage();
    await again.goto(link);
    await expect(again.locator('main')).toContainText('Ask the admin of this server for a new invite link.');
    await other.close();

    await signOut(page, server.base);
    await signIn(page, server.base, 'invited@example.com', MEMBER_PASSWORD);
    await expectSignedIn(page);
  } finally {
    server.stop();
  }
});

test('open mode without email: the account is made and signed in at once', async ({ page }) => {
  const server = await startServer({ SIGNUP_MODE: 'open' });
  try {
    await page.goto(server.base + '/auth/sign-up');
    await page.locator('#email').fill('open@example.com');
    await page.locator('#password').fill(MEMBER_PASSWORD);
    await page.getByRole('button', { name: 'Create the account' }).click();
    await expectSignedIn(page);
  } finally {
    server.stop();
  }
});

test('open mode with email: the 6-digit code makes the account; a taken address gets no code', async ({ page }) => {
  const smtp = await startSmtp();
  const server = await startServer({ SIGNUP_MODE: 'open', SMTP_URL: smtp.url, SMTP_FROM: 'vault@example.com' });
  try {
    const email = 'mailed@example.com';
    await page.goto(server.base + '/auth/sign-up');
    await page.locator('#email').fill(email);
    await page.locator('#name').fill('Mailed Person');
    await page.locator('#password').fill(MEMBER_PASSWORD);
    await page.getByRole('button', { name: 'Create the account' }).click();
    await expect(page.getByRole('heading', { name: 'Check your email' })).toBeVisible();
    await expect(page.locator('main')).toContainText(email);
    const code = /account is (\d{6})/.exec((await smtp.next(email)).text)?.[1];
    expect(code, 'the code in the email').toBeTruthy();

    // A wrong code is refused and the page stays.
    await page.locator('#code').fill(code === '000000' ? '111111' : '000000');
    await page.getByRole('button', { name: 'Verify and create the account' }).click();
    await expect(page.locator('#error')).toBeVisible();
    expect(await session(page)).toBeFalsy();

    await page.locator('#code').fill(code as string);
    await page.getByRole('button', { name: 'Verify and create the account' }).click();
    await expectSignedIn(page);

    // The same address again: the same page, and the email says the account exists.
    await signOut(page, server.base);
    const since = smtp.mails.length;
    await page.goto(server.base + '/auth/sign-up');
    await page.locator('#email').fill(email);
    await page.locator('#password').fill(MEMBER_PASSWORD);
    await page.getByRole('button', { name: 'Create the account' }).click();
    await expect(page.getByRole('heading', { name: 'Check your email' })).toBeVisible();
    const second = await smtp.next(email, since);
    expect(second.text).not.toMatch(/account is \d{6}/);
  } finally {
    server.stop();
    smtp.stop();
  }
});

test('approve mode: the page waits, shows the approval, and the person signs in', async ({ page }) => {
  const server = await startServer({ SIGNUP_MODE: 'approve' });
  try {
    const email = 'waits@example.com';
    await page.goto(server.base + '/auth/sign-up');
    await page.locator('#email').fill(email);
    await page.locator('#password').fill(MEMBER_PASSWORD);
    await page.getByRole('button', { name: 'Create the account' }).click();
    await expect(page.locator('#pending')).toContainText('waiting for an admin to approve it');
    expect(await session(page)).toBeFalsy();

    // Not approved yet: no way in.
    const early = await api(server.base, 'POST', '/auth/sign-in', { email, password: MEMBER_PASSWORD });
    expect(early.status).not.toBe(200);

    const pending = await api(server.base, 'GET', `/api/admin/users?status=pending&q=${encodeURIComponent(email)}`, undefined, server.admin);
    const id = String(pending.json.users?.[0]?.id ?? '');
    expect(id, 'the pending account').not.toBe('');
    expect((await api(server.base, 'POST', `/api/admin/users/${id}/approve`, {}, server.admin)).status).toBeLessThan(300);

    // The page asks every 5 seconds, then offers the sign-in with the email filled in.
    await expect(page.locator('#approved')).toBeVisible({ timeout: 15_000 });
    await page.locator('#approved-signin').click();
    await expect(page.locator('#email')).toHaveValue(email);
    await page.locator('#password').fill(MEMBER_PASSWORD);
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expectSignedIn(page);
  } finally {
    server.stop();
  }
});

test('forgot password: the emailed link sets a new password once; an unknown address gets no email', async ({ page }) => {
  const smtp = await startSmtp();
  const server = await startServer({ SMTP_URL: smtp.url, SMTP_FROM: 'vault@example.com' });
  try {
    const email = 'forgets@example.com';
    await server.addUser(email, undefined, smtp);
    const signedUp = smtp.mails.length;
    await page.goto(server.base + '/auth/sign-in');
    await page.locator('#forgot').click();
    await expect(page.getByRole('heading', { name: 'Reset your password' })).toBeVisible();
    await page.locator('#email').fill(email);
    await page.getByRole('button', { name: 'Send the reset link' }).click();
    await expect(page.locator('#sent')).toContainText(email);
    const link = /(https?:\/\/\S+\/auth\/reset\?t=[\w-]+)/.exec((await smtp.next(email, signedUp)).text)?.[1];
    expect(link, 'the link in the email').toBeTruthy();

    // An address without an account: the same answer, no email.
    const since = smtp.mails.length;
    await page.goto(server.base + '/auth/forgot');
    await page.locator('#email').fill('nobody@example.com');
    await page.getByRole('button', { name: 'Send the reset link' }).click();
    await expect(page.locator('#sent')).toBeVisible();
    expect(smtp.mails.slice(since).some((m) => m.to.includes('nobody@example.com'))).toBe(false);

    await page.goto(link as string);
    await expect(page.getByRole('heading', { name: 'Set a new password' })).toBeVisible();
    await expect(page.locator('main')).toContainText(email);
    await page.locator('#password').fill(NEW_PASSWORD);
    await page.getByRole('button', { name: 'Set the new password' }).click();
    await expect(page.locator('#notice')).toContainText('Your password is changed.');
    await expect(page.locator('#email')).toHaveValue(email);

    // The link works once.
    await page.goto(link as string);
    await expect(page.locator('#error')).toContainText('expired or was already used');

    await signIn(page, server.base, email, MEMBER_PASSWORD);
    await expect(page.locator('#error')).toBeVisible();
    expect(await session(page)).toBeFalsy();
    await signIn(page, server.base, email, NEW_PASSWORD);
    await expectSignedIn(page);
  } finally {
    server.stop();
    smtp.stop();
  }
});

test('password change: the current one is asked, then only the new one signs in', async ({ page }) => {
  const server = await startServer();
  try {
    const email = 'changes@example.com';
    await server.addUser(email);
    await signIn(page, server.base, email, MEMBER_PASSWORD);
    await expectSignedIn(page);

    await page.goto(server.base + '/auth/password');
    await expect(page.locator('main')).toContainText(`Signed in as ${email}`);
    await page.locator('#current').fill('not the password at all');
    await page.locator('#password').fill(NEW_PASSWORD);
    await page.getByRole('button', { name: 'Change the password' }).click();
    await expect(page.locator('#error')).toBeVisible();

    await page.locator('#current').fill(MEMBER_PASSWORD);
    await page.locator('#password').fill(NEW_PASSWORD);
    await page.getByRole('button', { name: 'Change the password' }).click();
    await expect(page.locator('#notice')).toContainText('Your password is changed.');

    await signOut(page, server.base);
    await signIn(page, server.base, email, MEMBER_PASSWORD);
    await expect(page.locator('#error')).toBeVisible();
    expect(await session(page)).toBeFalsy();
    await signIn(page, server.base, email, NEW_PASSWORD);
    await expectSignedIn(page);
  } finally {
    server.stop();
  }
});

test('two-step verification: turn on with the app, sign in with a code and a backup code, turn off', async ({ page }) => {
  test.setTimeout(150_000);
  const server = await startServer();
  try {
    const email = 'twostep@example.com';
    await server.addUser(email);
    await signIn(page, server.base, email, MEMBER_PASSWORD);
    await expectSignedIn(page);

    // Set up: the password, then the key (shown in groups of four) and a code from it.
    await page.goto(server.base + '/auth/two-factor');
    await expect(page.locator('#state')).toContainText('off');
    await page.locator('#password').fill(MEMBER_PASSWORD);
    await page.getByRole('button', { name: 'Continue' }).click();
    await expect(page.getByRole('img', { name: 'QR code for your authenticator app' })).toBeVisible();
    const secret = await page.locator('input[name="secret"]').inputValue();
    expect(secret).toMatch(/^[A-Z2-7]{32}$/);
    expect((await page.locator('#key').textContent())?.replace(/\s/g, '')).toBe(secret);

    await page.locator('#code').fill(totp(secret) === '000000' ? '111111' : '000000');
    await page.getByRole('button', { name: 'Turn on' }).click();
    await expect(page.locator('#error')).toBeVisible();
    await expect(page.locator('#key')).toBeVisible();

    await page.locator('#code').fill(totp(secret));
    await page.getByRole('button', { name: 'Turn on' }).click();
    const codes = (await page.locator('#backup-codes li').allTextContents()).map((c) => c.trim());
    expect(codes).toHaveLength(10);
    for (const c of codes) expect(c).toMatch(/^[A-Za-z0-9]{4}(-[A-Za-z0-9]{4}){3}$/);
    await page.getByRole('link', { name: 'I saved them' }).click();
    await expect(page.locator('#state')).toContainText('on');

    // The password alone no longer signs in: the app's code does (a new one, each works once).
    await signOut(page, server.base);
    await nextWindow();
    await signIn(page, server.base, email, MEMBER_PASSWORD);
    await expect(page.getByRole('heading', { name: 'Enter your code' })).toBeVisible();
    expect(await session(page)).toBeFalsy();
    await page.locator('#code').fill(totp(secret));
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expectSignedIn(page);

    // A backup code works once.
    await signOut(page, server.base);
    await signIn(page, server.base, email, MEMBER_PASSWORD);
    await page.locator('#code').fill(codes[0]);
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expectSignedIn(page);
    await signOut(page, server.base);
    await signIn(page, server.base, email, MEMBER_PASSWORD);
    await page.locator('#code').fill(codes[0]);
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page.locator('#error')).toBeVisible();
    expect(await session(page)).toBeFalsy();

    // Turn it off: then the password alone signs in again.
    await signIn(page, server.base, email, MEMBER_PASSWORD);
    await page.locator('#code').fill(codes[1]);
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expectSignedIn(page);
    await page.goto(server.base + '/auth/two-factor');
    await page.locator('#password-off').fill(MEMBER_PASSWORD);
    await page.getByRole('button', { name: 'Turn off' }).click();
    await expect(page.locator('#state')).toContainText('off');
    await signOut(page, server.base);
    await signIn(page, server.base, email, MEMBER_PASSWORD);
    await expectSignedIn(page);
  } finally {
    server.stop();
  }
});
