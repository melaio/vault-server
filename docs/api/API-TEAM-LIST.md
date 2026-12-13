---
id: API-TEAM-LIST
title: List my teams
method: GET
path: /api/teams
screens: []
---
# API-TEAM-LIST — List my teams

`GET /api/teams`

The caller's live teams, by name, as on melaio.com. melaio-one and the
extension call it. US-SH1.2.1 added it early to check bearer sessions;
US-SH1.5.1 adds the rest of the team API.

## Request

A session: `Authorization: Bearer <session token>` or the cookie. On the
self-hosted server an approved browser's device token works too, as for every
`/api/teams*` route (US-SH3.4.1): the console calls them with it.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `[{"id","name","slug","keyVersion","autoConfirm","role","createdAt","members"}]` | A bare array, `[]` when none. `role` is the caller's (`owner`, `admin`, `member`); `members` counts the team's members; deleted teams are left out. |
| `401` | `{"error":"sign in first"}` | No session, an expired or signed-out one, or a locked account. |

## Example

```sh
$ curl -s https://vault.example.com/api/teams -H 'Authorization: Bearer …'
[{"id":"…","name":"Ops","slug":"ops","keyVersion":3,"autoConfirm":true,"role":"owner","createdAt":"2026-12-01T00:00:00.000Z","members":1}]
```

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthBearerSession`).
- Unit: `internal/web/auth_test.go` (`TestTeamList`, `TestBearerAndSignOut`).
