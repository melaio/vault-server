// The console (US-SH3.1.1): the open vault's frame, with a sidebar that
// follows the account's role and a URL per screen, and the screens that live
// only here. Each depends on its props only, so a test renders it to HTML.
// SCR-CONSOLE-SHELL, SCR-CONSOLE-DENIED, SCR-CONSOLE-NOTFOUND, SCR-ADMIN-LICENSE
import { useEffect, useState } from 'react';
import type { FormEvent, MouseEvent, ReactNode } from 'react';
import { lang, t } from './i18n.ts';
import type { Key, Lang } from './i18n.ts';
import type { LicenseSource, LicenseView } from './lib/admin.ts';
import { PATHS } from './lib/route.ts';
import type { Page, Route } from './lib/route.ts';

const DEV = import.meta.env.DEV;
const said = (e: unknown): string => (e instanceof Error ? e.message : String(e));

interface NavItem { page: Page; label: Key }

const MAIN: NavItem[] = [
  { page: 'vault', label: 'navVault' },
  { page: 'teams', label: 'navTeams' },
];
const ADMIN: NavItem[] = [
  { page: 'admin-users', label: 'navUsers' },
  { page: 'admin-teams', label: 'navAdminTeams' },
  { page: 'admin-license', label: 'navLicense' },
];

/** AC1: everyone gets Vault and Teams; admins also get the Admin group. */
export function navFor(admin: boolean): Page[] {
  return (admin ? [...MAIN, ...ADMIN] : MAIN).map((i) => i.page);
}

/** A console screen's panel, with its SCR id in a dev build. */
export function Panel({ id, title, wide = false, children }: { id: string; title: string; wide?: boolean; children: ReactNode }) {
  return (
    <section className={wide ? 'screen wide' : 'screen'} aria-labelledby={`${id}-title`} {...(DEV ? { 'data-screen-id': id } : {})}>
      <h1 id={`${id}-title`}>{title}</h1>
      {children}
      {DEV ? <span className="screen-id">{id}</span> : null}
    </section>
  );
}

export function Problem({ text }: { text: string }) {
  return text ? <p className="problem" role="alert">{text}</p> : null;
}

export function ConsoleShell({ route, admin, server, account, badges = {}, onGo, onLang, onLock, onSignOut, children }: {
  route: Route;
  admin: boolean;
  /** US-SH3.3.2 AC4: a count beside a sidebar item (the pending sign-ups). */
  badges?: Partial<Record<Page, number>>;
  server: string;
  account: string;
  onGo: (to: Page) => void;
  onLang: (to: Lang) => void;
  onLock: () => void;
  onSignOut: () => void;
  children: ReactNode;
}) {
  const link = (item: NavItem) => (
    <li key={item.page}>
      <a
        href={PATHS[item.page]}
        aria-current={route === item.page ? 'page' : undefined}
        onClick={(e: MouseEvent) => {
          if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
          e.preventDefault();
          onGo(item.page);
        }}
      >
        {t(item.label)}
        {badges[item.page] ? <span className="count">{badges[item.page]}</span> : null}
      </a>
    </li>
  );
  return (
    <div className="console" {...(DEV ? { 'data-screen-id': 'SCR-CONSOLE-SHELL' } : {})}>
      <header className="console-head">
        <span className="console-server">{server}</span>
        <span className="console-tools">
          {account ? <span className="who">{account}</span> : null}
          <label className="lang">
            <span className="sr-only">{t('language')}</span>
            <select value={lang()} onChange={(e) => onLang(e.target.value as Lang)}>
              <option value="en">English</option>
              <option value="vi">Tiếng Việt</option>
            </select>
          </label>
          <button type="button" onClick={onLock}>{t('lock')}</button>
          <button type="button" onClick={onSignOut}>{t('signOut')}</button>
        </span>
      </header>
      <nav className="console-nav" aria-label={t('navLabel')}>
        <div className="console-brand" aria-hidden="true">
          <img src="/logo.svg" alt="" width={26} height={26} />
          <span>Melaio Vault</span>
        </div>
        <ul>{MAIN.map(link)}</ul>
        {admin ? (
          <>
            <p className="nav-group" id="nav-admin">{t('navAdmin')}</p>
            <ul aria-labelledby="nav-admin">{ADMIN.map(link)}</ul>
          </>
        ) : null}
      </nav>
      <main className="console-main">{children}</main>
      {DEV ? <span className="screen-id">SCR-CONSOLE-SHELL</span> : null}
    </div>
  );
}

/** AC2: an /admin page opened by someone who isn't an admin. */
export function AdminsOnly({ onBack }: { onBack: () => void }) {
  return (
    <Panel id="SCR-CONSOLE-DENIED" title={t('adminsOnlyTitle')}>
      <p className="help">{t('adminsOnlyHelp')}</p>
      <button type="button" onClick={onBack}>{t('backToVault')}</button>
    </Panel>
  );
}

