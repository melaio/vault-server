---
id: API-VAULT-IDENTITY-PUT
title: Store the caller's public key
method: PUT
path: /api/vault/identity
screens: []
---
# API-VAULT-IDENTITY-PUT — Store the caller's public key

`PUT /api/vault/identity`

The app uploads its X25519 public key; the private key never leaves the
device. When the account has a keyring, only the keyring's public key is
accepted. Writes an `identity.update` audit line.

## Request

A session only, and a JSON body:

```json
{"publicKey": "<base64 of 32 bytes>"}
```

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | Stored. |
| `400` | `{"error":"that request isn't valid"}` | No `publicKey`, or more than 64 characters. |
| `400` | `{"error":"that public key isn't valid"}` | Not standard base64 of exactly 32 bytes. |
| `401` | `{"error":"sign in first"}` | No session, or a device token. |
| `409` | `{"error":"this account's identity is its keyring's: open the keyring with your passphrase"}` | The account has a keyring with another public key. |
| `429` | `{"error":"too many requests"}` | Over 60 vault requests a minute. |

## Tests

- Contract: `test/contract/keys_test.go` (`TestVaultIdentity`).
