// The web vault on a real server (SCR-VAULTWEB-UNLOCK, -LIST): items sealed
// the way the extension seals them, opened in the browser with the master
// password. What the list shows, search, the vault chips, a secret shown and
// copied, Lock, a reload and the idle timeout locking it again; a deleted item
// stays out. The web vault reads only: writing is the extension's.
import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { accountWrap, sealRow } from '../test/helpers.ts';
import type { RowSpec } from '../test/helpers.ts';
import { newShareKey, sealShare } from '../src/lib/sharelink.ts';
import { api, MASTER, MEMBER_PASSWORD, openConsole, startServer, unlock } from './harness.ts';
import type { Server } from './harness.ts';

const MAIL: RowSpec = {
  id: 'e2e-mail-0001',
  name: 'Mail',
  updated: Date.now(),
  meta: { url: 'https://mail.example', user: 'ana@mail.example' },
  secrets: { password: 'pw-mail-123' },
  sealed: true,
};
const WIFI: RowSpec = { id: 'e2e-wifi-0001', kind: 'note', name: 'Office wifi', updated: Date.now(), secrets: { text: 'wifi-pass-456' }, sealed: true };
const GONE: RowSpec = { id: 'e2e-gone-0001', name: 'Old forum', updated: Date.now(), secrets: { password: 'pw-old' }, sealed: true };
const DEPLOY: RowSpec = { id: 'e2e-deploy-001', kind: 'api', name: 'Deploy key', updated: Date.now(), secrets: { key: 'dk-789' }, sealed: true };

/** A vault key for ownerKind/ownerId, wrapped for the account's keyring with its MAC. */
async function putKey(server: Server, session: string, accountId: string, ownerKind: 'user' | 'team', teamId = ''): Promise<Uint8Array> {
  const raw = crypto.getRandomValues(new Uint8Array(32));
  const w = await accountWrap(raw, ownerKind, ownerKind === 'user' ? accountId : teamId);
  const body = { ownerKind, ownerId: ownerKind === 'user' ? 'me' : teamId, keyVersion: 1, wrappedKey: w.wrappedKey, mac: w.mac };
  const r = await api(server.base, 'PUT', '/api/vault/keys', body, session);
  expect(r.status, `key ${ownerKind}: ${JSON.stringify(r.json)}`).toBeLessThan(300);
  return raw;
}

/** An item sealed as the extension seals it, written through the API. */
async function putRow(server: Server, session: string, raw: Uint8Array, row: RowSpec, teamId = ''): Promise<void> {
  const sealed = await sealRow(raw, teamId ? 'team' : 'user', teamId || 'me', row);
  const query = teamId ? `?scope=team&teamId=${encodeURIComponent(teamId)}` : '';
  const res = await fetch(`${server.base}/api/vault/entries/${row.id}${query}`, {
    method: 'PUT',
    headers: { 'content-type': 'application/json', authorization: `Bearer ${session}`, 'if-none-match': '*' },
    body: JSON.stringify({ kind: sealed.kind, meta: sealed.meta, ciphertext: sealed.ciphertext, nonce: sealed.nonce, keyVersion: 1 }),
  });
  expect(res.status, `put ${row.id}: ${await res.text()}`).toBe(200);
}

// The items, not the team settings rows (li.entry[data-team]) under them.
const ITEMS = '.entry:not([data-team])';
const names = (page: Page) => page.locator(`${ITEMS} .entry-name`);
const item = (page: Page, name: string) => page.locator(ITEMS, { hasText: name });

