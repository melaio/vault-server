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
| `redirect` | `https://*.chromiumapp.org/…` (the extension's web auth flow), `chrome-extension://<id>/…` (the extension's own page, id = 32 letters a–p, no port), or an origin of the web vault: `PUBLIC_URL` or one of `WEB_ORIGINS`. No user info. |
| `name` | Optional; `Browser` when empty; at most 80 characters are kept. |
| `step` | `signin` (or empty): the password step. `code`: the code step, with `codeStep` and `code`, when two-step verification is on. `allow`: Allow, with `pass`. |
| `password` | Password step: the account's Melaio password. A browser pairs with the password, never with a session alone (US-P116.1.3). A session signed in to under 10 minutes ago counts as the password just typed: the connect page opens on Allow with a `pass` of its own. Not with two-step verification on: then only a sign-in that just gave a code comes back with a `pass`. |
| `codeStep` | Code step: what the password step sent back. Good for 10 minutes and 5 wrong codes. |
| `code` | Code step: the authenticator app's code or a backup code, as in API-AUTH-SIGNIN-CODE. |
| `pass` | Allow: what the password step, or the code step, sent back. With two-step verification on, a `pass` from the password alone is refused. Bound to the account and `challenge`, good for 5 minutes, signed with a key made at each server start. |

The device keeps the 26-character code, whatever length was sent; the device
lists return it. The connect page shows the code at the length sent, in groups
of four characters.

The device is `web` when the redirect is on a web vault origin, and
`extension` otherwise. Each pairing writes a `device.connect` audit line with
the client IP.

## Responses

| Status | Body | When |
|---|---|---|
| `303` | `Location: /extension/connect?…&pass=…` | Password step: the password is right; code step: the code is right. The page shows Allow; nothing is paired yet. |
| `303` | `Location: /extension/connect?…&codeStep=…` | Password step with two-step verification on: the password is right. The page asks for a code. |
| `303` | `Location: /extension/connect?…&error=code&codeStep=…` | Code step: wrong or used code; the page asks again. |
| `303` | `Location: /extension/connect?…&error=attempts` | Two-step verification on: 5 failures within 15 minutes for the account's email and client IP, counted with API-AUTH-SIGNIN. The step is over. |
| `302` | `Location: <redirect>?code=…` | Allowed (step `allow` with a good `pass`). |
| `302` | `Location: <redirect>?error=signin` | No session. |
| `200` | SCR-PAIR-CONNECT with `id="problem"` and a Close link to `<redirect>?error=denied` | A refusal, shown in the sign-in window: `the extension sent no usable key`, `the PKCE challenge isn't valid`, `the fingerprint doesn't match the key`, `an account keeps 5 browsers — revoke one first`, or `something went wrong`. Always `200`: Chrome's sign-in window (`launchWebAuthFlow`) drops a `4xx`/`5xx` page with "Authorization page could not be loaded.". |
| `303` | `Location: /extension/connect?…&error=no-password` | The account has no Melaio password: it creates one on that page, then allows the browser. |
| `303` | `Location: /extension/connect?…&error=password` | Password step: the Melaio password is missing or wrong; the page asks again. |
| `303` | `Location: /extension/connect?…&error=expired` | Allow without a good `pass` (missing, forged, another pairing's, or older than 5 minutes), or a code step that is over; the page asks for the password again. |
| `400` | `Bad redirect` (text) | The redirect isn't allowed. |
| `403` | `{"error":"connecting a new browser extension is turned off on this server","code":"feature_disabled","feature":"extensionPairing"}` | The `extensionPairing` feature is off (API-ADMIN-FEATURES-GET) and the redirect isn't on a web vault origin. The connect page itself then answers `200` with a message and a Close link instead of the steps, signed in or not. |
| `403` | `{"error":"that request came from another site"}` | A browser's `Origin` isn't `PUBLIC_URL`'s. |

## Differences from melaio.com

- melaio.com answers with `307`. This server answers with `302`.
- This server also checks `Origin`, so another site can't post the form.
- melaio.com sends a refusal back as `302 <redirect>?error=<message>`. This
  server shows it on the connect page, so the sign-in window says it.
- The page's `Content-Security-Policy` allows `form-action` to the request's
  redirect origin only.

## Tests

- Contract: `test/contract/pair_test.go` (`TestPairConnectPage`, `TestPairApprove`),
  `test/contract/p114_test.go` (`TestP114PairFingerprint`),
  `test/contract/signin_code_test.go` (`TestPairCode`).
- Unit: `internal/pair/pair_test.go` (`TestTarget`, `TestFingerprint`, `TestValidPublicKey`).
