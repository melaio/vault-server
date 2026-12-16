// US-P126.2.1 — the page a share link opens (SCR-VAULTWEB-SHARE), rendered
// to HTML against a fake server, no browser.
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest';
import { setLang, t } from '../src/i18n.ts';
import type { Key, Lang } from '../src/i18n.ts';
import type { Fetch } from '../src/lib/api.ts';
import { newShareKey, sealShare, shareSecrets } from '../src/lib/sharelink.ts';
import type { SharePlain } from '../src/lib/sharelink.ts';
import { SharePage, ShareView, openLink, safeHref, takeShareLink } from '../src/share.tsx';

const here = dirname(fileURLToPath(import.meta.url));
const source = (p: string) => readFileSync(join(here, '..', p), 'utf8');
const noop = () => undefined;
const MASK = '••••••••';
const ID = 'AbC_-12';

const login: SharePlain = {
  v: 1,
  kind: 'login',
  name: 'GitHub',
  url: 'https://github.com/login',
  user: 'me@example.com',
  password: 'hunter2-Secret!',
};

interface Call { url: string; init?: RequestInit }
function server(reply: (call: Call) => Response) {
  const calls: Call[] = [];
  const fetcher: Fetch = async (url, init) => {
    const call = { url, init };
    calls.push(call);
    return reply(call);
  };
  return { calls, fetcher };
}
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json' } });
const where = (path: string, hash = '', search = '', host = 'https://vault.melaio.com') =>
  ({ href: `${host}${path}${search}${hash}`, pathname: path, search, hash });
const button = (label: string, flags = '') => new RegExp(`<button[^>]*>${label}</button>`, flags);

let key: string;
let sealed: { ciphertext: string; nonce: string };
beforeAll(async () => {
  key = newShareKey();
  const s = await sealShare(key, login);
  sealed = { ciphertext: s.ciphertext, nonce: s.nonce };
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});
const opened = () => server(() => json({ ...sealed, expiresAt: '2026-12-17T00:00:00Z', viewsLeft: 0 }));

describe('AC1 — the page shows View; nothing is fetched or counted before it is pressed', () => {
  test('a link opened signed out: View, no call, nothing of the item', () => {
    const { calls, fetcher } = opened();
    const html = renderToStaticMarkup(<SharePage link={{ id: ID, key }} fetcher={fetcher} />);
    expect(html).toContain('data-screen-id="SCR-VAULTWEB-SHARE"');
    expect(html).toMatch(button(t('shareView')));
    expect(html).not.toContain(login.name);
    expect(html).not.toContain(login.password!);
    expect(calls).toHaveLength(0);
  });

  test('reading the link calls nothing', () => {
    const f = vi.fn();
    vi.stubGlobal('fetch', f);
    expect(takeShareLink(where(`/s/${ID}`, `#${key}`), { replaceState: noop })).toEqual({ link: { id: ID, key } });
    expect(f).not.toHaveBeenCalled();
  });

  test('only the button opens it: the page runs no effect and makes no vault', () => {
    expect(source('src/share.tsx')).not.toMatch(/useEffect|useLayoutEffect|WebVault/);
  });

  test('pressing View makes exactly one call', async () => {
    const { calls, fetcher } = opened();
    await openLink({ id: ID, key }, '', fetcher);
    expect(calls).toHaveLength(1);
  });
});

