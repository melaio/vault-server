---
id: API-EXT-PENDING
title: Browsers waiting for approval
method: GET
path: /api/extension/devices
screens: []
---
# API-EXT-PENDING — Browsers waiting for approval

`GET /api/extension/devices`

An approved extension calls this endpoint to list the account's other
browsers that wait for approval. The user compares the fingerprint, and the
extension then approves the browser with API-EXT-DEVICE-APPROVE.

## Request

`Authorization: Bearer <device token>` of an approved extension.

| Query | Meaning |
|---|---|
| `all=1` | List every browser of the account instead (US-P117.1.1), see below. |

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"devices":[…]}`, see below. | |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | `{"error":"only a paired browser approves browsers here"}` | The caller is a session. |
| `403` | `{"error":"the web vault can't approve or deny browsers"}` | The caller is the web vault. |
| `403` | `{"error":"a browser waiting for approval can't approve or deny others"}` | The caller is pending itself. |

```json
{"devices": [{"id": "…", "name": "Chrome", "publicKey": "<base64 of 32 bytes>", "fingerprint": "MZUHVLPY", "createdAt": "2026-12-09T10:00:00.000Z"}]}
```

- Revoked and approved browsers are left out. The oldest comes first.
- When the account has a keyring, no browser waits, so the answer is always
  `{"devices":[]}`.

### With `all=1`

```json
{"keyring": false,
 "devices": [{"id": "…", "name": "Chrome", "fingerprint": "MZUHVLPY", "createdAt": "2026-12-09T10:00:00.000Z", "approvedAt": "2026-12-09T10:05:00.000Z", "this": true}]}
```

- Every browser not revoked, pending (`approvedAt` is `null`) and approved,
  web vault tabs included. The oldest comes first.
- Metadata only: no `publicKey`.
- `this` is true for the calling extension; `keyring` is true when the
  account has a keyring.
- The same `401` and `403` answers as without `all=1`.

## Tests

- Contract: `test/contract/devices_test.go` (`TestExtDevicesApprove`,
  `TestExtDevicesAll`).
