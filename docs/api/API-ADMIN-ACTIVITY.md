---
id: API-ADMIN-ACTIVITY
title: Server activity log, for the admin
method: GET
path: /api/admin/activity
screens: [SCR-ADMIN-ACTIVITY]
---
# API-ADMIN-ACTIVITY — Server activity log

`GET /api/admin/activity`

Lists metadata-only audit events merged newest-first from `vault_audit` and
`team_audit`, for server admins. Never selects or returns secrets, ciphertext,
wrapped keys, verifiers, tokens, entry contents or key material. Self-hosted
server only.

## Request

An admin's session (cookie or bearer) or an admin's device token.

| Query | Meaning |
|---|---|
| `source` | Optional: `all` (default), `vault` or `team`. |
| `actor` | Optional: matches the actor's account id, or a substring of their email or name (case-insensitive). |
| `action` | Optional: an exact action name, or a comma-separated list of action names (at most 50). |
| `q` | Optional: case-insensitive substring search across `action`, `actorEmail`, `actorName`, `target` and `teamName`. |
| `from`, `to` | Optional: `YYYY-MM-DD` (UTC date; `to` includes the whole day) or RFC 3339 timestamp bounds on `at`. |
| `limit` | Optional: 1–200 events a page; 50 by default. |
| `cursor` | Optional: the `next` cursor from the previous page. |

Events are ordered deterministically by `at DESC, source ASC, id ASC`, so
paging with `cursor` neither skips nor duplicates rows.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"events":[{"id","source","at","action","actorId"?,"actorEmail"?,"actorName"?,"ownerKind"?,"ownerId"?,"teamId"?,"teamName"?,"entryId"?,"target"?,"ip"?,"actorDeviceId"?,"targetDeviceId"?}],"next":<string or null>,"total":<int>}` | Empty optional fields are omitted. `source` is `vault` or `team`. `total` counts every event the filters match. `next` is `null` on the last page. |
| `400` | `{"error":"source must be all, vault or team"}` | |
| `400` | `{"error":"limit must be between 1 and 200"}` | |
| `400` | `{"error":"action filter isn't valid"}` | |
| `400` | `{"error":"from and to must be YYYY-MM-DD or RFC 3339 timestamps"}` | |
| `400` | `{"error":"that cursor isn't valid"}` | |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not a server admin. |

## Tests

- Unit: `internal/web/adminactivity_test.go` (`TestAdminActivityAPI`).
- Contract: `test/contract/adminactivity_test.go` (`TestAdminActivity`).
