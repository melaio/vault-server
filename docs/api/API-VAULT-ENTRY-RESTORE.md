---
id: API-VAULT-ENTRY-RESTORE
title: Restore a vault entry from the trash
method: POST
path: /api/vault/entries/{id}/restore
screens: []
---
# API-VAULT-ENTRY-RESTORE — Restore a vault entry from the trash

`POST /api/vault/entries/{id}/restore?scope=personal|team&teamId=…`

Brings an entry of the trash back. Its version moves on, so every other client
sees it again through API-VAULT-CHANGES.

## Request

A device token (an approved browser) or a session. In a team vault only an
`admin` or an `owner` may restore. No body.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | The entry, with `ciphertext`, `nonce` and `deleted: false`, as API-VAULT-CHANGES shows it. | Restored. |
| `403` | `{"error":"teams are turned off on this server","code":"feature_disabled","feature":"teams"}` | `scope=team` while the `teams` feature is off (API-ADMIN-FEATURES-GET). `sshSync` and `dbSync` never stop a restore. |
| `403` | `{"error":"that entry belongs to another vault"}` | The entry is in another vault. |
| `403` | `{"error":"you don't have access to that","code":"forbidden"}` | A team `member` restores. |
| `404` | `{"error":"that entry doesn't exist"}` | No such entry. |
| `404` | `{"error":"that entry was purged"}` | It was deleted 30 days ago or more. |
| `409` | `{"error":"that entry isn't in the trash"}` | The entry isn't deleted. |
| `409` | `{"error":"someone else changed this entry"}` | Another client changed it at the same time. |

The answers of API-VAULT-CHANGES for the scope, the caller and the limit
apply too. A restore adds an `entry.restore` audit line.

## Tests

- Contract: `test/contract/vault_test.go` (`TestVaultTrash`, `TestVaultScope`).
