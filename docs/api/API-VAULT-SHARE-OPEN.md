---
id: API-VAULT-SHARE-OPEN
title: Open a share link
method: POST
path: /api/vault/shares/{id}/open
screens: []
---
# API-VAULT-SHARE-OPEN — Open a share link

`POST /api/vault/shares/{id}/open`

Hands the sealed copy to whoever has the link, and counts one view. No
account is needed. The link page calls it when the recipient presses a
button, never on load: chat apps fetch links to preview them.

## Request

No token. The access code derived from the key after the `#` of the link
(see API-VAULT-SHARE-CREATE), as standard base64:

```json
{"access": "…"}
```

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ciphertext": "…", "nonce": "…", "expiresAt": "2026-12-16T10:00:00.123Z", "viewsLeft": 0}` | Opened; one view counted. |
| `400` | `{"error":"that request isn't JSON"}` | |
| `403` | `{"error":"share links are turned off on this server","code":"feature_disabled","feature":"shareLinks"}` | An admin turned the `shareLinks` feature off (API-ADMIN-FEATURES-GET), whatever the link. No view is counted. |
| `404` | `{"error":"this link can't be opened"}` | No such link, expired, used up, revoked, or a wrong or missing access code. |
| `413` | `{"error":"that request is too large"}` | The body is over 1,024 bytes. |
| `429` | `{"error":"too many requests"}` | Over 30 opens a minute from the client's IP; `Retry-After` says when to try again. |

- Every `404` is the same status, headers and body, so a caller can't tell
  why a link doesn't open.
- One statement checks the access code, the expiry and the views and counts
  the view: a link of one view opens once however many ask at the same time,
  and a wrong access code counts nothing.
- The last view deletes the row. Expired links are deleted by the purge job,
  which runs every hour.
- Behind a reverse proxy, set `TRUST_PROXY` so the limit counts the client's
  IP rather than the proxy's.
- The access code and the ciphertext are never written to the server's log.

## Tests

- Contract: `test/contract/shares_test.go` (`TestShareAPI`,
  `TestShareOpenOnce`, `TestShareGoneAlike`, `TestShareWrongAccess`,
  `TestShareOpenLimit`, `TestShareLogs`).
- Unit: `internal/vault/shares_test.go` (`TestPurgeShares`,
  `TestLimiterMax`).
