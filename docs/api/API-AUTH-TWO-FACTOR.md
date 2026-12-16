---
id: API-AUTH-TWO-FACTOR
title: Turn two-step verification on or off
method: POST
path: /auth/two-factor
screens: [SCR-AUTH-TWO-FACTOR]
---
# API-AUTH-TWO-FACTOR — Turn two-step verification on or off

`POST /auth/two-factor`

Turns TOTP (an authenticator app) on or off for the signed-in account, and
makes new backup codes. SCR-AUTH-TWO-FACTOR (`GET /auth/two-factor`) posts it.
Self-hosted server only.

Turning it on takes two requests: `setup` checks the password and returns the
key, then `enable` sends the key back with the first code of the app. A setup
waits 10 minutes for its code; a new `setup` replaces it.

## Request

A session: the cookie or `Authorization: Bearer <session token>`. A form or a
JSON object; a browser's `Origin` must be the origin of `PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `step` | string | Yes | `setup`, `enable`, `disable` or `backup-codes`. |
| `password` | string | For `setup`, `disable` and `backup-codes` | The account's Melaio password. |
| `secret` | string | For `enable` | The key `setup` returned. |
| `code` | string | For `enable` | The 6-digit code the app shows. |

Codes follow RFC 6238: SHA-1, 6 digits, 30 seconds. A code one step early or
late is accepted, and a used code never works again.

## Responses

A form gets SCR-AUTH-TWO-FACTOR with the same status.

| Status | JSON body | When |
|---|---|---|
| `200` | `{"secret":"…","uri":"otpauth://totp/…"}` | `setup`: the key in base32, and the address a QR code carries. Nothing is on yet. |
| `200` | `{"backupCodes":["XXXX-XXXX-XXXX-XXXX", …]}` | `enable` and `backup-codes`: 10 codes, returned only this once. The server keeps their hashes. `backup-codes` ends the old ones. |
| `200` | `{"ok":true}` | `disable`: the key and the backup codes are deleted. |
| `400` | `{"error":"step must be setup, enable, disable or backup-codes"}` | Unknown `step`. |
| `401` | `{"error":"sign in first"}` | No session. |
| `403` | `{"error":"that password isn't right"}` | Wrong `password`. |
| `403` | `{"error":"that code isn't right or has expired"}` | Wrong `code`. |
| `403` | `{"error":"that request came from another site"}` | `Origin` is another site. |
| `409` | `{"error":"two-step verification is already on"}` | `setup` or `enable` while it is on. |
| `409` | `{"error":"two-step verification is off"}` | `disable` or `backup-codes` while it is off. |
| `410` | `{"error":"that setup has expired: start again"}` | `enable` without a live setup, or with another setup's `secret`. |
| `429` | `{"error":"too many failed attempts: try again in 15 minutes"}` | 5 wrong passwords or codes within 15 minutes. |

## Example

```sh
$ curl -s https://vault.example.com/auth/two-factor -H 'Authorization: Bearer …' \
    -H 'Content-Type: application/json' -d '{"step":"setup","password":"a long passphrase"}'
{"secret":"GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ","uri":"otpauth://totp/Melaio%20Vault:you@example.com?secret=…"}
```

## Tests

- Unit: `internal/auth/twofactor_test.go`, `internal/web/twofactor_test.go`
  (`TestTwoFactorQR`).
- Contract: `test/contract/twofactor_test.go` (`TestTwoFactorPage`,
  `TestTwoFactorAPI`).
