---
id: API-TEAM-INVITE-ACCEPT
title: Accept a team invitation
method: POST
path: /api/teams/invites/{token}
screens: [SCR-TEAMS-LIST]
---
# API-TEAM-INVITE-ACCEPT — Accept a team invitation

`POST /api/teams/invites/{token}`

Joins the caller to the team of an invitation addressed to their email
(US-SH1.5.1 AC5). The invitation works once. Joining also writes a
`member.join` event, so the team's admins' apps see the new member waiting for
a Confirm.

Someone without an account signs up from the same link first: SCR-AUTH-SIGNUP
takes the invitation's token as `team` (API-AUTH-SIGNUP), creates the account
for the invited email, and, when `SIGNUP_MODE` is `approve` or `invite`, keeps
it pending until an admin approves it. Only then can the person sign in and
accept.

## Request

A session, or (self-hosted, US-SH3.4.1) an approved browser's device token.
A browser still waiting for approval accepts with the Go pages' session
cookie instead, for the same account: the console opens before its browser
is approved, and joining a team needs no key. The path holds the token from
the invitation's link, or the invitation's `id` as API-TEAM-INVITES-MINE
lists it: the console accepts by id. Either way the invitation must be
addressed to the caller's email.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"id":"…","name":"Ops","slug":"ops-a1b2c3","role":"member"}` | The caller joined. |
| `400` | `{"error":"that invitation link is incomplete"}` | The token is empty. |
| `401` | `{"error":"sign in first"}` | No session, or an expired or signed-out one. |
| `403` | `{"error":"this invitation is for another email address"}` | The signed-in account's email doesn't match. |
| `404` | `{"error":"this invitation doesn't exist"}` | No invitation has that token. |
| `404` | `{"error":"that team no longer exists"}` | The team was deleted. |
| `409` | `{"error":"this invitation was already used"}` | Accepted before. |
| `409` | `{"error":"you're already in that team"}` | The caller is already a member. |
| `410` | `{"error":"this invitation has expired"}` | Past its 7 days. |

## Tests

- Contract: `test/contract/teams_test.go` (`TestTeamLifecycle`,
  `TestTeamInviteRefusals`).
