---
id: API-VAULT-SHARE-REVOKE
title: Revoke a share link
method: DELETE
path: /api/vault/shares/{id}
screens: []
---
# API-VAULT-SHARE-REVOKE — Revoke a share link

`DELETE /api/vault/shares/{id}`

Deletes one of the caller's links at once: it no longer opens, and its row
is gone from the database.

## Request

A device token (an approved browser) or a session. No body.

## Responses

| Status | Body | When |
|---|---|---|
| `204` | None. | Revoked. |
| `401` | `{"error":"sign in first"}` | No device token or session. |
| `403` | `{"error":"this browser isn't paired yet — unlock the Melaio app to approve it"}` | The browser waits for approval. |
| `404` | `{"error":"that link doesn't exist"}` | The caller has no link with that id: none exists, it was revoked, used up or purged, or it belongs to another account. |
| `429` | `{"error":"too many requests"}` | Over the limit of the vault routes, 60 requests a minute per account. |

## Tests

- Contract: `test/contract/shares_test.go` (`TestShareAPI`,
  `TestShareOthers`).
