---
id: API-EXT-SIGNIN
title: Sign in inside the extension
method: POST
path: /api/extension/sign-in
screens: []
---
# API-EXT-SIGNIN — Sign in inside the extension

`POST /api/extension/sign-in`

Signs a browser in with the email and password typed in the extension, without
the connect page (API-PAIR-APPROVE). It needs no auth, and makes no session and
no cookie: the answer is a device token, as API-EXT-TOKEN gives. The password
is the account's Melaio password, never the vault's master password.

## Request

A JSON object. A form is refused.

| Field | Type | Required | Rule |
|---|---|---|---|
| `email` | string | Yes | Case and outer spaces don't matter. |
| `password` | string | Yes | The account's Melaio password. |
| `publicKey` | string | Yes | The browser's X25519 public key: the standard base64 of 32 bytes. |
| `fingerprint` | string | Yes | The first 26 (or 8) base32 characters of `sha256(public key)`. |
| `name` | string | No | The browser's name, cut at 80 characters. `Browser` when empty. |

## Responses

A refusal is `{"error":"…","code":"…"}`. Clients choose their words by `code`.

| Status | Body or `code` | When |
|---|---|---|
| `200` | `{"token":"mld_…","deviceId":"…","account":{"id","email","name"}}` | Signed in. The device waits for its vault key like a paired one. |
| `200` | `{"step":"…"}` | The password is right and two-step verification is on. No device yet: send `step` and a code to API-EXT-SIGNIN-CODE within 10 minutes. |
| `400` | `bad-request` | Not JSON, a missing field, a bad key or fingerprint, or an extension `EXTENSION_IDS` leaves out (by `Origin`). It doesn't count as a failure. |
| `401` | `bad-credentials` | Wrong password, unknown email, locked account, or an account without a Melaio password: the same body for all. |
| `403` | `pending` | The password is right, but the account waits for an admin. |
| `403` | `feature_disabled`, with `"feature":"extensionPairing"` | An admin turned the `extensionPairing` feature off (API-ADMIN-FEATURES-GET). The password isn't checked. |
| `409` | `device-limit` | The account has 5 browsers already. |
| `429` | `too-many` | 5 failures within 15 minutes for this email and client IP. `Retry-After: 900`. |

Failures count together with API-AUTH-SIGNIN and the wrong codes of both
sign-ins: either one blocks the other.

A sign-in writes a `device.connect` audit line.

## Example

```sh
$ curl -s https://vault.example.com/api/extension/sign-in -H 'Content-Type: application/json' \
    -d '{"email":"admin@example.com","password":"a long passphrase","name":"Chrome","publicKey":"…","fingerprint":"…"}'
{"token":"mld_…","deviceId":"…","account":{"id":"…","email":"admin@example.com","name":"admin"}}
```

## Tests

- Contract: `test/contract/ext_signin_test.go` (`TestExtSignIn`,
  `TestExtSignInRefusals`, `TestExtSignInLimit`, `TestExtSignInBadRequest`,
  `TestExtSignInExtensionIDs`).
