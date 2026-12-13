---
id: API-ADMIN-USER
title: One account, with its browsers, sessions and teams
method: GET
path: /api/admin/users/{id}
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER — One account

`GET /api/admin/users/{id}`

The account, its browsers, its live sessions and its teams, for the admin's
detail panel. It carries no key, no wrap and no item. Self-hosted server
only. The console's SCR-ADMIN-USERS calls it.

## Request

An admin's session (cookie or bearer) or an admin's device token; `{id}` is
the account's id.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"user":{AdminUser},"devices":[{"id","name","kind","fingerprint","createdAt","lastUsedAt","approvedAt"}],"sessions":[{"id","ip","userAgent","createdAt","updatedAt","expiresAt"}],"teams":[{"id","name","role"}]}` | Browsers not revoked, sessions not expired, teams not deleted; `approvedAt` is null for a browser that still waits. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin. |
| `404` | `{"error":"that account doesn't exist"}` | |

## Tests

- Unit: `internal/web/adminadvanced_test.go` (`TestAdminAdvancedUsersAPI`).