describe('AC2 — View shows the name, site, user and the password hidden, with Show and Copy', () => {
  test('opening gives back the item', async () => {
    const { fetcher } = opened();
    expect(await openLink({ id: ID, key }, '', fetcher)).toEqual({ state: 'open', plain: login, viewsLeft: 0 });
  });

  test('the opened item: password hidden, Show and Copy', () => {
    const html = renderToStaticMarkup(<ShareView view={{ state: 'open', plain: login }} onOpen={noop} />);
    for (const s of [login.name, login.url!, login.user!, t('f_url'), t('f_user'), t('f_password'), MASK]) {
      expect(html).toContain(s);
    }
    expect(html).not.toContain(login.password!);
    expect(html).toMatch(button(t('show')));
    expect(html.match(button(t('copy'), 'g'))).toHaveLength(2); // user and password
  });

  test('Show shows the password', () => {
    const html = renderToStaticMarkup(<ShareView view={{ state: 'open', plain: login }} onOpen={noop} reveal />);
    expect(html).toContain(login.password!);
    expect(html).toMatch(button(t('hide')));
  });

  test('an API item and a note', () => {
    const api: SharePlain = { v: 1, kind: 'api', name: 'Stripe', url: 'https://api.stripe.com', clientId: 'cli_123', password: 'sk_live_x' };
    const a = renderToStaticMarkup(<ShareView view={{ state: 'open', plain: api }} onOpen={noop} />);
    expect(a).toContain(t('f_clientId'));
    expect(a).toContain('cli_123');
    expect(a).not.toContain('sk_live_x');
    const note: SharePlain = { v: 1, kind: 'note', name: 'Wi-Fi', text: 'pass: abc123' };
    expect(renderToStaticMarkup(<ShareView view={{ state: 'open', plain: note }} onOpen={noop} />)).not.toContain('abc123');
    expect(renderToStaticMarkup(<ShareView view={{ state: 'open', plain: note }} onOpen={noop} reveal />)).toContain('pass: abc123');
  });
});

describe('AC3 — the key leaves the address bar at once and is in no request', () => {
  test('read, then taken out of the address bar', () => {
    const replaced: unknown[] = [];
    const got = takeShareLink(where(`/s/${ID}`, `#${key}`, '?ref=chat'), { replaceState: (_d, _u, url) => replaced.push(url) });
    expect(got).toEqual({ link: { id: ID, key } });
    expect(replaced).toEqual([`/s/${ID}?ref=chat`]);
  });

  test('a damaged key is taken out too', () => {
    const replaced: unknown[] = [];
    expect(takeShareLink(where(`/s/${ID}`, '#abc'), { replaceState: (_d, _u, url) => replaced.push(url) })).toEqual({ link: null });
    expect(replaced).toEqual([`/s/${ID}`]);
  });

  test('other pages are not share links and are left alone', () => {
    const replaced: unknown[] = [];
    for (const p of ['/', '/vault', '/s/', '/s/a/b']) {
      expect(takeShareLink(where(p, `#${key}`), { replaceState: (_d, _u, url) => replaced.push(url) })).toBeNull();
    }
    expect(replaced).toEqual([]);
  });

  test('the one request carries the id and the access code, never the key', async () => {
    const { calls, fetcher } = opened();
    await openLink({ id: ID, key }, '', fetcher);
    expect(calls).toHaveLength(1);
    const [{ url, init }] = calls;
    expect(url).toBe(`/api/vault/shares/${ID}/open`);
    expect(init?.method).toBe('POST');
    const access = (await shareSecrets(key)).access;
    expect(access).not.toBe(key);
    expect(JSON.parse(String(init?.body))).toEqual({ access });
    expect(init?.credentials).toBe('omit');
    expect(init?.referrerPolicy).toBe('no-referrer');
    expect(Object.keys((init?.headers ?? {}) as Record<string, string>).map((h) => h.toLowerCase())).not.toContain('authorization');
    expect(JSON.stringify(calls)).not.toContain(key);
  });

  test('a link that fails sends the key nowhere either', async () => {
    const { calls, fetcher } = server(() => json({ error: "this link can't be opened" }, 404));
    await openLink({ id: ID, key }, '', fetcher);
    expect(JSON.stringify(calls)).not.toContain(key);
  });

  test('the page sends no referrer', () => {
    expect(source('index.html')).toContain('<meta name="referrer" content="no-referrer" />');
  });
});

