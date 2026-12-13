---
id: API-ADMIN-TEAM-INVITE-REVOKE
title: Revoke a team invitation, for the server admin
method: DELETE
path: /api/admin/teams/{id}/invites/{inviteId}
screens: [SCR-ADMIN-TEAMS]
---
# API-ADMIN-TEAM-INVITE-REVOKE — Revoke a team invitation

`DELETE /api/admin/teams/{id}/invites/{inviteId}`

The server admin deletes a team's open invitation (US-SH3.4.2 AC2); its link
stops working. `team_audit` gets an `invite.revoke` line whose actor is the
server admin.

## Request

An admin's session (cookie or bearer) or an admin's device token; no body.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | The invitation was revoked. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't a server admin, or the call came from another site. |
| `404` | `{"error":"that team doesn't exist"}` | No such live team. |
| `404` | `{"error":"that invitation doesn't exist"}` | No such open invitation in this team. |

## Tests

- Contract: `test/contract/adminteams_test.go` (`TestAdminTeams`).
