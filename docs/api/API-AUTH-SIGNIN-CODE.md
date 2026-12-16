---
id: API-AUTH-SIGNIN-CODE
title: Finish a sign-in with a code
method: POST
path: /auth/sign-in/code
screens: [SCR-AUTH-SIGNIN-CODE]
---
# API-AUTH-SIGNIN-CODE — Finish a sign-in with a code

`POST /auth/sign-in/code`

Finishes a sign-in that API-AUTH-SIGNIN held because the account has two-step
verification on (API-AUTH-TWO-FACTOR). SCR-AUTH-SIGNIN-CODE, the page a right
password gets, posts it. Self-hosted server only.

The step waits 10 minutes and ends at its fifth wrong code. It is kept in
memory: after a server restart, sign in again.

## Request

A form or a JSON object; a browser's `Origin` must be the origin of
`PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `id` | string | Yes | The `id` API-AUTH-SIGNIN answered. It stands for the password: keep it secret. |
| `code` | string | Yes | The 6-digit code of the authenticator app, or a backup code. Spaces, dashes and case don't matter. Each works once. |
| `next` | string | No | A path on this server to go to after a form sign-in, as API-AUTH-SIGNIN. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `200` | `{"token":"…","user":{…}}` | Signed in, with the session cookie of API-AUTH-SIGNIN. A form gets `303` to `PUBLIC_URL` + `next`. |
| `403` | `{"error":"that code isn't right or has expired"}` | Wrong or used code. A form gets SCR-AUTH-SIGNIN-CODE again. |
| `403` | `{"error":"that request came from another site"}` | `Origin` is another site. |
| `410` | `{"error":"that sign-in has expired: sign in again"}` | Unknown, finished or expired `id`. A form gets SCR-AUTH-SIGNIN. |
| `429` | `{"error":"too many wrong codes: sign in again"}` | This wrong code ended the step. `Retry-After: 900`. A form gets SCR-AUTH-SIGNIN. |
| `429` | `{"error":"too many failed attempts: try again in 15 minutes"}` | The email and client IP are blocked already. |

Wrong codes count with the wrong passwords of API-AUTH-SIGNIN: 5 failures
within 15 minutes for one email and client IP block both. With two-step
verification on, only a right code clears the count.

When `next` is the extension's connect page, a form's refusals answer `200`:
Chrome's sign-in window drops a `4xx` page.

## Example

```sh
$ curl -s https://vault.example.com/auth/sign-in -H 'Content-Type: application/json' \
    -d '{"email":"admin@example.com","password":"a long passphrase"}'
{"id":"…","twoFactor":true}
$ curl -s https://vault.example.com/auth/sign-in/code -H 'Content-Type: application/json' \
    -d '{"id":"…","code":"123456"}'
{"token":"…","user":{"id":"…","email":"admin@example.com","name":"admin","role":"root"}}
```

## Tests

- Unit: `internal/auth/codestep_test.go`.
- Contract: `test/contract/signin_code_test.go` (`TestSignInCode`,
  `TestSignInCodeLimit`, `TestPairCode`).
