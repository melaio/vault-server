---
id: API-VAULT-ENTRY-PUT
title: Create or update a vault entry
method: PUT
path: /api/vault/entries/{id}
screens: []
---
# API-VAULT-ENTRY-PUT — Create or update a vault entry

`PUT /api/vault/entries/{id}?scope=personal|team&teamId=…`

Writes one entry as the client sealed it. The server never decrypts it.
Sharing an entry with a team is a new entry in the team vault, made with
`If-None-Match: *`.

## Request

A device token (an approved browser) or a session. In a team vault only an
`admin` or an `owner` may write.

- `{id}`: `^[A-Za-z0-9_-]{8,64}$`, unique on the whole server.
- `If-None-Match: *` creates the entry (version 1). `If-Match: <version>`
  updates it (version + 1).
- Body, at most 1,200,000 bytes:

```json
{"kind": "login", "meta": {"name": "Mail", "url": "https://mail.example"}, "ciphertext": "…", "nonce": "…", "keyVersion": 1}
```

- `kind`: 1–16 characters. `nonce`: 1–64. `keyVersion`: 1–1,000,000.
- `meta` is plain or sealed. Sealed meta is `{"v": 2, "enc": {"c": "…", "n": "…"}, "folderId": "…"}` and nothing else.
  `folderId` is optional and must name a folder of the same vault that isn't
  in the trash.
- Plain meta: a `folder` has `{}` (its name is in the ciphertext); any other
  kind has a `name` of 1–120 characters. A `url` with a scheme must be http or
  https. A `passkey` has no other check on this server.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"id": "…", "version": 2, "updatedAt": "2026-12-09T10:00:00.123Z"}` | Written; or the same write sent again (same kind, ciphertext, nonce and keyVersion), with the current version. |
| `400` | `{"error":"that request isn't JSON"}` | The body isn't JSON. |
| `400` | `{"error":"that entry isn't valid"}` | A field is missing or of the wrong type, or `meta.url` isn't http(s). |
| `400` | `{"error":"that entry id isn't valid"}` | `{id}` doesn't match. |
| `400` | `{"error":"a folder's meta must be empty"}` | A folder with plain meta. |
| `400` | `{"error":"an entry needs a name of at most 120 characters"}` | No name, or a longer one. |
| `400` | `{"error":"that sealed meta isn't valid"}` | Sealed meta with other keys. |
| `400` | `{"error":"that folder isn't in this vault"}` | Sealed `folderId` of no live folder of the vault. |
| `403` | `{"error":"SSH sync is turned off on this server","code":"feature_disabled","feature":"sshSync"}` | The `sshSync` feature is off and the entry's kind, stored or new, is `ssh`, `key` or `snippet`. The same with `dbSync` for `db` and `broker` (API-ADMIN-FEATURES-GET). |
| `403` | `{"error":"teams are turned off on this server","code":"feature_disabled","feature":"teams"}` | `scope=team` while the `teams` feature is off. |
| `403` | `{"error":"that entry belongs to another vault"}` | The id is an entry of another vault. |
| `403` | `{"error":"you don't have access to that","code":"forbidden"}` | A team `member` writes. |
| `409` | `{"error":"this entry doesn't exist yet","current":null}` | No entry and no `If-None-Match: *`. |
| `409` | `{"error":"that entry was deleted","current":{…}}` | The entry is in the trash. |
| `409` | `{"error":"someone else changed this entry","current":{…}}` | `If-Match` isn't the current version, or another client created the id first. |
| `413` | `{"error":"that entry is too large"}` | The entry as JSON is over 1,000,000 bytes. |
| `413` | `{"error":"that request is too large"}` | The body is over 1,200,000 bytes. |

`current` has the shape of an entry of API-VAULT-CHANGES. The answers of
API-VAULT-CHANGES for the scope, the caller and the limit apply too.

Each write adds an `entry.create` or `entry.update` line to the vault's audit.

## Tests

- Contract: `test/contract/vault_test.go` (`TestVaultEntryPut`,
  `TestVaultConflictTwoClients`, `TestVaultLimits`).
