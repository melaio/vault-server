---
id: API-ADMIN-USER-LOCK
title: Lock an account
method: POST
path: /api/admin/users/{id}/lock
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-LOCK — Lock an account

`POST /api/admin/users/{id}/lock`

The admin locks an account: its sessions are deleted, and while it is locked
its sign-ins, sessions and device tokens get `401` from the next request on.
Unlock with [API-ADMIN-USER-UNLOCK](API-ADMIN-USER-UNLOCK.md). The server
always keeps one active admin. Self-hosted server only. The console's
SCR-ADMIN-USERS calls it.

## Request

An admin's session (cookie or bearer) or an admin's device token; `{id}` is
the account's id; no body. A browser's `Origin` must be the origin of
`PUBLIC_URL`.

## Responses

| Status | JSON body | When |
|---|---|---|
| `200` | `{"ok":true}` | Locked (`user.disabled_at` set). |
| `401` | `{"error":"sign in first"}` | No session. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin. |
| `404` | `{"error":"that account doesn't exist"}` | |
| `409` | `{"error":"you can't lock your own account"}` | |
| `409` | `{"error":"the server needs at least one admin"}` | It is the last active admin. |

## Tests

- Contract: `test/contract/adminusers_test.go` (`TestAdminRoleRace`),
  `test/contract/auth_test.go` (`TestAuthInviteLink`).
- Unit: `internal/auth` (`TestLock`), `internal/web/auth_test.go`
  (`TestAdminInviteAndLock`, `TestLockRefusesDeviceToken`).
