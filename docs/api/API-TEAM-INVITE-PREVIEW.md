---
id: API-TEAM-INVITE-PREVIEW
title: Read the invitation a link carries
method: GET
path: /api/teams/invites/preview/{token}
screens: [SCR-TEAMS-LIST]
---
# API-TEAM-INVITE-PREVIEW — Read the invitation a link carries

`GET /api/teams/invites/preview/{token}`

What the token of an invitation link stands for, before the caller accepts
it (US-SH1.5.1 AC5, US-SH3.4.1 AC1): which team invites them, the role
offered, when the invitation expires, who invited them and how many members
the team has. It changes nothing. SCR-TEAMS-LIST shows it above Accept.

## Request

A session, or an approved browser's device token (self-hosted, US-SH3.4.1).
The path holds the token from the invitation's link. The caller's email need
not match the invitation's: `forYou` says whether API-TEAM-INVITE-ACCEPT
would let them in. A browser still waiting for approval reads it with the Go
pages' session cookie, for the same account.

The path is `/invites/preview/{token}` rather than `/invites/{token}` because
the latter conflicts with `/api/teams/{id}/members` in Go's ServeMux.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | an object, see below | The invitation is open. |
| `400` | `{"error":"that invitation link is incomplete"}` | The token is empty. |
| `401` | `{"error":"sign in first"}` | No session, or an expired or signed-out one. |
| `404` | `{"error":"this invitation doesn't exist"}` | No invitation has that token. |
| `404` | `{"error":"that team no longer exists"}` | The team was deleted. |
| `409` | `{"error":"this invitation was already used"}` | Accepted before. |
| `410` | `{"error":"this invitation has expired"}` | Past its 7 days. |

```json
[{"teamId":"…","teamName":"Ops","role":"member","expiresAt":"2026-12-19T00:00:00.000Z",
  "invitedBy":"Lan","members":4,"forYou":true}]
```

`invitedBy` is the inviting account's name, or `null` when that account is
gone. `forYou` is true when the invitation is addressed to the caller's
email.

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`).
- Component: `web/test/teamsscreen.test.tsx` (AC1).
