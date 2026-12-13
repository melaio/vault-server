---
id: API-ADMIN-TEAM-POLICY-PUT
title: Set who may create teams
method: PUT
path: /api/admin/team-policy
screens: [SCR-ADMIN-TEAMS]
---
# API-ADMIN-TEAM-POLICY-PUT — Set who may create teams

`PUT /api/admin/team-policy`

Sets the host's permission to create teams (US-SH3, host level). Bodies that
aren't JSON, or carry `userIds` of another type, are refused.

## Request

An admin's session (cookie or bearer) or an admin's device token, and JSON.
Either every account:

```json
{"mode":"all"}
```

or only the accounts listed:

```json
{"mode":"list","userIds":["0b6f…","9a1c…"]}
```

`userIds` are account ids (at most 500, duplicates folded); each must be a
live account. Server admins may create teams in either mode.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"mode":"list","users":[{"id","email","name"}]}` | Saved; the body is what `API-ADMIN-TEAM-POLICY-GET` then returns. |
| `400` | `{"error":"mode must be all or list"}` | `mode` is missing or another value. |
| `400` | `{"error":"that account doesn't exist"}` | An id has no live account. |
| `400` | `{"error":"a policy lists at most 500 accounts"}` | More than 500 ids. |
| `400` | `{"error":"send mode and userIds as JSON"}` | The body isn't JSON. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't a server admin. |

## Tests

- Unit: `internal/teams/policy_test.go`.
