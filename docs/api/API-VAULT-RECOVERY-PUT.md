---
id: API-VAULT-RECOVERY-PUT
title: Replace the recovery key
method: PUT
path: /api/vault/recovery
screens: []
---
# API-VAULT-RECOVERY-PUT — Replace the recovery key

`PUT /api/vault/recovery`

The app, or an approved browser that holds the personal key, stores a new
recovery key. The key itself never reaches the server. The client sends the
personal vault key sealed with a key that only the recovery key gives (the
blob), and the verifier that a browser later shows to get the blob back. An
account has one recovery key: a new one replaces the old.

## Request

A session or a device token, and a JSON body:

```json
{"verifier": "<base64 of 32 bytes>", "blob": "<base64 of 61 bytes>", "keyVersion": 1}
```

- `verifier` is standard base64 of exactly 32 bytes. The server keeps only its
  sha256.
- `blob` is standard base64 of exactly 61 bytes: version `0x01`, a 12-byte
  nonce, and AES-256-GCM of the 32-byte key.
- `keyVersion` is the personal key's version, an integer from 1 to 1000000.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true,"createdAt":"2026-12-09T10:00:00.000Z"}` | Stored, with a `recovery.set` audit line. |
| `400` | `{"error":"that recovery key isn't valid"}` | The body doesn't have the shape above. |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | `{"error":"the web vault can't make a recovery key"}` | The caller is the web vault. |
| `403` | `{"error":"a browser waiting for approval can't make a recovery key"}` | The caller is a pending browser. |

## Tests

- Contract: `test/contract/devices_test.go` (`TestVaultRecovery`).
