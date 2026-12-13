---
id: API-ADMIN-USER-APPROVE
title: Approve a sign-up
method: POST
path: /api/admin/users/{id}/approve
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USER-APPROVE — Approve a sign-up

`POST /api/admin/users/{id}/approve`

Lets in an account that signed up with `SIGNUP_MODE=approve`
(US-SH3.3.2 AC1). It takes a seat in the same transaction, so two approvals
can't both take the last seat. With SMTP set, the person gets an email in
English and Vietnamese with the sign-in link.

## Request

An admin's session or device token; no body. A browser's `Origin` must be
the origin of `PUBLIC_URL`.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true,"mailed":bool}` | Approved; `mailed` says whether the email went. |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `402` | `{"error":"this server has reached its user limit: ask your admin to add seats"}` | No seat left: the account stays pending. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin, or another site. |
| `404` | `{"error":"that account doesn't exist"}` | |
| `409` | `{"error":"this account isn't waiting for approval"}` | |

## Tests

- Contract: `test/contract/adminusers_test.go` (`TestSignupApproval`).
- Unit: `internal/auth` (`TestApproveModeSignUp`).
