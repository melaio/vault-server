// The console's calls (US-SH3.1.1): the server's info and, for an admin, the
// /api/admin routes, with this browser's device token (the server takes an
// admin's device token there).
import { ConsoleHttp } from './api.ts';
import type { Fetch } from './api.ts';

/** API-SERVER-INFO: the seats only show for an admin. */
export interface ServerInfo {
  selfHosted?: boolean;
  edition?: string;
  version?: string;
  signupMode?: string;
  /** ORG_NAME; "" when unset. */
  orgName?: string;
  /** The feature toggles; a server before them sends none (all on). */
  features?: FeatureFlags;
  plan?: string;
  seats?: number;
  used?: number;
  inviteBlocked?: boolean;
  grace?: boolean;
  expiresAt?: string | null;
}

export type LicenseSource = 'env' | 'admin' | 'none';

/** API-ADMIN-LICENSE-GET / -PUT / -DELETE. */
export interface LicenseView {
  plan: string;
  seats: number;
  used: number;
  licenseId?: string;
  customer?: string;
  expiresAt?: string;
  grace: boolean;
  source: LicenseSource;
}

export type UserStatus = 'active' | 'pending' | 'locked';
export type UserCounts = Record<UserStatus, number>;
export type UserSort = 'email' | 'name' | 'created' | 'lastSeen' | 'devices' | 'teams';
export type SortDir = 'asc' | 'desc';
export type BulkAction = 'lock' | 'unlock' | 'approve' | 'reject' | 'role';

/** An account as API-ADMIN-USERS lists it. */
export interface AdminUser {
  id: string;
  email: string;
  name: string;
  role: 'admin' | 'user';
  status: UserStatus;
  createdAt: string;
  lastSeenAt: string | null;
  lastIp?: string;
  devices: number;
  teams: number;
}

export interface UserPage { users: AdminUser[]; next?: string; total?: number; counts: UserCounts }
export interface UserQuery {
  status?: UserStatus;
  q?: string;
  cursor?: string;
  role?: 'admin' | 'user';
  team?: string;
  from?: string;
  to?: string;
  sort?: UserSort;
  dir?: SortDir;
  limit?: number;
}

/** One account with its browsers, live sessions and teams (API-ADMIN-USER). */
export interface AdminDevice {
  id: string;
  name: string;
  kind: string;
  fingerprint: string;
  createdAt: string;
  lastUsedAt: string | null;
  approvedAt: string | null;
}
export interface AdminSession {
  id: string;
  ip: string;
  userAgent: string;
  createdAt: string;
  updatedAt: string;
  expiresAt: string;
}
export interface AdminTeamRef { id: string; name: string; role: TeamRole }
export interface AdminUserDetail { user: AdminUser; devices: AdminDevice[]; sessions: AdminSession[]; teams: AdminTeamRef[] }

/** API-ADMIN-USERS-BULK's answer: what went and what didn't. */
export interface BulkResult { ok: boolean; done: number; failed: { id: string; error: string }[] }

/** A live invite link (API-ADMIN-INVITES); email is '' for anyone. */
export interface InviteRow { id: string; email: string; expiresAt: string; createdAt: string }

/** API-ADMIN-INVITE's answer. */
export interface NewInvite { id: string; email: string; expiresAt: string; url: string; mailed: boolean }

/** What SCR-ADMIN-USERS calls (US-SH3.2.2); AdminApi in the app, a fake in tests. */
export interface UsersApi {
  serverInfo(): Promise<ServerInfo>;
  users(q: UserQuery): Promise<UserPage>;
  user(id: string): Promise<AdminUserDetail>;
  setRole(id: string, role: 'admin' | 'user'): Promise<unknown>;
  lock(id: string): Promise<unknown>;
  unlock(id: string): Promise<unknown>;
  approve(id: string): Promise<{ mailed?: boolean }>;
  reject(id: string): Promise<unknown>;
  deleteUser(id: string): Promise<unknown>;
  endSessions(id: string): Promise<{ ended: number }>;
  endSession(userId: string, sessionId: string): Promise<unknown>;
  revokeDevice(userId: string, deviceId: string): Promise<unknown>;
  bulk(action: BulkAction, ids: string[], role?: 'admin' | 'user'): Promise<BulkResult>;
  exportCsv(q: UserQuery): Promise<Blob>;
  invites(): Promise<InviteRow[]>;
  invite(email: string): Promise<NewInvite>;
  revokeInvite(id: string): Promise<unknown>;
  /** The teams of the team filter; a fake may leave it out. */
  teams?(): Promise<AdminTeam[]>;
}

