---
id: API-VAULT-ENTRY-DELETE
title: Move a vault entry to the trash, or purge it
method: DELETE
path: /api/vault/entries/{id}
screens: []
---
# API-VAULT-ENTRY-DELETE — Move a vault entry to the trash, or purge it

`DELETE /api/vault/entries/{id}?scope=personal|team&teamId=…[&purge=1]`

Without `purge`, the entry becomes a tombstone (soft delete): its version
moves on, and every other client learns it through API-VAULT-CHANGES.
Deleting it again is fine. With `purge=1`, an entry already in the trash is
deleted for good.

## Request

A device token (an approved browser) or a session. In a team vault only an
`admin` or an `owner` may delete.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | Deleted, or already in the trash. |
| `403` | `{"error":"teams are turned off on this server","code":"feature_disabled","feature":"teams"}` | `scope=team` while the `teams` feature is off (API-ADMIN-FEATURES-GET). `sshSync` and `dbSync` never stop a delete. |
| `403` | `{"error":"that entry belongs to another vault"}` | The entry is in another vault. |
| `403` | `{"error":"you don't have access to that","code":"forbidden"}` | A team `member` deletes. |
| `404` | `{"error":"that entry doesn't exist"}` | No such entry. |
| `409` | `{"error":"that entry isn't in the trash"}` | `purge=1` on an entry that isn't deleted. |

The answers of API-VAULT-CHANGES for the scope, the caller and the limit
apply too. A delete adds an `entry.delete` audit line, a purge `entry.purge`.
A tombstone older than 30 days is purged by the server's hourly job.

## Tests

- Contract: `test/contract/vault_test.go` (`TestVaultTrash`, `TestVaultScope`).
- Unit: `internal/vault/vault_test.go` (`TestPurgeExpired`, `TestRunPurge`).
