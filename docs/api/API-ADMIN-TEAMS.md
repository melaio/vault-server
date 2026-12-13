---
id: API-ADMIN-TEAMS
title: Every team on the server, for the server admin
method: GET
path: /api/admin/teams
screens: [SCR-ADMIN-TEAMS]
---
# API-ADMIN-TEAMS — Every team on the server

`GET /api/admin/teams`

Lists every live team for the server admin (US-SH3.4.2 AC1): names, people
and counts only. Never an item, a key or a wrap.

## Request

An admin's session (cookie or bearer) or an admin's device token.

| Query | Meaning |
|---|---|
| `q` | Optional. Keeps the teams whose name, or a member's email, contains it (case-insensitive). |

At most 500 teams, by name; narrow with `q`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"teams":[{"id","name","owner","members","pending","invites","keyVersion","createdAt"}]}` | Always for an admin. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't a server admin. |

`owner` is the email of the team's oldest owner (null if none). `pending`
counts the members who hold no key at the team's `keyVersion`. `invites`
counts the open invitations.

## Tests

- Contract: `test/contract/adminteams_test.go` (`TestAdminTeams`).
