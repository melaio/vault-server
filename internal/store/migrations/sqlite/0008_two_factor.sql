-- SPDX-License-Identifier: AGPL-3.0-only
-- Two-step verification with an authenticator app (API-AUTH-TWO-FACTOR).
-- A row without enabled_at is a setup waiting for its first code. last_step is
-- the 30-second step of the last code used: no code up to it works again.

CREATE TABLE two_factor (
	user_id text PRIMARY KEY REFERENCES "user"(id) ON DELETE CASCADE,
	secret text NOT NULL,
	last_step integer NOT NULL DEFAULT 0,
	enabled_at text,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- The backup codes not used yet, hashed. They go with their two_factor row.
CREATE TABLE two_factor_backup_code (
	user_id text NOT NULL REFERENCES two_factor(user_id) ON DELETE CASCADE,
	code_hash text NOT NULL,
	PRIMARY KEY (user_id, code_hash)
);
