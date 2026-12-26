---
id: API-EXT-SIGNIN-CODE
title: Finish the extension's sign-in with a code
method: POST
path: /api/extension/sign-in/code
screens: []
---
# API-EXT-SIGNIN-CODE — Finish the extension's sign-in with a code

`POST /api/extension/sign-in/code`

Finishes a sign-in that API-EXT-SIGNIN held because the account has two-step
verification on. It needs no auth, and makes no session and no cookie.

The step waits 10 minutes, works once, ends at its fifth wrong code, and only
takes the `publicKey` sent with the password. It is kept in memory: after a
server restart, start again from the password.

## Request

A JSON object. A form is refused.

| Field | Type | Required | Rule |
|---|---|---|---|
| `step` | string | Yes | What API-EXT-SIGNIN answered. It stands for the password: keep it secret. |
| `code` | string | Yes | The authenticator app's code or a backup code, as in API-AUTH-SIGNIN-CODE. |
| `publicKey` | string | Yes | The same key as in API-EXT-SIGNIN. |
| `fingerprint` | string | Yes | As in API-EXT-SIGNIN. |
| `name` | string | No | As in API-EXT-SIGNIN. |

## Responses

A refusal is `{"error":"…","code":"…"}`.

| Status | Body or `code` | When |
|---|---|---|
| `200` | `{"token":"mld_…","deviceId":"…","account":{"id","email","name"}}` | Signed in, as API-EXT-SIGNIN. |
| `400` | `bad-request` | As API-EXT-SIGNIN. |
| `401` | `bad-code` | Wrong or used code; the step still waits. |
| `401` | `bad-credentials` | The account was locked after the password step. |
| `403` | `feature_disabled`, with `"feature":"extensionPairing"` | As API-EXT-SIGNIN. The code isn't checked. |
| `409` | `device-limit` | The account has 5 browsers already. |
| `410` | `step-over` | Unknown, finished or expired step, another `publicKey`, or this wrong code ended it. Start again from the password. |
| `429` | `too-many` | The email and client IP are blocked already. `Retry-After: 900`. |

Wrong codes count with the wrong passwords of API-EXT-SIGNIN and
API-AUTH-SIGNIN. Only a right code clears the count.

## Tests

- Unit: `internal/auth/codestep_test.go` (`TestBoundCodeStep`).
- Contract: `test/contract/ext_signin_test.go` (`TestExtSignInCode`).
