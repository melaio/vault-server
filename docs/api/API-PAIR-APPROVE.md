---
id: API-PAIR-APPROVE
title: Allow a browser to pair
method: POST
path: /extension/connect/approve
screens: [SCR-PAIR-CONNECT]
---
# API-PAIR-APPROVE — Allow a browser to pair

`POST /extension/connect/approve`

The Allow button of the connect page (SCR-PAIR-CONNECT). It makes a pending
device for the signed-in account and sends the browser back to the redirect
with a one-time code. The code lives 60 seconds and carries 256 random bits.
The extension or the web vault then trades the code for a device token
(API-EXT-TOKEN).

The extension opens the page as
`GET /extension/connect?challenge&redirect&name&fingerprint&publicKey`.
Without a session, the page sends the user to `/auth/sign-in` and back.

## Request

A form post (`application/x-www-form-urlencoded`) with the session cookie.

| Field | Rule |
|---|---|
| `publicKey` | Standard base64 of exactly 32 bytes (the browser's X25519 key). |
| `challenge` | PKCE S256 challenge, 43–128 characters. |
| `fingerprint` | Optional. The first 26 base32 characters of `sha256(publicKey)` (128 bits, P114), or the first 8 from a client before P114, in any case. It is checked at the length sent; any other length is refused. |
| `redirect` | `https://*.chromiumapp.org/…` (the extension), or an origin of the web vault: `PUBLIC_URL` or one of `WEB_ORIGINS`. No user info. |
| `name` | Optional; `Browser` when empty; at most 80 characters are kept. |
| `password` | Required: the account's Melaio password. A browser pairs with the password, never with a session alone (US-P116.1.3). |

The device keeps the 26-character code, whatever length was sent; the device
lists return it. The connect page shows the code at the length sent, in groups
of four characters.

The device is `web` when the redirect is on a web vault origin, and
`extension` otherwise. Each pairing writes a `device.connect` audit line with
the client IP.

## Responses

| Status | Body | When |
|---|---|---|
| `302` | `Location: <redirect>?code=…` | Allowed. |
| `302` | `Location: <redirect>?error=signin` | No session. |
| `302` | `Location: <redirect>?error=<message>` | A refusal: `the extension sent no usable key`, `the PKCE challenge isn't valid`, `the fingerprint doesn't match the key`, `an account keeps 5 browsers — revoke one first`. |
| `302` | `Location: /extension/connect?…&error=no-password` | The account has no Melaio password: it creates one on that page, then allows the browser. |
| `302` | `Location: /extension/connect?…&error=password` | The Melaio password is missing or wrong; the page asks again. |
| `400` | `Bad redirect` (text) | The redirect isn't allowed. |
| `403` | `{"error":"that request came from another site"}` | A browser's `Origin` isn't `PUBLIC_URL`'s. |

## Differences from melaio.com

- melaio.com answers with `307`. This server answers with `302`.
- This server also checks `Origin`, so another site can't post the form.
- The page's `Content-Security-Policy` allows `form-action` to the request's
  redirect origin only.

## Tests

- Contract: `test/contract/pair_test.go` (`TestPairConnectPage`, `TestPairApprove`),
  `test/contract/p114_test.go` (`TestP114PairFingerprint`).
- Unit: `internal/pair/pair_test.go` (`TestTarget`, `TestFingerprint`, `TestValidPublicKey`).
