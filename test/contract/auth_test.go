// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	adminEmail    = "admin@example.com"
	adminPassword = "the admin password 7"
	eleven        = "12345678901"
)

// noRedirect is a client that returns redirects instead of following them.
var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// call sends a JSON body (when body is not nil) with an optional bearer token
// and returns the response, its body and the decoded JSON (nil if none).
func call(t *testing.T, method, u string, body any, token string) (*http.Response, string, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		rd = bytes.NewReader(j)
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var j map[string]any
	_ = json.Unmarshal(raw, &j)
	return res, string(raw), j
}

func wantError(t *testing.T, what string, res *http.Response, body string, j map[string]any, status int, msg string) {
	t.Helper()
	if res.StatusCode != status || j["error"] != msg {
		t.Fatalf("%s = %d %s, want %d {\"error\":%q}", what, res.StatusCode, body, status, msg)
	}
}

// setup creates the first admin and returns the admin's session token.
func setup(t *testing.T, tg target) string {
	t.Helper()
	tok := tg.setupToken()
	if tok == "" {
		t.Skip("no setup token: set SETUP_TOKEN with BASE_URL, on a server without accounts")
	}
	res, body, j := call(t, "POST", tg.base+"/setup", map[string]string{"token": tok, "email": adminEmail, "password": adminPassword}, "")
	if res.StatusCode != 201 {
		t.Fatalf("setup = %d %s", res.StatusCode, body)
	}
	s, _ := j["token"].(string)
	if s == "" {
		t.Fatalf("setup body %s has no token", body)
	}
	return s
}

// API-AUTH-SETUP (US-SH1.2.1 AC1, AC8).
func TestAuthSetup(t *testing.T) {
	selfHostOnly(t, "/setup exists only on the self-host server")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			tok := tg.setupToken()
			if tok == "" {
				t.Skip("no setup token")
			}
			res, body, j := call(t, "POST", tg.base+"/setup", map[string]string{"email": adminEmail, "password": adminPassword}, "")
			wantError(t, "no token", res, body, j, 403, "that setup token isn't valid")
			res, body, j = call(t, "POST", tg.base+"/setup", map[string]string{"token": tok + "x", "email": adminEmail, "password": adminPassword}, "")
			wantError(t, "wrong token", res, body, j, 403, "that setup token isn't valid")
			res, body, j = call(t, "POST", tg.base+"/setup", map[string]string{"token": tok, "email": adminEmail, "password": eleven}, "")
			wantError(t, "11 characters", res, body, j, 400, "use at least 12 characters")
			if res, _, _ := call(t, "GET", tg.base+"/setup", nil, ""); res.StatusCode != 200 {
				t.Fatalf("refused setups created an account: GET /setup = %d", res.StatusCode)
			}
			res, body, j = call(t, "POST", tg.base+"/setup", map[string]string{"token": tok, "email": adminEmail, "password": adminPassword}, "")
			user, _ := j["user"].(map[string]any)
			if res.StatusCode != 201 || user["email"] != adminEmail || user["role"] != "root" {
				t.Fatalf("right token = %d %s", res.StatusCode, body)
			}
			res, body, _ = call(t, "POST", tg.base+"/setup", map[string]string{"token": tok, "email": "b@example.com", "password": adminPassword}, "")
			if res.StatusCode != 404 {
				t.Fatalf("again = %d %s", res.StatusCode, body)
			}
			if res, _, _ := call(t, "GET", tg.base+"/setup", nil, ""); res.StatusCode != 404 {
				t.Fatalf("GET /setup after = %d", res.StatusCode)
			}
		})
	}
}