test('the personal vault: list, search, a secret shown and copied, Lock, reload and idle lock', async ({ page, context }) => {
  const server = await startServer();
  try {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: server.base });
    const email = 'reader@example.com';
    const user = await server.addUser(email);
    await openConsole(page, server, email, MEMBER_PASSWORD, user.token);
    const me = await api(server.base, 'GET', '/api/extension/me', undefined, user.token);
    const accountId = String(me.json.account?.id);

    const raw = await putKey(server, user.token, accountId, 'user');
    for (const row of [MAIL, WIFI, GONE]) await putRow(server, user.token, raw, row);
    // One item in the trash: the vault doesn't show it.
    expect((await api(server.base, 'DELETE', `/api/vault/entries/${GONE.id}`, undefined, user.token)).status).toBeLessThan(300);

    // Keys live in memory only: a reload asks for the master password again.
    await page.clock.install();
    await page.reload();
    await expect(page.getByRole('heading', { name: 'Unlock' })).toBeVisible();
    await unlock(page);
    // The order is the vault's: compare as a set.
    await expect.poll(async () => (await names(page).allInnerTexts()).sort(), { timeout: 15_000 }).toEqual(['Mail', 'Office wifi']);
    await expect(item(page, 'Mail').locator('.entry-sub')).toHaveText('ana@mail.example');
    await expect(page.getByText('Old forum')).toHaveCount(0);

    // Search.
    await page.getByRole('searchbox').fill('wif');
    await expect(names(page)).toHaveText(['Office wifi']);
    await page.getByRole('searchbox').fill('');
    await expect(names(page)).toHaveCount(2);

    // A secret: masked, shown on Show, copied as is.
    const mail = item(page, 'Mail');
    await mail.locator('.entry-head').click();
    await expect(mail.locator('code')).toHaveText('••••••••');
    await mail.getByRole('button', { name: 'Show' }).click();
    await expect(mail.locator('code')).toHaveText(MAIL.secrets!.password);
    await mail.getByRole('button', { name: 'Copy' }).click();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(MAIL.secrets!.password);

    // Lock: the list goes, a wrong master password is refused, the right one opens it.
    await page.getByRole('button', { name: 'Lock', exact: true }).first().click();
    await expect(page.getByRole('heading', { name: 'Unlock' })).toBeVisible();
    await expect(names(page)).toHaveCount(0);
    await page.locator('input[type="password"]').fill('not the master password');
    await page.getByRole('button', { name: 'Unlock', exact: true }).click();
    await expect(page.getByRole('alert')).toBeVisible();
    await page.locator('input[type="password"]').fill(MASTER);
    await page.getByRole('button', { name: 'Unlock', exact: true }).click();
    await expect(names(page)).toHaveCount(2);

    // Ten idle minutes lock it.
    await page.clock.fastForward('10:30');
    await expect(page.getByRole('heading', { name: 'Unlock' })).toBeVisible();
    await expect(names(page)).toHaveCount(0);
  } finally {
    server.stop();
  }
});

test('a team vault beside the personal one: the chips pick a vault, All vaults shows both with badges', async ({ page }) => {
  const server = await startServer();
  try {
    const email = 'owner@example.com';
    const user = await server.addUser(email);
    await openConsole(page, server, email, MEMBER_PASSWORD, user.token);
    const me = await api(server.base, 'GET', '/api/extension/me', undefined, user.token);
    const accountId = String(me.json.account?.id);
    const team = await api(server.base, 'POST', '/api/teams', { name: 'Ops' }, user.token);
    expect(team.status).toBe(201);
    const teamId = String(team.json.id);

    const personal = await putKey(server, user.token, accountId, 'user');
    await putRow(server, user.token, personal, MAIL);
    const ops = await putKey(server, user.token, accountId, 'team', teamId);
    await putRow(server, user.token, ops, DEPLOY, teamId);

    await page.reload();
    await unlock(page);
    await expect(names(page)).toHaveCount(2, { timeout: 15_000 });
    await expect(item(page, 'Deploy key').locator('.badge')).toHaveText('Ops');
    await expect(item(page, 'Mail').locator('.badge')).toHaveText('Personal');

    await page.getByRole('button', { name: 'Ops', exact: true }).click();
    await expect(names(page)).toHaveText(['Deploy key']);
    const deploy = item(page, 'Deploy key');
    await deploy.locator('.entry-head').click();
    await deploy.getByRole('button', { name: 'Show' }).click();
    await expect(deploy.locator('code')).toHaveText(DEPLOY.secrets!.key);

    await page.getByRole('button', { name: 'Personal', exact: true }).click();
    await expect(names(page)).toHaveText(['Mail']);
    await page.getByRole('button', { name: 'All vaults' }).click();
    await expect(names(page)).toHaveCount(2);
  } finally {
    server.stop();
  }
});

