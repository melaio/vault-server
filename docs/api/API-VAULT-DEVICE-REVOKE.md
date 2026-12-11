---
id: API-VAULT-DEVICE-REVOKE
title: Revoke a browser from the app
method: DELETE
path: /api/vault/devices/{id}
screens: []
---
# API-VAULT-DEVICE-REVOKE — Revoke a browser from the app

`DELETE /api/vault/devices/{id}`

melaio-one calls this endpoint to deny a waiting browser or to revoke a
paired one.

## Request

A session (bearer or cookie). A device token is refused: a browser uses
`DELETE /api/extension/devices/{id}` (API-EXT-DEVICE-DENY).

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | The browser is revoked. |
| `401` | `{"error":"sign in first"}` | No session. |
| `403` | `{"error":"use /api/extension/devices from a browser"}` | The caller is a device token. |
| `403` | `{"error":"that browser isn't yours"}` | The browser belongs to another account. |
| `404` | `{"error":"that browser isn't there"}` | No browser has that id, or the id isn't a UUID. |

Revoking sets `revoked_at` and deletes the browser's token, its pairing codes
and every key wrapped for it, in one transaction. The account gets a
`device.revoke` audit line.

## Tests

- Contract: `test/contract/devices_test.go` (`TestVaultDevices`).
