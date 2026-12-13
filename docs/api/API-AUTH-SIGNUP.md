---
id: API-AUTH-SIGNUP
title: Create an account
method: POST
path: /auth/sign-up
screens: [SCR-AUTH-SIGNUP]
---
# API-AUTH-SIGNUP — Create an account

`POST /auth/sign-up`

Creates a member account from an invite link (API-ADMIN-INVITE), or from any
email when `SIGNUP_MODE` is `open` (or `OPEN_SIGNUP=true`) or `approve`. In
`approve` the account waits for an admin: no session, no seat, and sign-in
answers 403 until it is approved (US-SH3.3.1). SCR-AUTH-SIGNUP
(`GET /auth/sign-up?invite=…`, or `?signup=1` from the extension) posts it.
Self-hosted server only.

With `SMTP_URL` set, no account is made yet: the server mails a 6-digit
code and only API-AUTH-SIGNUP-VERIFY creates the account. Without SMTP the
account is made at once, as before. The admin of API-AUTH-SETUP needs no
code.

## Request

A form or a JSON object; a browser's `Origin` must be the origin of
`PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `invite` | string | In `invite` mode | The `invite` value of the link. Its email is used; `email` is ignored. |
| `email` | string | In `approve` or `open` mode, without an invite | A plain address, at most 254 characters. |
| `name` | string | No | At most 80 characters. |
| `password` | string | Yes | At least 12 characters. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `201` | `{"token":"…","user":{"id","email","name","role":"user"}}` | Created and signed in; the invite is used up. A form gets `303` to `/`. |
| `202` | `{"pending":true,"user":{"id","email","name","role":"user","pending":true}}` | `approve` mode without an invite: created, waiting for an admin. A form gets the page "Your account is waiting for an admin to approve it". |
| `202` | `{"otp":true,"id":"…","email":"…"}` | `SMTP_URL` is set: the code went out; send `id` and the code to API-AUTH-SIGNUP-VERIFY. A form gets SCR-AUTH-VERIFY. |
| `400` | `{"error":"use at least 12 characters"}` | Password too short; the invite stays usable. |
| `400` | `{"error":"enter a valid email address"}`, `{"error":"a name is at most 80 characters"}` | Bad email or name. |
| `402` | `{"error":"this server has reached its user limit: ask your admin to add seats"}` | `open` mode and no seat left: an invite link holds its seat from API-ADMIN-INVITE. Never in `approve` mode. |
| `403` | `{"error":"you need an invite link to create an account"}` | No invite in `invite` mode. |
| `429` | `{"error":"too many sign-ups are waiting: try again later"}` | `approve` mode with 100 sign-ups already waiting. |
| `409` | `{"error":"there's already an account with that email"}` | |
| `410` | `{"error":"this invite link has expired or was already used"}` | Unknown, used, or older than 7 days. |
| `503` | `{"error":"couldn't send the code email: try again"}` | `SMTP_URL` is set but the mail failed; nothing was created. |

## Example

```sh
$ curl -s https://vault.example.com/auth/sign-up -H 'Content-Type: application/json' \
    -d '{"invite":"q3Vb…","password":"another long passphrase"}'
{"token":"…","user":{"id":"…","email":"m@example.com","name":"m","role":"user"}}
```

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthInviteLink`),
  `test/contract/license_test.go` (`TestSeatLimit`).
- Unit: `internal/auth` (`TestInvites`, `TestApproveModeSignUp`,
  `TestTooManyPending`), `internal/web/auth_test.go`
  (`TestAdminInviteAndLock`, `TestPasswordLengthEverywhere`),
  `internal/web/signup_test.go` (`TestSignUpApproveMode`,
  `TestSignUpParamInviteMode`).
