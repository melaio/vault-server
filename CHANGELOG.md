# Changelog

All notable changes to this project are written here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org). A release tag `vX.Y.Z` is only
published when this file has a `## [X.Y.Z]` section.

## [Unreleased]

## [0.4.0] - 2026-12-28

### Added

- Admin › Activity (SCR-ADMIN-ACTIVITY, API-ADMIN-ACTIVITY): a read-only log
  of what happened in the server's vaults and teams.
- The pages the server renders (SCR-AUTH-*, SCR-PAIR-CONNECT) are in
  Vietnamese for a browser whose `Accept-Language` prefers it, English
  otherwise. JSON answers stay in English.
- The console's header (SCR-CONSOLE-SHELL) shows `ORG_NAME` when it is set.
- Offboarding (SCR-ADMIN-OFFBOARDING, API-ADMIN-USER-OFFBOARDING): after a
  server admin removes someone from a team or locks a team's member, the console
  lists the team vaults they could open, says which team keys wait for a
  rotation, and lists the passwords to change. Item names come from the
  admin's own open vault, never from the server.
- Admin › Features (SCR-ADMIN-FEATURES, API-ADMIN-FEATURES-GET,
  API-ADMIN-FEATURES-PUT): an admin turns SSH sync, database sync, teams,
  share links and browser extension pairing on or off. What is off answers
  `403` with `code: "feature_disabled"`. `FEATURE_*` settings give the
  defaults, all on.
- Clients learn the features from API-SERVER-INFO and the new API-VAULT-PLAN.

### Changed

- The console asks in its own dialog instead of the browser's: Cancel has the
  focus, Escape cancels, and what deletes, removes, revokes or locks has a red
  button.
- Export CSV is on the toolbar of SCR-ADMIN-USERS, no longer inside Filters.
- The brand and dark colours are the extension's. Text and filled buttons use
  a slightly darker brand in the light theme, to stay readable (WCAG AA).

## [0.3.0] - 2026-12-19

### Added

- Forgot password (SCR-AUTH-FORGOT, API-AUTH-FORGOT, SCR-AUTH-RESET,
  API-AUTH-RESET): "Forgot password?" on the sign-in page opens
  `/auth/forgot`, which mails a one-time link, good for 30 minutes, that sets
  a new Melaio password and signs the account out everywhere. The answer
  doesn't tell whether the address has an account. It needs `SMTP_URL`; the
  vault's master password doesn't change.

### Changed

- SCR-AUTH-SIGNIN has a cleaner layout: a narrow card, the logo over the
  title, a line under it, fields stacked under their labels and one
  full-width button.

## [0.2.0] - 2026-12-16

### Added

- Two-step verification settings (SCR-AUTH-TWO-FACTOR, API-AUTH-TWO-FACTOR):
  `/auth/two-factor` sets up an authenticator app (TOTP) after the password and
  gives 10 one-time backup codes, kept only as hashes. Turning it off and
  making new codes need the password.
- Sign-in asks for the code (SCR-AUTH-SIGNIN-CODE, API-AUTH-SIGNIN-CODE) after
  the password when two-step verification is on, and so does connecting a
  browser (API-PAIR-APPROVE) before Allow. A backup code works in its place.
  Five wrong codes end the sign-in and count like wrong passwords.
  `POST /auth/sign-in` in JSON then answers `202` with `twoFactor` and `id`.
- `GET /api/extension/me` (API-EXT-ME) tells whether the account has two-step
  verification on (`account.twoFactor`) and the page that turns it on
  (`account.twoFactorUrl`).
- The extension can sign in by itself, without the connect page
  (API-EXT-SIGNIN-INFO, API-EXT-SIGNIN, API-EXT-SIGNIN-CODE): email, password
  and, with two-step verification on, a code give it a device token. Failures
  count together with the sign-in page's, no session is made, and
  `EXTENSION_IDS` holds for it too.
- A new team has `autoConfirm` on; teams made before keep their setting. The
  server still confirms nobody: the admins' apps do.
