// SCR-VAULTWEB-SHARE (P126, US-P126.2.1): the page a share link opens,
// `<web vault>/s/<id>#<key>`. No account and nothing kept: the key after `#`
// is read once, taken out of the address bar at once, and lives in memory
// only; the server sees the link's id and its access code, never the key.
// Nothing is fetched until View is pressed: chat apps load links ahead to
// preview them, and that must not use up a view. Everything shown is text
// rendered by React; only an http or https site becomes a link.
// Format and API: the extension's specs/P126-link-chia-se-co-han/design.md.
// The same page as melaio-vault-web's: a self-hosted server answers its links
// as PUBLIC_URL/s/<id>#<key> (API-VAULT-SHARE-CREATE), so it opens them here.
import { useState } from 'react';
import type { ReactNode } from 'react';
import { t } from './i18n.ts';
import { ApiError, openShareLink } from './lib/api.ts';
import type { Fetch, OpenedShare } from './lib/api.ts';
import { openShare, parseShareUrl, shareSecrets } from './lib/sharelink.ts';
import type { ShareLink, SharePlain } from './lib/sharelink.ts';

const DEV = import.meta.env.DEV;
const MASK = '••••••••';
const SHARE_PATH = /^\/s\/[A-Za-z0-9_-]+\/?$/;

export interface Here { href: string; pathname: string; search: string; hash: string }
export interface AddressBar { replaceState(data: unknown, unused: string, url?: string | null): void }

/** AC1, AC3: null when this is not a share link's page. Otherwise the link,
 *  or null when the part after `#` is missing or damaged; the part after `#`
 *  leaves the address bar (and the history) as soon as it is read. */
export function takeShareLink(here: Here, bar: AddressBar): { link: ShareLink | null } | null {
  if (!SHARE_PATH.test(here.pathname)) return null;
  let link: ShareLink | null = null;
  try {
    link = parseShareUrl(here.href);
  } catch {
    link = null;
  }
  if (here.hash) bar.replaceState(null, '', here.pathname + here.search);
  return { link };
}

export type ShareState =
  | { state: 'ready' | 'busy' | 'gone' | 'incomplete' | 'later' }
  | { state: 'error'; message: string }
  | { state: 'open'; plain: SharePlain; viewsLeft?: number };

/** AC2, AC4: opens the link once. Every way a link can't be used (gone on
 *  the server, a wrong key, changed content) ends the same: `gone`. */
export async function openLink(link: ShareLink, base: string, fetcher?: Fetch): Promise<ShareState> {
  let access: string;
  try {
    ({ access } = await shareSecrets(link.key));
  } catch {
    return { state: 'gone' };
  }
  let res: OpenedShare;
  try {
    res = await openShareLink(base, link.id, access, fetcher);
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) return { state: 'gone' };
    if (e instanceof ApiError && e.status === 429) return { state: 'later' };
    return { state: 'error', message: e instanceof Error ? e.message : String(e) };
  }
  try {
    const plain = await openShare(link.key, res.ciphertext, res.nonce);
    return { state: 'open', plain, viewsLeft: res.viewsLeft };
  } catch {
    return { state: 'gone' };
  }
}

/** AC5: the site's address as a link only when it is http or https. */
export function safeHref(url: string | undefined): string | null {
  if (!url) return null;
  try {
    const u = new URL(url);
    return u.protocol === 'http:' || u.protocol === 'https:' ? u.href : null;
  } catch {
    return null;
  }
}

function Screen({ title, children }: { title: string; children: ReactNode }) {
  const id = 'SCR-VAULTWEB-SHARE';
  return (
    <main className="screen" {...(DEV ? { 'data-screen-id': id } : {})}>
      <p className="brand">Melaio Vault</p>
      <h1>{title}</h1>
      {children}
      {DEV ? <span className="screen-id">{id}</span> : null}
    </main>
  );
}

function Problem({ text }: { text: string }) {
  return text ? <p className="problem" role="alert">{text.charAt(0).toUpperCase() + text.slice(1)}</p> : null;
}

const copy = (value: string) => {
  void navigator.clipboard?.writeText(value).catch(() => undefined);
};

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="secret">
      <dt>{label}</dt>
      <dd>{children}</dd>
    </div>
  );
}

function Field({ label, value, secret = false, reveal = false, multiline = false }: {
  label: string;
  value: string;
  secret?: boolean;
  reveal?: boolean;
  multiline?: boolean;
}) {
  const [shown, setShown] = useState(reveal);
  const text = secret && !shown ? MASK : value;
  return (
    <Row label={label}>
      {multiline ? <pre>{text}</pre> : <code>{text}</code>}
      {secret ? <button type="button" onClick={() => setShown(!shown)}>{shown ? t('hide') : t('show')}</button> : null}
      <button type="button" onClick={() => copy(value)}>{t('copy')}</button>
    </Row>
  );
}

/** What the page shows in each state; `reveal` starts with the secrets shown (tests). */
export function ShareView({ view, onOpen, reveal = false }: { view: ShareState; onOpen: () => void; reveal?: boolean }) {
  if (view.state === 'open') {
    const { plain } = view;
    const href = safeHref(plain.url);
    return (
      <Screen title={plain.name || t('untitled')}>
        <dl className="secrets">
          {plain.url ? (
            <Row label={t('f_url')}>
              {href ? <a href={href} target="_blank" rel="noopener noreferrer">{plain.url}</a> : <span>{plain.url}</span>}
            </Row>
          ) : null}
          {plain.user ? <Field label={t('f_user')} value={plain.user} /> : null}
          {plain.clientId ? <Field label={t('f_clientId')} value={plain.clientId} /> : null}
          {plain.password ? <Field label={t('f_password')} value={plain.password} secret reveal={reveal} /> : null}
          {plain.text ? <Field label={t('f_text')} value={plain.text} secret reveal={reveal} multiline /> : null}
        </dl>
        <p className="help">{view.viewsLeft === 0 ? t('shareLastView') : t('shareKeepNothing')}</p>
      </Screen>
    );
  }
  if (view.state === 'gone' || view.state === 'incomplete') {
    return (
      <Screen title={t('shareGoneTitle')}>
        <p className="help">{t(view.state === 'gone' ? 'shareGone' : 'shareIncomplete')}</p>
        <p className="help">{t('shareAskSender')}</p>
      </Screen>
    );
  }
  const busy = view.state === 'busy';
  return (
    <Screen title={t('shareTitle')}>
      <p className="help">{t('shareHelp')}</p>
      <div className="actions">
        <button type="button" className="primary" disabled={busy} onClick={onOpen}>{busy ? t('shareOpening') : t('shareView')}</button>
      </div>
      {view.state === 'later' ? <Problem text={t('shareLater')} /> : null}
      {view.state === 'error' ? <Problem text={t('shareFailed', view.message)} /> : null}
    </Screen>
  );
}

/** AC1: the page of one link; it calls the server only when View is pressed. */
export function SharePage({ link, base = '', fetcher }: { link: ShareLink | null; base?: string; fetcher?: Fetch }) {
  const [view, setView] = useState<ShareState>(link ? { state: 'ready' } : { state: 'incomplete' });
  const open = async () => {
    if (!link || view.state === 'busy') return;
    setView({ state: 'busy' });
    setView(await openLink(link, base, fetcher));
  };
  return <ShareView view={view} onOpen={() => void open()} />;
}
