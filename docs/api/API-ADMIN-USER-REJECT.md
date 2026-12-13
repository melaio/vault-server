---
id: API-ADMIN-USER-REJECT
title: Reject a sign-up
method: POST
path: /api/admin/users/{id}/reject
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-REJECT — Reject a sign-up

`POST /api/admin/users/{id}/reject`

Deletes an account that waits for approval and all it has
(US-SH3.3.2 AC2). No email goes out. An account that was ever let in can't
be rejected: lock it instead.

## Request

An admin's session or device token; no body. A browser's `Origin` must be
the origin of `PUBLIC_URL`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | Deleted. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin, or another site. |
| `404` | `{"error":"that account doesn't exist"}` | |
| `409` | `{"error":"only a pending sign-up can be rejected"}` | |

## Tests

- Contract: `test/contract/adminusers_test.go` (`TestSignupApproval`).