export type TeamRole = 'owner' | 'admin' | 'member';
export type MemberStatus = 'confirmed' | 'pending' | 'noKeyring';

/** A team as API-ADMIN-TEAMS lists it: names, people and counts, no key. */
export interface AdminTeam {
  id: string;
  name: string;
  owner: string | null;
  members: number;
  pending: number;
  invites: number;
  keyVersion: number;
  createdAt: string;
}

export interface AdminTeamMember {
  userId: string;
  name: string;
  email: string;
  role: TeamRole;
  joinedAt: string;
  status: MemberStatus;
}

export interface TeamInviteRow {
  id: string;
  email: string;
  role: TeamRole;
  expiresAt: string;
  invitedBy: string | null;
  createdAt: string;
}

/** API-ADMIN-TEAM's answer. */
export interface AdminTeamDetail { team: AdminTeam; members: AdminTeamMember[]; invites: TeamInviteRow[] }

export type TeamPolicyMode = 'all' | 'list';

/** An account in a list policy (API-ADMIN-TEAM-POLICY-GET). */
export interface TeamPolicyUser { id: string; email: string; name: string }

/** The host's permission to create teams: everyone, or listed accounts.
 *  Admins may always create one. */
export interface TeamPolicy { mode: TeamPolicyMode; users: TeamPolicyUser[] }

/** What SCR-ADMIN-TEAMS calls (US-SH3.4.2): read, remove, revoke; nothing
 *  that adds anyone or confirms (AC5). */
export interface TeamsAdminApi {
  teams(q?: string): Promise<AdminTeam[]>;
  team(id: string): Promise<AdminTeamDetail>;
  removeMember(teamId: string, userId: string): Promise<unknown>;
  revokeTeamInvite(teamId: string, inviteId: string): Promise<unknown>;
  /** API-ADMIN-TEAM-POLICY-GET; a fake may leave it out. */
  teamPolicy?(): Promise<TeamPolicy>;
  setTeamPolicy?(mode: TeamPolicyMode, userIds: string[]): Promise<TeamPolicy>;
  /** API-ADMIN-USERS, for the policy's account search; a fake may leave it out. */
  users?(q: UserQuery): Promise<UserPage>;
}

/** The server's feature toggles (API-ADMIN-FEATURES-GET), in the order shown. */
export const FEATURES = ['sshSync', 'dbSync', 'teams', 'shareLinks', 'extensionPairing'] as const;
export type Feature = (typeof FEATURES)[number];
export type FeatureFlags = Record<Feature, boolean>;

/** What SCR-ADMIN-FEATURES calls; AdminApi in the app, a fake in tests. */
export interface FeaturesAdminApi {
  features(): Promise<FeatureFlags>;
  /** Changes the features named and answers all of them. */
  setFeatures(patch: Partial<FeatureFlags>): Promise<FeatureFlags>;
}

export type ActivitySource = 'all' | 'vault' | 'team';

/** One metadata-only audit row returned by API-ADMIN-ACTIVITY. */
export interface ActivityEvent {
  id: string;
  source: 'vault' | 'team';
  at: string;
  action: string;
  actorId?: string;
  actorEmail?: string;
  actorName?: string;
  ownerKind?: string;
  ownerId?: string;
  teamId?: string;
  teamName?: string;
  entryId?: string;
  target?: string;
  ip?: string;
  actorDeviceId?: string;
  targetDeviceId?: string;
}

export interface ActivityQuery {
  source?: ActivitySource;
  actor?: string;
  action?: string;
  q?: string;
  from?: string;
  to?: string;
  limit?: number;
  cursor?: string;
}

export interface ActivityPage {
  events: ActivityEvent[];
  next: string | null;
  total?: number;
}

/** An item someone could open: its id and kind, never its name. */
export interface OffboardItem { id: string; kind: string; updatedAt: string }

