---
id: API-ADMIN-USERS-EXPORT
title: Export the accounts as CSV
method: GET
path: /api/admin/users/export
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USERS-EXPORT — Export the accounts as CSV

`GET /api/admin/users/export`

Every account the filters of [API-ADMIN-USERS](API-ADMIN-USERS.md) match,
as CSV, up to 10000 rows. It carries names, emails, roles and usage counts,
never an item, a key or a wrap. Self-hosted server only. The console's
SCR-ADMIN-USERS calls it.

## Request

An admin's session (cookie or bearer) or an admin's device token.

| Query | Meaning |
|---|---|
| `status`, `q`, `role`, `team`, `from`, `to` | The same filters as API-ADMIN-USERS. |
| `sort`, `dir` | The same order as API-ADMIN-USERS. |

`cursor` and `limit` are ignored: the export takes the first 10000 matches.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | CSV, `Content-Type: text/csv; charset=utf-8`, `Content-Disposition: attachment` | A UTF-8 BOM, then `email,name,role,status,createdAt,lastSeenAt,lastIp,devices,teams` and one row per account. |
| `400` | `{"error":"…"}` | A filter that isn't valid, as in API-ADMIN-USERS. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin. |

## Tests

- Unit: `internal/web/adminadvanced_test.go` (`TestAdminAdvancedUsersAPI`).
