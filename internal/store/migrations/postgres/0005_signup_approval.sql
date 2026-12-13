-- SPDX-License-Identifier: AGPL-3.0-only
-- US-SH3.3.1: with SIGNUP_MODE=approve, a self sign-up waits for an admin.
-- pending_at is set until then; a pending account can't sign in and takes no
-- seat. Accounts made before this migration are active (NULL).

ALTER TABLE "user" ADD COLUMN pending_at timestamptz(3);

-- US-SH3.2.1 AC1: when the account last used a session or device token,
-- written at most every 5 minutes.
ALTER TABLE "user" ADD COLUMN last_seen_at timestamptz(3);
