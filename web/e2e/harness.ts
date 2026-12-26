// The e2e harness (SH3): a real vault-server on a temporary SQLite database,
// serving web/dist, and the steps that open the console in a browser the way a
// person does: the account's keyring (sealed with the master password, as the
// extension makes it), the Go sign-in and connect pages, then the account's
// master password.
import { spawn } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect } from '@playwright/test';
import type { Page } from '@playwright/test';
import { sealedKeyring } from '../test/helpers.ts';
import type { Smtp } from './mail.ts';

export const ROOT = fileURLToPath(new URL('../..', import.meta.url));
export const BIN = join(ROOT, '.e2e', 'vault-server');
export const ADMIN = { email: 'admin@example.com', password: 'the admin password 7' };
export const MEMBER_PASSWORD = 'a member password 3';
export const MASTER = 'a master password 1';

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type Json = Record<string, any>;

function freePort(): Promise<number> {
  return new Promise((ok, fail) => {
    const s = createServer();
    s.listen(0, '127.0.0.1', () => {
      const a = s.address();
      s.close(() => (a && typeof a === 'object' ? ok(a.port) : fail(new Error('no free port'))));
    });
  });
}

/** A JSON call to the server, as a script would make it (no Origin). */
export async function api(base: string, method: string, path: string, body?: unknown, token?: string): Promise<{ status: number; json: Json }> {
  const res = await fetch(base + path, {
    method,
    headers: {
      ...(body !== undefined ? { 'content-type': 'application/json' } : {}),
      ...(token ? { authorization: `Bearer ${token}` } : {}),
    },
    body: body !== undefined ? JSON.stringify(body) : undefined,
    redirect: 'manual',
  });
  const text = await res.text();
  let json: Json = {};
  try {
    json = JSON.parse(text) as Json;
  } catch {
    // Not JSON.
  }
  return { status: res.status, json };
}

export interface Server {
  base: string;
  /** The first admin's session token. */
  admin: string;
  /** A new account through an admin's invite link: its session and id. With
   *  SMTP on, the server mails a code first: pass the mailbox to enter it. */
  addUser(email: string, password?: string, mail?: Smtp): Promise<{ token: string; id: string }>;
  stop(): void;
}

