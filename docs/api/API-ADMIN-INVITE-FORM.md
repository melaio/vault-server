---
id: API-ADMIN-INVITE-FORM
title: Create an invite link (form post)
method: POST
path: /admin/invites
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-INVITE-FORM — Create an invite link (form post)

`POST /admin/invites`

The form post of the Go page SCR-ADMIN-USERS. It does what
[API-ADMIN-INVITE](API-ADMIN-INVITE.md) does and also answers JSON. It goes
away when the console's Admin › Users screen replaces the Go page
(US-SH3.2.1 AC6).

## Request

An admin's session (cookie or bearer); a form or a JSON object with `email`.
A browser's `Origin` must be the origin of `PUBLIC_URL`.

## Responses

As API-ADMIN-INVITE; a form gets SCR-ADMIN-USERS showing the link or the
error.

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthInviteLink`),
  `test/contract/license_test.go` (`TestSeatLimit`).
