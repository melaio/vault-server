-- SPDX-License-Identifier: AGPL-3.0-only
-- US-SH1.1.1: the first schema. Tables follow the original protocol's schema
-- (its migrations up to 0021), without organizations, departments, groups,
-- resource grants or audit_event. Times are timestamptz(3): millisecond
-- precision, the same as the SQLite schema.

CREATE TABLE "user" (
	id text PRIMARY KEY,
	name text NOT NULL,
	email text NOT NULL UNIQUE,
	email_verified boolean NOT NULL DEFAULT false,
	image text,
	role text NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'root')),
	created_at timestamptz(3) NOT NULL DEFAULT now(),
	updated_at timestamptz(3) NOT NULL DEFAULT now()
);

CREATE TABLE session (
	id text PRIMARY KEY,
	expires_at timestamptz(3) NOT NULL,
	token text NOT NULL UNIQUE,
	created_at timestamptz(3) NOT NULL DEFAULT now(),
	updated_at timestamptz(3) NOT NULL DEFAULT now(),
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
	access_token_expires_at timestamptz(3),
	refresh_token_expires_at timestamptz(3),
	scope text,
	password text,
	created_at timestamptz(3) NOT NULL DEFAULT now(),
	updated_at timestamptz(3) NOT NULL DEFAULT now()
);
CREATE INDEX account_user_id_idx ON account (user_id);

-- organization_id and department_id stay empty: this server has no
-- organizations.
CREATE TABLE team (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	name varchar(80) NOT NULL,
	slug varchar(96) NOT NULL UNIQUE,
	key_version integer NOT NULL DEFAULT 1,
	auto_confirm boolean NOT NULL DEFAULT false,
	organization_id uuid,
	department_id uuid,
	parent_team_id uuid REFERENCES team(id) ON DELETE SET NULL,
	suspended_at timestamptz(3),
	created_by text REFERENCES "user"(id) ON DELETE SET NULL,
	created_at timestamptz(3) NOT NULL DEFAULT now(),
	updated_at timestamptz(3) NOT NULL DEFAULT now(),
	deleted_at timestamptz(3)
);

CREATE TABLE team_member (
	team_id uuid NOT NULL REFERENCES team(id) ON DELETE CASCADE,
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
	role text NOT NULL DEFAULT 'member' CHECK (role IN ('owner', 'admin', 'member')),
	created_at timestamptz(3) NOT NULL DEFAULT now(),
	PRIMARY KEY (team_id, user_id)
);
CREATE INDEX team_member_user_id_idx ON team_member (user_id);

CREATE TABLE team_invite (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	team_id uuid NOT NULL REFERENCES team(id) ON DELETE CASCADE,
	email text NOT NULL,
	role text NOT NULL DEFAULT 'member' CHECK (role IN ('owner', 'admin', 'member')),
	token_hash varchar(64) NOT NULL UNIQUE,
	invited_by text REFERENCES "user"(id) ON DELETE SET NULL,
	expires_at timestamptz(3) NOT NULL,
	accepted_at timestamptz(3),
	created_at timestamptz(3) NOT NULL DEFAULT now()
);
CREATE INDEX team_invite_team_id_idx ON team_invite (team_id);
CREATE INDEX team_invite_email_idx ON team_invite (email);

CREATE TABLE team_audit (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	team_id uuid NOT NULL REFERENCES team(id) ON DELETE CASCADE,
	actor_id text REFERENCES "user"(id) ON DELETE SET NULL,
	action varchar(32) NOT NULL,
	target varchar(320),
	at timestamptz(3) NOT NULL DEFAULT now()
);
CREATE INDEX team_audit_team_id_idx ON team_audit (team_id, at DESC);

CREATE TABLE vault_identity (
	user_id text PRIMARY KEY REFERENCES "user"(id) ON DELETE CASCADE,
	public_key text NOT NULL,
	created_at timestamptz(3) NOT NULL DEFAULT now(),
	updated_at timestamptz(3) NOT NULL DEFAULT now()
);

