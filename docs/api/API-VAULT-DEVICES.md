---
id: API-VAULT-DEVICES
title: List the account's browsers
method: GET
path: /api/vault/devices
screens: []
---
# API-VAULT-DEVICES — List the account's browsers

`GET /api/vault/devices`

melaio-one's Vault › Browsers calls this endpoint. It lists the account's
paired browsers, both waiting and approved.

## Request

A session (bearer or cookie). A device token is refused.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | A bare array, see below. | |
| `401` | `{"error":"sign in first"}` | No session. |
| `403` | `{"error":"a browser can't list devices"}` | The caller is a device token. |

```json
[{"id": "…", "name": "Chrome", "publicKey": "<base64 of 32 bytes>", "fingerprint": "MZUHVLPY", "createdAt": "2026-12-09T10:00:00.000Z", "approvedAt": null}]
```

- Revoked browsers are left out. The oldest comes first.
- `approvedAt` is `null` while the browser waits for approval.

## Tests

- Contract: `test/contract/devices_test.go` (`TestVaultDevices`).
