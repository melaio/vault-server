---
id: API-VAULT-SHARE-CREATE
title: Create a share link
method: POST
path: /api/vault/shares
screens: []
---
# API-VAULT-SHARE-CREATE — Create a share link

`POST /api/vault/shares`

Keeps a copy of one entry behind a link that expires after a time or a number
of views. The client seals the copy with the link's key, which never reaches
the server: it stays after the `#` of the link. The server keeps the
ciphertext, the nonce, the SHA-256 of the access code, the expiry and the
views, and nothing that names the entry the copy came from.

## Format

- The link is `<web vault>/s/<id>#<key>`; the key is 32 random bytes in
  base64url.
- HKDF-SHA256 over the key, with an empty salt, gives two 32-byte values: the
  encryption key (info `melaio/share/enc/v1`) and the access code (info
  `melaio/share/access/v1`).
- The copy is AES-256-GCM with a 12-byte nonce and the additional data
  `melaio/share/v1`. Its plaintext is JSON:
  `{"v": 1, "kind", "name", "url"?, "user"?, "password"?, "text"?, "clientId"?}`.

## Request

A device token (an approved browser) or a session.

```json
{"ciphertext": "…", "nonce": "…", "access": "…", "expiresIn": 86400, "maxViews": 1}
```

| Field | Rule |
|---|---|
| `ciphertext` | Standard base64 (with padding) of the AES-256-GCM output: 16 bytes to 64 KB (65,536 bytes). |
| `nonce` | Standard base64 of 12 bytes. |
| `access` | Standard base64 of the 32-byte access code. The server keeps only its SHA-256. |
| `expiresIn` | `3600`, `86400` or `604800` (seconds). |
| `maxViews` | `1`, `3` or `10`. |

## Responses

| Status | Body | When |
|---|---|---|
| `201` | `{"id": "…", "expiresAt": "2026-12-16T10:00:00.123Z", "url": "https://vault.example.com/s/…"}` | Created. |
| `400` | `{"error":"that request isn't JSON"}` | |
| `400` | `{"error":"that share isn't valid"}` | A field is missing or breaks a rule above. |
| `401` | `{"error":"sign in first"}` | No device token or session. |
| `403` | `{"error":"this browser isn't paired yet — unlock the Melaio app to approve it"}` | The browser waits for approval. |
| `403` | `{"error":"share links are turned off on this server","code":"feature_disabled","feature":"shareLinks"}` | An admin turned the `shareLinks` feature off (API-ADMIN-FEATURES-GET). |
| `409` | `{"error":"you already have 50 open links: revoke some first"}` | The account has 50 links that have neither expired nor been used up. |
| `413` | `{"error":"that item is too large to share"}` | The ciphertext is over 64 KB, or the body over 100,000 bytes. |
| `429` | `{"error":"too many requests"}` | Over the limit of the vault routes, 60 requests a minute per account; `Retry-After` says when to try again. |

- `id` is 16 random bytes in base64url (22 characters), made by the server.
- `url` is the link on this server's web vault (`PUBLIC_URL`) without the
  key: the client adds `#<key>`.
- The access code and the ciphertext are never written to the server's log.

## Tests

- Contract: `test/contract/shares_test.go` (`TestShareAPI`,
  `TestShareLiveLimit`, `TestShareLogs`).
- Unit: `internal/vault/shares_test.go` (`TestParseShare`).
