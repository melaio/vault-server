---
id: API-TEAM-MEMBER-ROLE
title: Change a member's role
method: PATCH
path: /api/teams/{id}/members/{userId}
screens: [SCR-TEAMS-DETAIL]
---
# API-TEAM-MEMBER-ROLE — Change a member's role

`PATCH /api/teams/{id}/members/{userId}`

Sets a member's role, for owners only; a team always keeps at least one owner
(US-SH1.5.1 AC3).

## Request

A session, or an approved browser's device token (self-hosted, US-SH3.4.1),
of an owner, and JSON:

```json
{"role":"admin","endorsement":"<base64 of 64 bytes>"}
```

`role` is `member`, `admin` or `owner`. `endorsement` is optional: when given
it must be base64 of exactly 64 bytes (an Ed25519 signature). It is kept for
an admin or an owner and cleared when the person becomes a member.

The console (SCR-TEAMS-DETAIL, US-SH3.4.1) changes roles without an
`endorsement`: the new role counts at once, and the endorsement — which makes
other members trust that admin's signatures on the team key — is written in
the Melaio extension or Melaio One.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"userId":"…","role":"admin"}` | The role changed. |
| `400` | `{"error":"unknown role"}` | `role` is missing or not one of the three. |
| `400` | `{"error":"that endorsement isn't valid"}` | `endorsement` isn't base64 of 64 bytes. |
| `401` | `{"error":"sign in first"}` | No session, or an expired or signed-out one. |
| `403` | `{"error":"you don't have access to that team"}` | The caller is an admin or a member, or there is no such live team. |
| `404` | `{"error":"that person isn't in the team"}` | `userId` isn't a member. |
| `409` | `{"error":"a team keeps at least one owner"}` | The last owner would stop being an owner. |

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`).
