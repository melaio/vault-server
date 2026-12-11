---
id: API-VAULT-TEAM-AUTOCONFIRM
title: Set a team's autoConfirm flag
method: PATCH
path: /api/vault/teams/{id}
screens: []
---
# API-VAULT-TEAM-AUTOCONFIRM — Set a team's autoConfirm flag

`PATCH /api/vault/teams/{id}`

Sets whether the team's admins' apps confirm new members without asking, for
the team's owners (US-SH1.5.1 AC9). The server never confirms anyone itself:
the flag is read by the apps, and by API-VAULT-TEAM-PENDING.

## Request

A session or the device token of an approved browser, of an owner, and JSON:

```json
{"autoConfirm":true}
```

`autoConfirm` must be a JSON boolean; a string such as `"yes"`, a number or a
missing field is refused.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"id":"…","autoConfirm":true}` | The flag changed. |
| `400` | `{"error":"autoConfirm is true or false"}` | The field isn't a boolean. |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | `{"error":"you don't have access to that team"}` | The caller is an admin or a member, or there is no such live team. |
| `403` | pairing error | The browser still waits for approval. |
| `429` | `{"error":"too many requests"}` | Over 60 vault requests a minute, with `Retry-After`. |

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`).
