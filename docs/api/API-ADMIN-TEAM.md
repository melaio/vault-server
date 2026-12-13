---
id: API-ADMIN-TEAM
title: One team's members and invitations, for the server admin
method: GET
path: /api/admin/teams/{id}
screens: [SCR-ADMIN-TEAMS]
---
# API-ADMIN-TEAM — One team, for the server admin

`GET /api/admin/teams/{id}`

A live team's members and open invitations (US-SH3.4.2 AC2).

## Request

An admin's session (cookie or bearer) or an admin's device token.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"team":{…as in API-ADMIN-TEAMS},"members":[{"userId","name","email","role","joinedAt","status"}],"invites":[{"id","email","role","expiresAt","invitedBy","createdAt"}]}` | The team exists. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't a server admin. |
| `404` | `{"error":"that team doesn't exist"}` | No such live team. |

A member's `status` is `confirmed` (holds the key at the team's version),
`pending` (has a vault, waits for a team admin's Confirm) or `noKeyring`
(hasn't set up a vault yet).

## Tests

- Contract: `test/contract/adminteams_test.go` (`TestAdminTeams`).
