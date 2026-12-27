// SCR-ADMIN-FEATURES: the server's feature toggles, each saved as it is
// switched. The server enforces them; turning one off deletes nothing.
// Calls API-ADMIN-FEATURES-GET, API-ADMIN-FEATURES-PUT.
import { useCallback, useEffect, useState } from 'react';
import { Panel, Problem } from './console.tsx';
import { t } from './i18n.ts';
import type { Key } from './i18n.ts';
import { FEATURES } from './lib/admin.ts';
import type { Feature, FeatureFlags, FeaturesAdminApi } from './lib/admin.ts';

const said = (e: unknown): string => (e instanceof Error ? e.message : String(e));

const LABEL: Record<Feature, Key> = {
  sshSync: 'featureSshSync',
  dbSync: 'featureDbSync',
  teams: 'featureTeams',
  shareLinks: 'featureShareLinks',
  extensionPairing: 'featureExtensionPairing',
};
const HELP: Record<Feature, Key> = {
  sshSync: 'featureSshSyncHelp',
  dbSync: 'featureDbSyncHelp',
  teams: 'featureTeamsHelp',
  shareLinks: 'featureShareLinksHelp',
  extensionPairing: 'featureExtensionPairingHelp',
};

export interface FeatureChange { flags: FeatureFlags; problem: string }

/** Switches one feature: the server's flags after it, or the flags as they
 *  were and the server's words when it refuses. */
export async function changeFeature(api: FeaturesAdminApi, flags: FeatureFlags, feature: Feature, on: boolean): Promise<FeatureChange> {
  try {
    return { flags: await api.setFeatures({ [feature]: on }), problem: '' };
  } catch (e) {
    return { flags, problem: said(e) };
  }
}

export function FeaturesScreen({ api, initial }: {
  api: FeaturesAdminApi;
  /** Tests: what the screen shows without calling the API. */
  initial?: { flags?: FeatureFlags; problem?: string };
}) {
  const [flags, setFlags] = useState<FeatureFlags | null>(initial?.flags ?? null);
  const [saving, setSaving] = useState<Feature | null>(null);
  const [saved, setSaved] = useState(false);
  const [problem, setProblem] = useState(initial?.problem ?? '');

  const load = useCallback(() => {
    setProblem('');
    api.features().then(setFlags, (e) => setProblem(said(e)));
  }, [api]);
  useEffect(() => {
    if (!initial) load();
  }, [initial, load]);

  const change = async (feature: Feature, on: boolean) => {
    if (!flags) return;
    setSaving(feature);
    setSaved(false);
    setProblem('');
    const res = await changeFeature(api, flags, feature, on);
    setFlags(res.flags);
    setProblem(res.problem);
    setSaved(!res.problem);
    setSaving(null);
  };

  return (
    <Panel id="SCR-ADMIN-FEATURES" title={t('featuresTitle')}>
      <p className="help">{t('featuresHelp')}</p>
      {flags ? (
        <ul className="features" aria-busy={saving !== null}>
          {FEATURES.map((f) => (
            <li key={f} data-feature={f}>
              <label>
                <input
                  type="checkbox"
                  role="switch"
                  aria-describedby={`feature-${f}-help`}
                  // The one being saved already shows its new state.
                  checked={saving === f ? !flags[f] : flags[f]}
                  disabled={saving !== null}
                  onChange={(e) => void change(f, e.target.checked)}
                />
                {t(LABEL[f])}
              </label>
              <p className="help" id={`feature-${f}-help`}>{t(HELP[f])}</p>
            </li>
          ))}
        </ul>
      ) : problem ? (
        <button type="button" onClick={load}>{t('retry')}</button>
      ) : (
        <p className="help">{t('loading')}</p>
      )}
      <p className="help" role="status">{saving ? t('featuresSaving') : saved ? t('featuresSaved') : ''}</p>
      <Problem text={problem} />
    </Panel>
  );
}
