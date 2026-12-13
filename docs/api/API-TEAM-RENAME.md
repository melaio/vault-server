---
id: API-TEAM-RENAME
title: Rename a team
method: PATCH
path: /api/teams/{id}
screens: [SCR-TEAMS-DETAIL]
---
# API-TEAM-RENAME — Rename a team

`PATCH /api/teams/{id}`

Changes a team's name, for its admins and owners (US-SH1.5.1 AC2). The slug
stays as it was, so links to the team keep working.

## Request

A session, or an approved browser's device token (self-hosted, US-SH3.4.1),
and JSON:

```json
{"name":"Operations"}
```

`name` follows API-TEAM-CREATE's rules: trimmed, spaces folded, 2 to 80
characters. A body that isn't JSON counts as an empty name, which is refused.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"id":"…","name":"Operations","slug":"ops-a1b2c3"}` | The name changed. |
| `400` | `{"error":"a team needs a name of at least 2 characters"}` | The name is too short. |
| `400` | `{"error":"a team name is at most 80 characters"}` | The name is too long. |
| `401` | `{"error":"sign in first"}` | No session, or an expired or signed-out one. |
| `403` | `{"error":"you don't have access to that team"}` | The caller is below admin, or there is no such live team. |

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`).
