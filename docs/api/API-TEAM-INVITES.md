---
id: API-TEAM-INVITES
title: List a team's open invitations
method: GET
path: /api/teams/{id}/invites
screens: [SCR-TEAMS-DETAIL]
---
# API-TEAM-INVITES — List a team's open invitations

`GET /api/teams/{id}/invites`

The invitations of a team that nobody has accepted and that haven't expired,
for its admins and owners. Oldest first.

## Request

A session, or an approved browser's device token (self-hosted, US-SH3.4.1),
of an admin or owner.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | a bare array, see below; `[]` when none | The caller is an admin or owner. |
| `401` | `{"error":"sign in first"}` | No session, or an expired or signed-out one. |
| `403` | `{"error":"you don't have access to that team"}` | The caller is a member, or there is no such live team. |

```json
[{"id":"…","email":"new@example.com","role":"member","expiresAt":"2026-12-19T00:00:00.000Z","invitedBy":"<user id>","createdAt":"2026-12-12T00:00:00.000Z"}]
```

`invitedBy` is `null` when the account that made the invitation is gone.

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`).