describe('AC4 — a link that no longer works: one message, ask the sender', () => {
  test.each([
    ['a 404 from the server', () => json({ error: "this link can't be opened" }, 404)],
    ['a 404 page from a server without the route', () => new Response('<!doctype html>Not found', { status: 404 })],
  ])('%s is gone', async (_what, reply) => {
    const { fetcher } = server(reply);
    expect(await openLink({ id: ID, key }, '', fetcher)).toEqual({ state: 'gone' });
  });

  test('a wrong key or changed content is gone too', async () => {
    const { fetcher } = opened();
    expect(await openLink({ id: ID, key: newShareKey() }, '', fetcher)).toEqual({ state: 'gone' });
    const flipped = (sealed.ciphertext[0] === 'A' ? 'B' : 'A') + sealed.ciphertext.slice(1);
    const changed = server(() => json({ ...sealed, ciphertext: flipped }));
    expect(await openLink({ id: ID, key }, '', changed.fetcher)).toEqual({ state: 'gone' });
  });

  test('one message, with the hint to ask the sender', () => {
    const html = renderToStaticMarkup(<ShareView view={{ state: 'gone' }} onOpen={noop} />);
    expect(html).toContain(t('shareGone'));
    expect(html).toContain(t('shareAskSender'));
    expect(html).not.toContain("can't be opened");
    expect(html).not.toMatch(button(t('shareView')));
  });

  test('an incomplete link says so, asks the sender and calls nothing', () => {
    const { calls, fetcher } = opened();
    const html = renderToStaticMarkup(<SharePage link={null} fetcher={fetcher} />);
    expect(html).toContain(t('shareIncomplete'));
    expect(html).toContain(t('shareAskSender'));
    expect(calls).toHaveLength(0);
  });

  test('too many tries or no network keep View to try again', async () => {
    expect(await openLink({ id: ID, key }, '', server(() => json({ error: 'too many requests' }, 429)).fetcher)).toEqual({ state: 'later' });
    const offline: Fetch = async () => {
      throw new TypeError('Failed to fetch');
    };
    expect(await openLink({ id: ID, key }, '', offline)).toEqual({ state: 'error', message: 'Failed to fetch' });
    const html = renderToStaticMarkup(<ShareView view={{ state: 'later' }} onOpen={noop} />);
    expect(html).toContain(t('shareLater'));
    expect(html).toMatch(button(t('shareView')));
  });
});

describe('AC5 — the site is a link only for http and https; everything shows as text', () => {
  test('safeHref', () => {
    expect(safeHref('https://github.com/login')).toBe('https://github.com/login');
    expect(safeHref('http://intranet.local:8080/x')).toBe('http://intranet.local:8080/x');
    for (const u of ['javascript:alert(1)', 'JavaScript:alert(1)', ' javascript:alert(1)', 'data:text/html,<script>alert(1)</script>',
      'vbscript:x', 'file:///etc/passwd', 'ftp://example.com', 'github.com/login', '', undefined]) {
      expect(safeHref(u)).toBeNull();
    }
  });

  test('an <a> only for http and https, opened with noopener', () => {
    const ok = renderToStaticMarkup(<ShareView view={{ state: 'open', plain: login }} onOpen={noop} />);
    expect(ok).toMatch(/<a href="https:\/\/github.com\/login" target="_blank" rel="noopener noreferrer">/);
    for (const url of ['javascript:alert(1)', 'data:text/html,x', 'file:///etc/passwd', 'github.com']) {
      const html = renderToStaticMarkup(<ShareView view={{ state: 'open', plain: { ...login, url } }} onOpen={noop} />);
      expect(html).not.toContain('<a ');
      expect(html).toContain(t('f_url'));
    }
  });

  test('HTML in the item is shown as text, not run', () => {
    const evil: SharePlain = { v: 1, kind: 'note', name: '<img src=x onerror=alert(1)>', text: '<script>alert(1)</script><b>x</b>' };
    const html = renderToStaticMarkup(<ShareView view={{ state: 'open', plain: evil }} onOpen={noop} reveal />);
    expect(html).toContain('&lt;img src=x onerror=alert(1)&gt;');
    expect(html).toContain('&lt;script&gt;');
    expect(html).not.toMatch(/<img|<script|<b>/);
    const user = renderToStaticMarkup(<ShareView view={{ state: 'open', plain: { ...login, user: '<b>x</b>' } }} onOpen={noop} />);
    expect(user).not.toContain('<b>');
  });

  test('the page sets no raw HTML', () => {
    expect(source('src/share.tsx')).not.toMatch(/dangerouslySetInnerHTML|innerHTML|outerHTML|insertAdjacentHTML/);
  });
});