- `GET /api/vault/teams/{id}/pending` tells with `fresh` whether the team has
  never had a key or an entry, so an admin's app may make its first key.
- A team's first key is stored once: of two admins publishing one at the same
  time, one gets `409`. `PUT /api/vault/keys` takes `first: true`, which
  refuses it for a second machine of the same account too.
- Share links (SCR-VAULTWEB-SHARE, API-VAULT-SHARE-CREATE,
  API-VAULT-SHARE-LIST, API-VAULT-SHARE-OPEN, API-VAULT-SHARE-REVOKE): one
  entry can be sent behind a link that expires after a time or a number of
  views. The client seals the copy with the link's key, which stays after the
  `#` and never reaches the server; the link page opens it only when the
  recipient presses a button. The owner lists and revokes their links.
- New dependency `rsc.io/qr` (BSD-3-Clause), which draws the setup's QR code:
  the Go standard library has no QR encoder.

### Fixed

- An account from before keyrings whose last browser was revoked was taken for
  a new one: a new personal key was made and its items could not be opened. An
  account with a recovery key or personal items is no longer new
  (API-EXT-ME), and a keyring (API-VAULT-KEYRING-PUT) or a first personal key
  (API-VAULT-KEYS-WRAP) is refused until the recovery key opens it.

## [0.1.17] - 2026-12-14

### Fixed

- A server whose first account came from the sign-up page instead of the
  setup page (SCR-AUTH-SETUP) no longer gets stuck without an admin. With
  `SIGNUP_MODE=approve` that account waited for an approval nobody could
  give, and it closed `/setup`. The setup page now stays open, and the setup
  token is logged at start, until an admin exists; sign-up sends to `/setup`
  (or answers `409` to JSON) before then. To unstick such a server, restart
  it, open `/setup` with the logged token, make an admin with another email
  and approve the waiting account.

## [0.1.16] - 2026-12-13

### Fixed

- Connecting the browser extension no longer fails with "Authorization page
  could not be loaded." when the server refuses a step (no usable key, bad
  PKCE challenge, fingerprint mismatch, device limit). Chrome's sign-in
  window drops any 4xx/5xx page, so the connect page (SCR-PAIR-CONNECT,
  API-PAIR-APPROVE) now answers `200` and shows the refusal itself.
- The web vault goes back to sign in when its session has ended (expired or
  signed out elsewhere) instead of showing "sign in first" on every call: a
  `401` makes it check the session again and lock the vault.

### Changed

- Error messages start with a capital letter; Edge's own password reveal
  button is hidden so only the vault's shows; short notices are no longer
  justified.
- Source files are gofmt-formatted again, so the CI format check passes. No
  change in behaviour.

## [0.1.15] - 2026-12-13

### Security

- The web vault no longer acts as the previous account after someone else
  signs in on the same browser. Sign-out kept the browser's device token, and
  the server takes a bearer token before the session cookie, so the next
  account to sign in saw the previous one's vault, teams and admin screens.
  The token is now kept with its account and forgotten when the signed-in
  account differs. Browsers paired before this release connect again once.

## [0.1.14] - 2026-12-13

### Security

- Sessions keep only the sha256 of their token, so a copy of the database
  signs no one in. Existing sessions end with this release: everyone signs in
  again once.
- `SIGNUP_MODE` defaults to `invite` instead of `open`: a new server only
  makes accounts from invite links. Set `SIGNUP_MODE=open` to keep the old
  behaviour.
- `EXTENSION_IDS` limits the Chrome extensions a pairing may send its code
  to; the server warns at start when it is empty.
- API-AUTH-APP-SIGNIN asks the user to Allow (SCR-AUTH-APP-SIGNIN,
  API-AUTH-APP-SIGNIN-CONFIRM) when another site sent the browser there, so
  no page can sign an account into whatever listens on `127.0.0.1`.
- Sign-up (API-AUTH-SIGNUP) is limited to 20 attempts per IP and 5 per address
  within 15 minutes. With `SMTP_URL`, an address that already has an account
  gets the same answer and a mail to sign in instead, so sign-up doesn't tell
  who has an account.
