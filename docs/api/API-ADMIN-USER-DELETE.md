---
id: API-ADMIN-USER-DELETE
title: Delete an account
method: DELETE
path: /api/admin/users/{id}
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-DELETE — Delete an account

`DELETE /api/admin/users/{id}`

Deletes the account and everything it owns: its sessions, credentials,
browsers, keys, keyring, recovery key, personal vault and its personal vault
audit. Its team memberships go; teams do not, and a team it created keeps
with `created_by` empty. The caller can't delete its own account, and the
server always keeps one active admin. Self-hosted server only. The console's
SCR-ADMIN-USERS calls it, after the admin types the account's email.

## Request

An admin's session (cookie or bearer) or an admin's device token; `{id}` is
the account's id; no body. A browser's `Origin` must be the origin of
`PUBLIC_URL`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | Deleted. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin, or another site. |
| `404` | `{"error":"that account doesn't exist"}` | |
| `409` | `{"error":"you can't delete your own account"}` | |
| `409` | `{"error":"the server needs at least one admin"}` | It is the last active admin. |

## Tests

- Unit: `internal/web/adminadvanced_test.go` (`TestAdminAdvancedUsersAPI`).
