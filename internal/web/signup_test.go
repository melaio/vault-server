// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/melaio/vault-server/internal/teams"
)

// US-SH3.3.1 AC2, AC3, AC6.
func TestSignUpApproveMode(t *testing.T) {
	a := newAuthServer(t, map[string]string{"SIGNUP_MODE": "approve"})
	a.setupAdmin(t)
	if _, body := a.call(t, "GET", "/auth/sign-in", nil, nil); !strings.Contains(body, "/auth/sign-up\"") {
		t.Fatalf("sign-in page has no Create an account link:\n%s", body)
	}
	if res, body := a.call(t, "GET", "/auth/sign-up?signup=1", nil, nil); res.StatusCode != 200 || !strings.Contains(body, `name="password"`) {
		t.Fatalf("sign-up page = %d %s", res.StatusCode, body)
	}
	res, body := a.call(t, "POST", "/auth/sign-up", map[string]string{"email": "p@example.com", "password": "pending password 1"}, nil)
	if res.StatusCode != 202 || !strings.Contains(body, `"pending":true`) || strings.Contains(body, `"token"`) || sessionCookieOf(res) != nil {
		t.Fatalf("approve sign-up = %d %s", res.StatusCode, body)
	}
	res, body = a.call(t, "POST", "/auth/sign-in", map[string]string{"email": "p@example.com", "password": "pending password 1"}, nil)
	if res.StatusCode != 403 || strings.TrimSpace(body) != `{"error":"your account is waiting for an admin"}` {
		t.Fatalf("pending sign-in = %d %s", res.StatusCode, body)
	}
	if _, body := a.call(t, "GET", "/api/server/info", nil, nil); !strings.Contains(body, `"signupMode":"approve"`) {
		t.Fatalf("server info = %s", body)
	}
}

// US-SH3.3.1 AC5: invite mode.
func TestSignUpParamInviteMode(t *testing.T) {
	a := newAuthServer(t, map[string]string{"SIGNUP_MODE": "invite"})
	a.setupAdmin(t)
	res, body := a.call(t, "GET", "/auth/sign-up?signup=1", nil, nil)
	if res.StatusCode != 200 || !strings.Contains(body, "/auth/sign-in\"") || !strings.Contains(body, "Sign-up needs an invite from your admin.") {
		t.Fatalf("?signup=1 in invite mode = %d %s", res.StatusCode, body)
	}
	res, body = a.call(t, "GET", "/auth/sign-up", nil, nil)
	if res.StatusCode != 403 || !strings.Contains(body, "Sign-up needs an invite from your admin.") {
		t.Fatalf("sign-up page in invite mode = %d %s", res.StatusCode, body)
	}
	if _, body := a.call(t, "GET", "/api/server/info", nil, nil); !strings.Contains(body, `"signupMode":"invite"`) {
		t.Fatalf("server info = %s", body)
	}
}

// An invitation landing keeps next through sign-up, so the browser goes back
// to it once the account exists (a team invitation opens after sign-in).
func TestSignUpKeepsNext(t *testing.T) {
	a := newAuthServer(t, map[string]string{"SIGNUP_MODE": "open"})
	a.setupAdmin(t)
	const next = "/en/account/teams/invite?token=tok"
	_, body := a.call(t, "GET", "/auth/sign-up?next="+url.QueryEscape(next), nil, nil)
	if !strings.Contains(body, `<input type="hidden" name="next" value="`) {
		t.Fatalf("sign-up page carries no next:\n%s", body)
	}
	form := url.Values{"email": {"n@example.com"}, "password": {"a long password 1"}, "next": {next}}
	res, body := a.call(t, "POST", "/auth/sign-up", form, nil)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != a.cfg.URL(next) {
		t.Fatalf("sign-up = %d Location %q %s", res.StatusCode, res.Header.Get("Location"), body)
	}
}

// teamInvite makes a team owned by the setup admin and an invitation for
// email; it returns the token its link carries.
func teamInvite(t *testing.T, a *authServer, email string) string {
	t.Helper()
	var admin string
	must(t, a.store.DB.QueryRow(`SELECT id FROM "user" ORDER BY email LIMIT 1`).Scan(&admin))
	// An invitation needs a real team id: requireMember refuses anything that
	// isn't a UUID.
	const teamID = "11111111-1111-4111-8111-111111111111"
	_, err := a.store.DB.Exec(`INSERT INTO team (id, name, slug, created_by) VALUES (?, 'Ops', 'ops', ?)`, teamID, admin)
	must(t, err)
	_, err = a.store.DB.Exec(`INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, 'owner')`, teamID, admin)
	must(t, err)
	inv, err := teams.CreateInvite(context.Background(), a.store, admin, teamID, email, "member")
	must(t, err)
	return inv.Token
}

