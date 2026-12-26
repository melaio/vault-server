---
id: API-VAULT-PLAN
title: What the account may use
method: GET
path: /api/vault/plan
screens: []
---
# API-VAULT-PLAN — What the account may use

`GET /api/vault/plan`

Tells a client what the caller's plan includes, in melaio.com's shape. On a
self-hosted server every account syncs across its devices and every team has a
vault, so `plan`, `syncAcrossDevices` and each team's `vault` never change.
`features` says what the server's admin left on. A server before this
endpoint answers `404`: treat every feature as on.

## Request

A device token (an approved browser) or a session. No parameters.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | See below. | |
| `401` | `{"error":"sign in first"}` | No device token or session. |
| `403` | `{"error":"this browser isn't paired yet — unlock the Melaio app to approve it"}` | The browser waits for approval. |
| `429` | `{"error":"too many requests"}` | Over the limit of the vault routes, 60 requests a minute per account; `Retry-After` says when to try again. |

```json
{
  "plan": "team",
  "syncAcrossDevices": true,
  "teams": [
    {"id": "…", "name": "Ops", "slug": "ops-a1b2c3", "keyVersion": 1, "autoConfirm": true, "role": "owner", "createdAt": "2026-12-01T00:00:00.000Z", "members": 1, "vault": true}
  ],
  "features": {"sshSync": true, "dbSync": true, "teams": true, "shareLinks": true, "extensionPairing": true}
}
```

- `teams` are the caller's teams as API-TEAM-LIST lists them, with `vault`;
  `[]` when none.
- `features` are the features in force; API-ADMIN-FEATURES-GET says what each
  controls.

## Tests

- Unit: `internal/web/features_test.go` (`TestVaultPlan`).
