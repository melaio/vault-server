// The console's calls to the team routes (US-SH3.4.1), with this browser's
// device token. No call sends a key, a wrap or an item: Confirm, a team's
// first key and rotation are the extension's or Melaio One's, which hold the
// account's signing key (P114; spec SH3, Decisions). A role change takes
// effect at once; its endorsement for team-key signing is still written there.
import { ConsoleHttp } from './api.ts';
import type { Fetch } from './api.ts';
import type { TeamInviteRow, TeamRole } from './admin.ts';

const seg = encodeURIComponent;

/** A team as API-TEAM-LIST gives it, with the caller's role. */
export interface MyTeam {
  id: string;
  name: string;
  slug?: string;
  keyVersion: number;
  autoConfirm?: boolean;
  role: TeamRole;
  createdAt?: string;
  members: number;
}

/** An open invitation to the caller (API-TEAM-INVITES-MINE). */
export interface MyInvite { id: string; teamId: string; teamName: string; role: TeamRole; expiresAt: string }

/** An invitation a link carries, as API-TEAM-INVITE-PREVIEW gives it. */
export interface InvitePreview {
  teamId: string;
  teamName: string;
  role: TeamRole;
  expiresAt: string;
  invitedBy: string | null;
  members: number;
  forYou: boolean;
}

/** A member as API-TEAM-MEMBERS lists them. */
export interface TeamMemberRow {
  userId: string;
  role: TeamRole;
  joinedAt: string;
  name: string;
  email: string;
  signingKey: string | null;
  endorsement: string | null;
}

/** A member waiting for a key, or without a vault (API-VAULT-TEAM-PENDING). */
export interface WaitingRow {
  userId: string;
  name: string;
  email: string;
  role: TeamRole;
  joinedAt: string;
  publicKey?: string;
  fingerprint?: string;
  signingKey?: string | null;
}

export interface PendingList {
  teamId: string;
  keyVersion: number;
  autoConfirm: boolean;
  keyed: boolean;
  pending: WaitingRow[];
  noKeyring: WaitingRow[];
}

/** API-TEAM-INVITE-CREATE's answer. */
export interface NewTeamInvite { id: string; email: string; role: TeamRole; expiresAt: string; link: string; mailed: boolean }

/** What SCR-TEAMS-LIST and SCR-TEAMS-DETAIL call; TeamsClient in the app, a fake in tests. */
export interface TeamsApi {
  list(): Promise<MyTeam[]>;
  mine(): Promise<MyInvite[]>;
  preview(token: string): Promise<InvitePreview>;
  accept(idOrToken: string): Promise<{ id: string; name: string; role: TeamRole }>;
  create(name: string): Promise<{ id: string; name: string }>;
  rename(id: string, name: string): Promise<{ id: string; name: string }>;
  remove(id: string): Promise<unknown>;
  members(id: string): Promise<TeamMemberRow[]>;
  pending(id: string): Promise<PendingList>;
  invites(id: string): Promise<TeamInviteRow[]>;
  invite(id: string, email: string, role: 'member' | 'admin'): Promise<NewTeamInvite>;
  revokeInvite(id: string, inviteId: string): Promise<unknown>;
  setRole(id: string, userId: string, role: TeamRole): Promise<unknown>;
  removeMember(id: string, userId: string): Promise<unknown>;
  setAutoConfirm(id: string, on: boolean): Promise<{ autoConfirm: boolean }>;
  /** API-TEAM-PERMISSIONS: whether this account may create a team; a fake may
   *  leave it out. */
  permissions?(): Promise<{ canCreate: boolean }>;
}

export class TeamsClient implements TeamsApi {
  readonly base: string;
  private readonly http: ConsoleHttp;

  constructor(base: string, token: string, fetcher?: Fetch) {
    this.base = base;
    this.http = new ConsoleHttp(base, token, fetcher);
  }

  private call<T>(path: string, init: { method?: 'POST' | 'PATCH' | 'DELETE'; body?: Record<string, string | boolean> } = {}): Promise<T> {
    return this.http.send<T>(path, init.method ?? 'GET', init.body ? JSON.stringify(init.body) : undefined);
  }

  list(): Promise<MyTeam[]> {
    return this.call('/api/teams');
  }

  mine(): Promise<MyInvite[]> {
    return this.call('/api/teams/invites');
  }

  preview(token: string): Promise<InvitePreview> {
    return this.call(`/api/teams/invites/preview/${seg(token)}`);
  }

  accept(idOrToken: string): Promise<{ id: string; name: string; role: TeamRole }> {
    return this.call(`/api/teams/invites/${seg(idOrToken)}`, { method: 'POST' });
  }

  create(name: string): Promise<{ id: string; name: string }> {
    return this.call('/api/teams', { method: 'POST', body: { name } });
  }

  rename(id: string, name: string): Promise<{ id: string; name: string }> {
    return this.call(`/api/teams/${seg(id)}`, { method: 'PATCH', body: { name } });
  }

  remove(id: string): Promise<unknown> {
    return this.call(`/api/teams/${seg(id)}`, { method: 'DELETE' });
  }

  members(id: string): Promise<TeamMemberRow[]> {
    return this.call(`/api/teams/${seg(id)}/members`);
  }

  pending(id: string): Promise<PendingList> {
    return this.call(`/api/vault/teams/${seg(id)}/pending`);
  }

  invites(id: string): Promise<TeamInviteRow[]> {
    return this.call(`/api/teams/${seg(id)}/invites`);
  }

  invite(id: string, email: string, role: 'member' | 'admin'): Promise<NewTeamInvite> {
    return this.call(`/api/teams/${seg(id)}/invites`, { method: 'POST', body: { email, role } });
  }

  revokeInvite(id: string, inviteId: string): Promise<unknown> {
    return this.call(`/api/teams/${seg(id)}/invites/${seg(inviteId)}`, { method: 'DELETE' });
  }

  setRole(id: string, userId: string, role: TeamRole): Promise<unknown> {
    return this.call(`/api/teams/${seg(id)}/members/${seg(userId)}`, { method: 'PATCH', body: { role } });
  }

  removeMember(id: string, userId: string): Promise<unknown> {
    return this.call(`/api/teams/${seg(id)}/members/${seg(userId)}`, { method: 'DELETE' });
  }

  async setAutoConfirm(id: string, on: boolean): Promise<{ autoConfirm: boolean }> {
    const res = await this.call<{ autoConfirm?: boolean }>(`/api/vault/teams/${seg(id)}`, { method: 'PATCH', body: { autoConfirm: on } });
    return { autoConfirm: res.autoConfirm === true };
  }

  permissions(): Promise<{ canCreate: boolean }> {
    return this.call('/api/teams/permissions');
  }
}
