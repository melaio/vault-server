-- SPDX-License-Identifier: AGPL-3.0-only
-- US-SH1.2.1: local accounts. Not in the original protocol: an admin can lock
-- an account (user.disabled_at), and accounts are made from single-use invite
-- links (signup_invite) unless OPEN_SIGNUP is on. Only the sha256 of an invite
-- token is stored.

ALTER TABLE "user" ADD COLUMN disabled_at timestamptz(3);

CREATE TABLE signup_invite (
	id text PRIMARY KEY,
	email text NOT NULL,
	token_hash varchar(64) NOT NULL UNIQUE,
	invited_by text REFERENCES "user"(id) ON DELETE SET NULL,
	expires_at timestamptz(3) NOT NULL,
	used_at timestamptz(3),
	created_at timestamptz(3) NOT NULL DEFAULT now()
);
