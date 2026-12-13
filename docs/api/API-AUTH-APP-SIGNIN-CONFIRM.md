---
id: API-AUTH-APP-SIGNIN-CONFIRM
title: Allow the Melaio app's sign-in
method: POST
path: /app/sign-in
screens: [SCR-AUTH-APP-SIGNIN]
---
# API-AUTH-APP-SIGNIN-CONFIRM — Allow the Melaio app's sign-in

`POST /app/sign-in`

SCR-AUTH-APP-SIGNIN's Allow. API-AUTH-APP-SIGNIN shows that page instead of
sending a token when another site sent the browser there, so that no page
can sign a browser's account into whatever listens on `127.0.0.1`.

## Request

A form or JSON object:

| Field | Rule |
|---|---|
| `port` | An integer, 1024–65535. |
| `state` | 16–128 characters of `A-Z a-z 0-9 _ -`; given back unchanged. |

The browser's session cookie, or `Authorization: Bearer`. A browser's request
must come from this site (`Origin` is `PUBLIC_URL`'s, or `Sec-Fetch-Site:
same-origin`).

## Responses

| Status | Location / body | When |
|---|---|---|
| `303` | `http://127.0.0.1:<port>/callback?token=<session token>&state=<state>` | A session: the token is a new session for the app. |
| `302` | `PUBLIC_URL/auth/sign-in?next=/app/sign-in%3Fport%3D…%26state%3D…` | No session. |
| `400` | `{"error":"this sign-in link is not valid: start again from Melaio"}` | Bad `port` or `state`. |
| `403` | `{"error":"that request came from another site"}` | Posted from another site. |

Every response has `Cache-Control: no-store`.

## Tests

- Unit: `internal/web/auth_test.go` (`TestAppSignInCrossSite`).
