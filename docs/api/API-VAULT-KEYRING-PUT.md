---
id: API-VAULT-KEYRING-PUT
title: Store the account's keyring
method: PUT
path: /api/vault/keyring
screens: []
---
# API-VAULT-KEYRING-PUT — Store the account's keyring

`PUT /api/vault/keyring`

The first write makes the account's keyring. A later write only replaces the
wrap, salt and iterations (a new passphrase), and must name the same `version`
and `publicKey`. That condition is part of one conditional upsert, so two
devices setting one up at once never replace each other's identity.

## Request

A session or a device token, and a JSON body:

```json
{"publicKey": "<32 bytes>", "wrappedPrivateKey": "<60–512 bytes>", "salt": "<16–64 bytes>", "iterations": 600000, "version": 1, "signingKey": "<optional, 32 bytes>"}
```

The values are standard base64. `iterations` is 100000–10000000 and `version`
is at least 1.

`signingKey` (P114) is optional. A write without it keeps the stored one, so
an older client rewrapping the keyring doesn't drop it. A write with another
signing key than the stored one replaces it and writes a `keyring.signing`
audit line (also for the first one sent to a keyring that already exists).
The server checks only its format.

The first write:

- Sets the account's identity (API-VAULT-IDENTITY-GET) to `publicKey`. If the
  old identity had another public key, the team keys wrapped for it are
  deleted in the same transaction. The account then waits for a Confirm in
  each team.
- Adds a `member.keyring` team event for each team whose current key the
  account doesn't hold.
- Writes a `keyring.set` audit line.

A rewrap writes a `keyring.rewrap` audit line. The replaced wrap becomes
`previous`, and isn't pushed out by another rewrap for 30 days. Sending the
same wrap again moves nothing.

A browser waiting for approval sets up a keyring only for an account that has
no keyring, no personal key anywhere, no recovery key and no personal item
outside the trash. An account with items but no key left uses the reset below.

### Reset with the recovery key (US-P116.4.1 AC5)

A forgotten master password on an account whose recovery key holds the
personal vault key only (blob v1). The body adds:

```json
{"recoveryVerifier": "<32 bytes>", "personalKey": {"keyVersion": 1, "wrappedKey": "<wrap>", "mac": "<32 bytes>"}}
```

The verifier is checked as API-EXT-RECOVER checks it (a wrong one is a
`recovery.fail` audit line; 5 in an hour make every try a 429), from any
browser, waiting or not. `personalKey.keyVersion` must be the recovery key's
`keyVersion` and `mac` is required. Then, in one transaction, the keyring is
replaced by the one sent, with another `publicKey` allowed, at `version` one
above the stored one (1 when there is none), with no `previous`. The identity
becomes `publicKey`, the team keys wrapped for the old keyring are deleted with
a `member.keyring` team event, and the personal key is stored with its MAC.
The audit lines are `keyring.reset` and `key.wrap`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true,"version":1}` | Stored. |
| `400` | `{"error":"that keyring isn't valid"}` | The body doesn't have the shape above, including a `signingKey` that isn't base64 of 32 bytes. |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | `{"error":"the web vault can't set up a keyring"}` | The caller is the web vault. |
| `403` | `{"error":"a browser waiting for approval can't set up a keyring"}` | A waiting browser whose account has a personal key elsewhere, a recovery key or personal items. |
| `403` | `{"error":"that recovery key doesn't open this vault"}` | A reset with a wrong `recoveryVerifier`. |
| `409` | `{"error":"this account has another keyring: read it again and open it with your passphrase"}` | Another `publicKey` or `version` than the stored keyring, or a waiting browser that lost the race; on a reset, a `version` that isn't the next one. |
| `409` | `{"error":"the recovery key changed meanwhile: type it again"}` | A reset whose `personalKey.keyVersion` isn't the recovery key's. |
| `429` | `{"error":"too many wrong recovery keys: try again in an hour"}` | 5 wrong recovery keys in an hour. |
| `429` | `{"error":"too many requests"}` | Over 60 vault requests a minute. |

## Tests

- Contract: `test/contract/keys_test.go` (`TestVaultKeyring`, `TestVaultKeyringWaitingBrowser`, `TestVaultSelfSetup`, `TestVaultOrphanedItems`),
  `test/contract/p114_test.go` (`TestP114SigningKey`), `test/contract/p116_test.go` (`TestKeyringRecoveryReset`).
