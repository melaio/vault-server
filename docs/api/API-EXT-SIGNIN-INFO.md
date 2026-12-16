---
id: API-EXT-SIGNIN-INFO
title: Whether the extension can sign in by itself
method: GET
path: /api/extension/sign-in
screens: []
---
# API-EXT-SIGNIN-INFO — Whether the extension can sign in by itself

`GET /api/extension/sign-in`

The extension asks this before it shows its sign-in form, so it never sends a
password to a server that doesn't have API-EXT-SIGNIN. It needs no auth.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"password":true}` | The server has API-EXT-SIGNIN and API-EXT-SIGNIN-CODE. |

An older server answers `404`; the extension then signs in through
SCR-PAIR-CONNECT.

## Tests

- Contract: `test/contract/ext_signin_test.go` (`TestExtSignIn`).
