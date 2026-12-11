---
id: API-ADMIN-LICENSE-DELETE
title: Remove the license key
method: DELETE
path: /api/admin/license
screens: []
---
# API-ADMIN-LICENSE-DELETE — Remove the license key

`DELETE /api/admin/license`

The admin removes the key they pasted; the server goes back to the free plan
at once. A `LICENSE_KEY` is never removed by this call (`409`). The license
clock isn't reset. Self-hosted server only.

## Request

An admin's session (cookie or bearer); a browser's `Origin` must be the origin
of `PUBLIC_URL`, otherwise `403`. No body.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | a license view of the free plan: `{"plan":"free","seats":5,"used":…,"grace":false,"source":"none"}` | The saved key was removed (or there was none). |
| `401` | `{"error":"sign in first"}` | No session. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't an admin. |
| `403` | `{"error":"that request came from another site"}` | `Origin` is another site. |
| `409` | `{"error":"the license is set by LICENSE_KEY"}` | `LICENSE_KEY` is set and wins. |

## Example

```sh
$ curl -s -X DELETE https://vault.example.com/api/admin/license -H 'Authorization: Bearer …'
{"plan":"free","seats":5,"used":2,"grace":false,"source":"none"}
```

## Tests

- Contract: `test/contract/license_test.go` (`TestLicenseAdmin`,
  `TestLicenseFromEnv`).
- Unit: `internal/license` (`TestServiceKey`).
