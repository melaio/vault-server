---
id: API-ADMIN-USERS
title: The server's accounts, for the admin
method: GET
path: /api/admin/users
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USERS — The server's accounts

`GET /api/admin/users`

Lists the accounts by email, 50 a page, with each status's count
(US-SH3.2.1 AC1). Self-hosted server only.

## Request

An admin's session (cookie or bearer) or an admin's device token.

| Query | Meaning |
|---|---|
| `status` | Optional: `active`, `pending` or `locked`. |
| `q` | Optional: part of the email or the name, case-insensitive. |
| `role` | Optional: `admin` or `user`. |
| `team` | Optional: only accounts that belong to this team id. |
| `from`, `to` | Optional: `YYYY-MM-DD` bounds on `createdAt`; `to` includes that day. |
| `sort` | Optional: `email` (default), `name`, `created`, `lastSeen`, `devices` or `teams`. |
| `dir` | Optional: `asc` (default) or `desc`. |
| `limit` | Optional: 1–200 accounts a page; 50 by default. The CSV export allows up to 10000. |
| `cursor` | Optional: the `next` of the page before. |

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"users":[{"id","email","name","role","status","createdAt","lastSeenAt","lastIp","devices","teams"}],"next"?,"total","counts":{"active","pending","locked"}}` | `role` is `admin` or `user`; `lastSeenAt` is null before the first use and is written at most every 5 minutes; `lastIp` is the IP of the newest session, or of the newest vault audit line; `total` counts every account the filters match; `next` only when there is another page. |
| `400` | `{"error":"status must be active, pending or locked"}` | |
| `400` | `{"error":"role must be admin or user"}` | |
| `400` | `{"error":"dates must be YYYY-MM-DD"}` | |
| `400` | `{"error":"sort must be email, name, created, lastSeen, devices or teams"}` | |
| `400` | `{"error":"order must be asc or desc"}` | |
| `400` | `{"error":"that cursor isn't valid"}` | |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin. |

## Tests

- Contract: `test/contract/adminusers_test.go` (`TestSignupApproval`, `TestAdminRoleRace`).
- Unit: `internal/web/adminusers_test.go` (`TestAdminUsersAPI`),
  `internal/web/adminadvanced_test.go` (`TestAdminAdvancedUsersAPI`).
