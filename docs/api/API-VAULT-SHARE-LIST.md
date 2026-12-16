---
id: API-VAULT-SHARE-LIST
title: List the account's share links
method: GET
path: /api/vault/shares
screens: []
---
# API-VAULT-SHARE-LIST — List the account's share links

`GET /api/vault/shares`

Lists the caller's links that still open: neither expired, used up nor
revoked. Newest first. It never returns a ciphertext, an access code or
anything about the entry a link copies: a client that wants to show names
keeps them itself.

## Request

A device token (an approved browser) or a session. Only the caller's own
links are listed.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | See below. | |
| `401` | `{"error":"sign in first"}` | No device token or session. |
| `403` | `{"error":"this browser isn't paired yet — unlock the Melaio app to approve it"}` | The browser waits for approval. |
| `429` | `{"error":"too many requests"}` | Over the limit of the vault routes, 60 requests a minute per account. |

```json
{
  "shares": [
    {"id": "q1Yx0b3kT2m8u9cZpA4hWg", "createdAt": "2026-12-15T10:00:00.123Z",
     "expiresAt": "2026-12-16T10:00:00.123Z", "views": 1, "maxViews": 3}
  ]
}
```

`shares` is `[]` when there is none. A server that answers `404` here has no
share links: a client then hides the feature.

## Tests

- Contract: `test/contract/shares_test.go` (`TestShareAPI`,
  `TestShareOthers`).
