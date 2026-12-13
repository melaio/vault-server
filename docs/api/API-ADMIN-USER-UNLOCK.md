---
id: API-ADMIN-USER-UNLOCK
title: Unlock an account
method: POST
path: /api/admin/users/{id}/unlock
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-UNLOCK — Unlock an account

`POST /api/admin/users/{id}/unlock`

The admin unlocks an account locked by
[API-ADMIN-USER-LOCK](API-ADMIN-USER-LOCK.md). Its device tokens work again;
its old sessions don't (locking deleted them), so it signs in again.
Self-hosted server only. The console's SCR-ADMIN-USERS calls it.

## Request

As API-ADMIN-USER-LOCK.

## Responses

| Status | JSON body | When |
|---|---|---|
| `200` | `{"ok":true}` | Unlocked. |
| `401` | `{"error":"sign in first"}` | No session. |
| `402` | `{"error":"this server has reached its user limit: ask your admin to add seats"}` | Unlocking would take a seat and every seat is taken. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin. |
| `404` | `{"error":"that account doesn't exist"}` | |

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthInviteLink`),
  `test/contract/license_test.go` (`TestSeatLimit`).
- Unit: `internal/auth` (`TestLock`), `internal/web/auth_test.go`
  (`TestAdminInviteAndLock`).
