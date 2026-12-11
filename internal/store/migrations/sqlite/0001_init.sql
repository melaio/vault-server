-- SPDX-License-Identifier: AGPL-3.0-only
-- US-SH1.1.1: the first schema. Tables follow the original protocol's schema
-- (its migrations up to 0021), without organizations, departments, groups,
-- resource grants or audit_event. Times are ISO 8601 UTC text with
-- milliseconds (2026-12-09T10:00:00.123Z), so they compare as text and keep
-- the millisecond precision of the Postgres schema. Ids that Postgres makes
-- with gen_random_uuid() are made by the server here.

CREATE TABLE "user" (
	id text PRIMARY KEY,
	name text NOT NULL,
	email text NOT NULL UNIQUE,
	email_verified integer NOT NULL DEFAULT 0,
	image text,
	role text NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'root')),
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	updated_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE session (
	id text PRIMARY KEY,
	expires_at text NOT NULL,
	token text NOT NULL UNIQUE,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	updated_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	ip_address text,
	user_agent text,
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE
);
CREATE INDEX session_user_id_idx ON session (user_id);

CREATE TABLE account (
	id text PRIMARY KEY,
	account_id text NOT NULL,
	provider_id text NOT NULL,
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
	access_token text,
	refresh_token text,
	id_token text,
	access_token_expires_at text,
	refresh_token_expires_at text,
	scope text,
	password text,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	updated_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX account_user_id_idx ON account (user_id);

-- organization_id and department_id stay empty: this server has no
-- organizations.
CREATE TABLE team (
	id text PRIMARY KEY,
	name varchar(80) NOT NULL,
	slug varchar(96) NOT NULL UNIQUE,
	key_version integer NOT NULL DEFAULT 1,
	auto_confirm integer NOT NULL DEFAULT 0,
	organization_id text,
	department_id text,
	parent_team_id text REFERENCES team(id) ON DELETE SET NULL,
	suspended_at text,
	created_by text REFERENCES "user"(id) ON DELETE SET NULL,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	updated_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	deleted_at text
);

CREATE TABLE team_member (
	team_id text NOT NULL REFERENCES team(id) ON DELETE CASCADE,
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
	role text NOT NULL DEFAULT 'member' CHECK (role IN ('owner', 'admin', 'member')),
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	PRIMARY KEY (team_id, user_id)
);
CREATE INDEX team_member_user_id_idx ON team_member (user_id);

CREATE TABLE team_invite (
	id text PRIMARY KEY,
	team_id text NOT NULL REFERENCES team(id) ON DELETE CASCADE,
	email text NOT NULL,
	role text NOT NULL DEFAULT 'member' CHECK (role IN ('owner', 'admin', 'member')),
	token_hash varchar(64) NOT NULL UNIQUE,
	invited_by text REFERENCES "user"(id) ON DELETE SET NULL,
	expires_at text NOT NULL,
	accepted_at text,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX team_invite_team_id_idx ON team_invite (team_id);
CREATE INDEX team_invite_email_idx ON team_invite (email);

CREATE TABLE team_audit (
	id text PRIMARY KEY,
	team_id text NOT NULL REFERENCES team(id) ON DELETE CASCADE,
	actor_id text REFERENCES "user"(id) ON DELETE SET NULL,
	action varchar(32) NOT NULL,
	target varchar(320),
	at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX team_audit_team_id_idx ON team_audit (team_id, at DESC);

CREATE TABLE vault_identity (
	user_id text PRIMARY KEY REFERENCES "user"(id) ON DELETE CASCADE,
	public_key text NOT NULL,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	updated_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE vault (
	id text PRIMARY KEY,
	owner_kind varchar(8) NOT NULL,
	owner_id text NOT NULL,
	name varchar(80) NOT NULL DEFAULT 'Vault',
	key_version integer NOT NULL DEFAULT 1,
	created_by text REFERENCES "user"(id) ON DELETE SET NULL,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	updated_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE UNIQUE INDEX vault_owner_idx ON vault (owner_kind, owner_id);

CREATE TABLE vault_entry (
	id text PRIMARY KEY,
	owner_kind varchar(8) NOT NULL,
	owner_id text NOT NULL,
	kind varchar(16) NOT NULL,
	meta text NOT NULL,
	ciphertext text NOT NULL,
	nonce varchar(64) NOT NULL,
	key_version integer NOT NULL DEFAULT 1,
	version integer NOT NULL DEFAULT 1,
	updated_by text REFERENCES "user"(id) ON DELETE SET NULL,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	updated_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	deleted_at text
);
CREATE INDEX vault_entry_owner_idx ON vault_entry (owner_kind, owner_id, updated_at, id);

CREATE TABLE vault_member_key (
	owner_kind varchar(8) NOT NULL,
	owner_id text NOT NULL,
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
	key_version integer NOT NULL,
	wrapped_key text NOT NULL,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	PRIMARY KEY (owner_kind, owner_id, user_id, key_version)
);
CREATE INDEX vault_member_key_user_idx ON vault_member_key (user_id);

CREATE TABLE vault_audit (
	id text PRIMARY KEY,
	owner_kind varchar(8) NOT NULL,
	owner_id text NOT NULL,
	actor_id text REFERENCES "user"(id) ON DELETE SET NULL,
	action varchar(32) NOT NULL,
	entry_id text,
	ip varchar(64),
	actor_device_id text,
	target_device_id text,
	at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX vault_audit_owner_idx ON vault_audit (owner_kind, owner_id, at DESC);

CREATE TABLE vault_device (
	id text PRIMARY KEY,
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
	name varchar(80) NOT NULL,
	public_key text NOT NULL,
	fingerprint varchar(16) NOT NULL,
	kind varchar(16) NOT NULL DEFAULT 'extension' CHECK (kind IN ('extension', 'web')),
	token_hash varchar(64) UNIQUE,
	token_expires_at text,
	approved_at text,
	revoked_at text,
	last_used_at text,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX vault_device_user_idx ON vault_device (user_id);

CREATE TABLE vault_device_key (
	owner_kind varchar(8) NOT NULL,
	owner_id text NOT NULL,
	device_id text NOT NULL REFERENCES vault_device(id) ON DELETE CASCADE,
	key_version integer NOT NULL,
	wrapped_key text NOT NULL,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	PRIMARY KEY (owner_kind, owner_id, device_id, key_version)
);
CREATE INDEX vault_device_key_device_idx ON vault_device_key (device_id);

CREATE TABLE vault_device_code (
	id text PRIMARY KEY,
	device_id text NOT NULL REFERENCES vault_device(id) ON DELETE CASCADE,
	code_hash varchar(64) NOT NULL UNIQUE,
	challenge varchar(128) NOT NULL,
	redirect text NOT NULL,
	expires_at text NOT NULL,
	used_at text,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX vault_device_code_device_idx ON vault_device_code (device_id);

CREATE TABLE vault_recovery (
	user_id text PRIMARY KEY REFERENCES "user"(id) ON DELETE CASCADE,
	verifier_hash varchar(64) NOT NULL UNIQUE,
	blob text NOT NULL,
	key_version integer NOT NULL,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE vault_keyring (
	user_id text PRIMARY KEY REFERENCES "user"(id) ON DELETE CASCADE,
	public_key text NOT NULL,
	wrapped_private_key text NOT NULL,
	salt varchar(128) NOT NULL,
	iterations integer NOT NULL,
	version integer NOT NULL,
	previous_wrapped_private_key text,
	previous_salt varchar(128),
	previous_iterations integer,
	previous_replaced_at text,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	updated_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE vault_team_event (
	id integer PRIMARY KEY AUTOINCREMENT,
	team_id text NOT NULL REFERENCES team(id) ON DELETE CASCADE,
	kind varchar(24) NOT NULL,
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
	at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX vault_team_event_team_idx ON vault_team_event (team_id, id);

-- Server-wide values, such as the epoch (US-SH1.1.1 AC9). Not in the
-- original protocol.
CREATE TABLE server_meta (
	key text PRIMARY KEY,
	value text NOT NULL
);
