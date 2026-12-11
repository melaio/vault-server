---
id: API-ADMIN-LICENSE-PUT
title: Save a license key
method: PUT
path: /api/admin/license
screens: []
---
# API-ADMIN-LICENSE-PUT — Save a license key

`PUT /api/admin/license`

The admin pastes a license key. The server checks it offline and, when the
Checker (`internal/license`) accepts it, saves it; it is in use from the next
request on. A key that is refused changes nothing: the saved key stays as it
was. Self-hosted server only.

## Request

An admin's session (cookie or bearer); a browser's `Origin` must be the origin
of `PUBLIC_URL`, otherwise `403`. A JSON object or a form:

| Field | Type | Required | Rule |
|---|---|---|---|
| `key` | string | Yes | The signed key; surrounding whitespace is trimmed. |

The key is never logged; the server logs only its `licenseId`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | a license view, as API-ADMIN-LICENSE-GET | The key was accepted and saved. |
| `400` | `{"error":"paste a license key"}` | `key` is empty. |
| `400` | `{"error":"<the Checker's message>"}` | The key was refused; the saved key is unchanged. On a build without the EE module the message is `this build can't read license keys: use the official image`. |
| `401` | `{"error":"sign in first"}` | No session. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't an admin. |
| `403` | `{"error":"that request came from another site"}` | `Origin` is another site. |
| `409` | `{"error":"the license is set by LICENSE_KEY"}` | `LICENSE_KEY` is set and wins. |

## Example

```sh
$ curl -s -X PUT https://vault.example.com/api/admin/license -H 'Authorization: Bearer …' \
    -H 'Content-Type: application/json' -d '{"key":"MLV1.…"}'
{"plan":"team","seats":20,"used":1,"licenseId":"lic_7Q…","customer":"Example Co","expiresAt":"2027-06-01T00:00:00Z","grace":false,"source":"admin"}
```

## Tests

- Contract: `test/contract/license_test.go` (`TestLicenseAdmin`,
  `TestLicenseFromEnv`).
- Unit: `internal/license` (`TestServiceKey`).