CREATE TABLE vault (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	owner_kind varchar(8) NOT NULL,
	owner_id text NOT NULL,
	name varchar(80) NOT NULL DEFAULT 'Vault',
	key_version integer NOT NULL DEFAULT 1,
	created_by text REFERENCES "user"(id) ON DELETE SET NULL,
	created_at timestamptz(3) NOT NULL DEFAULT now(),
	updated_at timestamptz(3) NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX vault_owner_idx ON vault (owner_kind, owner_id);

CREATE TABLE vault_entry (
	id text PRIMARY KEY,
	owner_kind varchar(8) NOT NULL,
	owner_id text NOT NULL,
	kind varchar(16) NOT NULL,
	meta jsonb NOT NULL,
	ciphertext text NOT NULL,
	nonce varchar(64) NOT NULL,
	key_version integer NOT NULL DEFAULT 1,
	version integer NOT NULL DEFAULT 1,
	updated_by text REFERENCES "user"(id) ON DELETE SET NULL,
	created_at timestamptz(3) NOT NULL DEFAULT now(),
	updated_at timestamptz(3) NOT NULL DEFAULT now(),
	deleted_at timestamptz(3)
);
CREATE INDEX vault_entry_owner_idx ON vault_entry (owner_kind, owner_id, updated_at, id);

CREATE TABLE vault_member_key (
	owner_kind varchar(8) NOT NULL,
	owner_id text NOT NULL,
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
	key_version integer NOT NULL,
	wrapped_key text NOT NULL,
	created_at timestamptz(3) NOT NULL DEFAULT now(),
	PRIMARY KEY (owner_kind, owner_id, user_id, key_version)
);
CREATE INDEX vault_member_key_user_idx ON vault_member_key (user_id);

CREATE TABLE vault_audit (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	owner_kind varchar(8) NOT NULL,
	owner_id text NOT NULL,
	actor_id text REFERENCES "user"(id) ON DELETE SET NULL,
	action varchar(32) NOT NULL,
	entry_id text,
	ip varchar(64),
	actor_device_id uuid,
	target_device_id uuid,
	at timestamptz(3) NOT NULL DEFAULT now()
);
CREATE INDEX vault_audit_owner_idx ON vault_audit (owner_kind, owner_id, at DESC);

CREATE TABLE vault_device (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
	name varchar(80) NOT NULL,
	public_key text NOT NULL,
	fingerprint varchar(16) NOT NULL,
	kind varchar(16) NOT NULL DEFAULT 'extension' CHECK (kind IN ('extension', 'web')),
	token_hash varchar(64) UNIQUE,
	token_expires_at timestamptz(3),
	approved_at timestamptz(3),
	revoked_at timestamptz(3),
	last_used_at timestamptz(3),
	created_at timestamptz(3) NOT NULL DEFAULT now()
);
CREATE INDEX vault_device_user_idx ON vault_device (user_id);

CREATE TABLE vault_device_key (
	owner_kind varchar(8) NOT NULL,
	owner_id text NOT NULL,
	device_id uuid NOT NULL REFERENCES vault_device(id) ON DELETE CASCADE,
	key_version integer NOT NULL,
	wrapped_key text NOT NULL,
	created_at timestamptz(3) NOT NULL DEFAULT now(),
	PRIMARY KEY (owner_kind, owner_id, device_id, key_version)
);
CREATE INDEX vault_device_key_device_idx ON vault_device_key (device_id);

CREATE TABLE vault_device_code (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	device_id uuid NOT NULL REFERENCES vault_device(id) ON DELETE CASCADE,
	code_hash varchar(64) NOT NULL UNIQUE,
	challenge varchar(128) NOT NULL,
	redirect text NOT NULL,
	expires_at timestamptz(3) NOT NULL,
	used_at timestamptz(3),
	created_at timestamptz(3) NOT NULL DEFAULT now()
);
CREATE INDEX vault_device_code_device_idx ON vault_device_code (device_id);

CREATE TABLE vault_recovery (
	user_id text PRIMARY KEY REFERENCES "user"(id) ON DELETE CASCADE,
	verifier_hash varchar(64) NOT NULL UNIQUE,
	blob text NOT NULL,
	key_version integer NOT NULL,
	created_at timestamptz(3) NOT NULL DEFAULT now()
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
	previous_replaced_at timestamptz(3),
	created_at timestamptz(3) NOT NULL DEFAULT now(),
	updated_at timestamptz(3) NOT NULL DEFAULT now()
);

CREATE TABLE vault_team_event (
	id bigserial PRIMARY KEY,
	team_id uuid NOT NULL REFERENCES team(id) ON DELETE CASCADE,
	kind varchar(24) NOT NULL,
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
	at timestamptz(3) NOT NULL DEFAULT now()
);
CREATE INDEX vault_team_event_team_idx ON vault_team_event (team_id, id);

-- Server-wide values, such as the epoch (US-SH1.1.1 AC9). Not in the
-- original protocol.
CREATE TABLE server_meta (
	key text PRIMARY KEY,
	value text NOT NULL
);
