---
id: API-TEAM-INVITE-CREATE
title: Invite someone to a team
method: POST
path: /api/teams/{id}/invites
screens: [SCR-TEAMS-DETAIL]
---
# API-TEAM-INVITE-CREATE — Invite someone to a team

`POST /api/teams/{id}/invites`

Invites an email address to a team as a member or an admin, for the team's
admins and owners (US-SH1.5.1 AC5). A new invitation replaces the open ones
for the same address. It lasts 7 days and works once.

The route is registered as `POST /api/teams/{id}/{action}` so that it does not
conflict with `POST /api/teams/invites/{token}`; any other action answers 404.

## Request

A session, or an approved browser's device token (self-hosted, US-SH3.4.1),
of an admin or owner, and JSON:

```json
{"email":"new@example.com","role":"member","locale":"en"}
```

`role` is `member` (the default) or `admin`; an owner is never invited.
`locale` picks the link's language from `en`, `vi`, `ja`, `zh`; anything else
means `en`.

## Responses

| Status | Body | When |
|---|---|---|
| `201` | `{"id","email","role","expiresAt","link","mailed"}` | The invitation was made. |
| `400` | `{"error":"a new member can be a member or an admin"}` | `role` is neither. |
| `400` | `{"error":"that email address doesn't look right"}` | `email` is missing or malformed. |
| `401` | `{"error":"sign in first"}` | No session, or an expired or signed-out one. |
| `403` | `{"error":"you don't have access to that team"}` | The caller is a member, or there is no such live team. |
| `409` | `{"error":"that person is already in the team"}` | The address belongs to a member. |

`link` is `PUBLIC_URL/<locale>/account/teams/invite?token=…` — melaio.com's
path, which the invitation itself doesn't depend on. `mailed` is true only
when `SMTP_URL` is set and the email went; with no SMTP, or a failed send, the
invitation still stands and `mailed` is false, so the inviter passes the link
on.

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`,
  `TestTeamInviteRefusals`) and `test/contract/mail_test.go`
  (`TestTeamInviteMail`).
