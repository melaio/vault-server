---
id: API-VAULT-ROTATE
title: Rotate a team's vault key
method: POST
path: /api/vault/rotate
screens: []
---
# API-VAULT-ROTATE — Rotate a team's vault key

`POST /api/vault/rotate`

A team admin or owner publishes a new team key: one wrap per remaining member
at a new version. Older versions stay, so entries not sealed again still
open. Every wrap is checked before anything is written, and everything is
written in one transaction. Writes a `key.rotate` audit line.

## Request

A session only, and a JSON body:

```json
{"ownerKind": "team", "ownerId": "<team id>", "keyVersion": 4, "wraps": [{"userId": "<member id>", "wrappedKey": "<base64>", "signature": "<optional, 64 bytes>"}]}
```

- `keyVersion` is 2–1000000.
- `wraps` has 1–1000 items. `userId` is 1–64 characters. `wrappedKey` is
  1–8192 characters of standard base64 of at least 61 bytes.
- Each wrap may carry `mac` (32 bytes) and `signature` (64 bytes), standard
  padded base64, as in API-VAULT-KEYS-WRAP (P114). The server checks only their
  format and stores them with the wrap.
- The team's current version is allowed only while nothing is wrapped at it
  yet (removing a member moves the version on).

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"keyVersion":4}` | Published. `team.key_version` and the vault's are now 4. |
| `400` | `{"error":"that request isn't valid"}` | The body doesn't have the shape above. |
| `400` | `{"error":"a wrapped key isn't valid"}` | A wrap that isn't base64 of at least 61 bytes. |
| `400` | `{"error":"that wrapped key isn't valid"}` | A wrap's `mac` or `signature` that isn't base64 of 32 or 64 bytes. |
| `401` | `{"error":"sign in first"}` | No session, or a device token. |
| `403` | `{"error":"you don't have access to that team"}` | The caller isn't in the team. |
| `403` | `{"error":"you don't have access to that","code":"forbidden"}` | A plain member. |
| `404` | `{"error":"a wrapped key is for someone outside the team"}` | A wrap for a non-member. |
| `409` | `{"error":"the team's key has already moved past that version"}` | An older version. |
| `409` | `{"error":"the team's key is already at that version"}` | The current version, already published. |
| `429` | `{"error":"too many requests"}` | Over 60 vault requests a minute. |

## Tests

- Contract: `test/contract/keys_test.go` (`TestVaultRotate`),
  `test/contract/p114_test.go` (`TestP114RotateAuth`).
