---
id: API-ADMIN-FEATURES-GET
title: The server's features
method: GET
path: /api/admin/features
screens: [SCR-ADMIN-FEATURES]
---
# API-ADMIN-FEATURES-GET — The server's features

`GET /api/admin/features`

Reads which features are on. Until an admin saves them
(API-ADMIN-FEATURES-PUT), the `FEATURE_*` settings apply; each is on when
unset. Once saved, the saved values win over the settings.

## Request

An admin's session (cookie or bearer) or an admin's device token. No
parameters.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"sshSync":true,"dbSync":true,"teams":true,"shareLinks":true,"extensionPairing":true}` | The features in force. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't a server admin. |

| Feature | Setting | What is refused while it is off |
|---|---|---|
| `sshSync` | `FEATURE_SSH_SYNC` | Creating and updating entries of kind `ssh`, `key` and `snippet`, in personal and team vaults (API-VAULT-ENTRY-PUT). Reading and deleting them still works. |
| `dbSync` | `FEATURE_DB_SYNC` | The same for `db` (S3 included) and `broker`. |
| `teams` | `FEATURE_TEAMS` | API-TEAM-CREATE, and every write to entries of a team vault: create, update, delete and restore. Reading still works. |
| `shareLinks` | `FEATURE_SHARE_LINKS` | API-VAULT-SHARE-CREATE and API-VAULT-SHARE-OPEN. |
| `extensionPairing` | `FEATURE_EXTENSION_PAIRING` | Connecting a new browser extension or app: SCR-PAIR-CONNECT, API-PAIR-APPROVE, API-EXT-TOKEN, API-EXT-SIGNIN and API-EXT-SIGNIN-CODE. Connected ones keep working. The web vault can still connect, as the console runs on it. |

A refusal is `403` with the feature's name:

```json
{"error":"SSH sync is turned off on this server","code":"feature_disabled","feature":"sshSync"}
```

## Tests

- Unit: `internal/features/features_test.go`, `internal/web/features_test.go`.
- End to end: `web/e2e/features.spec.ts`.
