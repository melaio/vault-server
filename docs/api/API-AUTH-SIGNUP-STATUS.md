---
id: API-AUTH-SIGNUP-STATUS
title: Whether a waiting sign-up is approved
method: GET
path: /auth/sign-up/status
screens: [SCR-AUTH-SIGNUP]
---
# API-AUTH-SIGNUP-STATUS — Whether a waiting sign-up is approved

`GET /auth/sign-up/status?t=…`

SCR-AUTH-SIGNUP, shown to a sign-up waiting for an admin (API-AUTH-SIGNUP or
API-AUTH-SIGNUP-VERIFY in `approve` mode), polls this endpoint. Once the
account is approved, the page shows a banner with a link to SCR-AUTH-SIGNIN,
the email filled in (`/auth/sign-in?email=…`).

No session: the token `t` the page got names that one account, so the
endpoint tells nothing about any other address. It works for 7 days and is
signed with a key made at each start of the server, so a restart ends it.

## Request

| Field | Type | Required | Rule |
|---|---|---|---|
| `t` (query) | string | Yes | The token in the page's `data-status` URL. |

## Responses

| Status | JSON body | When |
|---|---|---|
| `200` | `{"approved":true}` | An admin approved the account and it isn't locked. |
| `200` | `{"approved":false}` | Still waiting, locked, or rejected. |
| `410` | `{"error":"this page can't check the account any more: sign in instead"}` | Bad or expired token, or the server restarted. The page stops polling. |

## Tests

- Unit: `internal/web` (`TestTeamInviteSignUp`).
