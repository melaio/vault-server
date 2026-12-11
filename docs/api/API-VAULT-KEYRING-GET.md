---
id: API-VAULT-KEYRING-GET
title: Read the account's keyring
method: GET
path: /api/vault/keyring
screens: []
---
# API-VAULT-KEYRING-GET — Read the account's keyring

`GET /api/vault/keyring`

The caller's own keyring: the account's X25519 public key, and its private
key sealed with a key only the vault passphrase gives. The server never opens
it.

## Request

A session, or a device token of any browser of the account, including one
waiting for approval.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"publicKey":"…","wrappedPrivateKey":"…","salt":"…","iterations":600000,"version":1,"createdAt":"…","updatedAt":"…","previous":null,"signingKey":"…"}` | The account has a keyring. |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `404` | `{"error":"this account has no keyring yet"}` | No keyring. |
| `429` | `{"error":"too many requests"}` | Over 60 vault requests a minute. |

`previous` is `{"wrappedPrivateKey","salt","iterations","replacedAt","expiresAt"}`
for 30 days after a rewrap (`expiresAt` = `replacedAt` + 30 days), and `null`
otherwise. The old passphrase still opens it.

`signingKey` (P114) is the account's Ed25519 public key, standard base64 of 32
bytes, as a client sent it; `null` until one does.

## Tests

- Contract: `test/contract/keys_test.go` (`TestVaultKeyring`, `TestVaultKeyringWaitingBrowser`),
  `test/contract/p114_test.go` (`TestP114SigningKey`).