export interface OffboardTeam {
  id: string;
  name: string;
  owner: string | null;
  access: 'member' | 'removed' | 'left';
  /** '' once they are out of the team. */
  role: TeamRole | '';
  endedAt: string | null;
  keyVersion: number;
  keyState: 'current' | 'rotate' | 'none';
  itemCount: number;
  items: OffboardItem[];
}

/** API-ADMIN-USER-OFFBOARDING's answer. */
export interface Offboarding { userId: string; email: string; name: string; locked: boolean; teams: OffboardTeam[] }

/** What SCR-ADMIN-OFFBOARDING calls (US-P133.1.1). */
export interface OffboardingApi {
  offboarding(userId: string): Promise<Offboarding>;
  removeMember(teamId: string, userId: string): Promise<unknown>;
}

/** What SCR-ADMIN-ACTIVITY calls (API-ADMIN-ACTIVITY); AdminApi in the app, a fake in tests. */
export interface ActivityAdminApi {
  activity(q?: ActivityQuery): Promise<ActivityPage>;
}

const seg = encodeURIComponent;

export function activityQueryString(q: ActivityQuery = {}): string {
  const query = new URLSearchParams();
  if (q.source && q.source !== 'all') query.set('source', q.source);
  if (q.actor) query.set('actor', q.actor);
  if (q.action) query.set('action', q.action);
  if (q.q) query.set('q', q.q);
  if (q.from) query.set('from', q.from);
  if (q.to) query.set('to', q.to);
  if (q.limit) query.set('limit', String(q.limit));
  if (q.cursor) query.set('cursor', q.cursor);
  const s = query.toString();
  return s ? `?${s}` : '';
}

// userQueryString is the list's filters as a query string (API-ADMIN-USERS,
// API-ADMIN-USERS-EXPORT).
function userQueryString(q: UserQuery): string {
  const query = new URLSearchParams();
  if (q.status) query.set('status', q.status);
  if (q.q) query.set('q', q.q);
  if (q.cursor) query.set('cursor', q.cursor);
  if (q.role) query.set('role', q.role);
  if (q.team) query.set('team', q.team);
  if (q.from) query.set('from', q.from);
  if (q.to) query.set('to', q.to);
  if (q.sort) query.set('sort', q.sort);
  if (q.dir) query.set('dir', q.dir);
  if (q.limit) query.set('limit', String(q.limit));
  const s = query.toString();
  return s ? `?${s}` : '';
}

/** The console shows the Admin group when the server info shows the seats:
 *  the server sends them to its admins only, so no /api/admin call is made
 *  to find out (US-SH3.1.1 AC2). */
export const isAdmin = (info: ServerInfo | null): boolean => typeof info?.seats === 'number';

export class AdminApi implements UsersApi, TeamsAdminApi, ActivityAdminApi, FeaturesAdminApi, OffboardingApi {
  readonly base: string;
  private readonly http: ConsoleHttp;

  constructor(base: string, token: string, fetcher?: Fetch) {
    this.base = base;
    this.http = new ConsoleHttp(base, token, fetcher);
  }

  private call<T>(path: string, init: { method?: 'POST' | 'PATCH' | 'PUT' | 'DELETE'; body?: string } = {}): Promise<T> {
    return this.http.send<T>(path, init.method ?? 'GET', init.body);
  }

  serverInfo(): Promise<ServerInfo> {
    return this.call('/api/server/info');
  }

  license(): Promise<LicenseView> {
    return this.call('/api/admin/license');
  }

  setLicense(key: string): Promise<LicenseView> {
    return this.http.putLicense(JSON.stringify({ key }));
  }

  clearLicense(): Promise<LicenseView> {
    return this.call('/api/admin/license', { method: 'DELETE' });
  }

  users(q: UserQuery): Promise<UserPage> {
    return this.call(`/api/admin/users${userQueryString(q)}`);
  }

  user(id: string): Promise<AdminUserDetail> {
    return this.call(`/api/admin/users/${seg(id)}`);
  }

  deleteUser(id: string): Promise<unknown> {
    return this.call(`/api/admin/users/${seg(id)}`, { method: 'DELETE' });
  }

