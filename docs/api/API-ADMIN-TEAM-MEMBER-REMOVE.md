---
id: API-ADMIN-TEAM-MEMBER-REMOVE
title: Remove a team member, for the server admin
method: DELETE
path: /api/admin/teams/{id}/members/{userId}
screens: [SCR-ADMIN-TEAMS, SCR-ADMIN-OFFBOARDING]
---
# API-ADMIN-TEAM-MEMBER-REMOVE — Remove a team member

`DELETE /api/admin/teams/{id}/members/{userId}`

The server admin takes someone out of a team, even when the team's owner
is away (US-SH3.4.2 AC2, AC3). As with API-TEAM-MEMBER-REMOVE, the member's
wrapped team keys and their browsers' go, and the team's `keyVersion` goes up
by one, so the team's admins are asked to rotate the key. `team_audit` gets a
`member.remove` line whose actor is the server admin.

The server admin can't add anyone or confirm anyone (AC5).

## Request

An admin's session (cookie or bearer) or an admin's device token; no body.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | The person was removed. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't a server admin, or the call came from another site. |
| `404` | `{"error":"that team doesn't exist"}` | No such live team. |
| `404` | `{"error":"that person isn't in the team"}` | `userId` isn't a member. |
| `409` | `{"error":"transfer ownership before removing the owner"}` | The target is an owner. |

## Tests

- Contract: `test/contract/adminteams_test.go` (`TestAdminTeams`).