export async function startServer(env: Record<string, string> = {}): Promise<Server> {
  const port = await freePort();
  const dir = mkdtempSync(join(tmpdir(), 'melaio-e2e-'));
  const base = `http://127.0.0.1:${port}`;
  const child = spawn(BIN, [], {
    env: {
      PATH: process.env.PATH ?? '',
      HOME: process.env.HOME ?? '',
      DATABASE_URL: `sqlite://${join(dir, 'vault.db')}`,
      LISTEN_ADDR: `127.0.0.1:${port}`,
      PUBLIC_URL: base,
      WEB_DIR: join(ROOT, 'web', 'dist'),
      ...env,
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  const stop = () => {
    child.kill('SIGTERM');
    rmSync(dir, { recursive: true, force: true });
  };
  let log = '';
  const setupToken = await new Promise<string>((ok, fail) => {
    const timer = setTimeout(() => fail(new Error(`no setup token in the log:\n${log}`)), 20_000);
    const read = (b: Buffer) => {
      log += b.toString();
      const m = /setup_token=(\S+)/.exec(log);
      if (m) {
        clearTimeout(timer);
        ok(m[1]);
      }
    };
    child.stdout?.on('data', read);
    child.stderr?.on('data', read);
    child.on('exit', (code) => {
      clearTimeout(timer);
      fail(new Error(`vault-server exited (${code}):\n${log}`));
    });
  });
  // The token is logged before the listener is up: try until it answers.
  let admin = '';
  for (let i = 0; i < 100 && !admin; i++) {
    try {
      const r = await api(base, 'POST', '/setup', { token: setupToken, email: ADMIN.email, password: ADMIN.password });
      if (r.status !== 201) throw new Error(`setup = ${r.status} ${JSON.stringify(r.json)}`);
      admin = String(r.json.token);
    } catch (e) {
      if (e instanceof Error && e.message.startsWith('setup =')) {
        stop();
        throw e;
      }
      await new Promise((r) => setTimeout(r, 100));
    }
  }
  if (!admin) {
    stop();
    throw new Error(`vault-server never answered:\n${log}`);
  }
  return {
    base,
    admin,
    async addUser(email, password = MEMBER_PASSWORD, mail) {
      const inv = await api(base, 'POST', '/api/admin/invites', { email }, admin);
      if (inv.status !== 201) throw new Error(`invite ${email} = ${inv.status} ${JSON.stringify(inv.json)}`);
      const invite = new URL(String(inv.json.url)).searchParams.get('invite');
      const since = mail?.mails.length ?? 0;
      let r = await api(base, 'POST', '/auth/sign-up', { invite, password });
      // With SMTP the account is made only after the mailed code (API-AUTH-SIGNUP-VERIFY).
      if (r.status === 202 && r.json.otp) {
        if (!mail) throw new Error(`sign-up ${email} wants the mailed code: pass the Smtp to addUser`);
        const code = /account is (\d{6})/.exec((await mail.next(email, since)).text)?.[1];
        if (!code) throw new Error(`no sign-up code in the email to ${email}`);
        r = await api(base, 'POST', '/auth/sign-up/verify', { id: r.json.id, code });
      }
      if (r.status !== 201) throw new Error(`sign-up ${email} = ${r.status} ${JSON.stringify(r.json)}`);
      return { token: String(r.json.token), id: String(r.json.user.id) };
    },
    stop,
  };
}

/** Opens the console in page as email: the account gets a keyring sealed with
 *  MASTER (as the extension makes it), then the console's Connect and the Go
 *  connect page, and the account's master password opens the vault. */
export async function openConsole(page: Page, server: Server, email: string, password: string, session: string): Promise<void> {
  // The account's keyring first: the web vault opens it with MASTER.
  const me = await api(server.base, 'GET', '/api/extension/me', undefined, session);
  const accountId = String(me.json.account?.id ?? '');
  expect(accountId, 'the account id').not.toBe('');
  const ring = await sealedKeyring(MASTER, accountId);
  expect((await api(server.base, 'PUT', '/api/vault/keyring', ring, session)).status).toBeLessThan(300);
  // The homepage is the console: sign in with the Go pages first.
  await page.goto(server.base + '/auth/sign-in?next=/');
  await page.locator('#email').fill(email);
  await page.locator('#password').fill(password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  // The console asks to connect this browser. Signed in already, the Go page
  // only asks to allow it; else it asks the password first.
  await page.getByRole('button', { name: 'Connect to Melaio' }).click();
  const allow = page.getByRole('button', { name: 'Allow', exact: true });
  const asked = page.locator('#password');
  await expect(allow.or(asked).first()).toBeVisible();
  if (await asked.isVisible()) await asked.fill(password);
  await allow.click();
  // Back from the connect page: the account's master password opens the vault.
  await expect(page.getByRole('heading', { name: 'Unlock' })).toBeVisible();
  await page.locator('input[type="password"]').fill(MASTER);
  await page.getByRole('button', { name: 'Unlock', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Vault' })).toBeVisible({ timeout: 15_000 });
}

/** Answers the console's confirm dialog with its confirm button, by name. */
export async function agree(page: Page, name: string): Promise<void> {
  await page.getByRole('alertdialog').getByRole('button', { name, exact: true }).click();
}

/** After a reload the keys are gone from memory: unlock again. */
export async function unlock(page: Page): Promise<void> {
  await page.locator('input[type="password"]').fill(MASTER);
  await page.getByRole('button', { name: 'Unlock', exact: true }).click();
  await expect(page.locator('.console')).toBeVisible();
}

/** Goes to a console screen through the sidebar (no reload). */
export async function go(page: Page, href: string): Promise<void> {
  await page.locator(`nav a[href="${href}"]`).click();
  // A screen may add its own filters as a query (/admin/users?status=active).
  await expect(page).toHaveURL(new RegExp(`${href.replace(/\//g, '\\/')}(\\?.*)?$`));
}
