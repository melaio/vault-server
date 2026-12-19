---
id: API-AUTH-RESET
title: Set a new password with a reset link
method: POST
path: /auth/reset
screens: [SCR-AUTH-RESET]
---
# API-AUTH-RESET — Set a new password with a reset link

`POST /auth/reset`

Sets a new Melaio password with the link API-AUTH-FORGOT mailed. The link
works once and for 30 minutes; using it ends the account's other links and
every session of the account. Two-step verification stays on, and paired
browsers stay paired: the vault's master password and keys don't change.
SCR-AUTH-RESET (`GET /auth/reset?t=<token>`) posts it; a link that doesn't
work gets SCR-AUTH-FORGOT with the problem.

## Request

A form or a JSON object; a browser's `Origin` must be the origin of
`PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `token` | string | Yes | The `t` of the mailed link. |
| `password` | string | Yes | The new password, at least 12 characters. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `200` | `{"ok":true}` | Changed. A form gets SCR-AUTH-SIGNIN with the email filled in and a notice. |
| `400` | `{"error":"use at least 12 characters"}` | Password too short. The link still works. |
| `403` | `{"error":"that request came from another site"}` | A browser's `Origin` is another site. |
| `410` | `{"error":"this reset link has expired or was already used: ask for a new one"}` | Unknown, used, replaced or expired link. |
| `429` | `{"error":"too many failed attempts: try again in 15 minutes"}` | Over 20 requests from one client IP in 15 minutes, with API-AUTH-FORGOT's. `Retry-After: 900`. |

## Tests

- Unit: `internal/auth` (`TestPasswordReset`), `internal/web`
  (`TestForgotPassword`).
- End to end: `web/e2e/accounts.spec.ts` ("forgot password: …").
