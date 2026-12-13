---
id: API-TEAM-DELETE
title: Delete a team
method: DELETE
path: /api/teams/{id}
screens: [SCR-TEAMS-DETAIL]
---
# API-TEAM-DELETE — Delete a team

`DELETE /api/teams/{id}`

Deletes a team, for its owners (US-SH1.5.1 AC2). The delete is soft: the team
leaves every list at once, and the hourly job purges its entries, wrapped keys
and audit after 30 days.

## Request

A session, or an approved browser's device token (self-hosted, US-SH3.4.1);
no body.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | The team was deleted. |
| `401` | `{"error":"sign in first"}` | No session, or an expired or signed-out one. |
| `403` | `{"error":"you don't have access to that team"}` | The caller is an admin or a member, or there is no such live team. |

## Example

```sh
$ curl -s -X DELETE https://vault.example.com/api/teams/… \
    -H 'Authorization: Bearer …'
{"ok":true}
```

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`).
