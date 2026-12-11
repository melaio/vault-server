---
id: API-ADMIN-USER-LOCK
title: Lock an account
method: POST
path: /admin/users/{id}/lock
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-LOCK — Lock an account

`POST /admin/users/{id}/lock`

The admin locks an account: its sessions are deleted, and while it is locked
its sign-ins, sessions and device tokens get `401` from the next request on.
Unlock with [API-ADMIN-USER-UNLOCK](API-ADMIN-USER-UNLOCK.md). Self-hosted
server only.

## Request

An admin's session (cookie or bearer); `{id}` is the account's id. A form
(SCR-ADMIN-USERS) or a JSON object (`{}`); a browser's `Origin` must be the
origin of `PUBLIC_URL`.

## Responses

| Status | JSON body | When |
|---|---|---|
| `200` | `{"ok":true}` | Locked (`user.disabled_at` set). A form gets `303` to `/admin/users`. |
| `401` | `{"error":"sign in first"}` | No session. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin. |
| `404` | `{"error":"that account doesn't exist"}` | |
| `409` | `{"error":"you can't lock your own account"}` | |

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthInviteLink`).
- Unit: `internal/auth` (`TestLock`), `internal/web/auth_test.go`
  (`TestAdminInviteAndLock`, `TestLockRefusesDeviceToken`).
