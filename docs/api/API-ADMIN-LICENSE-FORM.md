---
id: API-ADMIN-LICENSE-FORM
title: Save or remove a license key (admin page)
method: POST
path: /admin/license
screens: [SCR-ADMIN-LICENSE]
---
# API-ADMIN-LICENSE-FORM — Save or remove a license key (admin page)

`POST /admin/license`

The form of SCR-ADMIN-LICENSE: it saves a pasted key, or removes the saved
one. It shares its checks and results with API-ADMIN-LICENSE-PUT and
API-ADMIN-LICENSE-DELETE; on success the browser goes back to the page.

## Request

The admin's session cookie; the form's `Origin` must be the origin of
`PUBLIC_URL`. One of:

| Field | Type | Required | Rule |
|---|---|---|---|
| `key` | string | with no `action` | The signed key; surrounding whitespace is trimmed. |
| `action` | `"remove"` | to remove | Removes the key an admin pasted. |

## Responses

| Status | Body | When |
|---|---|---|
| `303` | `Location: /admin/license` | Saved or removed. |
| `400` | SCR-ADMIN-LICENSE again, with the message | Empty or refused key. |
| `401` | `{"error":"sign in first"}` | No session. |
| `403` | `{"error":"only an admin can do that"}` | The caller isn't an admin. |
| `403` | `{"error":"that request came from another site"}` | `Origin` is another site. |
| `409` | the page again, with `the license is set by LICENSE_KEY` | `LICENSE_KEY` is set and wins. |

When the change fails with an error the page can show, SCR-ADMIN-LICENSE is
rendered again with the message and the error's status, so the admin can
correct the key.

## Tests

- Contract: `test/contract/license_test.go` (`TestLicenseAdmin`,
  `TestLicenseFromEnv`) exercises the shared handler path.
- Unit: `internal/web/license_test.go` (`TestAdminLicensePage`).
