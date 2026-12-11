---
id: API-VAULT-CHANGES
title: Entries changed since a cursor
method: GET
path: /api/vault
screens: []
---
# API-VAULT-CHANGES — Entries changed since a cursor

`GET /api/vault?scope=personal|team&teamId=…&since=<ms>|<id>`

The extension, the web vault and melaio-one sync a vault with this endpoint.
It returns the entries changed after the cursor, tombstones included.

## Request

A device token (an approved browser) or a session.

- `scope`: `personal` (the default) or `team` with `teamId`. Any team member
  may read.
- `since`: optional, `<milliseconds since the epoch>|<entry id>`, as
  `nextCursor` gives it.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | See below. | |
| `400` | `{"error":"that cursor isn't valid"}` | `since` isn't `<ms>|<id>`. |
| `400` | `{"error":"teamId is required for a team vault"}` | `scope=team` without `teamId`. |
| `400` | `{"error":"organizations aren't supported on this server"}` | `scope=org`. Differs from melaio.com. |
| `400` | `{"error":"scope is personal, team or org"}` | Any other `scope`. |
| `401` | `{"error":"sign in first"}` | No device token and no session. |
| `403` | `{"error":"this browser isn't paired yet — unlock the Melaio app to approve it"}` | The browser waits for approval. |
| `403` | `{"error":"you don't have access to that team"}` | Not a member of a live team. |
| `429` | `{"error":"too many requests"}` | More than 60 entry requests in a minute by this account. Has `Retry-After`. |

```json
{
  "entries": [
    {"id": "a1b2c3d4", "kind": "login", "meta": {"name": "Mail"}, "keyVersion": 1, "version": 2,
     "updatedBy": "<user id>", "updatedAt": "2026-12-09T10:00:00.123Z",
     "ciphertext": "…", "nonce": "…", "deleted": false},
    {"id": "e5f6g7h8", "kind": "login", "meta": {"name": "Old"}, "keyVersion": 1, "version": 3,
     "updatedBy": "<user id>", "updatedAt": "2026-12-09T10:00:00.123Z", "deleted": true}
  ],
  "nextCursor": null
}
```

- Entries are sorted by `(updatedAt, id)`, oldest first, and are those after
  the cursor in that order: two entries of the same millisecond are told
  apart by `id`.
- A page has at most 200 entries. `nextCursor` is `null` on the last page,
  otherwise the cursor of its last entry.
- A tombstone (`deleted: true`) has no `ciphertext` and no `nonce`.

## Tests

- Contract: `test/contract/vault_test.go` (`TestVaultChanges`,
  `TestVaultScope`, `TestVaultLimits`, `TestVaultPendingBrowser`).
