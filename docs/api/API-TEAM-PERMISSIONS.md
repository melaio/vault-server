---
id: API-TEAM-PERMISSIONS
title: Whether the caller may create a team
method: GET
path: /api/teams/permissions
screens: [SCR-TEAMS-LIST]
---
# API-TEAM-PERMISSIONS — Whether the caller may create a team

`GET /api/teams/permissions`

Tells a client whether this account may make a team on this server. The
console's Teams screen asks before it shows **New team**; `API-TEAM-CREATE`
enforces the same policy either way.

## Request

A session (cookie or `Authorization: Bearer …`) or an approved browser's
device token.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"canCreate":true}` | Always, for a signed-in account. |
| `401` | `{"error":"sign in first"}` | No session or token, or a locked account. |

`canCreate` is true for a server admin, and for everyone while the policy is
`all` (the default). With a list policy only the accounts in it get `true`.

## Tests

- Unit: `internal/teams/policy_test.go`.
