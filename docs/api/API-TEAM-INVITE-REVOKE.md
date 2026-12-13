---
id: API-TEAM-INVITE-REVOKE
title: Revoke a team invitation
method: DELETE
path: /api/teams/{id}/invites/{inviteId}
screens: [SCR-TEAMS-DETAIL]
---
# API-TEAM-INVITE-REVOKE — Revoke a team invitation

`DELETE /api/teams/{id}/invites/{inviteId}`

A team's admin or owner deletes one of its open invitations
(US-SH3.4.1 AC2); its link stops working. `team_audit` gets an
`invite.revoke` line. Self-hosted server only: melaio.com has no such route.

## Request

A session, or an approved browser's device token; no body.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | The invitation was revoked. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"you don't have access to that team"}` | The caller is below admin, or there is no such live team. |
| `404` | `{"error":"that invitation doesn't exist"}` | No such open invitation in this team. |

## Tests

- Contract: `test/contract/teamsconsole_test.go` (`TestTeamsFromTheConsole`).
