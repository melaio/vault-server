---
id: API-AUTH-FORGOT
title: Ask for a password reset link
method: POST
path: /auth/forgot
screens: [SCR-AUTH-FORGOT]
---
# API-AUTH-FORGOT — Ask for a password reset link

`POST /auth/forgot`

Mails a link that sets a new Melaio password (API-AUTH-RESET) to the
address, when it has an account with a Melaio password that is neither locked
nor waiting for an admin. The answer is the same either way, so it doesn't
tell who has an account. A new link replaces the account's earlier ones; a
link works once, for 30 minutes. SCR-AUTH-FORGOT (`GET /auth/forgot`, linked
from SCR-AUTH-SIGNIN's "Forgot password?") posts it.

It needs `SMTP_URL`. The vault's master password is never on the server and
doesn't change.

## Request

A form or a JSON object; a browser's `Origin` must be the origin of
`PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `email` | string | Yes | The account's address. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `202` | `{"sent":true}` | Whether the address has an account or not. A form gets `200` with SCR-AUTH-FORGOT saying a link went out. |
| `400` | `{"error":"enter a valid email address"}` | Not an address. |
| `403` | `{"error":"that request came from another site"}` | A browser's `Origin` is another site. |
| `429` | `{"error":"too many failed attempts: try again in 15 minutes"}` | Over 20 requests from one client IP, or 3 for one address, in 15 minutes (API-AUTH-RESET counts with them). `Retry-After: 900`. |
| `503` | `{"error":"this server can't send email: ask the admin of this server for help"}` | No `SMTP_URL`. |

## The email

Subject `Reset your Melaio Vault password / Đặt lại mật khẩu Melaio Vault`, in
English and Vietnamese, with the link `PUBLIC_URL/auth/reset?t=<token>`
(SCR-AUTH-RESET). The token is 32 random bytes in base64url; the server keeps
only its SHA-256. A mail that fails is logged, and the answer stays the same.

## Tests

- Unit: `internal/auth` (`TestPasswordReset`), `internal/web`
  (`TestForgotPassword`).
- End to end: `web/e2e/accounts.spec.ts` ("forgot password: …").