- Every request body is capped; HSTS adds `includeSubDomains`; the server
  warns at start when `PUBLIC_URL` is http on a non-local host.

### Fixed

- Two pairings at once on PostgreSQL can no longer both pass the device limit.
- A conflicting entry write only returns a row of the same vault.
- The password field's eye button falls back to a plain field with an older
  `base.css`.

## [0.1.13] - 2026-12-13

### Changed

- The connect page (SCR-PAIR-CONNECT) opens on Allow without asking for the
  password again when the session was signed in to under 10 minutes ago
  (US-P116.1.3); an older session still types the Melaio password.
- "Not you?" on the connect page signs out and back to sign-in, then returns
  to the same pairing.
- Built with Go 1.27.5.

### Fixed

- Recovery (API-DEVICE-RECOVER) no longer approves a device that was revoked.
- Session tokens and IDs panic instead of going out empty when the system's
  random source fails.

## [0.1.12] - 2026-12-13

### Added

- The connect flow (SCR-PAIR-CONNECT, API-PAIR-APPROVE) accepts the
  extension's own page `chrome-extension://<id>/…` as redirect, so the
  extension can sign in from a normal tab instead of a web auth flow.

## [0.1.11] - 2026-12-13

### Added

- A sign-up waiting for an admin (SCR-AUTH-SIGNUP) checks by itself whether
  it is approved (API-AUTH-SIGNUP-STATUS) and then shows a banner with a
  Sign in link that fills the email in; `/auth/sign-in` takes `?email=`.

## [0.1.10] - 2026-12-13

### Added

- Password fields on the server's pages and the web vault's Unlock screen
  have a button that shows or hides what is typed.
- The connect page (SCR-PAIR-CONNECT) opened with `signup=1` by a browser
  that isn't signed in goes to sign-up instead of sign-in, so Create account
  in the extension lands there (US-P116.1.1 AC3).
- `docker-compose.yml` takes `VAULT_IMAGE` to run another image than
  `ghcr.io/melaio/vault-server:latest`.

## [0.1.9] - 2026-12-13

### Changed

- The connect page (SCR-PAIR-CONNECT) pairs a browser in two steps: the
  account password (Continue), then Allow once the server has checked it.
  `API-PAIR-APPROVE` takes `step` (`signin` or `allow`) and, for Allow, the
  `pass` the password step sent back: bound to the account and the PKCE
  challenge, good for 5 minutes, signed with a key made at each server start.
  A missing, forged or expired `pass` answers `error=expired` and asks for the
  password again (US-P116.1.3).
- A refusal (no usable key, bad PKCE challenge, fingerprint mismatch, too many
  browsers) is shown on the connect page with its status and a Close link,
  instead of a redirect back to the client. The redirects of the page are
  `303`.
- The password forms show the account email, so password managers fill the
  right sign-in.

## [0.1.8] - 2026-12-13

### Fixed

- The release image really ships the EE license checker v0.1.1: 0.1.7 was
  still built with v0.1.0, so licenses issued by melaio.com failed with
  "this license key's signature is not valid".

## [0.1.7] - 2026-12-13

### Changed

- The image ships the EE license checker v0.1.1: it trusts the license
  signing key melaio.com issues licenses with. Licenses signed with the
  earlier key no longer verify.
- `docker-compose.build.yml` builds with EE `v0.1.1` by default, the same
  tag the release workflow uses.

## [0.1.6] - 2026-12-13

### Changed

- The admin console and the server's own pages have a refreshed look: a
  softer highlight for the current page, picked rows and the bulk bar,
  clearer borders and hover states on inputs and buttons, the user filter
  tabs as a segmented control, and a header that stays on top while
  scrolling.

## [0.1.5] - 2026-12-13

### Added

- An approved extension lists every browser of the account with
  `GET /api/extension/devices?all=1` (`API-EXT-PENDING`, US-P117.1.1):
  pending and approved, metadata only (never a public key), which one it is,
  and whether the account has a keyring. Without `all=1` the answer is the
  waiting list older extensions know.
