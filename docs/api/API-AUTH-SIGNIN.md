---
id: API-AUTH-SIGNIN
title: Sign in with email and password
method: POST
path: /auth/sign-in
screens: [SCR-AUTH-SIGNIN]
---
# API-AUTH-SIGNIN — Sign in with email and password

`POST /auth/sign-in`

Checks an email and password and starts a session. SCR-AUTH-SIGNIN posts it.
The self-hosted server's own path; melaio.com signs in elsewhere.

An account with two-step verification on gets no session here: the answer is a
step that API-AUTH-SIGNIN-CODE finishes with a code.

## Request

A form or a JSON object. A browser's `Origin` must be the origin of
`PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `email` | string | Yes | Compared in lower case. |
| `password` | string | Yes | |
| `next` | string | No | A path on this server to go to after a form sign-in; anything else becomes `/`. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `200` | `{"token":"…","user":{"id","email","name","role"}}` | Signed in. A form gets `303` to `PUBLIC_URL` + `next`. |
| `202` | `{"twoFactor":true,"id":"…"}` | The password is right and two-step verification is on: no session yet. Send `id` and a code to API-AUTH-SIGNIN-CODE within 10 minutes. A form gets `200` with SCR-AUTH-SIGNIN-CODE. |
| `401` | `{"error":"that email or password isn't right"}` | Wrong password, unknown email or locked account: one message for all. |
| `429` | `{"error":"too many failed attempts: try again in 15 minutes"}` | 5 failures within 15 minutes for this email and client IP, wrong codes of API-AUTH-SIGNIN-CODE included. `Retry-After: 900`. |
| `403` | `{"error":"that request came from another site"}` | `Origin` is another site. |

The client IP is the TCP peer, or the `X-Forwarded-For` client when the peer is
a `TRUST_PROXY` proxy. It is also stored with the session.

The session cookie: `melaio_session=<token>; Path=/; Max-Age=604800; HttpOnly;
SameSite=Lax`, plus `Secure` when `PUBLIC_URL` is https. The same token works
as `Authorization: Bearer <token>`. A session lives 7 days and gets 7 more each
time it is used (at most once an hour).

## Example

```sh
$ curl -si https://vault.example.com/auth/sign-in -H 'Content-Type: application/json' \
    -d '{"email":"admin@example.com","password":"a long passphrase"}'
HTTP/1.1 200 OK
Set-Cookie: melaio_session=…; Path=/; Max-Age=604800; HttpOnly; Secure; SameSite=Lax

{"token":"…","user":{"id":"…","email":"admin@example.com","name":"admin","role":"root"}}
```

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthBearerSession`).
- Unit: `internal/web/auth_test.go` (`TestSessionCookieAndRedirect`,
  `TestSignInErrorsAndLimit`, `TestClientIPForLimitAndSession`),
  `internal/auth` (`TestSignInLimit`, `TestLimiter`, `TestSessionLifetime`).
