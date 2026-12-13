---
id: API-ADMIN-INVITE-REVOKE
title: Revoke an invite link
method: DELETE
path: /api/admin/invites/{id}
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-INVITE-REVOKE — Revoke an invite link

`DELETE /api/admin/invites/{id}`

Deletes an unused invite link (US-SH3.2.1 AC2): it stops working and its
seat is free at once.

## Request

An admin's session or device token; no body. A browser's `Origin` must be
the origin of `PUBLIC_URL`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin, or another site. |
| `404` | `{"error":"that invite link doesn't exist or was already used"}` | |

## Tests

- Contract: `test/contract/adminusers_test.go` (`TestAdminInviteAPI`).
- Unit: `internal/web/adminusers_test.go` (`TestAdminInvitesAPI`).
