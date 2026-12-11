---
id: API-AUTH-SIGNOUT
title: Sign out
method: POST
path: /api/auth/sign-out
screens: [SCR-AUTH-PASSWORD, SCR-ADMIN-USERS]
---
# API-AUTH-SIGNOUT — Sign out

`POST /api/auth/sign-out`

Ends the caller's session. The path is melaio.com's, so melaio-one signs out
of a self-hosted server unchanged; the pages post a form to it.

## Request

The session as `Authorization: Bearer <session token>` (melaio-one) or as the
cookie. The body is ignored. A browser's `Origin` must be the origin of
`PUBLIC_URL`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"success":true}` | The session is deleted (or there was none); the cookie is cleared. A form gets `303` to `/auth/sign-in`. |
| `403` | `{"error":"that request came from another site"}` | `Origin` is another site; the session stays. |

Afterwards the token gets `401 {"error":"sign in first"}` on every
session-only route. Other sessions of the account (melaio-one's own) stay.

## Example

```sh
$ curl -s -X POST https://vault.example.com/api/auth/sign-out -H 'Authorization: Bearer …' -d '{}'
{"success":true}
```

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthBearerSession`).
- Unit: `internal/web/auth_test.go` (`TestBearerAndSignOut`).
