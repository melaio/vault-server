---
id: API-TEAM-CREATE
title: Create a team
method: POST
path: /api/teams
screens: [SCR-TEAMS-LIST]
---
# API-TEAM-CREATE — Create a team

`POST /api/teams`

Makes a team and makes the caller its owner. melaio-one's New team and the
extension's team list call it (US-SH1.5.1 AC1). The new team has `autoConfirm`
on (US-P127.1.1); its owner turns it off with API-VAULT-TEAM-AUTOCONFIRM.

## Request

A session (the cookie or `Authorization: Bearer <session token>`) or, on the
self-hosted server, an approved browser's device token (US-SH3.4.1), and JSON:

```json
{"name":"Ops"}
```

`name` is trimmed and its runs of spaces folded into one; it needs 2 to 80
characters. A body that isn't JSON counts as an empty name. At most 16 KiB.

## Responses

| Status | Body | When |
|---|---|---|
| `201` | `{"id":"…","name":"Ops","slug":"ops-a1b2c3","role":"owner","createdAt":"…","members":1}` | The team was made. |
| `400` | `{"error":"a team needs a name of at least 2 characters"}` | The name is empty or shorter than 2 characters. |
| `400` | `{"error":"a team name is at most 80 characters"}` | The name is longer than 80 characters. |
| `401` | `{"error":"sign in first"}` | No session, an expired or signed-out one, or a locked account. |
| `403` | `{"error":"teams are turned off on this server","code":"feature_disabled","feature":"teams"}` | An admin turned the `teams` feature off (API-ADMIN-FEATURES-GET); admins are refused too. |
| `403` | `{"error":"an admin hasn't allowed this account to create teams"}` | The host's policy (`API-ADMIN-TEAM-POLICY-GET`) lists other accounts and the caller isn't a server admin. |

`slug` starts from the name in lowercase ASCII with dashes (at most 48
characters) and ends with six random characters. `createdAt` is ISO 8601 UTC
with milliseconds.

## Example

```sh
$ curl -s -X POST https://vault.example.com/api/teams \
    -H 'Authorization: Bearer …' -H 'Content-Type: application/json' \
    -d '{"name":"Ops"}'
{"id":"…","name":"Ops","slug":"ops-a1b2c3","role":"owner","createdAt":"2026-12-12T00:00:00.000Z","members":1}
```

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`).
