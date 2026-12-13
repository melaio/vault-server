---
id: API-ADMIN-USER-LOCK-FORM
title: Lock an account (form post)
method: POST
path: /admin/users/{id}/lock
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-LOCK-FORM — Lock an account (form post)

`POST /admin/users/{id}/lock`

The form post of the Go page SCR-ADMIN-USERS. It does what
[API-ADMIN-USER-LOCK](API-ADMIN-USER-LOCK.md) does and also answers JSON. It
goes away when the console's Admin › Users screen replaces the Go page
(US-SH3.2.1 AC6).

## Request

An admin's session (cookie or bearer); a form or `{}`. A browser's `Origin`
must be the origin of `PUBLIC_URL`.

## Responses

As API-ADMIN-USER-LOCK; a form gets `303` to `/admin/users`.

## Tests

- Contract: `test/contract/auth_test.go` (`TestAuthInviteLink`).
