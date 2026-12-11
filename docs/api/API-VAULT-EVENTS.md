---
id: API-VAULT-EVENTS
title: Members waiting for a Confirm
method: GET
path: /api/vault/events
screens: []
---
# API-VAULT-EVENTS — Members waiting for a Confirm

`GET /api/vault/events?since=<event id>`

The events of the live teams the caller administers, oldest first, a page at a
time (US-SH1.5.1 AC10). An admin's app polls it to find members it may need to
Confirm.

## Request

A session, or the device token of an approved browser. `since` is the last
`id` the caller saw; without it the page starts at the oldest event.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"events":[…],"cursor":<id>,"more":false}` | Always, for an approved caller. |
| `400` | `{"error":"since is an event id"}` | `since` isn't 1 to 15 digits. |
| `401` | `{"error":"sign in first"}` | No token or session. |
| `403` | `{"error":"this browser isn't paired yet — unlock the Melaio app to approve it"}` | The browser still waits for approval. |
| `429` | `{"error":"too many requests"}` | Over 60 vault requests a minute, with `Retry-After`. |

```json
{"events":[{"id":41,"teamId":"…","kind":"member.join","userId":"…","at":"2026-12-12T00:00:00.000Z"}],"cursor":41,"more":false}
```

`kind` is `member.join` (someone accepted an invitation) or `member.keyring`
(an account made its keyring). A page holds 200 events; when there are more,
`more` is true and `cursor` is the last id on the page. A member who
administers no team gets `{"events":[],"cursor":<since>,"more":false}`.

## Tests

- Contract: `test/contract/teams_test.go`
  (`TestTeamRemoveDevicesAndEventPages`).
