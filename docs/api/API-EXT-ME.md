---
id: API-EXT-ME
title: Who this browser is
method: GET
path: /api/extension/me
screens: []
---
# API-EXT-ME — Who this browser is

`GET /api/extension/me`

The extension and the web vault call this endpoint to learn the account, its
teams and the browser's own state. melaio-one may call it with a session.

## Request

`Authorization: Bearer <device token>`, or a session (bearer or cookie).

## Responses

| Status | Body | When |
|---|---|---|
| `200` | See below. | |
| `401` | `{"error":"sign in first"}` | No token, or the token is unknown, revoked or expired, or the account is locked. |

```json
{
  "account": {
    "id": "…", "email": "…", "name": "…",
    "signIn": {"password": true, "providers": []},
    "twoFactor": false,
    "twoFactorUrl": "https://vault.example.com/auth/two-factor"
  },
  "teams": [{"id": "…", "name": "Ops", "role": "owner", "autoConfirm": false}],
  "device": {"id": "…", "pending": true, "newAccount": true},
  "recovered": [{"id": "…", "deviceId": "…", "name": "Chrome", "at": "2026-12-09T10:00:00.000Z"}],
  "epoch": "…"
}
```

- `device` is present only for a device token.
  - `pending` is `true` when the browser isn't approved and the account has
    no keyring.
  - `newAccount` is `true` when the browser is pending, isn't the web vault,
    and the account was never set up. An account is set up when it has a
    keyring, a personal key wrapped for it or for one of its browsers, a
    recovery key, or a personal item outside the trash. Team keys don't count.
- `signIn.password` is `true` when the account has a local password.
  `signIn.providers` lists any other ways in; it is empty while the server
  signs in with an email and a password only.
- `twoFactor` is `true` when the account has two-step verification on; a setup
  still waiting for its first code is `false`. A server from before this field
  sends none: read that as unknown, not as off.
- `twoFactorUrl` is the page that turns it on or off: SCR-AUTH-TWO-FACTOR on
  `PUBLIC_URL`.
- `recovered` holds the `device.recover` audit lines of the last 7 days,
  newest first, at most 10. It leaves out the calling browser, and it is
  empty while that browser is pending.
- `epoch` changes when `vault-server new-epoch` runs after a backup is
  restored.

## Differences from melaio.com

- `epoch` is the self-host server's own.
- `twoFactorUrl` is the site's `/account` page on melaio.com.

## Tests

- Contract: `test/contract/pair_test.go` (`TestExtMe`, `TestExtMeEpoch`, `TestPairFullChain`),
  `test/contract/twofactor_test.go` (`TestExtMeTwoFactor`).
