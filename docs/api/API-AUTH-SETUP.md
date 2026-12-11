---
id: API-AUTH-SETUP
title: Create the first admin
method: POST
path: /setup
screens: [SCR-AUTH-SETUP]
---
# API-AUTH-SETUP — Create the first admin

`POST /setup`

Creates the first account of a new server, as its admin, with the setup token
the server wrote to its log at start-up. It exists only on the self-hosted
server.

While the server has no account, each start writes a new random token
(256 bits, base64url) to the log at level `WARN`, as `setup_token=…`, with
`setup_url`. The token stops working once the first admin exists; after that
both `GET /setup` (SCR-AUTH-SETUP) and `POST /setup` answer `404`.

## Request

No session. The body is a form (`application/x-www-form-urlencoded`, posted by
SCR-AUTH-SETUP) or a JSON object. A browser's `Origin` must be the origin of
`PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `token` | string | Yes | The setup token of this start. |
| `email` | string | Yes | A plain address (`a@b.c`), stored in lower case, at most 254 characters. |
| `name` | string | No | At most 80 characters; empty means the email's local part. |
| `password` | string | Yes | At least 12 characters. Stored as an argon2id hash. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `201` | `{"token":"…","user":{"id","email","name","role":"root"}}` | The admin is created and signed in; the session cookie is set. A form gets `303` to `/admin/users` instead. |
| `400` | `{"error":"use at least 12 characters"}` | Password too short. |
| `400` | `{"error":"enter a valid email address"}`, `{"error":"a name is at most 80 characters"}` | Bad email or name. |
| `403` | `{"error":"that setup token isn't valid"}` | No token, or not this start's token. Nothing is created. |
| `403` | `{"error":"that request came from another site"}` | `Origin` is another site. |
| `404` | `{"error":"Not found"}` | The server already has an account. |

A form gets the same status with SCR-AUTH-SETUP and the message. The session
cookie is described in [API-AUTH-SIGNIN](API-AUTH-SIGNIN.md).

## Example

```sh
$ docker logs melaio-vault 2>&1 | grep setup_token
… level=WARN msg="this server has no account yet: …" setup_url=https://vault.example.com/setup setup_token=Zm9v…
$ curl -s https://vault.example.com/setup -H 'Content-Type: application/json' \
    -d '{"token":"Zm9v…","email":"admin@example.com","password":"a long passphrase"}'
{"token":"…","user":{"id":"…","email":"admin@example.com","name":"admin","role":"root"}}
```

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthSetup`).
- Unit: `internal/auth/auth_test.go` (`TestSetup`), `internal/web/auth_test.go`
  (`TestSetupTokenAtEachStart`, `TestPasswordLengthEverywhere`).
