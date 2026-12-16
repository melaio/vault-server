---
id: API-VAULT-KEYS-WRAP
title: Store a wrapped vault key
method: PUT
path: /api/vault/keys
screens: []
---
# API-VAULT-KEYS-WRAP — Store a wrapped vault key

`PUT /api/vault/keys`

Stores a vault key wrapped for an account, or for a paired browser when
`deviceId` is set. A wrap at the same owner, recipient and version is
replaced. Each write leaves a `key.wrap` audit line.

## Request

A session or a device token, and a JSON body:

```json
{"ownerKind": "user", "ownerId": "me", "userId": "<optional>", "deviceId": "<optional uuid>", "keyVersion": 1, "wrappedKey": "<base64>", "first": false, "mac": "<optional, 32 bytes>", "signature": "<optional, 64 bytes>"}
```

- `first` (P127) is optional. `true` says the caller just made this key as the
  team's first one: it is stored only while no member or browser holds a key
  at that version, the caller's own account included, and only at the team's
  current version. It goes with `ownerKind` `team`, no `deviceId`, and `userId`
  empty or the caller's own. Without it, a wrap by an account that already holds
  the key replaces its wrap. With or without it, of two admins publishing a
  first key at once, one gets `409`.

- `mac` and `signature` (P114) are optional, absent or `null`. When sent,
  each is standard padded base64 of exactly 32 (`mac`) or 64 (`signature`)
  bytes. The server checks only that format, never the value, and stores them
  with the wrap: rewriting a wrap replaces them, so a rewrite without them
  leaves `null`.

- `ownerKind` is `user` or `team`. `ownerId` and `userId` are 1–64 characters.
  `keyVersion` is 1–1000000. `wrappedKey` is 1–8192 characters, and must be
  standard base64 of at least 61 bytes.
- A personal key always belongs to the caller: `ownerId` is ignored for
  `user`.
- With a session: the personal key for the caller's own account or browsers;
  a team admin or owner wraps the team key for a member or a member's browser.
  An admin who holds no wrap at that version may only publish the team's
  first key.
- With `deviceId`: a device key. The first one approves the browser and writes
  a `device.approve` audit line.
- With a device token, only two cases:
  - (a) An approved browser (not the web vault) of an account with a keyring,
    without `deviceId`, with `userId` empty or the caller's own. It wraps for
    its account a key that the account or this browser already holds at that
    version. The exception is the account's first personal key: `ownerKind`
    `user`, `keyVersion` 1, no personal key for the account or any of its
    browsers, and no personal item outside the trash. That key is only inserted, never replaced.
    A second exception is a team's first key: `ownerKind` `team`, the caller is
    an admin or owner of it, `keyVersion` is the team's current version, and
    neither a member nor a browser holds a key there. A team that already has
    one at that version answers `409`.
  - (b) A Confirm: the team key for a member whose account has a keyring.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | Stored. |
| `400` | `{"error":"that request isn't valid"}` | The body doesn't have the shape above. |
| `400` | `{"error":"that wrapped key isn't valid"}` | Not base64, or fewer than 61 bytes; or a `mac` or `signature` that isn't base64 of 32 or 64 bytes. |
| `400` | `{"error":"organizations aren't supported on this server"}` | `ownerKind` `org` (differs from melaio.com). |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | `{"error":"a browser can't wrap keys"}` | A device token outside cases (a) and (b). |
| `403` | `{"error":"this browser holds no key of that vault at that version"}` | Case (a) with a key it doesn't hold, a first personal key when the account has one or has personal items, or a team's first key from someone who isn't its admin or owner, or at a version the team isn't at. |
| `403` | `{"error":"a personal key is wrapped only for its account"}` | A personal key for another account or its browser. |
| `403` | `{"error":"you don't have access to that team"}` | A team the caller isn't in. |
| `403` | `{"error":"you don't have access to that","code":"forbidden"}` | A plain team member. |
| `404` | `{"error":"that person isn't in the team"}` | A team key for someone outside the team. |
| `404` | `{"error":"you aren't in that team"}` | Case (a) for a team the caller isn't in. |
| `404` | `{"error":"that browser isn't there"}` | `deviceId` unknown or revoked. |
| `404` | `{"error":"the browser's account isn't in the team"}` | A team device key for a browser of someone outside the team. |
| `409` | `{"error":"this account already has a personal vault key: sync to get it"}` | The first personal key lost a race to another browser. |
| `409` | `{"error":"this team's vault already has a key: ask an admin who holds it to share it with you"}` | An admin without a wrap tries to make a second team key, or `first` when someone holds one. |
| `409` | `{"error":"the team's key has already moved past that version"}` | `first` from a session at a version the team isn't at. |
| `429` | `{"error":"too many requests"}` | Over 60 vault requests a minute. |

## Tests

- Contract: `test/contract/keys_test.go` (`TestVaultKeys`, `TestVaultPutOwnKey`, `TestVaultSelfSetup`, `TestVaultOrphanedItems`, `TestVaultFirstPersonalKeyRace`,
  `TestVaultFirstTeamKeyRace`, `TestVaultFirstTeamKeyRefusals`),
  `test/contract/p114_test.go` (`TestP114WrapAuth`).
