---
id: API-ADMIN-USER-SESSIONS-DELETE
title: Sign every session of an account out
method: DELETE
path: /api/admin/users/{id}/sessions
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-SESSIONS-DELETE — Sign every session out

`DELETE /api/admin/users/{id}/sessions`

Ends every session of the account, so a lost laptop or a shared password
stops working at once. Device tokens are not sessions: revoke a browser with
[API-ADMIN-USER-DEVICE-DELETE](API-ADMIN-USER-DEVICE-DELETE.md). Self-hosted
server only. The console's SCR-ADMIN-USERS calls it.

## Request

An admin's session (cookie or bearer) or an admin's device token; `{id}` is
the account's id; no body. A browser's `Origin` must be the origin of
`PUBLIC_URL`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true,"ended":2}` | `ended` counts the sessions deleted. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin, or another site. |
| `404` | `{"error":"that account doesn't exist"}` | |

## Tests

- Unit: `internal/web/adminadvanced_test.go` (`TestAdminAdvancedUsersAPI`).