export function NotFound({ onBack }: { onBack: () => void }) {
  return (
    <Panel id="SCR-CONSOLE-NOTFOUND" title={t('notFoundTitle')}>
      <p className="help">{t('notFoundHelp')}</p>
      <button type="button" onClick={onBack}>{t('backToVault')}</button>
    </Panel>
  );
}

const SOURCE: Record<LicenseSource, Key> = { env: 'sourceEnv', admin: 'sourceAdmin', none: 'sourceNone' };

/** AC5: the plan, the seats in use and the limit, the expiry and the key's source. */
export function LicenseDetails({ view }: { view: LicenseView }) {
  return (
    <dl className="facts">
      <dt>{t('licensePlan')}</dt>
      <dd id="plan">{view.plan}</dd>
      <dt>{t('licenseSeats')}</dt>
      <dd id="seats">{t('licenseSeatsOf', String(view.used), String(view.seats))}</dd>
      {view.customer ? (
        <>
          <dt>{t('licenseCustomer')}</dt>
          <dd id="customer">{view.customer}</dd>
        </>
      ) : null}
      {view.licenseId ? (
        <>
          <dt>{t('licenseId')}</dt>
          <dd id="license-id">{view.licenseId}</dd>
        </>
      ) : null}
      <dt>{t('licenseExpires')}</dt>
      <dd id="expires">{view.expiresAt ? view.expiresAt.slice(0, 10) : t('licenseNever')}</dd>
      <dt>{t('licenseSource')}</dt>
      <dd id="source">{t(SOURCE[view.source] ?? 'sourceNone')}</dd>
    </dl>
  );
}

/** SCR-ADMIN-LICENSE (AC5): reads API-ADMIN-LICENSE-GET, saves with -PUT and
 *  removes with -DELETE; a key from LICENSE_KEY can't be changed here. */
export function LicenseScreen({ load, save, remove, ask = (text) => window.confirm(text), initial = null, edition }: {
  load: () => Promise<LicenseView>;
  save: (key: string) => Promise<LicenseView>;
  remove: () => Promise<LicenseView>;
  ask?: (text: string) => boolean;
  initial?: LicenseView | null;
  /** The build's edition (API-SERVER-INFO): only "ee" reads license keys. */
  edition?: string;
}) {
  const [view, setView] = useState<LicenseView | null>(initial);
  const [key, setKey] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  useEffect(() => {
    if (initial) return;
    let live = true;
    load().then(
      (v) => live && setView(v),
      (e) => live && setProblem(said(e)),
    );
    return () => {
      live = false;
    };
    // Once, when the screen opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const change = async (work: () => Promise<LicenseView>) => {
    setBusy(true);
    setProblem('');
    try {
      setView(await work());
      setKey('');
    } catch (e) {
      setProblem(said(e));
    } finally {
      setBusy(false);
    }
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const k = key.trim();
    if (k) void change(() => save(k));
  };
  return (
    <Panel id="SCR-ADMIN-LICENSE" title={t('licenseTitle')}>
      {view ? <LicenseDetails view={view} /> : problem ? null : <p className="help">{t('loading')}</p>}
      {view?.grace ? <p className="note" id="warning">{t('licenseGrace')}</p> : null}
      {view && view.used >= view.seats ? <p className="note">{t('licenseFull')}</p> : null}
      {edition === 'core' ? (
        <>
          <p className="note" id="core-note">
            {t('licenseCoreNote')}{' '}
            <a href={`https://melaio.com/${lang()}/melaio-vault/self-host`} target="_blank" rel="noopener noreferrer">
              {t('licenseCoreMore')}
            </a>
          </p>
          {view?.source === 'admin' ? (
            <div className="actions">
              <button
                type="button"
                className="danger"
                disabled={busy}
                onClick={() => {
                  if (ask(t('licenseRemoveAsk'))) void change(remove);
                }}
              >
                {t('licenseRemove')}
              </button>
            </div>
          ) : null}
        </>
      ) : view?.source === 'env' ? (
        <p className="note" id="env-note">{t('licenseEnvNote')}</p>
      ) : view ? (
        <form className="form" onSubmit={submit}>
          <label>
            {t('licenseKey')}
            <textarea value={key} rows={3} spellCheck={false} autoComplete="off" onChange={(e) => setKey(e.target.value)} />
          </label>
          <div className="actions">
            <button type="submit" className="primary" disabled={busy || !key.trim()}>{t('licenseSave')}</button>
            {view.source === 'admin' ? (
              <button
                type="button"
                className="danger"
                disabled={busy}
                onClick={() => {
                  if (ask(t('licenseRemoveAsk'))) void change(remove);
                }}
              >
                {t('licenseRemove')}
              </button>
            ) : null}
          </div>
        </form>
      ) : null}
      <Problem text={problem} />
    </Panel>
  );
}
