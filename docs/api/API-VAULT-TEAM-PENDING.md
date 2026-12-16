---
id: API-VAULT-TEAM-PENDING
title: List members waiting for the team key
method: GET
path: /api/vault/teams/{id}/pending
screens: []
---
# API-VAULT-TEAM-PENDING — List members waiting for the team key

`GET /api/vault/teams/{id}/pending`

Who may need a Confirm, for the team's admins and owners (US-SH1.5.1 AC7):
the members with a keyring but no wrapped team key at the team's current
`keyVersion`, and the members with no keyring yet.

## Request

A session or the device token of an approved browser, of an admin or owner.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | see below | The caller is an admin or owner. |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | `{"error":"you don't have access to that team"}` | The caller is a member, or there is no such live team. |
| `403` | pairing error | The browser still waits for approval. |
| `429` | `{"error":"too many requests"}` | Over 60 vault requests a minute, with `Retry-After`. |

```json
{"teamId":"…","keyVersion":3,"autoConfirm":false,"keyed":true,"fresh":false,
 "holders":[{"userId":"…","name":"Mai","email":"mai@example.com","role":"owner","joinedAt":"…"}],
 "pending":[{"userId":"…","name":"Duke","email":"duke@example.com","role":"member","joinedAt":"…","publicKey":"<32 bytes, base64>","fingerprint":"MZUHVLPY…","signingKey":null}],
 "noKeyring":[{"userId":"…","name":"Lan","email":"lan@example.com","role":"member","joinedAt":"…"}]}
```

`keyed` is true when someone already holds the team key at `keyVersion`, and
`holders` names those members (US-P117.1.2).
`fresh` is true when the team is at version 1, no member or browser holds its
key and it has no entry, the trash included: an admin's app may then make the
first key without asking (US-P127.1.1). `keyed` is false in more cases, such as
after a member is removed.
`fingerprint` is the first 26 base32 characters of `sha256(publicKey)` (128
bits), which the admin compares with what the member's browser shows. The
server checks no key; the apps do. `holders`, `pending` and `noKeyring` are
`[]` when empty.

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`, `TestTeamPendingFresh`).