// A team invitation lets someone without an account sign up for the invited
// address; the account waits for an admin unless sign-up is open. Once
// approved, the person signs in and accepts the invitation.
func TestTeamInviteSignUp(t *testing.T) {
	for _, mode := range []string{"invite", "approve"} {
		t.Run(mode, func(t *testing.T) {
			a := newAuthServer(t, map[string]string{"SIGNUP_MODE": mode})
			admin := a.setupAdmin(t)
			tok := teamInvite(t, a, "invitee@example.com")
			next := "/en/account/teams/invite?token=" + tok

			res, body := a.call(t, "GET", "/auth/sign-up?team="+tok+"&next="+url.QueryEscape(next), nil, nil)
			if res.StatusCode != 200 || !strings.Contains(body, `<input type="hidden" name="team" value="`+tok+`"`) ||
				!strings.Contains(body, "You're invited as <strong>invitee@example.com</strong>") {
				t.Fatalf("sign-up page = %d %s", res.StatusCode, body)
			}

			// The form's email is ignored: the invitation names it.
			form := url.Values{"team": {tok}, "email": {"someone@else.com"}, "password": {"a long password 1"}, "next": {next}}
			res, body = a.call(t, "POST", "/auth/sign-up", form, nil)
			if res.StatusCode != http.StatusAccepted || !strings.Contains(body, "waiting for an admin") || sessionCookieOf(res) != nil {
				t.Fatalf("sign-up = %d %s", res.StatusCode, body)
			}
			var id string
			var pending int
			must(t, a.store.DB.QueryRow(`SELECT id, CASE WHEN pending_at IS NULL THEN 0 ELSE 1 END FROM "user" WHERE email = 'invitee@example.com'`).Scan(&id, &pending))
			if pending != 1 {
				t.Fatal("the account isn't pending")
			}

			// The waiting page polls API-AUTH-SIGNUP-STATUS with its token.
			i := strings.Index(body, "/auth/sign-up/status?t=")
			if i < 0 || !strings.Contains(body, "/signup-wait.js") || !strings.Contains(body, `id="approved"`) {
				t.Fatalf("waiting page has no poll:\n%s", body)
			}
			statusPath := body[i:]
			statusPath = statusPath[:strings.IndexByte(statusPath, '"')]
			if res, body := a.call(t, "GET", statusPath, nil, nil); res.StatusCode != 200 || strings.TrimSpace(body) != `{"approved":false}` {
				t.Fatalf("status before approve = %d %s", res.StatusCode, body)
			}
			if res, _ := a.call(t, "GET", "/auth/sign-up/status?t="+id+".9999999999.bad", nil, nil); res.StatusCode != http.StatusGone {
				t.Fatalf("forged status token = %d", res.StatusCode)
			}

			// No way in before an admin approves it.
			res, body = a.call(t, "POST", "/auth/sign-in", map[string]string{"email": "invitee@example.com", "password": "a long password 1"}, nil)
			if res.StatusCode != http.StatusForbidden || !strings.Contains(body, "waiting for an admin") {
				t.Fatalf("pending sign-in = %d %s", res.StatusCode, body)
			}
			if res, body = a.call(t, "POST", "/api/admin/users/"+id+"/approve", nil, bearer(admin)); res.StatusCode != 200 {
				t.Fatalf("approve = %d %s", res.StatusCode, body)
			}
			if res, body := a.call(t, "GET", statusPath, nil, nil); res.StatusCode != 200 || strings.TrimSpace(body) != `{"approved":true}` {
				t.Fatalf("status after approve = %d %s", res.StatusCode, body)
			}
			// The banner's link opens sign-in with the email filled in.
			if _, body := a.call(t, "GET", "/auth/sign-in?email=invitee%40example.com", nil, nil); !strings.Contains(body, `value="invitee@example.com"`) {
				t.Fatalf("sign-in page doesn't fill the email in:\n%s", body)
			}

			// Approved: sign in, then take the invitation.
			res, body = a.call(t, "POST", "/auth/sign-in", map[string]string{"email": "invitee@example.com", "password": "a long password 1"}, nil)
			c := sessionCookieOf(res)
			if res.StatusCode != 200 || c == nil {
				t.Fatalf("sign-in after approve = %d %s", res.StatusCode, body)
			}
			res, body = a.call(t, "POST", "/api/teams/invites/"+tok, nil, map[string]string{"Cookie": sessionCookie + "=" + c.Value})
			if res.StatusCode != 200 || !strings.Contains(body, `"name":"Ops"`) {
				t.Fatalf("accept = %d %s", res.StatusCode, body)
			}
		})
	}
}

// Open sign-up makes the invited account at once and goes back to the link.
func TestTeamInviteSignUpOpen(t *testing.T) {
	a := newAuthServer(t, map[string]string{"SIGNUP_MODE": "open"})
	a.setupAdmin(t)
	tok := teamInvite(t, a, "invitee@example.com")
	next := "/en/account/teams/invite?token=" + tok
	res, body := a.call(t, "POST", "/auth/sign-up", url.Values{"team": {tok}, "password": {"a long password 1"}, "next": {next}}, nil)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != a.cfg.URL(next) || sessionCookieOf(res) == nil {
		t.Fatalf("sign-up = %d Location %q %s", res.StatusCode, res.Header.Get("Location"), body)
	}
	var pending int
	must(t, a.store.DB.QueryRow(`SELECT CASE WHEN pending_at IS NULL THEN 0 ELSE 1 END FROM "user" WHERE email = 'invitee@example.com'`).Scan(&pending))
	if pending != 0 {
		t.Fatal("the account of an open sign-up is pending")
	}
}

// An invitation that is gone doesn't open sign-up.
func TestTeamInviteGone(t *testing.T) {
	a := newAuthServer(t, nil)
	a.setupAdmin(t)
	if res, body := a.call(t, "GET", "/auth/sign-up?team=nope", nil, nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown invitation = %d %s", res.StatusCode, body)
	}
}
