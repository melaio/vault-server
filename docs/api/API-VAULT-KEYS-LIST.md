---
id: API-VAULT-KEYS-LIST
title: List the caller's wrapped vault keys
method: GET
path: /api/vault/keys
screens: []
---
# API-VAULT-KEYS-LIST — List the caller's wrapped vault keys

`GET /api/vault/keys`

The vault keys wrapped for the caller, as the server stores them. The server
never has a key in clear: each one is wrapped for the account's public key
(`"account"`) or for one browser's (`"device"`).

## Request

A session or a device token.

- With a session (the app): the account's keys. Optional filters:
  `?ownerKind=user|team` and `?ownerId=…`. For the personal vault `ownerId` is
  the account id, or `me`.
- With a device token: the query is ignored. The answer has the account's keys
  and the keys wrapped for this browser, or `[]` while the browser waits for
  approval.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"keys":[{"ownerKind":"user","ownerId":"<user id>","keyVersion":1,"wrappedKey":"<base64>","createdAt":"2026-12-10T10:00:00.000Z","wrappedFor":"account","mac":"<base64>","signature":null}]}` | Always, when allowed. |
| `400` | `{"error":"ownerId is required"}` | `ownerKind=team` without `ownerId`. |
| `400` | `{"error":"ownerKind is user, team or org"}` | Another `ownerKind`, or `ownerId` alone. |
| `400` | `{"error":"organizations aren't supported on this server"}` | `ownerKind=org` (differs from melaio.com). |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | `{"error":"that vault isn't yours"}` | A personal vault of another account. |
| `403` | `{"error":"you don't have access to that team"}` | A team the caller isn't in. |
| `429` | `{"error":"too many requests"}` | Over 60 vault requests a minute, with `Retry-After`. |

`mac` and `signature` (P114) are returned as they were stored with the wrap,
and `null` when the wrap came without them. The server never checks them: the
client does, with the account's keyring.

## Tests

- Contract: `test/contract/keys_test.go` (`TestVaultKeys`),
  `test/contract/p114_test.go` (`TestP114WrapAuth`).