- `API-VAULT-TEAM-PENDING` names the members holding the team key at the
  team's current version (`holders`, US-P117.1.2).

### Changed

- The team setting reads "Auto-confirm new members".

## [0.1.4] - 2026-12-13

### Added

- The web vault opens the account's keyring (`GET /api/vault/keyring`) with the
  account's master password, the one the extension asks for, and opens only the
  vault keys that keyring wrapped for it and MACed (US-P114.2.4). It makes no
  key of its own and waits for no approval; a vault whose key it can't trust is
  named instead of opened.
- An admin's or owner's paired browser publishes their team's first vault key
  at the team's current version when nobody holds one (`API-VAULT-KEYS-WRAP`,
  US-SH1.4.2 AC2), so a team made in the web vault can be set up from the
  browser extension.
- A team invitation lets the person it is for sign up from its link
  (`API-AUTH-SIGNUP`, the `team` field) whatever `SIGNUP_MODE` is; in `invite`
  and `approve` modes the account waits for an admin. Sign-up and sign-in keep
  a `next` path, so the person lands back on the invitation once signed in.
- `ORG_NAME` also shows under the app title on the server's pages, and
  SCR-AUTH-SIGNIN is centered.

### Changed

- The web vault's screens are Connect (sign in on the server's connect page),
  the account's keyring (loading, missing, or a failure with Try again),
  Unlock, and the vault; SCR-VAULTWEB-SETUP and SCR-VAULTWEB-WAITING are
  retired.
- Deleting a team asks for its name again in a dialog; the invite form, an
  account's detail and that dialog share one modal.

## [0.1.3] - 2026-12-13

### Fixed

- The server's tests accept the 301 that Go 1.25's ServeMux returns for an
  unclean SPA path, so CI is green on the toolchain the module names. The
  image is the same code as 0.1.2; this tag exists to publish it.

## [0.1.2] - 2026-12-13

### Added

- `docker-compose.yml` runs the published official ee image with Docker
  Compose, or builds it from this checkout and the sibling
  `../melaio-vault-server-ee` checkout with `--build`; `EDITION=core` builds
  the pure AGPL edition instead.

### Changed

- The admin Users screen folds its filters into one panel, and a user's detail
  and the invite form open as modals. The account's fields in the detail show
  as a labelled table.

### Fixed

- The console works for a browser still waiting for approval that also sends
  its session cookie (US-SH3.4.1).

## [0.1.1] - 2026-12-13

### Added

- The admin console (US-SH3) at the server's URL: Vault, Teams, and Admin ›
  Users, Teams and License, in English or Vietnamese and the system's light or
  dark theme.
- Admin user management: approve or reject sign-ups, invite links, lock,
  unlock, change roles, bulk actions and CSV export, and per-user sessions and
  devices (API-ADMIN-USERS, API-ADMIN-USER-*, API-ADMIN-USERS-BULK,
  API-ADMIN-USERS-EXPORT).
- Sign-ups are verified by a 6-digit code emailed to the address when
  `SMTP_URL` is set (API-AUTH-SIGNUP-VERIFY).
- `ORG_NAME` shows the organization under the app title in clients.
- The License screen tells a build without the EE module that it can't read
  license keys, instead of offering the key form.

### Changed

- The console is the server's homepage, and the sidebar items have inline SVG
  icons.

## [0.1.0] - 2026-12-12

### Added

- Docker image `ghcr.io/melaio/vault-server`: the Go server and the web vault,
  built from its public source, in one non-root container (US-SH1.1.1).
- SQLite (default, `/data/vault.db`) or PostgreSQL through `DATABASE_URL`, with
  one set of migrations.
- `GET /healthz` (API-SYS-HEALTH).
- `GET /api/server/info` (API-SERVER-INFO): `{selfHosted: true, edition,
  version}` without sign-in, so the extension can connect to a self-hosted
  server (US-SH2.4.1 AC1).
