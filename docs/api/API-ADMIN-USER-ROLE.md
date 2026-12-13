---
id: API-ADMIN-USER-ROLE
title: Make an account an admin or not
method: PATCH
path: /api/admin/users/{id}
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-ROLE — Make an account an admin or not

`PATCH /api/admin/users/{id}`

Sets an account's server role (US-SH3.2.1 AC4). The server always keeps one
active admin: two admins demoting each other at once leave one.

## Request

An admin's session or device token; a browser's `Origin` must be the origin
of `PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `role` | string | Yes | `admin` or `user`. |

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | |
| `400` | `{"error":"role must be admin or user"}` | |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin, or another site. |
| `404` | `{"error":"that account doesn't exist"}` | |
| `409` | `{"error":"approve this account first"}` | The account waits for approval. |
| `409` | `{"error":"the server needs at least one admin"}` | It is the last active admin. |

## Tests

- Contract: `test/contract/adminusers_test.go` (`TestAdminRoleRace`).
- Unit: `internal/web/adminusers_test.go` (`TestAdminUsersAPI`).
