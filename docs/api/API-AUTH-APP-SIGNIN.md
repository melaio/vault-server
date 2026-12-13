---
id: API-AUTH-APP-SIGNIN
title: Sign melaio-one in
method: GET
path: /app/sign-in
screens: [SCR-AUTH-SIGNIN, SCR-AUTH-APP-SIGNIN]
---
# API-AUTH-APP-SIGNIN — Sign melaio-one in

`GET /app/sign-in?port=<port>&state=<state>`

melaio-one listens on `127.0.0.1:<port>` and opens this URL in the browser.
Once the browser has a session, the server makes a session of the app's own
and sends the browser back to the app with its token, as melaio.com does.
The token only ever goes to `127.0.0.1`.

## Request

| Query | Rule |
|---|---|
| `port` | An integer, 1024–65535. |
| `state` | 16–128 characters of `A-Z a-z 0-9 _ -`; given back unchanged. |

The browser's session cookie, or `Authorization: Bearer`.

## Responses

| Status | Location / body | When |
|---|---|---|
| `302` | `http://127.0.0.1:<port>/callback?token=<session token>&state=<state>` | A session: the token is a new session for the app; signing out in the browser doesn't end it. |
| `302` | `PUBLIC_URL/auth/sign-in?next=/app/sign-in%3Fport%3D…%26state%3D…` | No session: SCR-AUTH-SIGNIN, then back here. |
| `200` | SCR-AUTH-APP-SIGNIN | A cookie session in a browser another site sent here (`Sec-Fetch-Site: cross-site` or `same-site`): the user must Allow, which posts API-AUTH-APP-SIGNIN-CONFIRM. The page lets its form go on to `http://127.0.0.1:<port>`. |
| `400` | `text/plain`: `This sign-in link is not valid. Start again from Melaio.` | Bad `port` or `state`. |

Every response has `Cache-Control: no-store`.

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthBearerSession`).
- Unit: `internal/web/auth_test.go` (`TestAppSignIn`).
