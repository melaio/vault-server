-- SPDX-License-Identifier: AGPL-3.0-only
-- Password reset links (API-AUTH-FORGOT, API-AUTH-RESET): only the SHA-256 of
-- the token is kept. A link works once; a new one replaces the account's others.

CREATE TABLE password_reset (
	token_hash text PRIMARY KEY,
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
	expires_at timestamptz(3) NOT NULL,
	created_at timestamptz(3) NOT NULL DEFAULT now()
);
CREATE INDEX password_reset_user_id_idx ON password_reset (user_id);
