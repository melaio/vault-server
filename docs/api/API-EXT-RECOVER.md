---
id: API-EXT-RECOVER
title: Open the vault with the recovery key
method: POST
path: /api/extension/recovery
screens: []
---
# API-EXT-RECOVER — Open the vault with the recovery key

`POST /api/extension/recovery`

A browser opens the personal vault with the recovery key. Two kinds of
browser may call it:

- a browser waiting for approval;
- an approved browser of an account that has a keyring, for example after too
  many wrong master passwords.

The blob holds the personal key only. Team vaults still need another device.

## Request

`Authorization: Bearer <device token>`, and a JSON body:

```json
{"verifier": "<base64 of 32 bytes>", "keyVersion": 1, "wrappedKey": "<base64>"}
```

1. **The blob:** send the verifier alone. The answer is
   `{"blob":"…","keyVersion":1}`. The browser opens the blob itself.
2. **The browser's own wrap:** send the verifier again, with `keyVersion` of
   the blob and `wrappedKey`, the personal key wrapped for the browser's own
   public key. In one transaction, the server stores the key for the browser
   (replacing that version), sets `approved_at` if it was empty, and writes
   the `key.wrap` and `device.recover` audit lines. The answer is
   `{"ok":true,"deviceId":"…"}`.

The verifier is compared in constant time. A wrong one writes a
`recovery.fail` audit line. With 5 such lines in the last hour, every call of
the account gets a 429. The count lives in the audit, so a restart doesn't
reset it.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"blob":"…","keyVersion":1}` or `{"ok":true,"deviceId":"…"}` | See above. |
| `400` | `{"error":"that request isn't valid"}` | `verifier` isn't base64 of 32 bytes, `keyVersion` isn't 1–1000000, or `wrappedKey` is empty or longer than 8192 characters. |
| `400` | `{"error":"that wrapped key isn't valid"}` | `wrappedKey` isn't base64 of at least 61 bytes. |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | `{"error":"only a browser waiting for approval uses a recovery key"}` | The caller is a session. |
| `403` | `{"error":"that recovery key doesn't open this vault"}` | Wrong verifier, or the account has no recovery key. |
| `409` | `{"error":"this browser is approved already"}` | An approved browser of an account without a keyring. |
| `409` | `{"error":"the recovery key changed meanwhile: type it again"}` | `keyVersion` isn't the blob's: the key was replaced between the two calls. |
| `429` | `{"error":"too many wrong recovery keys: try again in an hour"}` | 5 wrong verifiers in the last hour. Sent with `Retry-After: 3600`. |

## Differences from melaio.com

- `Retry-After` on the 429 is the self-host server's own.
- melaio.com emails the account owner after a recovery. This server has no
  SMTP yet, so it only writes the audit and a log line. The account's other
  browsers see the recovery in `recovered` of API-EXT-ME.

## Tests

- Contract: `test/contract/devices_test.go` (`TestExtRecover`, `TestExtRecoverLimit`, `TestExtRecoverApproved`).