describe('AC6 — nothing goes to localStorage, sessionStorage or IndexedDB', () => {
  test('reading, opening and showing a link touches no storage', async () => {
    const touched: string[] = [];
    const trap = (name: string) =>
      new Proxy({}, {
        get: (_t, p) => {
          touched.push(`${name}.${String(p)}`);
          throw new Error(`${name} touched`);
        },
        set: (_t, p) => {
          touched.push(`${name}.${String(p)}=`);
          return true;
        },
      });
    vi.stubGlobal('localStorage', trap('localStorage'));
    vi.stubGlobal('sessionStorage', trap('sessionStorage'));
    vi.stubGlobal('indexedDB', trap('indexedDB'));
    const taken = takeShareLink(where(`/s/${ID}`, `#${key}`), { replaceState: noop });
    const { fetcher } = opened();
    renderToStaticMarkup(<SharePage link={taken!.link} fetcher={fetcher} />);
    const view = await openLink(taken!.link!, '', fetcher);
    expect(view.state).toBe('open');
    renderToStaticMarkup(<ShareView view={view} onOpen={noop} reveal />);
    expect(touched).toEqual([]);
  });

  test('the page\'s code names no storage', () => {
    for (const f of ['src/share.tsx', 'src/lib/sharelink.ts', 'src/lib/api.ts', 'src/lib/b64.ts', 'src/i18n.ts']) {
      expect(source(f)).not.toMatch(/localStorage|sessionStorage|indexedDB|IndexedDB|caches\./);
    }
  });

  test('main.tsx opens a share link before any vault or store is made', () => {
    const src = source('src/main.tsx');
    const share = src.indexOf('takeShareLink(window.location');
    const orElse = src.indexOf('} else {', share);
    expect(share).toBeGreaterThan(-1);
    expect(orElse).toBeGreaterThan(share);
    for (const s of ['new WebVault(', 'window.localStorage', 'window.sessionStorage']) expect(src.indexOf(s)).toBeGreaterThan(orElse);
  });
});

const SHARE_KEYS: Key[] = ['shareTitle', 'shareHelp', 'shareView', 'shareOpening', 'shareGoneTitle', 'shareGone', 'shareIncomplete',
  'shareAskSender', 'shareLater', 'shareFailed', 'shareKeepNothing', 'shareLastView', 'f_url', 'f_user', 'f_clientId'];

describe('AC7 — English and Vietnamese; the same page on vault.melaio.com and a self-hosted server', () => {
  test('every word of the page in both languages', () => {
    const words = (l: Lang): Record<string, string> => {
      setLang(l);
      return Object.fromEntries(SHARE_KEYS.map((k) => [k, t(k)]));
    };
    const viet = words('vi');
    const en = words('en');
    for (const k of SHARE_KEYS) {
      expect(en[k]).toBeTruthy();
      expect(viet[k]).toBeTruthy();
    }
    expect(en.shareView).toBe('View');
    expect(viet.shareView).toBe('Xem');
    expect(SHARE_KEYS.filter((k) => en[k] === viet[k])).toEqual(['f_clientId']);
  });

  test('a Vietnamese browser gets Vietnamese', async () => {
    vi.stubGlobal('navigator', { language: 'vi-VN' });
    vi.resetModules();
    const fresh = await import('../src/i18n.ts');
    expect(fresh.t('shareView')).toBe('Xem');
    expect(fresh.t('shareAskSender')).toBe('Hãy hỏi người gửi một link mới.');
  });

  test('the request goes to the origin the page is served from, or VITE_API_BASE', async () => {
    const same = opened();
    await openLink({ id: ID, key }, '', same.fetcher);
    expect(same.calls[0].url).toBe(`/api/vault/shares/${ID}/open`);
    const other = opened();
    await openLink({ id: ID, key }, 'https://vault.example.com', other.fetcher);
    expect(other.calls[0].url).toBe(`https://vault.example.com/api/vault/shares/${ID}/open`);
  });

  test('the link is read the same on vault.melaio.com and a self-hosted server', () => {
    for (const host of ['https://vault.melaio.com', 'https://vault.acme.internal:8443']) {
      expect(takeShareLink(where(`/s/${ID}`, `#${key}`, '', host), { replaceState: noop })).toEqual({ link: { id: ID, key } });
    }
  });
});