// P126: a share link of this server (PUBLIC_URL/s/<id>#<key>) opens on the
// server's own page, without an account, and only as many times as allowed.
test('a share link of this server opens without an account, once', async ({ browser }) => {
  const server = await startServer();
  try {
    const user = await server.addUser('sharer@example.com');
    const key = newShareKey();
    const plain = { v: 1, kind: 'login', name: 'Client server', url: 'https://example.com/login', user: 'alice@example.com', password: 'p@ss-share-1' } as const;
    const sealed = await sealShare(key, plain);
    const made = await api(server.base, 'POST', '/api/vault/shares', { ...sealed, expiresIn: 3600, maxViews: 1 }, user.token);
    expect(made.status, JSON.stringify(made.json)).toBe(201);
    const id = String(made.json.id);
    expect(String(made.json.url)).toMatch(new RegExp(`/s/${id}$`));

    // A fresh context: no session cookie, no extension.
    const context = await browser.newContext();
    const page = await context.newPage();
    await page.goto(`${server.base}/s/${id}#${key}`);
    await expect(page).not.toHaveURL(/\/auth\/sign-in/);
    await expect(page.getByRole('heading', { name: 'Someone shared an item with you' })).toBeVisible();
    // The key never stays in the address bar.
    expect(new URL(page.url()).hash).toBe('');
    await page.getByRole('button', { name: 'View', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Client server' })).toBeVisible();
    await expect(page.getByText('alice@example.com')).toBeVisible();
    await expect(page.getByText('p@ss-share-1')).toHaveCount(0);
    await page.getByRole('button', { name: 'Show', exact: true }).click();
    await expect(page.getByText('p@ss-share-1')).toBeVisible();

    // One view only: the same link is gone now.
    const again = await context.newPage();
    await again.goto(`${server.base}/s/${id}#${key}`);
    await again.getByRole('button', { name: 'View', exact: true }).click();
    await expect(again.getByRole('heading', { name: 'This link can’t be used' })).toBeVisible();

    // A link cut before the # says so, without asking the server.
    const cut = await context.newPage();
    await cut.goto(`${server.base}/s/${id}`);
    await expect(cut.getByText('The link is incomplete', { exact: false })).toBeVisible();
    await context.close();
  } finally {
    server.stop();
  }
});

test('a share link opened with the wrong key shows nothing and keeps its view', async ({ browser }) => {
  const server = await startServer();
  try {
    const user = await server.addUser('sharer2@example.com');
    const key = newShareKey();
    const sealed = await sealShare(key, { v: 1, kind: 'note', name: 'Door code', text: '4711' });
    const made = await api(server.base, 'POST', '/api/vault/shares', { ...sealed, expiresIn: 3600, maxViews: 1 }, user.token);
    expect(made.status, JSON.stringify(made.json)).toBe(201);
    const id = String(made.json.id);

    const context = await browser.newContext();
    const page = await context.newPage();
    await page.goto(`${server.base}/s/${id}#${newShareKey()}`);
    await page.getByRole('button', { name: 'View', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'This link can’t be used' })).toBeVisible();
    await expect(page.getByText('4711')).toHaveCount(0);

    // The wrong key's access token is refused, so the one view is still there.
    const right = await context.newPage();
    await right.goto(`${server.base}/s/${id}#${key}`);
    await right.getByRole('button', { name: 'View', exact: true }).click();
    await expect(right.getByRole('heading', { name: 'Door code' })).toBeVisible();
    await context.close();
  } finally {
    server.stop();
  }
});
