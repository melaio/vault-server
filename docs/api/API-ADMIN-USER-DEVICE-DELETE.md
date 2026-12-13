---
id: API-ADMIN-USER-DEVICE-DELETE
title: Revoke a browser of an account
method: DELETE
path: /api/admin/users/{id}/devices/{did}
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-DEVICE-DELETE — Revoke a browser

`DELETE /api/admin/users/{id}/devices/{did}`

Revokes one browser of the account: its device token, pairing codes and
wrapped keys go at once, and it must be approved again to open the vault.
The account's sessions stay. Self-hosted server only. The console's
SCR-ADMIN-USERS calls it.

## Request

An admin's session (cookie or bearer) or an admin's device token; `{id}` is
the account's id and `{did}` the browser's id; no body. A browser's `Origin`
must be the origin of `PUBLIC_URL`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | Revoked. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin, or another site. |
| `403` | `{"error":"that browser isn't yours"}` | The browser belongs to another account. |
| `404` | `{"error":"that browser isn't there"}` | |

## Tests

- Unit: `internal/web/adminadvanced_test.go` (`TestAdminAdvancedUsersAPI`).
