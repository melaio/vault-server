---
id: API-ADMIN-FEATURES-PUT
title: Turn the server's features on or off
method: PUT
path: /api/admin/features
screens: [SCR-ADMIN-FEATURES]
---
# API-ADMIN-FEATURES-PUT — Turn the server's features on or off

`PUT /api/admin/features`

Changes the features the body names and keeps the others. What each controls
is in API-ADMIN-FEATURES-GET. A change applies at once and deletes nothing.

The first change saves all five features: from then on the `FEATURE_*`
settings no longer apply.

## Request

An admin's session (cookie or bearer) or an admin's device token, and a JSON
object with some or all of the features, each `true` or `false`:

```json
{"sshSync":false}
```

An empty object changes and saves nothing.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"sshSync":false,"dbSync":true,"teams":true,"shareLinks":true,"extensionPairing":true}` | Saved; the features now in force. |
| `400` | `{"error":"send the features as a JSON object"}` | The body isn't a JSON object. |
| `400` | `{"error":"unknown feature: …"}` | A key isn't a feature. Nothing is saved. |
| `400` | `{"error":"sshSync must be true or false"}` | A value isn't a boolean. Nothing is saved. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't a server admin. |
| `403` | `{"error":"that request came from another site"}` | A browser's `Origin` isn't `PUBLIC_URL`'s. |

## Tests

- Unit: `internal/features/features_test.go`, `internal/web/features_test.go`.
- End to end: `web/e2e/features.spec.ts`.
