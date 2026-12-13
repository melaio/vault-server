-- SPDX-License-Identifier: AGPL-3.0-only
-- session.token now holds the sha256 of the token, never the token itself.
-- Sessions made before were kept in plain text and no longer match: they
-- end, and everyone signs in again once.

DELETE FROM session;
