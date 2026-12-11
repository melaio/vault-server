---
id: API-VAULT-IDENTITY-GET
title: Read a vault public key
method: GET
path: /api/vault/identity
screens: []
---
# API-VAULT-IDENTITY-GET — Read a vault public key

`GET /api/vault/identity`

The caller's public key, or with `?email=` the public key of someone the
caller may wrap a key for. When an account has a keyring, its public key is
the identity.

## Request

A session only. A device token gets 401.

- `?email=` (optional): any case. It answers only for the caller, a teammate,
  or an address with a live invite to one of the caller's teams. For anyone
  else it answers 404, the same as an address without a key.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"email":"ana@example.com","publicKey":"<base64 of 32 bytes>"}` | Found. |
| `401` | `{"error":"sign in first"}` | No session, or a device token. |
| `404` | `{"error":"this account has no vault key yet"}` | No `email`, and the caller has no key. |
| `404` | `{"error":"no vault key for that address"}` | With `email`: not allowed, unknown, or no key. |
| `429` | `{"error":"too many requests"}` | Over 60 vault requests a minute. |

## Tests

- Contract: `test/contract/keys_test.go` (`TestVaultIdentity`).
