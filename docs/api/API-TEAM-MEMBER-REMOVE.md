---
id: API-TEAM-MEMBER-REMOVE
title: Remove a member, or leave
method: DELETE
path: /api/teams/{id}/members/{userId}
screens: [SCR-TEAMS-DETAIL]
---
# API-TEAM-MEMBER-REMOVE — Remove a member, or leave

`DELETE /api/teams/{id}/members/{userId}`

Takes someone out of a team, for admins and owners above them; removing
yourself is leaving (US-SH1.5.1 AC4). The member's wrapped team keys and their
browsers' wrapped team keys go, and the team's `keyVersion` goes up by one,
so the team's apps rotate the key.

## Request

A session, or an approved browser's device token (self-hosted, US-SH3.4.1);
no body.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | The person was removed. |
| `401` | `{"error":"sign in first"}` | No session, or an expired or signed-out one. |
| `403` | `{"error":"you don't have access to that team"}` | The caller is below admin, or there is no such live team. |
| `403` | `{"error":"you can't remove someone at your level"}` | The target's role is the caller's or higher. |
| `404` | `{"error":"that person isn't in the team"}` | `userId` isn't a member. |
| `409` | `{"error":"make someone else owner before you leave"}` | The last owner leaves a team that still has other members. |

When the last owner leaves an empty team, the team is deleted and the answer
is still `{"ok":true}`.

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`,
  `TestTeamRemoveDevicesAndEventPages`).
