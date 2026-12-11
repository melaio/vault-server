---
id: API-VAULT-TRASH
title: List a vault's trash
method: GET
path: /api/vault/trash
screens: []
---
# API-VAULT-TRASH — List a vault's trash

`GET /api/vault/trash?scope=personal|team&teamId=…&before=<ms>|<id>`

Lists the entries deleted in the last 30 days, newest first. It never returns
a ciphertext.

## Request

A device token (an approved browser) or a session. Any team member may read.
`before` is optional: the `nextCursor` of the previous page.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | See below. | |
| `400` | `{"error":"that cursor isn't valid"}` | `before` isn't `<ms>|<id>`. |

```json
{
  "entries": [
    {"id": "a1b2c3d4", "kind": "login", "meta": {"v": 2, "enc": {"c": "…", "n": "…"}}, "version": 3, "keyVersion": 1,
     "deletedAt": "2026-12-09T10:00:00.123Z"}
  ],
  "nextCursor": null
}
```

- Sorted by `(deletedAt, id)`, newest first, 200 a page. `nextCursor` is
  `null` on the last page.
- Sealed meta was sealed for `version - 1`, because the delete moved the
  version on. `keyVersion` names the vault key it was sealed with.

The answers of API-VAULT-CHANGES for the scope, the caller and the limit
apply too.

## Tests

- Contract: `test/contract/vault_test.go` (`TestVaultTrash`,
  `TestVaultPendingBrowser`).
