# Melaio Vault Server

[![CI](https://github.com/melaio/vault-server/actions/workflows/ci.yml/badge.svg)](https://github.com/melaio/vault-server/actions/workflows/ci.yml)
[![License: AGPL-3.0-only](https://img.shields.io/badge/license-AGPL--3.0--only-blue.svg)](LICENSE)
[![Go 1.25](https://img.shields.io/badge/go-1.25-00ADD8.svg)](go.mod)

A self-hosted, zero-knowledge server for [Melaio](https://melaio.com) Vault.
Run it on your own infrastructure instead of melaio.com, for yourself or for a
team.

![The Melaio browser extension's vault: entries on the left, the selected entry's secrets on the right](docs/extension-vault.jpg)

> **Status: v0.3.0.** The current self-host release. Accounts, devices, vault
> sync, teams and the offline license key are implemented, and the contract suite
> runs the same tests against melaio.com's server. See
> [CHANGELOG.md](CHANGELOG.md) for what each release changed.

## What it is

- **One container.** A single Go binary in one Docker image. The image also
  serves the static build of the Melaio web vault on the same origin.
- **Wire-compatible with melaio.com.** The Melaio browser extension, the web
  vault and the Melaio desktop app work against it by changing only their API
  base URL. The paths, headers, JSON bodies and errors are the same.
- **Zero-knowledge.** The server stores ciphertext, wrapped keys and recovery
  blobs only. All encryption and decryption happens on the client; the server
  never sees a vault key or a plaintext entry.
- **Personal and team vaults.** It covers teams, roles, invites and team key
  rotation.
- **Your choice of storage.** SQLite by default (one file, easy to back up), or
  PostgreSQL through `DATABASE_URL`.
- **Local accounts.** Email and password: the first admin sets the server up
  with a token from the log, and everyone else signs up on their own
  (`SIGNUP_MODE=open`: anyone gets in; `approve`: an admin approves each
  account) or joins through an invite link (`invite`, the default). A team invitation
  lets the invited address sign up; in `approve` and `invite` modes that
  account waits for an admin.

## Security model

| The server holds | The server never holds |
|---|---|
| Encrypted entries (ciphertext + nonce) | Your master key or vault keys |
| Vault keys wrapped to each device / member | Plaintext entries |
| A hash of your recovery verifier and the encrypted recovery blob | Your recovery key |
| Account data, sessions, device tokens (hashed), audit log | |

### Share links

A share link (`/s/<id>#<key>`, API `API-VAULT-SHARE-*`) hands one item to
someone with no account, for a while or a few views. The extension seals the
item's copy before sending it; the key stays after `#`, which browsers never
send.

| The server sees | The server never sees |
|---|---|
| The sealed copy (AES-256-GCM ciphertext + nonce), at most 64 KB | The link's key, or the item in clear |
| The SHA-256 of the link's access code | The access code itself |
| Who made the link, when, its expiry, views allowed and used | The item's name, kind or id |
| The IP of each open, for the rate limit (30 opens a minute) | |

The row is deleted when the link is revoked or used up, and by the hourly
purge once it has expired. An unknown, expired, used-up or revoked link and a
wrong access code all get the same 404.

**If the server is taken over.** The page that opens a link is the web vault
this server serves, so whoever controls the server (or the files in
`WEB_DIR`) can serve a page that reads the key from the address bar and the
item when the recipient presses View. Encryption protects a link against a
stolen database or backup, not against a server that is serving changed code.
Keep the image and `WEB_DIR` under your control, and tell users to share with
short expiries and one view. The link page must be part of the web vault you
serve; the extension's `npm run e2e:share-link` checks the whole flow against
a local server.

TLS is the job of a reverse proxy in front of the server (see the quick start).
To report a vulnerability, follow [SECURITY.md](SECURITY.md); please don't open
a public issue.

## Quick start

```sh
docker run -d --name melaio-vault \
  -p 127.0.0.1:8080:8080 \
  -v melaio-vault:/data \
  -e PUBLIC_URL=https://vault.example.com \
  --stop-timeout 15 \
  ghcr.io/melaio/vault-server:latest
```

With no variable at all, the server listens on port 8080 and keeps everything
in one SQLite file, `/data/vault.db`. It runs as a non-root user (uid 65532).
On `docker stop` it stops taking requests and gives running ones up to 10
seconds; `--stop-timeout 15` keeps Docker from killing it before that.

Or with [Docker Compose](docker-compose.yml), which runs the published
official ee image (`ghcr.io/melaio/vault-server:latest`) and keeps the
database in a named volume:

```sh
cp .env.example .env    # set PUBLIC_URL, and LICENSE_KEY for more than 5 users
docker compose up -d
```

To build the image from source instead — this checkout plus the sibling
`../melaio-vault-server-ee` checkout (the `ee` build context) — add the build
override: `docker compose -f docker-compose.yml -f docker-compose.build.yml
up -d --build`. Set `EDITION=core` in `.env` to build the pure AGPL edition.
`docker compose pull` refreshes the `latest` image.

Check it with `curl http://127.0.0.1:8080/healthz`, which answers
`{"ok":true}` once the database is ready.

Then open `https://vault.example.com/setup` to create the first admin account.
It asks for the setup token that the server writes to its log at each start
while it has no account (`docker logs melaio-vault 2>&1 | grep setup_token`).

To put it behind [Caddy](https://caddyserver.com), which gets TLS certificates
for you, use this `Caddyfile`:

```caddyfile
vault.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

The server only believes `X-Forwarded-For`, `X-Real-IP` and
`X-Forwarded-Proto` from the proxies listed in `TRUST_PROXY`; the client IP
in sessions and the audit log comes from those headers only then. Without it
the server records the proxy's own address (often a private `172.x` one).

With Caddy on the Docker host, the container sees it as the Docker bridge
gateway, so set `-e TRUST_PROXY=172.17.0.1` (check yours with
`docker network inspect bridge`). With Compose, the proxy is on a project
network: use that subnet, e.g. `TRUST_PROXY=172.20.0.0/16`. Existing sessions
keep the IP they were made with; new sign-ins record the real one.

To build the image yourself (the web vault in `web/` is built into it):

```sh
# The official image: the AGPL core plus the EE license module (see License).
docker build --build-context ee=../melaio-vault-server-ee \
  -t ghcr.io/melaio/vault-server .

# A pure AGPL-3.0-only build, without the EE module.
docker build --build-arg EDITION=core -t ghcr.io/melaio/vault-server .
```

`EDITION` is `ee` by default and adds the license-key checker of
`github.com/melaio/vault-server-ee` under its own license, taken from the `ee`
build context at the fixed tag in `EE_VERSION` (default `v0.1.1`). With
`EDITION=core` the server is built from this repository alone and runs the free
plan of up to 5 users. `GET /api/server/info` answers `edition: "ee"` or
`edition: "core"` to match. The build argument `GO_TAGS=dev` builds a dev image
whose endpoints answer with an `X-Api-Id` header.

Then point your clients at `https://vault.example.com`:

- **Browser extension:** [install it from the Chrome Web Store](https://chromewebstore.google.com/detail/melaio-password-manager/mjgeiihgfcmehfmneoiofgaaejakkidg), then set the server URL in its options.
- **Web vault:** it is already served by this server at the same URL.
- **Desktop app:** set the vault server URL in its settings.

## Admin console

Once a browser is connected and its vault is open, the web vault at the
server's URL is a console with a sidebar, in English or Vietnamese and in the
system's light or dark theme:

- **Vault** (`/vault`): your items.
- **Teams** (`/teams`): your teams, the invitations sent to you, members,
  invitations and settings. Confirming a member, creating a team's first key,
  rotating it and making someone an admin need your account's signing key, so
  they stay in the Melaio extension or Melaio One; the console shows the
  fingerprint to compare and reminds you when a key needs rotating.
- **Admin** (admins only):
  - **Users** (`/admin/users`): accounts by status (pending, active,
    locked), the seats in use, invite links, approve or reject sign-ups,
    lock, unlock and change who is an admin.
  - **Teams** (`/admin/teams`): every team on the server, with removal of a
    member or of an invitation when a team's owner is away.
  - **License** (`/admin/license`): the plan, the seats and the license key.

The sign-in, sign-up, password and connect pages use the same stylesheet
(`/base.css`), served by this server.

## Configuration

All settings are environment variables. [`.env.example`](.env.example) lists
every one with a comment.

| Variable | Default | Meaning |
|---|---|---|
| `PUBLIC_URL` | `http://localhost:8080` | The URL users reach the server at. Used for redirects and secure cookies. |
| `ORG_NAME` | *(empty)* | The organization this server belongs to; clients show it under the app's title. Empty means no name. |
| `LISTEN_ADDR` | `:8080` | Address the HTTP server listens on. |
| `DATABASE_URL` | `sqlite:///data/vault.db` | `sqlite://<path>` or `postgres://…`. Both use the same migrations, which run at start-up. |
| `WEB_DIR` | `web/dist` (`/app/web/dist` in the image) | The static build of the web vault. |
| `TRUST_PROXY` | *(empty)* | IPs or CIDRs of reverse proxies whose `X-Forwarded-For`, `X-Real-IP` and `X-Forwarded-Proto` are trusted, comma-separated. Set it behind a proxy, or sessions and the audit log record the proxy's address. |
| `WEB_ORIGINS` | *(empty)* | Extra web vault origins allowed as pairing redirects. |
| `EXTENSION_IDS` | *(empty)* | Comma-separated Chrome extension ids (32 letters a–p) allowed to receive a pairing code, as `chrome-extension://<id>/` or `https://<id>.chromiumapp.org/`, and to sign in by themselves (API-EXT-SIGNIN). Empty: any extension, with a warning at start. Set it to your extension's id. |
| `CORS_ORIGINS` | *(empty)* | Origins allowed to call `/api` from another origin with a Bearer token, e.g. a web vault hosted elsewhere. Off by default. |
| `SIGNUP_MODE` | `invite` | Who may create an account: `invite` (only from an invite link or a team invitation; a team invitation's account waits for an admin), `approve` (anyone signs up, an admin approves the account before it can sign in; it takes no seat until then) or `open` (anyone, at once). |
| `OPEN_SIGNUP` | `false` | Older form of `SIGNUP_MODE=open`. Set with another `SIGNUP_MODE`, the server won't start. |
| `LICENSE_KEY` | *(empty)* | A license key for more than 5 users. When set, it wins over a key pasted in the console's Admin › License, which then can't be changed there. The key is never logged, only its license ID. Without a key the server is free for up to 5 users; existing users never lose access. |
| `FEATURE_SSH_SYNC` | `true` | Whether SSH hosts, keys and snippets can be added and edited, in personal and team vaults. Existing ones can always be read and deleted. Like every `FEATURE_*` setting, it applies until an admin saves Admin › Features in the console; what was saved there then wins. |
| `FEATURE_DB_SYNC` | `true` | The same for databases (S3 included) and brokers. |
| `FEATURE_TEAMS` | `true` | Whether teams can be created and team vaults changed. Team vaults can always be read. |
| `FEATURE_SHARE_LINKS` | `true` | Whether share links can be created and opened. |
| `FEATURE_EXTENSION_PAIRING` | `true` | Whether new browser extensions and the mobile app can connect. Those already connected keep working, and the web vault can always connect. |
| `SMTP_URL` | *(empty)* | Optional email for team invitations, sign-up codes and password reset links (SCR-AUTH-FORGOT; without it that page tells people to ask the admin): `smtp://user:pass@host:587` (STARTTLS) or `smtps://user:pass@host:465`, user and password percent-encoded (`@` is `%40`). Gmail: `smtp://you%40gmail.com:<app password>@smtp.gmail.com:587`, with 2-Step Verification and an App Password. The password only goes over TLS. Without it, the inviter gets the link to pass on (`mailed: false`). |
| `SMTP_FROM` | SMTP_URL's user, when it is an address | The From header, e.g. `Melaio Vault <you@gmail.com>`. |

## Pricing

- **Free:** the server is free to run. Personal use is unlimited, and a team
  of up to 5 active users gets every feature.
- **Team:** beyond 5 active users, a license key costs $3 per active user per
  month, billed annually, for the users above the 5 free ones. The server's
  admin buys it for the whole server; members don't pay.
- **Enterprise:** SCIM, high availability, audit export and an SLA. Contact us.

The clients (browser extension, web vault, desktop app) are always free. The
license key is checked on your server, offline; nothing calls melaio.com. If a
key expires or the server goes over its user count, only inviting new users
stops: everyone keeps reading, filling and exporting their vault.

## Backup and restore

**SQLite.** Copy the database with SQLite's online backup, which is safe while
the server runs:

```sh
docker run --rm -v melaio-vault:/data -v "$PWD":/backup alpine \
  sh -c 'apk add --no-cache sqlite >/dev/null && sqlite3 /data/vault.db ".backup /backup/vault-$(date +%F).db"'
```

**PostgreSQL.** Use `pg_dump` / `pg_restore` as usual.

**Restoring.** Clients remember the latest version of each entry they have
seen; after a restore the data may be older than that. Always end a restore
with `new-epoch`, which tells the clients to forget those versions:

1. Stop the server: `docker stop melaio-vault`.
2. Put the backup back. For SQLite, copy it over `/data/vault.db` in the
   volume and delete `/data/vault.db-wal` and `/data/vault.db-shm` if they
   exist. For PostgreSQL, `pg_restore` into the database.
3. Set a new epoch, with the server still stopped:
   `docker run --rm -v melaio-vault:/data ghcr.io/melaio/vault-server new-epoch`
   (add `-e DATABASE_URL=…` for PostgreSQL).
4. Start the server: `docker start melaio-vault`.

## Development

You need:

- Go 1.25 or newer.
- Node.js 22 and pnpm, for the web vault in `web/` (React + Vite):
  `cd web && pnpm install && pnpm test`.
- Docker, for the image and the PostgreSQL tests.

To check the code:

```sh
go vet ./...
go test -race ./...
go test -race -tags dev ./internal/web   # the dev build (X-Api-Id)
```

The ee edition (the official image) also checks the contract suite against
the EE module, checked out at `./vault-server-ee`:

```sh
cp go.sum go.ee.sum
go test -race -overlay=go.ee.overlay.json -modfile=go.ee.mod -tags ee ./test/contract
```

The store, `internal/auth` and the contract suite (`test/contract`) also run on PostgreSQL when
`TEST_DATABASE_URL` points at an empty database they may wipe:

```sh
docker run -d --rm --name vault-pg -e POSTGRES_PASSWORD=postgres -p 5432:5432 postgres:17-alpine
TEST_DATABASE_URL='postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable' \
  go test -race -p 1 ./internal/store ./internal/auth ./test/contract
```

`BASE_URL=<url> go test ./test/contract` runs the contract suite against a
running server instead.

To build the image and check it end to end (needs Docker):

```sh
scripts/image-test.sh
```

Work is spec-driven: read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a
pull request.

## Contributing

Contributions are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md). Every commit
needs a Developer Certificate of Origin sign-off (`git commit -s`). Everyone
taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md).

## License

Copyright © Melaio contributors.

Melaio Vault Server is free software, licensed under the
[GNU Affero General Public License v3.0 only](LICENSE) (`AGPL-3.0-only`). If you
run a modified version as a network service, you must offer its source code to
its users.

The official image `ghcr.io/melaio/vault-server` contains code under two
licenses: this repository under `AGPL-3.0-only`, and the license-key checker of
[`github.com/melaio/vault-server-ee`](https://github.com/melaio/vault-server-ee)
under its own source-available commercial license, which is not AGPL and is not
part of this repository. Build with `--build-arg EDITION=core` for a pure
AGPL-3.0-only server: it runs the free plan of up to 5 users and can't read a
license key.
