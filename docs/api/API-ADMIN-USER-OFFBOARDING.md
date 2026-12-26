---
id: API-ADMIN-USER-OFFBOARDING
title: What an account could open in the teams' vaults
method: GET
path: /api/admin/users/{id}/offboarding
screens: [SCR-ADMIN-OFFBOARDING]
---
# API-ADMIN-USER-OFFBOARDING — Offboarding an account

`GET /api/admin/users/{id}/offboarding`

The teams an account is in or was in, whether each team's key was rotated
since, and the items the account could open there. The server admin reads it
after removing or locking someone (US-P133.1.1). It changes nothing.
Self-hosted server only.

The answer carries item ids, kinds and times. It never carries an item's name,
meta or ciphertext, nor any key. The console finds the names in the admin's own
open vault, for the teams that vault opens.

## Request

An admin's session (cookie or bearer) or an admin's device token; `{id}` is
the account's id.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"userId","email","name","locked","teams":[{OffboardTeam}]}` | Teams by name; deleted teams are left out. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin. |
| `404` | `{"error":"that account doesn't exist"}` | |

An `OffboardTeam`:

| Field | Meaning |
|---|---|
| `id`, `name` | The team. |
| `owner` | The email of its oldest owner, or null. |
| `access` | `member`, `removed` or `left`. Someone who came back is a `member`. |
| `role` | `owner`, `admin` or `member`; empty once they are out. |
| `endedAt` | When they were last removed or left; null for a member. |
| `keyVersion` | The team's key version. |
| `keyState` | `current`: someone holds the key at that version. `rotate`: nobody does, so the key waits for API-VAULT-ROTATE. `none`: the team has no key and no item. |
| `itemCount` | The items they could open. |
| `items` | `[{"id","kind","updatedAt"}]`, least recently updated first, at most 1000. |

## Limits

- The items are those the account could open, not those it did open. Folders
  and the trash are left out, and so is what was made after `endedAt`.
- For a `member`, `current` doesn't mean safe: remove them first, since a key
  rotated while they are in the team is wrapped for them too.
- `updatedAt` doesn't tell whether a password changed: a client may write an
  item again only to seal it with a new key.
- A deleted account answers `404`.

## Tests

- Unit: `internal/teams/offboarding_test.go` (`TestOffboard`),
  `internal/web/adminoffboarding_test.go` (`TestAdminUserOffboarding`).
- End to end: `web/e2e/offboarding.spec.ts`.
