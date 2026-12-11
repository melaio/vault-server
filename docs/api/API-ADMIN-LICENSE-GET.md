---
id: API-ADMIN-LICENSE-GET
title: Read the license
method: GET
path: /api/admin/license
screens: []
---
# API-ADMIN-LICENSE-GET — Read the license

`GET /api/admin/license`

The admin reads the license in use: the plan, the seat limit, the seats in
use, and the key's owner and expiry. SCR-ADMIN-LICENSE (`/admin/license`)
shows the same view, rendered by the server (US-SH2.1.2 AC1). Self-hosted
server only.

## Request

An admin's session, as a cookie or a bearer token. No body, no parameters.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | a license view, below | |
| `401` | `{"error":"sign in first"}` | No session. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't an admin. |

| Field | Type | Meaning |
|---|---|---|
| `plan` | `"free"`, `"team"` or `"expired"` | `free` without a key or with a key the build refused; `team` with a valid key, in date or in its 14-day grace period; `expired` after that. |
| `seats` | int | The seat limit: the key's number of users, or `5` on the free plan. |
| `used` | int | Accounts that aren't locked, plus invite links that are still live and unused. |
| `licenseId` | string | The key's id. Omitted without a key. |
| `customer` | string | The key's owner. Omitted without a key. |
| `expiresAt` | string | The key's expiry, RFC 3339 UTC. Omitted without a key. |
| `grace` | bool | `true` between `expiresAt` and 14 days after it. |
| `source` | `"env"`, `"admin"` or `"none"` | `env`: the key is `LICENSE_KEY`; `admin`: pasted at `/admin/license`; `none`: no key. |

The key itself is never returned, only its `licenseId`.

When a key is refused (a build without the EE module, or a bad `LICENSE_KEY`),
the server runs the free plan: `plan` is `"free"`, `seats` is `5`, and
`source` still says where the key came from. A key an admin pastes is checked
before it is saved (API-ADMIN-LICENSE-PUT), so `admin` is always a key the
build accepted.

## Example

```sh
$ curl -s https://vault.example.com/api/admin/license -H 'Authorization: Bearer …'
{"plan":"team","seats":20,"used":3,"licenseId":"lic_7Q…","customer":"Example Co","expiresAt":"2027-06-01T00:00:00Z","grace":false,"source":"admin"}
```

## Tests

- Contract: `test/contract/license_test.go` (`TestLicenseAdmin`,
  `TestLicenseFromEnv`).
- Unit: `internal/license` (`TestServiceKey`), `internal/web/license_test.go`
  (`TestAdminLicensePage`).
