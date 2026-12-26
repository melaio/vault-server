// SCR-ADMIN-ACTIVITY: read-only server activity log built from vault_audit and
// team_audit. Metadata only, never secrets or keys.
// Calls API-ADMIN-ACTIVITY.
import { useCallback, useEffect, useRef, useState } from 'react';
import { Panel, Problem } from './console.tsx';
import { lang, t } from './i18n.ts';
import type { ActivityAdminApi, ActivityEvent, ActivityPage, ActivityQuery, ActivitySource } from './lib/admin.ts';

const said = (e: unknown): string => (e instanceof Error ? e.message : String(e));

export interface ActivityFilters {
  source: ActivitySource;
  actor: string;
  action: string;
  q: string;
  from: string;
  to: string;
}

export const NO_ACTIVITY_FILTERS: ActivityFilters = {
  source: 'all',
  actor: '',
  action: '',
  q: '',
  from: '',
  to: '',
};

export function hasActivityFilters(f: ActivityFilters): boolean {
  return f.source !== 'all' || Boolean(f.actor.trim() || f.action.trim() || f.q.trim() || f.from || f.to);
}

/** The query API-ADMIN-ACTIVITY takes for these filters and optional cursor. */
export function activityFiltersQuery(f: ActivityFilters, cursor?: string): ActivityQuery {
  return {
    source: f.source !== 'all' ? f.source : undefined,
    actor: f.actor.trim() || undefined,
    action: f.action.trim() || undefined,
    q: f.q.trim() || undefined,
    from: f.from || undefined,
    to: f.to || undefined,
    cursor,
  };
}

export interface ActivityLoadResult {
  events: ActivityEvent[];
  next: string | null;
  total: number | null;
  problem: string;
}

/** Fetches one page of API-ADMIN-ACTIVITY, appending to prev when cursor is set. */
export async function loadActivityPage(
  api: ActivityAdminApi,
  filters: ActivityFilters,
  prev: ActivityEvent[] = [],
  cursor?: string,
): Promise<ActivityLoadResult> {
  try {
    const page = await api.activity(activityFiltersQuery(filters, cursor));
    const list = page.events ?? [];
    return {
      events: cursor ? [...prev, ...list] : list,
      next: page.next ?? null,
      total: typeof page.total === 'number' ? page.total : null,
      problem: '',
    };
  } catch (e) {
    return {
      events: prev,
      next: cursor ?? null,
      total: null,
      problem: said(e),
    };
  }
}

