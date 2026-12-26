---
id: API-SERVER-INFO
title: Server info
method: GET
path: /api/server/info
screens: []
---
# API-SERVER-INFO — Server info

`GET /api/server/info`

Tells a client that it talks to a self-hosted Melaio Vault server, which
edition and version, and the organization the server belongs to. The
extension calls it when the user enters a server address (US-P112.1.1 AC4):
it only accepts a server whose body says `selfHosted: true`.

This endpoint exists only on the self-hosted server; melaio.com has no
equivalent.

## Request

No authentication, no parameters, no body. The server reads no cookie and no
token, so a client may call it before it trusts the server. A wrong or expired
`Authorization` header does not give a `401`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"selfHosted":true,"edition":"core","version":"1.2.3","orgName":""}` | Any caller without an admin session or device token. |
| `200` | the same, plus the license fields below | An admin, by a session or a `mld_…` device token (US-SH2.4.1 AC2). |

| Field | Type | Meaning |
|---|---|---|
| `selfHosted` | `true` | Always `true`. |
| `edition` | `"core"` or `"ee"` | `core` for the AGPL build, `ee` with the EE module (US-SH2.3.1). |
| `version` | string | The release the binary was built from; `dev` for a build without one. |
| `signupMode` | `"invite"`, `"approve"` or `"open"` | `SIGNUP_MODE` (US-SH3.3.1): whether a client offers to create an account. |
| `orgName` | string | `ORG_NAME`: the organization this server belongs to, shown by clients under the app's title (`""` when unset). |
| `features` | object | Which features are on, each `true` or `false`: `sshSync`, `dbSync`, `teams`, `shareLinks`, `extensionPairing` (API-ADMIN-FEATURES-GET says what each controls). A server before them sends none: treat every feature as on. |
| `plan` | `"free"`, `"team"` or `"expired"` | Admin only. The plan in use (US-SH2.2.2). |
| `seats` | int | Admin only. The key's users, or `5` on the free plan. |
| `used` | int | Admin only. Accounts that aren't locked, plus live unused invites. |
| `inviteBlocked` | bool | Admin only. `true` when `used >= seats`. |
| `grace` | bool | Admin only. `true` from `expiresAt` to 14 days after it. |
| `expiresAt` | string or null | Admin only. The key's expiry, RFC 3339 UTC; `null` without a key. |

The response is `application/json; charset=utf-8` with `Cache-Control: no-store`.

In a dev build the response carries `X-Api-Id: API-SERVER-INFO`.

Only an admin's session or device token gets the license fields. Anyone else,
or a wrong or expired token, gets the fields above and never a `401`
(US-SH2.4.1 AC3). `licenseId` and `customer` (the key's owner) are never in
this body. No field here turns a personal feature off (AC4).

## Example

```sh
$ curl -s http://localhost:8080/api/server/info
{"edition":"core","features":{"sshSync":true,"dbSync":true,"teams":true,"shareLinks":true,"extensionPairing":true},"orgName":"","selfHosted":true,"signupMode":"invite","version":"dev"}
```

## Tests

- Contract: `test/contract/server_test.go` (`TestServerInfo`),
  `test/contract/license_test.go` (`TestServerInfoLicense`, the admin license
  fields), on SQLite and PostgreSQL; skipped against melaio.com
  (`CONTRACT_UPSTREAM`).
- Unit: `internal/web/serverinfo_test.go` (`TestServerInfo`,
  `TestServerInfoEdition`).
