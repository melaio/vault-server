// SCR-ADMIN-FEATURES: the toggles, their loading and error states, saving one
// at a time, and both languages.
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, test } from 'vitest';
import { changeFeature, FeaturesScreen } from '../src/adminfeatures.tsx';
import { lang, setLang, t } from '../src/i18n.ts';
import { AdminApi, FEATURES } from '../src/lib/admin.ts';
import type { FeatureFlags, FeaturesAdminApi } from '../src/lib/admin.ts';
import { ApiError } from '../src/lib/api.ts';

const esc = (s: string) => s.replace(/'/g, '&#x27;');
const ON: FeatureFlags = { sshSync: true, dbSync: true, teams: true, shareLinks: true, extensionPairing: true };
const never: FeaturesAdminApi = {
  features: () => new Promise(() => undefined),
  setFeatures: () => new Promise(() => undefined),
};

describe('SCR-ADMIN-FEATURES — what it shows', () => {
  test('a switch with a description per feature, on or off as the server says', () => {
    const html = renderToStaticMarkup(<FeaturesScreen api={never} initial={{ flags: { ...ON, teams: false } }} />);
    expect(html.match(/role="switch"/g)).toHaveLength(FEATURES.length);
    expect(html.match(/checked=""/g)).toHaveLength(FEATURES.length - 1);
    for (const f of FEATURES) expect(html).toContain(`data-feature="${f}"`);
    const teams = html.slice(html.indexOf('data-feature="teams"'), html.indexOf('data-feature="shareLinks"'));
    expect(teams).not.toContain('checked=""');
    expect(teams).toContain(esc(t('featureTeams')));
    expect(teams).toContain(esc(t('featureTeamsHelp')));
  });

  test('loading, then an error with a way to try again', () => {
    const loading = renderToStaticMarkup(<FeaturesScreen api={never} />);
    expect(loading).toContain(t('loading'));
    expect(loading).not.toContain('role="switch"');
    const failed = renderToStaticMarkup(<FeaturesScreen api={never} initial={{ problem: 'failed to fetch' }} />);
    expect(failed).toContain('Failed to fetch');
    expect(failed).toContain(esc(t('retry')));
    expect(failed).not.toContain(t('loading'));
  });
});

describe('SCR-ADMIN-FEATURES — saving', () => {
  test('one feature is sent, and the server’s answer is shown', async () => {
    const sent: unknown[] = [];
    const after = { ...ON, sshSync: false, dbSync: false };
    const api: FeaturesAdminApi = {
      ...never,
      setFeatures: async (patch) => {
        sent.push(patch);
        return after;
      },
    };
    expect(await changeFeature(api, ON, 'sshSync', false)).toEqual({ flags: after, problem: '' });
    expect(sent).toEqual([{ sshSync: false }]);
  });

  test('a refusal keeps the flags and says why', async () => {
    const api: FeaturesAdminApi = {
      ...never,
      setFeatures: async () => {
        throw new ApiError(403, 'only an admin can do that');
      },
    };
    expect(await changeFeature(api, ON, 'teams', false)).toEqual({ flags: ON, problem: 'only an admin can do that' });
  });

  test('AdminApi calls API-ADMIN-FEATURES-GET and -PUT', async () => {
    const calls: { url: string; method: string; body: unknown }[] = [];
    const api = new AdminApi('https://vault.example.com', 'mld_x', async (url, init) => {
      calls.push({ url, method: init?.method ?? 'GET', body: init?.body ?? null });
      return new Response(JSON.stringify(ON), { status: 200, headers: { 'content-type': 'application/json' } });
    });
    expect(await api.features()).toEqual(ON);
    expect(await api.setFeatures({ shareLinks: false })).toEqual(ON);
    expect(calls).toEqual([
      { url: 'https://vault.example.com/api/admin/features', method: 'GET', body: null },
      { url: 'https://vault.example.com/api/admin/features', method: 'PUT', body: '{"shareLinks":false}' },
    ]);
  });
});

describe('SCR-ADMIN-FEATURES — English and Vietnamese', () => {
  const before = lang();
  afterEach(() => setLang(before));

  test('the words follow the language', () => {
    setLang('en');
    const en = renderToStaticMarkup(<FeaturesScreen api={never} initial={{ flags: ON }} />);
    expect(en).toContain('Browser extension pairing');
    setLang('vi');
    const vi = renderToStaticMarkup(<FeaturesScreen api={never} initial={{ flags: ON }} />);
    expect(vi).toContain('Kết nối extension trình duyệt');
    expect(vi).not.toContain('Browser extension pairing');
  });
});
