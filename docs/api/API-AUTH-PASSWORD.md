---
id: API-AUTH-PASSWORD
title: Change the password
method: POST
path: /auth/password
screens: [SCR-AUTH-PASSWORD]
---
# API-AUTH-PASSWORD — Change the password

`POST /auth/password`

Sets a new password for the signed-in account. SCR-AUTH-PASSWORD posts it.
Self-hosted server only.

## Request

A session: the cookie or `Authorization: Bearer <session token>`. A form or a
JSON object; a browser's `Origin` must be the origin of `PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `current` | string | Yes, when the account has a Melaio password | The current password. |
| `password` | string | Yes | At least 12 characters. It becomes the first Melaio password when the account has none. |
| `next` | string | No | A path on this server to go to after the change, e.g. the connect page that asked. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `200` | `{"ok":true}` | Changed or created. A form gets SCR-AUTH-PASSWORD with a notice, or goes to `next` when it sent one. |
| `400` | `{"error":"use at least 12 characters"}` | New password too short. |
| `401` | `{"error":"sign in first"}` | No session. |
| `403` | `{"error":"that password isn't right"}` | `current` is wrong. |
| `403` | `{"error":"that request came from another site"}` | `Origin` is another site. |

## Example

```sh
$ curl -s https://vault.example.com/auth/password -H 'Authorization: Bearer …' \
    -H 'Content-Type: application/json' -d '{"current":"a long passphrase","password":"a newer passphrase"}'
{"ok":true}
```

## Tests

- Unit: `internal/auth` (`TestChangePassword`), `internal/web/auth_test.go`
  (`TestPasswordLengthEverywhere`, `TestNoPlainPassword`).
