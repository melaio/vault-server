---
id: API-ADMIN-INVITE
title: Create an invite link
method: POST
path: /api/admin/invites
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-INVITE — Create an invite link

`POST /api/admin/invites`

The admin makes a link that creates one account (API-AUTH-SIGNUP), for one
email or, without one, for whoever opens it and types their address
(US-SH3.2.1 AC2). A link works once and for 7 days; the server stores only
the sha256 of its token. With `SIGNUP_MODE=invite` (the default) no one signs
up without a link. With SMTP set, a link with an email is emailed in English
and Vietnamese. Self-hosted server only. The console's SCR-ADMIN-USERS
calls it.

## Request

An admin's session (cookie or bearer) or an admin's device token, with a
JSON object; a browser's `Origin` must be the origin of `PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `email` | string | No | A plain address with no account yet. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `201` | `{"id","email","expiresAt","url","link","mailed"}` | `url` (and `link`, the same) is `PUBLIC_URL/auth/sign-up?invite=<token>`; `mailed` says whether the email went. |
| `400` | `{"error":"enter a valid email address"}` | |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin. |
| `402` | `{"error":"this server has reached its user limit: ask your admin to add seats"}` | Every seat is taken: accounts that aren't locked or pending plus live invite links. |
| `403` | `{"error":"that request came from another site"}` | `Origin` is another site. |
| `409` | `{"error":"there's already an account with that email"}` | |

## Example

```sh
$ curl -s https://vault.example.com/api/admin/invites -H 'Authorization: Bearer …' \
    -H 'Content-Type: application/json' -d '{"email":"m@example.com"}'
{"email":"m@example.com","expiresAt":"2026-12-16T10:00:00.000Z","id":"…","link":"https://vault.example.com/auth/sign-up?invite=…","mailed":false,"url":"https://vault.example.com/auth/sign-up?invite=…"}
```

## Tests

- Contract: `test/contract/adminusers_test.go` (`TestAdminInviteAPI`),
  `test/contract/auth_test.go` (`TestAuthInviteLink`),
  `test/contract/license_test.go` (`TestSeatLimit`).
- Unit: `internal/auth` (`TestInvites`), `internal/web/auth_test.go`
  (`TestAdminInviteAndLock`).
