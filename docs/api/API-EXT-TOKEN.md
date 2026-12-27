---
id: API-EXT-TOKEN
title: Trade a pairing code for a device token
method: POST
path: /api/extension/token
screens: []
---
# API-EXT-TOKEN — Trade a pairing code for a device token

`POST /api/extension/token`

The extension and the web vault call this endpoint after the connect page
sends them a code (API-PAIR-APPROVE). It needs no auth.

## Request

```json
{"code": "…", "verifier": "…", "publicKey": "…", "redirect": "…"}
```

`publicKey` and `redirect` are optional. When they are sent, they must match
the pairing.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"token":"mld_…","deviceId":"…","account":{"id","email","name"}}` | The token is the device's bearer token. The server keeps only its sha256. Each use pushes its expiry to 90 days from that use. |
| `400` | `{"error":"the pairing code or verifier is missing"}` | |
| `400` | `{"error":"that pairing code isn't valid"}` | Unknown code. |
| `400` | `{"error":"that pairing code was used already"}` | |
| `400` | `{"error":"the pairing code expired — connect again"}` | Older than 60 s. |
| `400` | `{"error":"the PKCE verifier doesn't match"}` | `base64url(sha256(verifier))` isn't the challenge. |
| `400` | `{"error":"that browser was revoked"}` | |
| `400` | `{"error":"the key doesn't match the pairing"}` | |
| `400` | `{"error":"the redirect doesn't match the pairing"}` | |
| `403` | `{"error":"connecting a new browser extension is turned off on this server","code":"feature_disabled","feature":"extensionPairing"}` | The `extensionPairing` feature is off (API-ADMIN-FEATURES-GET), unless `redirect` is on a web vault origin: the web vault must send it to connect then. |
| `429` | `{"error":"too many tries: wait a minute"}` | 10 failures within a minute from the client IP (`TRUST_PROXY` rules); `Retry-After: 60`. |

## Differences from melaio.com

- The 429 limit is the self-host server's own.

## Tests

- Contract: `test/contract/pair_test.go` (`TestExtTokenErrors`, `TestExtTokenLimit`, `TestPairFullChain`).
- Unit: `internal/pair/pair_test.go` (`TestLimiter`).
