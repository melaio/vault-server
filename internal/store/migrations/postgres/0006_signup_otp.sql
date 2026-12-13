-- SPDX-License-Identifier: AGPL-3.0-only
-- Email-code sign-ups: POST /auth/sign-up holds the account here until its
-- code is right (API-AUTH-SIGNUP-VERIFY). The password is already hashed.

CREATE TABLE signup_otp (
	id text PRIMARY KEY,
	email text NOT NULL,
	name text NOT NULL,
	password_hash text NOT NULL,
	invite text NOT NULL DEFAULT '',
	pending boolean NOT NULL DEFAULT false,
	code_hash text NOT NULL,
	attempts integer NOT NULL DEFAULT 0,
	expires_at timestamptz(3) NOT NULL,
	created_at timestamptz(3) NOT NULL DEFAULT now()
);
CREATE INDEX signup_otp_email_idx ON signup_otp (email);
