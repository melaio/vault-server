---
id: API-AUTH-SIGNUP-VERIFY
title: Verify a sign-up's email code
method: POST
path: /auth/sign-up/verify
screens: [SCR-AUTH-VERIFY]
---
# API-AUTH-SIGNUP-VERIFY — Verify a sign-up's email code

`POST /auth/sign-up/verify`

Finishes a sign-up that API-AUTH-SIGNUP held for an email code. The code
works for 10 minutes and 5 wrong tries; a new sign-up for the same email
replaces it. SCR-AUTH-VERIFY posts it.

## Request

A form or a JSON object; a browser's `Origin` must be the origin of
`PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `id` | string | Yes | The `id` API-AUTH-SIGNUP answered. |
| `code` | string | Yes | The 6 digits mailed to the address. |
| `next` | string | No | A path on this server to go to after a form sign-up, as API-AUTH-SIGNUP. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `201` | `{"token":"…","user":{…}}` | Created and signed in. A form gets `303` to `PUBLIC_URL` + `next` (default `/`). |
| `202` | `{"pending":true,"user":{…,"pending":true}}` | `approve` mode: created, waiting for an admin. |
| `403` | `{"error":"that code isn't right or has expired"}` | Wrong or expired code, or an unknown id. |
| `429` | `{"error":"too many wrong codes: start the sign-up again"}` | After 5 wrong tries. |
| `402`, `409`, `410` | as API-AUTH-SIGNUP | Seat full, email taken meanwhile, or invite gone. |

## Tests

- Unit: `internal/auth` (`TestSignUpCode`, `TestSignUpCodeAttempts`,
  `TestSignUpCodeApprove`).
