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
| `cursor` | Optional: the `next` of the page before. |

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"users":[{"id","email","name","role","status","createdAt","lastSeenAt","devices","teams"}],"next"?,"counts":{"active","pending","locked"}}` | `role` is `admin` or `user`; `lastSeenAt` is null before the first use and is written at most every 5 minutes; `next` only when there is another page. |
| `400` | `{"error":"status must be active, pending or locked"}` | |
| `400` | `{"error":"that cursor isn't valid"}` | |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin. |

## Tests

- Contract: `test/contract/adminusers_test.go` (`TestSignupApproval`, `TestAdminRoleRace`).
- Unit: `internal/web/adminusers_test.go` (`TestAdminUsersAPI`).