// API-ADMIN-INVITE, API-AUTH-SIGNUP and API-ADMIN-USER-LOCK (AC4, AC7, AC8).
func TestAuthInviteLink(t *testing.T) {
	selfHostOnly(t, "invite links are the self-host server's own")
	for _, tg := range targetsWith(t, map[string]string{"SIGNUP_MODE": "invite"}) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			res, body, j := call(t, "POST", tg.base+"/api/admin/invites", map[string]string{"email": "m@example.com"}, admin)
			link, _ := j["link"].(string)
			if res.StatusCode != 201 || j["email"] != "m@example.com" || j["expiresAt"] == nil || link == "" {
				t.Fatalf("invite = %d %s", res.StatusCode, body)
			}
			u, err := url.Parse(link)
			if err != nil || u.Path != "/auth/sign-up" {
				t.Fatalf("link %q", link)
			}
			invite := u.Query().Get("invite")
			res, body, j = call(t, "POST", tg.base+"/auth/sign-up", map[string]string{"invite": invite, "password": eleven}, "")
			wantError(t, "11 characters", res, body, j, 400, "use at least 12 characters")
			res, body, j = call(t, "POST", tg.base+"/auth/sign-up", map[string]string{"invite": invite, "password": "member password 3"}, "")
			user, _ := j["user"].(map[string]any)
			if res.StatusCode != 201 || user["email"] != "m@example.com" {
				t.Fatalf("sign-up = %d %s", res.StatusCode, body)
			}
			member, _ := j["token"].(string)

			// API-ADMIN-USER-LOCK (AC7): the member's next request gets 401.
			if res, _, _ := call(t, "GET", tg.base+"/api/teams", nil, member); res.StatusCode != 200 {
				t.Fatalf("member before lock = %d", res.StatusCode)
			}
			id, _ := user["id"].(string)
			if res, body, _ := call(t, "POST", tg.base+"/api/admin/users/"+id+"/lock", map[string]string{}, admin); res.StatusCode != 200 {
				t.Fatalf("lock = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "GET", tg.base+"/api/teams", nil, member)
			wantError(t, "locked member", res, body, j, 401, "sign in first")
			if res, _, _ := call(t, "POST", tg.base+"/api/admin/users/"+id+"/unlock", map[string]string{}, admin); res.StatusCode != 200 {
				t.Fatalf("unlock = %d", res.StatusCode)
			}
			res, body, j = call(t, "POST", tg.base+"/auth/sign-up", map[string]string{"invite": invite, "password": "member password 3"}, "")
			wantError(t, "second use", res, body, j, 410, "this invite link has expired or was already used")
			res, body, j = call(t, "POST", tg.base+"/auth/sign-up", map[string]string{"email": "x@example.com", "password": "member password 3"}, "")
			wantError(t, "no link", res, body, j, 403, "you need an invite link to create an account")
		})
	}
}

// setup → sign-in → /app/sign-in → GET /api/teams by bearer → sign-out → 401
// (API-AUTH-SIGNIN, API-AUTH-APP-SIGNIN, API-TEAM-LIST, API-AUTH-SIGNOUT;
// AC2, AC5, AC6).
func TestAuthBearerSession(t *testing.T) {
	selfHostOnly(t, "sign-in and setup are the self-host server's own pages")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			setup(t, tg)
			res, body, j := call(t, "POST", tg.base+"/auth/sign-in", map[string]string{"email": adminEmail, "password": "not the password"}, "")
			wantError(t, "wrong password", res, body, j, 401, "that email or password isn't right")
			res, body, _ = call(t, "POST", tg.base+"/auth/sign-in", map[string]string{"email": adminEmail, "password": adminPassword}, "")
			if res.StatusCode != 200 {
				t.Fatalf("sign-in = %d %s", res.StatusCode, body)
			}
			var cookie *http.Cookie
			for _, c := range res.Cookies() {
				if c.Name == "melaio_session" {
					cookie = c
				}
			}
			if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
				t.Fatalf("session cookie = %+v", cookie)
			}

			const state = "contract-state-0123456789"
			req, _ := http.NewRequest("GET", tg.base+"/app/sign-in?port=43210&state="+state, nil)
			req.AddCookie(cookie)
			res, err := noRedirect.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			loc, err := url.Parse(res.Header.Get("Location"))
			if res.StatusCode != 302 || err != nil || loc.Host != "127.0.0.1:43210" || loc.Path != "/callback" || loc.Query().Get("state") != state {
				t.Fatalf("/app/sign-in = %d Location %q", res.StatusCode, res.Header.Get("Location"))
			}
			app := loc.Query().Get("token")
			if res, _, _ := call(t, "GET", tg.base+"/app/sign-in?port=80&state="+state, nil, app); res.StatusCode != 400 {
				t.Fatalf("port 80 = %d", res.StatusCode)
			}

			res, body, _ = call(t, "GET", tg.base+"/api/teams", nil, app)
			if res.StatusCode != 200 || strings.TrimSpace(body) != "[]" {
				t.Fatalf("GET /api/teams by bearer = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "POST", tg.base+"/api/auth/sign-out", map[string]string{}, app)
			if res.StatusCode != 200 || j["success"] != true {
				t.Fatalf("sign-out = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "GET", tg.base+"/api/teams", nil, app)
			wantError(t, "after sign-out", res, body, j, 401, "sign in first")
		})
	}
}
