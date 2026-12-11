---
id: API-EXT-DEVICE-DENY
title: Deny a browser, or revoke this one
method: DELETE
path: /api/extension/devices/{id}
screens: []
---
# API-EXT-DEVICE-DENY — Deny a browser, or revoke this one

`DELETE /api/extension/devices/{id}`

- **A device token and another browser's `{id}`:** an approved extension
  denies a browser of the account that is still waiting. The same checks and
  answers as API-EXT-DEVICE-APPROVE apply. The denied browser is revoked: its
  token, pairing codes and wrapped keys go. The audit gets a `device.deny`
  line that names both browsers.
- **A device token and its own `{id}`:** the browser revokes itself, with a
  `device.revoke` audit line.
- **A session:** the app revokes one of the account's browsers, as
  API-VAULT-DEVICE-REVOKE does.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | Denied or revoked. |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | as API-EXT-DEVICE-APPROVE | Denying: the caller may not deny, or the browser isn't the caller's. |
| `403` | `{"error":"that browser isn't yours"}` | Revoking: the browser belongs to another account. |
| `404` | `{"error":"that browser isn't there"}` | No such browser, or it was revoked already (when denying). |
| `409` | `{"error":"that browser is approved already"}` | Denying a browser that isn't waiting. |

## Tests

- Contract: `test/contract/devices_test.go` (`TestExtDeviceDeny`).
