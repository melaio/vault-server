// The e2e harness (SH3): a real vault-server on a temporary SQLite database,
// serving web/dist, and the steps that open the console in a browser the way a
// person does: a master password, the Go sign-in and connect pages, then the
// approval an approved app gives (a personal key wrapped for this browser,
// PUT /api/vault/keys with its deviceId).
import { spawn } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect } from '@playwright/test';
import type { Page } from '@playwright/test';
import { wrapFor } from '../test/helpers.ts';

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
  /** A new account through an admin's invite link: its session and id. */
  addUser(email: string, password?: string): Promise<{ token: string; id: string }>;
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
    async addUser(email, password = MEMBER_PASSWORD) {
      const inv = await api(base, 'POST', '/api/admin/invites', { email }, admin);
      if (inv.status !== 201) throw new Error(`invite ${email} = ${inv.status} ${JSON.stringify(inv.json)}`);
      const invite = new URL(String(inv.json.url)).searchParams.get('invite');
      const r = await api(base, 'POST', '/auth/sign-up', { invite, password });
      if (r.status !== 201) throw new Error(`sign-up ${email} = ${r.status} ${JSON.stringify(r.json)}`);
      return { token: String(r.json.token), id: String(r.json.user.id) };
    },
    stop,
  };
}

/** Opens the console in page as email: Go sign-in, then the console's Vault
 *  screen asks for the master password and the pairing, then the app's
 *  approval with session (that account's token). */
export async function openConsole(page: Page, server: Server, email: string, password: string, session: string): Promise<void> {
  // The homepage is the console: sign in with the Go pages first.
  await page.goto(server.base + '/auth/sign-in?next=/');
  await page.locator('#email').fill(email);
  await page.locator('#password').fill(password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  // The console's Vault screen asks for the master password, then to pair.
  const fields = page.locator('input[type="password"]');
  await fields.nth(0).fill(MASTER);
  await fields.nth(1).fill(MASTER);
  await page.getByRole('button', { name: 'Create the key' }).click();
  await page.getByRole('button', { name: 'Connect to Melaio' }).click();
  // The session is live: the Go page only asks to allow this browser.
  await page.locator('#allow').click();
  // Back from the connect page: the keys left memory with the page, so the
  // web vault asks for the master password again, then waits for approval.
  await expect(page.getByRole('heading', { name: 'Unlock' })).toBeVisible();
  await page.locator('input[type="password"]').fill(MASTER);
  await page.getByRole('button', { name: 'Unlock', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Waiting for approval' })).toBeVisible();
  // What an approved app does: wrap a personal key for this browser.
  const device = await page.evaluate(() => ({
    record: localStorage.getItem('melaio-vault:device'),
    id: localStorage.getItem('melaio-vault:deviceId'),
  }));
  const { publicKey } = JSON.parse(device.record ?? '{}') as { publicKey: string };
  const r = await api(server.base, 'PUT', '/api/vault/keys', {
    ownerKind: 'user',
    ownerId: 'me',
    deviceId: device.id,
    keyVersion: 1,
    wrappedKey: await wrapFor(crypto.getRandomValues(new Uint8Array(32)), publicKey),
  }, session);
  expect(r.status, JSON.stringify(r.json)).toBeLessThan(300);
  // The console is up at once now; wait for the vault itself to open.
  await expect(page.getByRole('heading', { level: 1, name: 'Vault' })).toBeVisible({ timeout: 15_000 });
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
  await expect(page).toHaveURL(new RegExp(`${href.replace(/\//g, '\\/')}$`));
}
