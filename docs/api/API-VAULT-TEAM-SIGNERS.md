---
id: API-VAULT-TEAM-SIGNERS
title: List who may sign a team's keys
method: GET
path: /api/vault/teams/{id}/signers
screens: []
---
# API-VAULT-TEAM-SIGNERS — List who may sign a team's keys

`GET /api/vault/teams/{id}/signers`

The team's admins and owners, each with their account signing key and the
`endorsement` written when they were made admin (P114, US-P114.3.2). A
member's client uses this list to check the `signature` on a team key wrapped
for it (Confirm, rotation). It takes a key only from an admin it has pinned,
or from one endorsed by such an admin.

## Request

A session or a device token of any member of the team. Device tokens of a
browser still waiting for approval are refused.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"teamId":"<team id>","signers":[{"userId":"<user id>","role":"owner","signingKey":"<32 bytes, base64>","endorsement":null},{"userId":"<user id>","role":"admin","signingKey":"<32 bytes>","endorsement":"<64 bytes>"}]}` | The caller is in the team. |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | `{"error":"you don't have access to that team"}` | Not a member, or no such team. |
| `403` | pairing error | A browser still waiting for approval. |
| `429` | `{"error":"too many requests"}` | Over 60 vault requests a minute. |

`signingKey` is `null` for an admin without a keyring, or one who never sent it.
`endorsement` is `null` when none was sent, and is dropped when the person is
made a member again. The order is oldest member first. The server checks
neither value; the client does.

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`).
