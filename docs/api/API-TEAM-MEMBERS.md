---
id: API-TEAM-MEMBERS
title: List a team's members
method: GET
path: /api/teams/{id}/members
screens: [SCR-TEAMS-DETAIL]
---
# API-TEAM-MEMBERS — List a team's members

`GET /api/teams/{id}/members`

Every member of a team, oldest first, for any member (US-SH1.5.1 AC3). The
app's Confirm screen reads `signingKey` and `endorsement` from here.

## Request

A session, or an approved browser's device token (self-hosted, US-SH3.4.1),
of a member of the team.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | a bare array, see below | The caller is in the team. |
| `401` | `{"error":"sign in first"}` | No session, or an expired or signed-out one. |
| `403` | `{"error":"you don't have access to that team"}` | The caller isn't in the team, or there is no such live team. |

```json
[{"userId":"…","role":"owner","joinedAt":"2026-12-01T00:00:00.000Z","name":"Duke","email":"duke@example.com","signingKey":"<32 bytes, base64>","endorsement":null}]
```

`signingKey` is the key in the member's keyring, or `null` when they have
none. `endorsement` is the Ed25519 signature written when they were made
admin, or `null`; it is dropped when they become a member again. The server
never checks either value.

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`).