- P114: API-VAULT-KEYS-WRAP and each wrap of API-VAULT-ROTATE take `mac` and
  `signature`, returned by API-VAULT-KEYS-LIST; API-VAULT-KEYRING-* take and
  return `signingKey`. The server checks their format only (US-SH1.4.2 AC9,
  AC10).
- Pairing takes the 26-character fingerprint (128 bits) and still the 8 of
  older clients; the connect page shows it in groups of four (US-SH1.3.1 AC11).
- A browser pairs only with the account's Melaio password: the connect page
  asks for it (US-P116.1.3).
- Team invitations are emailed through `SMTP_URL` (STARTTLS or smtps, e.g.
  Gmail with an App Password) and `SMTP_FROM`; API-TEAM-INVITE-CREATE answers
  `mailed: true` when the email went, and still makes the invitation when it
  didn't (US-SH1.5.1 AC5).
- `vault-server new-epoch`, to run after restoring a backup.
- Security headers on every response; HSTS when `PUBLIC_URL` is https.
- CORS for a client or web vault on another origin, through `CORS_ORIGINS`.
- Local accounts (US-SH1.2.1): `/setup` with a setup token from the log
  (API-AUTH-SETUP), sign-in with a rate limit (API-AUTH-SIGNIN), single-use
  invite links (API-ADMIN-INVITE, API-AUTH-SIGNUP, `OPEN_SIGNUP`), password
  change (API-AUTH-PASSWORD), account lock (API-ADMIN-USER-LOCK,
  API-ADMIN-USER-UNLOCK). Passwords are argon2id hashes of at least 12
  characters.
- 7-day sessions, as a cookie or `Authorization: Bearer`: melaio-one's
  `/app/sign-in` (API-AUTH-APP-SIGNIN), `/api/auth/get-session`
  (API-AUTH-SESSION) and `/api/auth/sign-out` (API-AUTH-SIGNOUT).
- `GET /api/teams` (API-TEAM-LIST).
- Pairing browsers (US-SH1.3.1): the connect page (SCR-PAIR-CONNECT,
  API-PAIR-APPROVE), one-time PKCE codes traded for 90-day device tokens with
  a limit of 10 failures a minute per IP (API-EXT-TOKEN), and
  `GET /api/extension/me` with the server's `epoch` (API-EXT-ME).
  `WEB_ORIGINS` is now read.
- Approving, denying and revoking browsers (US-SH1.3.2): the app lists and
  revokes them (API-VAULT-DEVICES, API-VAULT-DEVICE-REVOKE), an approved
  extension approves or denies a waiting one (API-EXT-PENDING,
  API-EXT-DEVICE-APPROVE, API-EXT-DEVICE-DENY). The recovery key
  (API-VAULT-RECOVERY-GET, API-VAULT-RECOVERY-PUT, API-EXT-RECOVER) has a
  limit of 5 wrong keys an hour per account, counted in the audit.
- Syncing vault entries (US-SH1.4.1): changes since a cursor
  (API-VAULT-CHANGES), create and update with `If-None-Match` / `If-Match`
  and 409 conflicts (API-VAULT-ENTRY-PUT), the trash (API-VAULT-ENTRY-DELETE,
  API-VAULT-ENTRY-RESTORE, API-VAULT-TRASH) for personal and team vaults.
  Team members read; admins and owners write. 60 requests a minute per
  account. An hourly job purges tombstones and deleted teams after 30 days.
- Vault keys (US-SH1.4.2): wrapped keys for an account or a browser
  (API-VAULT-KEYS-LIST, API-VAULT-KEYS-WRAP), where the app's first wrap for a
  browser approves it; the account's public key (API-VAULT-IDENTITY-GET,
  API-VAULT-IDENTITY-PUT); the account's keyring sealed with the passphrase,
  keeping the replaced wrap for 30 days (API-VAULT-KEYRING-GET,
  API-VAULT-KEYRING-PUT), so a new browser opens the vault with sign-in and
  passphrase; team key rotation (API-VAULT-ROTATE). The first browser of an
  account not set up makes its keyring and personal key.
