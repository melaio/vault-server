---
id: API-AUTH-SESSION
title: Who is signed in
method: GET
path: /api/auth/get-session
screens: []
---
# API-AUTH-SESSION — Who is signed in

`GET /api/auth/get-session`

Answers whose session the caller holds. melaio-one calls it, as on melaio.com,
to show the account and to learn that a token no longer works.

## Request

`Authorization: Bearer <session token>` or the session cookie. Using it
renews the session like any session use.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"session":{"id","userId","expiresAt"},"user":{"id","email","name","role"}}` | A live session. `expiresAt` is ISO 8601 UTC with milliseconds. |
| `200` | `null` | No session, an expired one, or a locked account. |

## Example

```sh
$ curl -s https://vault.example.com/api/auth/get-session -H 'Authorization: Bearer …'
{"session":{"expiresAt":"2026-12-16T10:00:00.000Z","id":"…","userId":"…"},"user":{"id":"…","email":"admin@example.com","name":"admin","role":"root"}}
```

## Tests

- Unit: `internal/web/auth_test.go` (`TestBearerAndSignOut`).
