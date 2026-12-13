---
id: API-ADMIN-USERS-BULK
title: Run one action on many accounts
method: POST
path: /api/admin/users/bulk
screens: [SCR-ADMIN-USERS]
---
# API-ADMIN-USERS-BULK — One action on many accounts

`POST /api/admin/users/bulk`

Locks, unlocks, approves, rejects or changes the role of up to 200 accounts
in one request. Each account goes through the same checks as the single
endpoints (the last admin keeps its role, a seat is needed to approve or
unlock, and approval emails the person), and the answer reports each one,
so a refusal on one doesn't hide the rest. Self-hosted server only. The
console's SCR-ADMIN-USERS calls it.

## Request

An admin's session (cookie or bearer) or an admin's device token, with a
JSON object; a browser's `Origin` must be the origin of `PUBLIC_URL`.

| Field | Type | Required | Rule |
|---|---|---|---|
| `action` | string | Yes | `lock`, `unlock`, `approve`, `reject` or `role`. |
| `ids` | string[] | Yes | 1–200 account ids. |
| `role` | string | For `role` | `admin` or `user`. |

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true,"done":2,"failed":[]}` | `ok` is false when at least one account failed; `failed` has `{"id","error"}` per refusal. |
| `400` | `{"error":"send 1 to 200 accounts and an action of lock, unlock, approve, reject or role"}` | |
| `400` | `{"error":"role must be admin or user"}` | |
| `401` | `{"error":"sign in first"}` | No session or token. |
| `403` | `{"error":"only an admin can do that"}` | Not an admin, or another site. |

## Tests

- Unit: `internal/web/adminadvanced_test.go` (`TestAdminAdvancedUsersAPI`).
