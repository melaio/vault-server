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
email when `OPEN_SIGNUP=true`. SCR-AUTH-SIGNUP (`GET /auth/sign-up?invite=…`)
posts it. Self-hosted server only.

## Request

A form or a JSON object; a browser's `Origin` must be the origin of
`PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `invite` | string | Without `OPEN_SIGNUP` | The `invite` value of the link. Its email is used; `email` is ignored. |
| `email` | string | With `OPEN_SIGNUP` and no invite | A plain address, at most 254 characters. |
| `name` | string | No | At most 80 characters. |
| `password` | string | Yes | At least 12 characters. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `201` | `{"token":"…","user":{"id","email","name","role":"user"}}` | Created and signed in; the invite is used up. A form gets `303` to `/`. |
| `400` | `{"error":"use at least 12 characters"}` | Password too short; the invite stays usable. |
| `400` | `{"error":"enter a valid email address"}`, `{"error":"a name is at most 80 characters"}` | Bad email or name. |
| `402` | `{"error":"this server has reached its user limit: ask your admin to add seats"}` | `OPEN_SIGNUP` and no seat left: an invite link holds its seat from API-ADMIN-INVITE. |
| `403` | `{"error":"you need an invite link to create an account"}` | No invite and `OPEN_SIGNUP` is off. |
| `409` | `{"error":"there's already an account with that email"}` | |
| `410` | `{"error":"this invite link has expired or was already used"}` | Unknown, used, or older than 7 days. |

## Example

```sh
$ curl -s https://vault.example.com/auth/sign-up -H 'Content-Type: application/json' \
    -d '{"invite":"q3Vb…","password":"another long passphrase"}'
{"token":"…","user":{"id":"…","email":"m@example.com","name":"m","role":"user"}}
```

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthInviteLink`),
  `test/contract/license_test.go` (`TestSeatLimit`).
- Unit: `internal/auth` (`TestInvites`), `internal/web/auth_test.go`
  (`TestAdminInviteAndLock`, `TestPasswordLengthEverywhere`).
