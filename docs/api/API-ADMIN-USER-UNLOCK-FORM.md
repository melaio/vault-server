---
id: API-ADMIN-USER-UNLOCK-FORM
title: Unlock an account (form post)
method: POST
path: /admin/users/{id}/unlock
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-UNLOCK-FORM — Unlock an account (form post)

`POST /admin/users/{id}/unlock`

The form post of the Go page SCR-ADMIN-USERS. It does what
[API-ADMIN-USER-UNLOCK](API-ADMIN-USER-UNLOCK.md) does and also answers JSON.
It goes away when the console's Admin › Users screen replaces the Go page
(US-SH3.2.1 AC6).

## Request

An admin's session (cookie or bearer); a form or `{}`. A browser's `Origin`
must be the origin of `PUBLIC_URL`.

## Responses

As API-ADMIN-USER-UNLOCK; a form gets `303` to `/admin/users`.

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthInviteLink`),
  `test/contract/license_test.go` (`TestSeatLimit`).
