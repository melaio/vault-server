---
id: API-ADMIN-INVITE
title: Create an invite link
method: POST
path: /admin/invites
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-INVITE — Create an invite link

`POST /admin/invites`

The admin makes a link that creates one account for one email
(API-AUTH-SIGNUP). A link works once and for 7 days; the server stores only
the sha256 of its token. Without a link no one can sign up, unless
`OPEN_SIGNUP=true`. Self-hosted server only.

## Request

An admin's session (cookie or bearer). A form (SCR-ADMIN-USERS) or a JSON
object; a browser's `Origin` must be the origin of `PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `email` | string | Yes | A plain address with no account yet. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `201` | `{"id","email","expiresAt","link"}` | `link` is `PUBLIC_URL/auth/sign-up?invite=<token>`. A form gets SCR-ADMIN-USERS showing the link. |
| `400` | `{"error":"enter a valid email address"}` | |
| `401` | `{"error":"sign in first"}` | No session. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin. |
| `402` | `{"error":"this server has reached its user limit: ask your admin to add seats"}` | Every seat is taken: accounts that aren't locked plus live invite links. A form gets SCR-ADMIN-USERS showing the message. |
| `403` | `{"error":"that request came from another site"}` | `Origin` is another site. |
| `409` | `{"error":"there's already an account with that email"}` | |

## Example

```sh
$ curl -s https://vault.example.com/admin/invites -H 'Authorization: Bearer …' \
    -H 'Content-Type: application/json' -d '{"email":"m@example.com"}'
{"email":"m@example.com","expiresAt":"2026-12-16T10:00:00.000Z","id":"…","link":"https://vault.example.com/auth/sign-up?invite=…"}
```

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthInviteLink`),
  `test/contract/license_test.go` (`TestSeatLimit`).
- Unit: `internal/auth` (`TestInvites`), `internal/web/auth_test.go`
  (`TestAdminInviteAndLock`).