  endSessions(id: string): Promise<{ ended: number }> {
    return this.call(`/api/admin/users/${seg(id)}/sessions`, { method: 'DELETE' });
  }

  endSession(userId: string, sessionId: string): Promise<unknown> {
    return this.call(`/api/admin/users/${seg(userId)}/sessions/${seg(sessionId)}`, { method: 'DELETE' });
  }

  revokeDevice(userId: string, deviceId: string): Promise<unknown> {
    return this.call(`/api/admin/users/${seg(userId)}/devices/${seg(deviceId)}`, { method: 'DELETE' });
  }

  bulk(action: BulkAction, ids: string[], role?: 'admin' | 'user'): Promise<BulkResult> {
    return this.call('/api/admin/users/bulk', { method: 'POST', body: JSON.stringify({ action, ids, role }) });
  }

  exportCsv(q: UserQuery): Promise<Blob> {
    return this.http.download(`/api/admin/users/export${userQueryString(q)}`);
  }

  setRole(id: string, role: 'admin' | 'user'): Promise<unknown> {
    return this.call(`/api/admin/users/${seg(id)}`, { method: 'PATCH', body: JSON.stringify({ role }) });
  }

  lock(id: string): Promise<unknown> {
    return this.call(`/api/admin/users/${seg(id)}/lock`, { method: 'POST' });
  }

  unlock(id: string): Promise<unknown> {
    return this.call(`/api/admin/users/${seg(id)}/unlock`, { method: 'POST' });
  }

  approve(id: string): Promise<{ mailed?: boolean }> {
    return this.call(`/api/admin/users/${seg(id)}/approve`, { method: 'POST' });
  }

  reject(id: string): Promise<unknown> {
    return this.call(`/api/admin/users/${seg(id)}/reject`, { method: 'POST' });
  }

  async invites(): Promise<InviteRow[]> {
    return (await this.call<{ invites?: InviteRow[] }>('/api/admin/invites')).invites ?? [];
  }

  invite(email: string): Promise<NewInvite> {
    return this.call('/api/admin/invites', { method: 'POST', body: JSON.stringify(email ? { email } : {}) });
  }

  revokeInvite(id: string): Promise<unknown> {
    return this.call(`/api/admin/invites/${seg(id)}`, { method: 'DELETE' });
  }

  async teams(q = ''): Promise<AdminTeam[]> {
    const query = q ? `?q=${seg(q)}` : '';
    return (await this.call<{ teams?: AdminTeam[] }>(`/api/admin/teams${query}`)).teams ?? [];
  }

  team(id: string): Promise<AdminTeamDetail> {
    return this.call(`/api/admin/teams/${seg(id)}`);
  }

  removeMember(teamId: string, userId: string): Promise<unknown> {
    return this.call(`/api/admin/teams/${seg(teamId)}/members/${seg(userId)}`, { method: 'DELETE' });
  }

  revokeTeamInvite(teamId: string, inviteId: string): Promise<unknown> {
    return this.call(`/api/admin/teams/${seg(teamId)}/invites/${seg(inviteId)}`, { method: 'DELETE' });
  }

  teamPolicy(): Promise<TeamPolicy> {
    return this.call('/api/admin/team-policy');
  }

  setTeamPolicy(mode: TeamPolicyMode, userIds: string[]): Promise<TeamPolicy> {
    return this.call('/api/admin/team-policy', { method: 'PUT', body: JSON.stringify({ mode, userIds }) });
  }

  // API-ADMIN-USER-OFFBOARDING
  offboarding(userId: string): Promise<Offboarding> {
    return this.call(`/api/admin/users/${seg(userId)}/offboarding`);
  }

  // API-ADMIN-FEATURES-GET
  features(): Promise<FeatureFlags> {
    return this.call('/api/admin/features');
  }

  // API-ADMIN-FEATURES-PUT
  setFeatures(patch: Partial<FeatureFlags>): Promise<FeatureFlags> {
    return this.call('/api/admin/features', { method: 'PUT', body: JSON.stringify(patch) });
  }

  // API-ADMIN-ACTIVITY
  activity(q: ActivityQuery = {}): Promise<ActivityPage> {
    return this.call(`/api/admin/activity${activityQueryString(q)}`);
  }
}
