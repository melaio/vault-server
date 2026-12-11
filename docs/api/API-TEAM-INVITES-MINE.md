---
id: API-TEAM-INVITES-MINE
title: List the invitations to me
method: GET
path: /api/teams/invites
screens: []
---
# API-TEAM-INVITES-MINE — List the invitations to me

`GET /api/teams/invites`

The open invitations to the caller's email in live teams, the one expiring
soonest first. The app shows them next to the team list.

## Request

A session only. The email compared is the account's own, lowercased.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | a bare array, see below; `[]` when none | Always, with a session. |
| `401` | `{"error":"sign in first"}` | No session, or an expired or signed-out one. |

```json
[{"id":"…","teamId":"…","teamName":"Ops","role":"member","expiresAt":"2026-12-19T00:00:00.000Z"}]
```

Accepted invitations, expired ones and those of deleted teams are left out.

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`).
