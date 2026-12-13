---
id: API-ADMIN-INVITES
title: The live invite links
method: GET
path: /api/admin/invites
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-INVITES — The live invite links

`GET /api/admin/invites`

Lists the invite links not used and not expired, newest first
(US-SH3.2.1 AC2). Each one holds a seat until it is used, expires or is
revoked. The links themselves aren't kept: only their hash.

## Request

An admin's session (cookie or bearer) or an admin's device token.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"invites":[{"id","email","expiresAt","createdAt"}]}` | `email` is `""` for a link anyone may use. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin. |

## Tests

- Contract: `test/contract/adminusers_test.go` (`TestAdminInviteAPI`).
- Unit: `internal/web/adminusers_test.go` (`TestAdminInvitesAPI`).
