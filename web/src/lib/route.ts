// The console's light router (US-SH3.1.1 AC3): one URL per screen, kept in
// the address bar with the History API, so a reload or a link opens the same
// screen once the vault is open.
import { useCallback, useEffect, useState } from 'react';

export type Route = 'vault' | 'teams' | 'admin-users' | 'admin-teams' | 'admin-activity' | 'admin-features' | 'admin-license' | 'unknown';
export type Page = Exclude<Route, 'unknown'>;

export const PATHS: Record<Page, string> = {
  vault: '/vault',
  teams: '/teams',
  'admin-users': '/admin/users',
  'admin-teams': '/admin/teams',
  'admin-activity': '/admin/activity',
  'admin-features': '/admin/features',
  'admin-license': '/admin/license',
};

/** The link a team invitation's email carries (melaio.com's path):
 *  /{locale}/account/teams/invite?token=…; the Teams screen accepts it. */
export const INVITE_PATH = /^\/[a-z]{2}\/account\/teams\/invite\/?$/;

/** Where a browser with no session goes from path: sign in, or sign up when
 *  it follows a team invitation (the person invited has no account yet). */
export function authPath(path: string): string {
  return INVITE_PATH.test(path) ? '/auth/sign-up' : '/auth/sign-in';
}

/** The query of that link: where to come back to, and the invitation's token
 *  when the browser followed one, so sign-up makes the account for its email. */
export function authQuery(path: string, search: string): string {
  const q = new URLSearchParams({ next: path + search });
  const token = INVITE_PATH.test(path) ? new URLSearchParams(search).get('token') : null;
  if (token) q.set('team', token);
  return q.toString();
}

/** The screen of a path; '/' is the vault. */
export function routeOf(path: string): Route {
  if (INVITE_PATH.test(path)) return 'teams';
  const p = path.replace(/\/+$/, '') || '/';
  if (p === '/') return 'vault';
  for (const [route, at] of Object.entries(PATHS)) {
    if (at === p) return route as Page;
  }
  return 'unknown';
}

export const isAdminRoute = (route: Route): boolean => route.startsWith('admin-');

/** The current screen and a way to go to another, with Back and Forward. */
export function useRoute(): [Route, (to: Page) => void] {
  const [path, setPath] = useState(() => window.location.pathname);
  useEffect(() => {
    const back = () => setPath(window.location.pathname);
    window.addEventListener('popstate', back);
    return () => window.removeEventListener('popstate', back);
  }, []);
  const go = useCallback((to: Page) => {
    const next = PATHS[to];
    if (window.location.pathname !== next) window.history.pushState(null, '', next);
    setPath(next);
    window.scrollTo(0, 0);
  }, []);
  return [routeOf(path), go];
}
