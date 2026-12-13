---
id: API-ADMIN-USER-SESSION-DELETE
title: Sign one session of an account out
method: DELETE
path: /api/admin/users/{id}/sessions/{sid}
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-SESSION-DELETE — Sign one session out

`DELETE /api/admin/users/{id}/sessions/{sid}`

Ends one session of the account, named in the detail view. Ending it again
is `404`, so a double press is harmless. Self-hosted server only. The
console's SCR-ADMIN-USERS calls it.

## Request

An admin's session (cookie or bearer) or an admin's device token; `{id}` is
the account's id and `{sid}` the session's id; no body. A browser's `Origin`
must be the origin of `PUBLIC_URL`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin, or another site. |
| `404` | `{"error":"that session doesn't exist"}` | No such session for this account. |

## Tests

- Unit: `internal/web/adminadvanced_test.go` (`TestAdminAdvancedUsersAPI`).