/** Formats an ISO timestamp in local readable time, falling back to raw text. */
export function formatActivityTime(iso: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  try {
    return d.toLocaleString(lang() === 'vi' ? 'vi-VN' : undefined, {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
  } catch {
    return iso.slice(0, 19).replace('T', ' ');
  }
}

export interface ActorDisplay {
  primary: string;
  secondary?: string;
  mono?: boolean;
  muted?: boolean;
}

/** Actor display: email/name, fallback to actorId, else system/deleted user. */
export function actorLabel(ev: ActivityEvent): ActorDisplay {
  if (ev.actorEmail && ev.actorName && ev.actorName !== ev.actorEmail) {
    return { primary: ev.actorEmail, secondary: ev.actorName };
  }
  if (ev.actorEmail) return { primary: ev.actorEmail };
  if (ev.actorName) return { primary: ev.actorName };
  if (ev.actorId) return { primary: ev.actorId, mono: true };
  return { primary: t('activityActorSystem'), muted: true };
}

export interface ActivityDetailItem {
  label: string;
  value: string;
  mono?: boolean;
}

/** Metadata details shown in the Details column; empty fields are skipped. */
export function activityDetails(ev: ActivityEvent): ActivityDetailItem[] {
  const out: ActivityDetailItem[] = [];
  if (ev.teamName) {
    out.push({ label: t('activityDetailTeam'), value: ev.teamName });
  } else if (ev.teamId) {
    out.push({ label: t('activityDetailTeam'), value: ev.teamId, mono: true });
  }
  if (ev.target) {
    out.push({ label: t('activityDetailTarget'), value: ev.target });
  }
  if (ev.entryId) {
    out.push({ label: t('activityDetailEntry'), value: ev.entryId, mono: true });
  }
  if (ev.ownerKind === 'user' && ev.ownerId && ev.ownerId !== ev.actorId) {
    out.push({ label: t('activityDetailOwner'), value: ev.ownerId, mono: true });
  }
  if (ev.actorDeviceId) {
    out.push({ label: t('activityDetailDevice'), value: ev.actorDeviceId, mono: true });
  }
  if (ev.targetDeviceId) {
    out.push({ label: t('activityDetailTargetDevice'), value: ev.targetDeviceId, mono: true });
  }
  if (ev.ip) {
    out.push({ label: t('activityDetailIp'), value: ev.ip, mono: true });
  }
  return out;
}

export function ActivityTable({ events }: { events: ActivityEvent[] }) {
  if (!events.length) return null;
  return (
    <table className="users">
      <thead>
        <tr>
          <th scope="col">{t('colTime')}</th>
          <th scope="col">{t('colActor')}</th>
          <th scope="col">{t('colAction')}</th>
          <th scope="col">{t('colSource')}</th>
          <th scope="col">{t('colDetails')}</th>
        </tr>
      </thead>
      <tbody>
        {events.map((ev) => {
          const actor = actorLabel(ev);
          const details = activityDetails(ev);
          return (
            <tr key={`${ev.source}:${ev.id}`} data-activity={`${ev.source}:${ev.id}`}>
              <td className="activity-time" data-label={t('colTime')}>
                <time dateTime={ev.at} title={ev.at}>{formatActivityTime(ev.at)}</time>
              </td>
              <td data-label={t('colActor')}>
                <span className="activity-actor">
                  {actor.mono ? (
                    <code>{actor.primary}</code>
                  ) : actor.muted ? (
                    <span className="muted">{actor.primary}</span>
                  ) : (
                    <span>{actor.primary}</span>
                  )}
                  {actor.secondary ? <span className="muted">{actor.secondary}</span> : null}
                </span>
              </td>
              <td data-label={t('colAction')}>
                <code>{ev.action}</code>
              </td>
              <td data-label={t('colSource')}>
                <span className={ev.source === 'vault' ? 'pill ok' : 'pill'}>
                  {t(ev.source === 'vault' ? 'activitySourceVault' : 'activitySourceTeam')}
                </span>
              </td>
              <td data-label={t('colDetails')}>
                {details.length ? (
                  <span className="activity-details">
                    {details.map((d) => (
                      <span key={`${d.label}:${d.value}`} className="activity-detail">
                        <span className="activity-detail-key">{d.label}:</span>{' '}
                        {d.mono ? <code>{d.value}</code> : <span>{d.value}</span>}
                      </span>
                    ))}
                  </span>
                ) : (
                  <span className="muted">—</span>
                )}
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

export function ActivityScreen({ api, initial }: {
  api: ActivityAdminApi;
  /** Tests: what the screen shows without calling the API. */
  initial?: {
    page?: ActivityPage;
    filters?: ActivityFilters;
    loading?: boolean;
    problem?: string;
  };
}) {
  const seeded = useRef(initial !== undefined);
  const apiRef = useRef(api);
  apiRef.current = api;
  const reqId = useRef(0);
  const [filters, setFilters] = useState<ActivityFilters>(initial?.filters ?? NO_ACTIVITY_FILTERS);
  const [events, setEvents] = useState<ActivityEvent[]>(initial?.page?.events ?? []);
  const [next, setNext] = useState<string | null>(initial?.page?.next ?? null);
  const [total, setTotal] = useState<number | null>(
    typeof initial?.page?.total === 'number' ? initial.page.total : null,
  );
  const [loading, setLoading] = useState(initial?.loading ?? false);
  const [problem, setProblem] = useState(initial?.problem ?? '');
  const [failedCursor, setFailedCursor] = useState<string | undefined>(undefined);

  const load = useCallback(
    async (cursor?: string) => {
      const id = ++reqId.current;
      setLoading(true);
      setProblem('');
      try {
        const page = await apiRef.current.activity(activityFiltersQuery(filters, cursor));
        if (reqId.current !== id) return;
        const list = page.events ?? [];
        setEvents((old) => (cursor ? [...old, ...list] : list));
        setNext(page.next ?? null);
        setTotal(typeof page.total === 'number' ? page.total : null);
        setFailedCursor(undefined);
      } catch (e) {
        if (reqId.current !== id) return;
        setProblem(said(e));
        setFailedCursor(cursor);
      } finally {
        if (reqId.current === id) setLoading(false);
      }
    },
    [filters],
  );

  const first = useRef(true);
  useEffect(() => {
    if (first.current && seeded.current) {
      first.current = false;
      return;
    }
    first.current = false;
    const debounced = Boolean(filters.q || filters.actor || filters.action);
    const timer = window.setTimeout(() => void load(), debounced ? 250 : 0);
    return () => window.clearTimeout(timer);
  }, [load, filters.q, filters.actor, filters.action]);

  const filtered = hasActivityFilters(filters);

  return (
    <Panel id="SCR-ADMIN-ACTIVITY" title={t('activityTitle')} wide>
      <p className="help">{t('activityHelp')}</p>
      <div className="toolbar">
        <input
          type="search"
          className="search"
          aria-label={t('activitySearch')}
          placeholder={t('activitySearch')}
          value={filters.q}
          onChange={(e) => setFilters((f) => ({ ...f, q: e.target.value }))}
        />
        <button
          type="button"
          disabled={!filtered}
          onClick={() => setFilters(NO_ACTIVITY_FILTERS)}
        >
          {t('clearFilters')}
        </button>
      </div>
      <div className="filters" id="activity-filters">
        <label>
          {t('activityFilterSource')}
          <select
            value={filters.source}
            onChange={(e) => setFilters((f) => ({ ...f, source: e.target.value as ActivitySource }))}
          >
            <option value="all">{t('activitySourceAll')}</option>
            <option value="vault">{t('activitySourceVault')}</option>
            <option value="team">{t('activitySourceTeam')}</option>
          </select>
        </label>
        <label>
          {t('activityFilterActor')}
          <input
            type="text"
            placeholder={t('activityFilterActorPlaceholder')}
            value={filters.actor}
            onChange={(e) => setFilters((f) => ({ ...f, actor: e.target.value }))}
          />
        </label>
        <label>
          {t('activityFilterAction')}
          <input
            type="text"
            placeholder={t('activityFilterActionPlaceholder')}
            value={filters.action}
            onChange={(e) => setFilters((f) => ({ ...f, action: e.target.value }))}
          />
        </label>
        <label>
          {t('activityFilterFrom')}
          <input
            type="date"
            value={filters.from}
            onChange={(e) => setFilters((f) => ({ ...f, from: e.target.value }))}
          />
        </label>
        <label>
          {t('activityFilterTo')}
          <input
            type="date"
            value={filters.to}
            onChange={(e) => setFilters((f) => ({ ...f, to: e.target.value }))}
          />
        </label>
      </div>
      <ActivityTable events={events} />
      {events.length === 0 && !loading && !problem ? (
        <p className="help">{t(filtered ? 'activityEmptyFiltered' : 'activityEmpty')}</p>
      ) : null}
      {loading ? <p className="help">{t('loading')}</p> : null}
      {total !== null && events.length > 0 ? (
        <p className="help">{t('activityTotal', String(total), String(events.length))}</p>
      ) : null}
      {problem ? (
        <>
          <Problem text={problem} />
          <div className="actions">
            <button type="button" disabled={loading} onClick={() => void load(failedCursor)}>
              {t('retry')}
            </button>
          </div>
        </>
      ) : null}
      {next && !problem ? (
        <div className="more">
          <button type="button" disabled={loading} onClick={() => void load(next)}>
            {t('loadMore')}
          </button>
        </div>
      ) : null}
    </Panel>
  );
}
