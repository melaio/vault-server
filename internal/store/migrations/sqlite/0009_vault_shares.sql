-- SPDX-License-Identifier: AGPL-3.0-only
-- Share links (API-VAULT-SHARE-*): a copy of one entry, sealed by the client
-- with a key the server never gets. The server keeps the ciphertext and nonce,
-- the SHA-256 of the access code, the expiry and the views; nothing names the
-- entry the copy came from. A row goes when its link is revoked or used up,
-- by the purge job once it has expired, and with its account.

CREATE TABLE vault_shares (
	id text PRIMARY KEY,
	user_id text NOT NULL REFERENCES "user"(id) ON DELETE CASCADE,
	ciphertext text NOT NULL,
	nonce text NOT NULL,
	access_hash text NOT NULL,
	expires_at text NOT NULL,
	max_views integer NOT NULL CHECK (max_views > 0),
	views integer NOT NULL DEFAULT 0,
	created_at text NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX vault_shares_user_idx ON vault_shares (user_id, created_at);
CREATE INDEX vault_shares_expires_idx ON vault_shares (expires_at);
