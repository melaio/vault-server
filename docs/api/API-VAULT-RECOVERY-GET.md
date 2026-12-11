---
id: API-VAULT-RECOVERY-GET
title: When the recovery key was made
method: GET
path: /api/vault/recovery
screens: []
---
# API-VAULT-RECOVERY-GET — When the recovery key was made

`GET /api/vault/recovery`

The app and the browsers call this endpoint to learn whether the account has
a recovery key, when it was made, for which version of the personal key, and
what its blob holds: `blobVersion` is the blob's first byte, `1` the personal
vault key only, `2` the account keyring (P116, US-P116.4.1 AC6).

## Request

A session (bearer or cookie), or `Authorization: Bearer <device token>`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"recovery":null}` | The account has no recovery key. |
| `200` | `{"recovery":{"createdAt":"2026-12-09T10:00:00.000Z","keyVersion":1,"blobVersion":2}}` | |
| `401` | `{"error":"sign in first"}` | No token or session. |

## Tests

- Contract: `test/contract/devices_test.go` (`TestVaultRecovery`), `test/contract/p116_test.go` (`TestRecoveryBlobVersions`).
