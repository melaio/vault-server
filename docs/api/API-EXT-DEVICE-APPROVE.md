---
id: API-EXT-DEVICE-APPROVE
title: Approve a browser from another browser
method: POST
path: /api/extension/devices/{id}
screens: []
---
# API-EXT-DEVICE-APPROVE — Approve a browser from another browser

`POST /api/extension/devices/{id}`

An approved extension approves another browser of the account that is still
waiting. It sends every vault key it holds, wrapped for the waiting browser's
public key. The server never sees a key in clear.

## Request

`Authorization: Bearer <device token>` of an approved extension, and a JSON
body:

```json
{"keys": [{"ownerKind": "user", "ownerId": "me", "keyVersion": 1, "wrappedKey": "<base64>"}]}
```

- `keys` holds 1 to 64 keys.
- `ownerKind` is `user` or `team`. `ownerId` has 1–64 characters; for `user`
  the server stores the caller's account, whatever `ownerId` says.
- `keyVersion` is an integer from 1 to 1000000.
- `wrappedKey` is standard base64 of at most 8192 characters that decodes to
  at least 61 bytes.
- A team key needs the caller to be a member of that team.

Every key is checked before anything is written. Then, in one transaction,
the server stores each key for the browser (replacing the same version), sets
`approved_at` and writes the audit: one `key.wrap` line per key and one
`device.approve` line. Each line names the approving and the approved browser.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true,"deviceId":"…"}` | The browser is approved. |
| `400` | `{"error":"that request isn't valid"}` | The body isn't JSON or doesn't have the shape above. |
| `400` | `{"error":"that wrapped key isn't valid"}` | A `wrappedKey` isn't base64 of at least 61 bytes. |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | as API-EXT-PENDING | The caller is a session, the web vault or a pending browser. |
| `403` | `{"error":"a browser can't approve or deny itself"}` | `{id}` is the caller. |
| `403` | `{"error":"that browser isn't yours"}` | The browser belongs to another account. |
| `403` | `{"error":"you don't have access to that team"}` | A team key of a team the caller isn't in. |
| `404` | `{"error":"that browser isn't there"}` | No such browser, it was revoked, or the id isn't a UUID. |
| `409` | `{"error":"that browser is approved already"}` | The browser isn't waiting. |

## Tests

- Contract: `test/contract/devices_test.go` (`TestExtDevicesApprove`).
