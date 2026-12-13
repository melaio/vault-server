---
id: API-ADMIN-TEAM-POLICY-GET
title: Who may create teams
method: GET
path: /api/admin/team-policy
screens: [SCR-ADMIN-TEAMS]
---
# API-ADMIN-TEAM-POLICY-GET — Who may create teams

`GET /api/admin/team-policy`

Reads the host's permission to create teams. The default, with no setting
yet, is `all`: every account may make a team. Server admins always may.

## Request

An admin's session (cookie or bearer) or an admin's device token. No
parameters.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"mode":"all","users":[]}` | Everyone may create a team. |
| `200` | `{"mode":"list","users":[{"id","email","name"}]}` | Only the listed live accounts, plus admins. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't a server admin. |

`users` holds only live accounts: a locked or pending account is left out and
can't create a team even while listed.

## Tests

- Unit: `internal/teams/policy_test.go`.
