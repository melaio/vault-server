// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/config"
	"github.com/melaio/vault-server/internal/store"
)

const (
	testAdminEmail    = "admin@example.com"
	testAdminPassword = "the admin password 7"
)

// authServer is a server on a new SQLite database whose log is kept.
type authServer struct {
	cfg   *config.Config
	store *store.Store
	srv   *Server
	h     http.Handler
	logs  *bytes.Buffer
}

func newAuthServer(t *testing.T, env map[string]string) *authServer {
	t.Helper()
	if env == nil {
		env = map[string]string{}
	}
	env["WEB_DIR"] = testWebDir(t)
	env["DATABASE_URL"] = "sqlite://" + filepath.Join(t.TempDir(), "vault.db")
	cfg, err := config.Load(func(k string) string { return env[k] })
	must(t, err)
	st, err := store.Open(context.Background(), cfg.DatabaseURL)
	must(t, err)
	t.Cleanup(func() { st.Close() })
	must(t, st.Migrate(context.Background()))
	a := &authServer{cfg: cfg, store: st, logs: &bytes.Buffer{}}
	a.srv = newServer(cfg, st, slog.New(slog.NewTextHandler(a.logs, nil)))
	a.h = a.srv.handler()
	return a
}

var setupTokenRE = regexp.MustCompile(`setup_token=(\S+)`)

func (a *authServer) setupToken(t *testing.T) string {
	t.Helper()
	m := setupTokenRE.FindAllStringSubmatch(a.logs.String(), -1)
	if len(m) == 0 {
		t.Fatalf("no setup token in the log:\n%s", a.logs)
	}
	return m[len(m)-1][1]
}

// call sends req; hdr are extra headers ("Bearer x" for Authorization etc.).
func (a *authServer) call(t *testing.T, method, target string, body any, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case url.Values:
		rd, ct = strings.NewReader(b.Encode()), "application/x-www-form-urlencoded"
	default:
		j, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(j), "application/json"
	}
	req := httptest.NewRequest(method, target, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	for k, v := range hdr {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	res := rec.Result()
	out, _ := io.ReadAll(res.Body)
	return res, string(out)
}

func bearer(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }

// setupAdmin creates the first admin by JSON and returns its session token.
func (a *authServer) setupAdmin(t *testing.T) string {
	t.Helper()
	res, body := a.call(t, "POST", "/setup", map[string]string{
		"token": a.setupToken(t), "email": testAdminEmail, "password": testAdminPassword,
	}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("setup = %d %s", res.StatusCode, body)
	}
	var got struct{ Token string }
	must(t, json.Unmarshal([]byte(body), &got))
	return got.Token
}

func sessionCookieOf(res *http.Response) *http.Cookie {
	for _, c := range res.Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	return nil
}

// AC1: a new setup token at each start, only while there is no account.
func TestSetupTokenAtEachStart(t *testing.T) {
	a := newAuthServer(t, nil)
	first := a.setupToken(t)
	if len(first) < 43 {
		t.Fatalf("setup token %q is under 256 bits", first)
	}
	again := newServer(a.cfg, a.store, slog.New(slog.NewTextHandler(a.logs, nil))) // a restart
	second := a.setupToken(t)
	if second == first {
		t.Fatal("a restart kept the setup token")
	}
	h := again.handler()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/setup", strings.NewReader(fmt.Sprintf(`{"token":%q,"email":"a@example.com","password":"%s"}`, first, testAdminPassword)))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "that setup token isn't valid") {
		t.Fatalf("the previous start's token = %d %s", rec.Code, rec.Body)
	}
	a.h = h
	a.setupAdmin(t)
	a.logs.Reset()
	newServer(a.cfg, a.store, slog.New(slog.NewTextHandler(a.logs, nil)))
	if strings.Contains(a.logs.String(), "setup_token") {
		t.Fatalf("a server with an account logged a setup token: %s", a.logs)
	}
	if res, _ := a.call(t, "GET", "/setup", nil, nil); res.StatusCode != 404 {
		t.Fatalf("GET /setup with an account = %d", res.StatusCode)
	}
}

// AC2, AC9: the session cookie and the redirect follow PUBLIC_URL, not the
// request's Host.
func TestSessionCookieAndRedirect(t *testing.T) {
	for _, tc := range []struct {
		publicURL string
		secure    bool
	}{{"http://localhost:8080", false}, {"https://vault.example.com", true}} {
		t.Run(tc.publicURL, func(t *testing.T) {
			a := newAuthServer(t, map[string]string{"PUBLIC_URL": tc.publicURL})
			form := url.Values{"token": {a.setupToken(t)}, "email": {testAdminEmail}, "password": {testAdminPassword}}
			res, body := a.call(t, "POST", "/setup", form, map[string]string{"Origin": a.cfg.Origin(), "Host": "evil.example"})
			if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != tc.publicURL+"/admin/users" {
				t.Fatalf("setup form = %d Location %q %s", res.StatusCode, res.Header.Get("Location"), body)
			}
			c := sessionCookieOf(res)
			if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure != tc.secure || c.Path != "/" {
				t.Fatalf("session cookie = %+v, want HttpOnly, SameSite=Lax, Secure=%v", c, tc.secure)
			}

			form = url.Values{"email": {testAdminEmail}, "password": {testAdminPassword}, "next": {"/app/sign-in?port=4000&state=abcdefghijklmnop"}}
			res, _ = a.call(t, "POST", "/auth/sign-in", form, nil)
			if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != tc.publicURL+"/app/sign-in?port=4000&state=abcdefghijklmnop" {
				t.Fatalf("sign-in form = %d Location %q", res.StatusCode, res.Header.Get("Location"))
			}
			if c := sessionCookieOf(res); c == nil || !c.HttpOnly || c.Secure != tc.secure || c.SameSite != http.SameSiteLaxMode {
				t.Fatalf("sign-in cookie = %+v", c)
			}
			for _, next := range []string{"//evil.example/x", "https://evil.example", "/\\evil.example"} {
				form.Set("next", next)
				if res, _ := a.call(t, "POST", "/auth/sign-in", form, nil); res.Header.Get("Location") != tc.publicURL+"/" {
					t.Errorf("next %q went to %q", next, res.Header.Get("Location"))
				}
			}
		})
	}
}

// AC2: a wrong password and an unknown email get one message; the 6th
// attempt within 15 minutes gets 429.
func TestSignInErrorsAndLimit(t *testing.T) {
	a := newAuthServer(t, nil)
	a.setupAdmin(t)
	_, wrongPw := a.call(t, "POST", "/auth/sign-in", map[string]string{"email": testAdminEmail, "password": "not the password"}, nil)
	res, unknown := a.call(t, "POST", "/auth/sign-in", map[string]string{"email": "who@example.com", "password": "not the password"}, nil)
	if res.StatusCode != 401 || wrongPw != unknown || !strings.Contains(wrongPw, "that email or password isn't right") {
		t.Fatalf("wrong password %q, unknown email %d %q: want one message", wrongPw, res.StatusCode, unknown)
	}
	for i := 0; i < 4; i++ {
		a.call(t, "POST", "/auth/sign-in", map[string]string{"email": testAdminEmail, "password": "not the password"}, nil)
	}
	res, body := a.call(t, "POST", "/auth/sign-in", map[string]string{"email": testAdminEmail, "password": testAdminPassword}, nil)
	if res.StatusCode != 429 || res.Header.Get("Retry-After") != "900" {
		t.Fatalf("6th attempt = %d %s Retry-After %q", res.StatusCode, body, res.Header.Get("Retry-After"))
	}
	// The form gets the page again, with the same status.
	res, body = a.call(t, "POST", "/auth/sign-in", url.Values{"email": {testAdminEmail}, "password": {testAdminPassword}}, nil)
	if res.StatusCode != 429 || !strings.Contains(body, "too many failed attempts") || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("form after the limit = %d %s", res.StatusCode, body)
	}
}

// AC9: X-Forwarded-For counts only from a TRUST_PROXY proxy, for the rate
// limit and for the IP written with the session.
func TestClientIPForLimitAndSession(t *testing.T) {
	// Not trusted: a client can't escape the limit by changing the header.
	a := newAuthServer(t, nil)
	a.setupAdmin(t)
	for i := 0; i < 5; i++ {
		a.call(t, "POST", "/auth/sign-in", map[string]string{"email": testAdminEmail, "password": "nope nope nope"},
			map[string]string{"X-Forwarded-For": fmt.Sprintf("198.51.100.%d", i)})
	}
	res, _ := a.call(t, "POST", "/auth/sign-in", map[string]string{"email": testAdminEmail, "password": testAdminPassword},
		map[string]string{"X-Forwarded-For": "198.51.100.99"})
	if res.StatusCode != 429 {
		t.Fatalf("spoofed X-Forwarded-For escaped the limit: %d", res.StatusCode)
	}

	// Trusted proxy (httptest's peer is 192.0.2.1): each client counts alone,
	// and the session keeps the client's IP.
	a = newAuthServer(t, map[string]string{"TRUST_PROXY": "192.0.2.1"})
	a.setupAdmin(t)
	for i := 0; i < 5; i++ {
		a.call(t, "POST", "/auth/sign-in", map[string]string{"email": testAdminEmail, "password": "nope nope nope"},
			map[string]string{"X-Forwarded-For": "198.51.100.1"})
	}
	res, _ = a.call(t, "POST", "/auth/sign-in", map[string]string{"email": testAdminEmail, "password": testAdminPassword},
		map[string]string{"X-Forwarded-For": "198.51.100.1"})
	if res.StatusCode != 429 {
		t.Fatalf("client behind the proxy not limited: %d", res.StatusCode)
	}
	res, body := a.call(t, "POST", "/auth/sign-in", map[string]string{"email": testAdminEmail, "password": testAdminPassword},
		map[string]string{"X-Forwarded-For": "198.51.100.2"})
	if res.StatusCode != 200 {
		t.Fatalf("another client behind the proxy = %d %s", res.StatusCode, body)
	}
	var got struct{ Token string }
	must(t, json.Unmarshal([]byte(body), &got))
	var ip string
	must(t, a.store.DB.QueryRow(`SELECT ip_address FROM session WHERE token = ?`, auth.HashToken(got.Token)).Scan(&ip))
	if ip != "198.51.100.2" {
		t.Fatalf("session IP = %q, want the client behind the proxy", ip)
	}
}

// AC3: no plain password in the database or in the log.
func TestNoPlainPassword(t *testing.T) {
	a := newAuthServer(t, map[string]string{"OPEN_SIGNUP": "true"})
	tok := a.setupAdmin(t)
	a.call(t, "POST", "/auth/sign-in", map[string]string{"email": testAdminEmail, "password": "a wrong password 5"}, nil)
	a.call(t, "POST", "/auth/password", map[string]string{"current": testAdminPassword, "password": "changed password 9"}, bearer(tok))
	a.call(t, "POST", "/auth/sign-up", map[string]string{"email": "m@example.com", "password": "member password 3"}, nil)
	secrets := []string{testAdminPassword, "a wrong password 5", "changed password 9", "member password 3"}

	rows, err := a.store.DB.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	must(t, err)
	var tables []string
	for rows.Next() {
		var n string
		must(t, rows.Scan(&n))
		tables = append(tables, n)
	}
	rows.Close()
	hashes := 0
	for _, tbl := range tables {
		r, err := a.store.DB.Query(`SELECT * FROM "` + tbl + `"`)
		must(t, err)
		cols, _ := r.Columns()
		for r.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			must(t, r.Scan(ptrs...))
			for i, v := range vals {
				s := fmt.Sprint(v)
				if strings.HasPrefix(s, "$argon2id$") {
					hashes++
				}
				for _, pw := range secrets {
					if strings.Contains(s, pw) {
						t.Errorf("%s.%s holds a plain password", tbl, cols[i])
					}
				}
			}
		}
		r.Close()
	}
	if hashes != 2 {
		t.Errorf("%d argon2id hashes in the database, want 2 accounts", hashes)
	}
	for _, pw := range secrets {
		if strings.Contains(a.logs.String(), pw) {
			t.Errorf("the log holds a plain password")
		}
	}
}

// A page on another site can't sign the app in without the user's Allow.
func TestAppSignInCrossSite(t *testing.T) {
	a := newAuthServer(t, map[string]string{"PUBLIC_URL": "https://vault.example.com"})
	tok := a.setupAdmin(t)
	const state = "abcdefghijklmnop_-1234"
	cookie := sessionCookie + "=" + tok
	res, body := a.call(t, "GET", "/app/sign-in?port=4000&state="+state, nil, map[string]string{"Cookie": cookie, "Sec-Fetch-Site": "cross-site"})
	if res.StatusCode != 200 || res.Header.Get("Location") != "" || !strings.Contains(body, `action="https://vault.example.com/app/sign-in"`) {
		t.Fatalf("cross-site = %d %s", res.StatusCode, body)
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self' http://127.0.0.1:4000") {
		t.Errorf("CSP = %q", csp)
	}
	form := map[string]string{"port": "4000", "state": state}
	if res, _ := a.call(t, "POST", "/app/sign-in", form, map[string]string{"Cookie": cookie, "Sec-Fetch-Site": "cross-site"}); res.StatusCode != 403 {
		t.Errorf("cross-site Allow = %d, want 403", res.StatusCode)
	}
	res, _ = a.call(t, "POST", "/app/sign-in", form, map[string]string{"Cookie": cookie, "Sec-Fetch-Site": "same-origin"})
	loc, err := url.Parse(res.Header.Get("Location"))
	if res.StatusCode != 303 || err != nil || loc.Host != "127.0.0.1:4000" || loc.Query().Get("state") != state || loc.Query().Get("token") == "" {
		t.Fatalf("Allow = %d Location %q", res.StatusCode, res.Header.Get("Location"))
	}
}

// AC5: melaio-one's sign-in.
func TestAppSignIn(t *testing.T) {
	a := newAuthServer(t, map[string]string{"PUBLIC_URL": "https://vault.example.com"})
	tok := a.setupAdmin(t)
	const state = "abcdefghijklmnop_-1234"
	for _, port := range []string{"", "abc", "0", "1023", "65536", "8080.5", "-1"} {
		res, body := a.call(t, "GET", "/app/sign-in?port="+port+"&state="+state, nil, bearer(tok))
		if res.StatusCode != 400 {
			t.Errorf("port %q = %d %s", port, res.StatusCode, body)
		}
	}
	if res, _ := a.call(t, "GET", "/app/sign-in?port=4000&state=short", nil, bearer(tok)); res.StatusCode != 400 {
		t.Errorf("bad state = %d", res.StatusCode)
	}

	res, _ := a.call(t, "GET", "/app/sign-in?port=4000&state="+state, nil, nil)
	want := "https://vault.example.com/auth/sign-in?next=" + url.QueryEscape("/app/sign-in?port=4000&state="+state)
	if res.StatusCode != 302 || res.Header.Get("Location") != want {
		t.Fatalf("no session = %d Location %q, want %q", res.StatusCode, res.Header.Get("Location"), want)
	}

	for _, port := range []string{"1024", "65535"} {
		res, _ = a.call(t, "GET", "/app/sign-in?port="+port+"&state="+state, nil, map[string]string{"Cookie": sessionCookie + "=" + tok})
		loc, err := url.Parse(res.Header.Get("Location"))
		if res.StatusCode != 302 || err != nil || loc.Scheme != "http" || loc.Host != "127.0.0.1:"+port || loc.Path != "/callback" ||
			loc.Query().Get("state") != state || !strings.HasPrefix(loc.RawQuery, "token=") {
			t.Fatalf("with a session = %d Location %q", res.StatusCode, res.Header.Get("Location"))
		}
		app := loc.Query().Get("token")
		if app == "" || app == tok {
			t.Fatal("the app must get a session of its own")
		}
		if res, body := a.call(t, "GET", "/api/teams", nil, bearer(app)); res.StatusCode != 200 || strings.TrimSpace(body) != "[]" {
			t.Fatalf("app token on /api/teams = %d %s", res.StatusCode, body)
		}
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("Cache-Control = %q", res.Header.Get("Cache-Control"))
		}
	}
}

// AC6: bearer and cookie sessions on session-only routes; sign-out ends them.
func TestBearerAndSignOut(t *testing.T) {
	a := newAuthServer(t, nil)
	tok := a.setupAdmin(t)
	if res, body := a.call(t, "GET", "/api/teams", nil, nil); res.StatusCode != 401 || strings.TrimSpace(body) != `{"error":"sign in first"}` {
		t.Fatalf("no session = %d %s", res.StatusCode, body)
	}
	if res, _ := a.call(t, "GET", "/api/teams", nil, map[string]string{"Cookie": sessionCookie + "=" + tok}); res.StatusCode != 200 {
		t.Fatalf("cookie = %d", res.StatusCode)
	}
	res, body := a.call(t, "GET", "/api/auth/get-session", nil, bearer(tok))
	if res.StatusCode != 200 || !strings.Contains(body, `"email":"admin@example.com"`) || !strings.Contains(body, `"expiresAt"`) {
		t.Fatalf("get-session = %d %s", res.StatusCode, body)
	}
	res, body = a.call(t, "POST", "/api/auth/sign-out", map[string]string{}, bearer(tok))
	if res.StatusCode != 200 || strings.TrimSpace(body) != `{"success":true}` {
		t.Fatalf("sign-out = %d %s", res.StatusCode, body)
	}
	if res, body := a.call(t, "GET", "/api/teams", nil, bearer(tok)); res.StatusCode != 401 || strings.TrimSpace(body) != `{"error":"sign in first"}` {
		t.Fatalf("after sign-out = %d %s", res.StatusCode, body)
	}
	if res, body := a.call(t, "GET", "/api/auth/get-session", nil, bearer(tok)); res.StatusCode != 200 || strings.TrimSpace(body) != "null" {
		t.Fatalf("get-session after sign-out = %d %s", res.StatusCode, body)
	}
}

// AC4, AC7: the admin invites, the member signs up, the admin locks them
// (through /api/admin, which the console calls: US-SH3.2.1).
func TestAdminInviteAndLock(t *testing.T) {
	a := newAuthServer(t, map[string]string{"SIGNUP_MODE": "invite"})
	admin := a.setupAdmin(t)

	res, body := a.call(t, "POST", "/api/admin/invites", map[string]string{"email": "m@example.com"}, map[string]string{"Cookie": sessionCookie + "=" + admin})
	var made struct{ URL string }
	must(t, json.Unmarshal([]byte(body), &made))
	if res.StatusCode != 201 || made.URL == "" {
		t.Fatalf("invite = %d %s", res.StatusCode, body)
	}
	link, _ := url.Parse(made.URL)
	if link.Host != "localhost:8080" || link.Path != "/auth/sign-up" {
		t.Fatalf("link = %q", made.URL)
	}
	if res, body := a.call(t, "GET", "/auth/sign-up?"+link.RawQuery, nil, nil); res.StatusCode != 200 || !strings.Contains(body, "m@example.com") {
		t.Fatalf("sign-up page = %d %s", res.StatusCode, body)
	}
	invite := link.Query().Get("invite")
	res, body = a.call(t, "POST", "/auth/sign-up", map[string]string{"invite": invite, "password": "member password 3"}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("sign-up = %d %s", res.StatusCode, body)
	}
	var got struct {
		Token string
		User  struct{ ID, Email, Role string }
	}
	must(t, json.Unmarshal([]byte(body), &got))
	if got.User.Email != "m@example.com" || got.User.Role != "user" {
		t.Fatalf("member = %+v", got.User)
	}
	if res, _ := a.call(t, "POST", "/auth/sign-up", map[string]string{"invite": invite, "password": "member password 3"}, nil); res.StatusCode != 410 {
		t.Fatalf("second use of the link = %d", res.StatusCode)
	}
	if res, _ := a.call(t, "GET", "/auth/sign-up", nil, nil); res.StatusCode != 403 {
		t.Fatalf("sign-up page without a link = %d", res.StatusCode)
	}
	if res, _ := a.call(t, "POST", "/auth/sign-up", map[string]string{"email": "x@example.com", "password": "member password 3"}, nil); res.StatusCode != 403 {
		t.Fatalf("sign-up without a link = %d", res.StatusCode)
	}

	// A member is no admin.
	if res, _ := a.call(t, "POST", "/api/admin/invites", map[string]string{"email": "y@example.com"}, bearer(got.Token)); res.StatusCode != 403 {
		t.Fatalf("member invites = %d", res.StatusCode)
	}
	if res, _ := a.call(t, "GET", "/api/admin/users", nil, map[string]string{"Cookie": sessionCookie + "=" + got.Token}); res.StatusCode != 403 {
		t.Fatalf("member lists the accounts = %d", res.StatusCode)
	}
	if res, _ := a.call(t, "GET", "/api/admin/users", nil, nil); res.StatusCode != 401 {
		t.Fatalf("the accounts without a session = %d", res.StatusCode)
	}

	// Lock: the member's next request is refused.
	res, body = a.call(t, "POST", "/api/admin/users/"+got.User.ID+"/lock", map[string]string{}, bearer(admin))
	if res.StatusCode != 200 {
		t.Fatalf("lock = %d %s", res.StatusCode, body)
	}
	if res, body := a.call(t, "GET", "/api/teams", nil, bearer(got.Token)); res.StatusCode != 401 || strings.TrimSpace(body) != `{"error":"sign in first"}` {
		t.Fatalf("locked member = %d %s", res.StatusCode, body)
	}
	if res, _ := a.call(t, "POST", "/api/admin/users/"+got.User.ID+"/unlock", map[string]string{}, map[string]string{"Cookie": sessionCookie + "=" + admin}); res.StatusCode != 200 {
		t.Fatalf("unlock = %d", res.StatusCode)
	}
	if res, _ := a.call(t, "POST", "/auth/sign-in", map[string]string{"email": "m@example.com", "password": "member password 3"}, nil); res.StatusCode != 200 {
		t.Fatalf("sign-in after unlock = %d", res.StatusCode)
	}
}

// AC7: a locked account's device token is refused (auth.DeviceByToken, used
// by the extension's routes from US-SH1.3.1).
func TestLockRefusesDeviceToken(t *testing.T) {
	a := newAuthServer(t, map[string]string{"OPEN_SIGNUP": "true"})
	admin := a.setupAdmin(t)
	res, body := a.call(t, "POST", "/auth/sign-up", map[string]string{"email": "m@example.com", "password": "member password 3"}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("open sign-up = %d %s", res.StatusCode, body)
	}
	var got struct{ User struct{ ID string } }
	must(t, json.Unmarshal([]byte(body), &got))
	_, err := a.store.DB.Exec(`INSERT INTO vault_device (id, user_id, name, public_key, fingerprint, token_hash, token_expires_at) VALUES ('d1', ?, 'Chrome', 'pk', 'ABCDEFGH', ?, '2999-01-01T00:00:00.000Z')`,
		got.User.ID, auth.HashToken("device-token"))
	must(t, err)
	ctx := context.Background()
	if _, _, err := a.srv.auth.DeviceByToken(ctx, "device-token"); err != nil {
		t.Fatalf("device token = %v", err)
	}
	if res, _ := a.call(t, "POST", "/api/admin/users/"+got.User.ID+"/lock", map[string]string{}, bearer(admin)); res.StatusCode != 200 {
		t.Fatalf("lock = %d", res.StatusCode)
	}
	if _, _, err := a.srv.auth.DeviceByToken(ctx, "device-token"); err == nil {
		t.Fatal("a locked account's device token still works")
	}
}

// AC8: 12 characters at least, everywhere a password is set.
func TestPasswordLengthEverywhere(t *testing.T) {
	a := newAuthServer(t, map[string]string{"OPEN_SIGNUP": "true"})
	const short = "12345678901"
	res, body := a.call(t, "POST", "/setup", map[string]string{"token": a.setupToken(t), "email": testAdminEmail, "password": short}, nil)
	if res.StatusCode != 400 || strings.TrimSpace(body) != `{"error":"use at least 12 characters"}` {
		t.Fatalf("setup = %d %s", res.StatusCode, body)
	}
	admin := a.setupAdmin(t)
	res, body = a.call(t, "POST", "/api/admin/invites", map[string]string{"email": "m@example.com"}, bearer(admin))
	var inv struct{ Link string }
	must(t, json.Unmarshal([]byte(body), &inv))
	link, _ := url.Parse(inv.Link)
	for name, in := range map[string]map[string]string{
		"invite link": {"invite": link.Query().Get("invite"), "password": short},
		"open signup": {"email": "o@example.com", "password": short},
	} {
		if res, body := a.call(t, "POST", "/auth/sign-up", in, nil); res.StatusCode != 400 || strings.TrimSpace(body) != `{"error":"use at least 12 characters"}` {
			t.Errorf("%s = %d %s", name, res.StatusCode, body)
		}
	}
	res, body = a.call(t, "POST", "/auth/password", map[string]string{"current": testAdminPassword, "password": short}, bearer(admin))
	if res.StatusCode != 400 || strings.TrimSpace(body) != `{"error":"use at least 12 characters"}` {
		t.Fatalf("password change = %d %s", res.StatusCode, body)
	}
	if res, _ := a.call(t, "POST", "/auth/password", map[string]string{"current": testAdminPassword, "password": "twelve chars"}, bearer(admin)); res.StatusCode != 200 {
		t.Fatalf("12 characters = %d", res.StatusCode)
	}
}

// Forms posted from another site are refused.
func TestOtherSiteRefused(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)
	for _, p := range []string{"/auth/sign-in", "/auth/sign-in/code", "/auth/sign-up", "/auth/password", "/auth/two-factor", "/api/auth/sign-out", "/api/admin/invites"} {
		res, _ := a.call(t, "POST", p, url.Values{"email": {"x@example.com"}}, map[string]string{"Origin": "https://evil.example", "Cookie": sessionCookie + "=" + admin})
		if res.StatusCode != 403 {
			t.Errorf("POST %s from another site = %d", p, res.StatusCode)
		}
	}
	if res, _ := a.call(t, "GET", "/api/teams", nil, bearer(admin)); res.StatusCode != 200 {
		t.Fatal("a refused sign-out still ended the session")
	}
}

// Referrer-Policy: no-referrer makes a browser post our forms with
// "Origin: null": Sec-Fetch-Site: same-origin lets them through, nothing else.
func TestNullOriginForms(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)
	form := url.Values{"email": {testAdminEmail}, "password": {testAdminPassword}}
	res, body := a.call(t, "POST", "/auth/sign-in", form, map[string]string{"Origin": "null", "Sec-Fetch-Site": "same-origin"})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("same-origin form with Origin: null = %d %s", res.StatusCode, body)
	}
	for _, site := range []string{"cross-site", "same-site", "none", ""} {
		hdr := map[string]string{"Origin": "null", "Cookie": sessionCookie + "=" + admin}
		if site != "" {
			hdr["Sec-Fetch-Site"] = site
		}
		if res, _ := a.call(t, "POST", "/auth/sign-in", form, hdr); res.StatusCode != 403 {
			t.Errorf("sign-in with Origin: null and Sec-Fetch-Site %q = %d", site, res.StatusCode)
		}
		if res, _ := a.call(t, "POST", "/api/auth/sign-out", nil, hdr); res.StatusCode != 403 {
			t.Errorf("sign-out with Origin: null and Sec-Fetch-Site %q = %d", site, res.StatusCode)
		}
	}
	if res, _ := a.call(t, "GET", "/api/teams", nil, bearer(admin)); res.StatusCode != 200 {
		t.Fatal("a refused sign-out still ended the session")
	}
}

// API-TEAM-LIST: the original's shape.
func TestTeamList(t *testing.T) {
	a := newAuthServer(t, nil)
	tok := a.setupAdmin(t)
	var uid string
	must(t, a.store.DB.QueryRow(`SELECT id FROM "user"`).Scan(&uid))
	_, err := a.store.DB.Exec(`INSERT INTO team (id, name, slug, key_version, auto_confirm, created_at) VALUES
		('t1', 'Ops', 'ops', 3, 1, '2026-12-01T00:00:00.000Z'), ('t2', 'Gone', 'gone', 1, 0, '2026-12-01T00:00:00.000Z')`)
	must(t, err)
	_, err = a.store.DB.Exec(`UPDATE team SET deleted_at = '2026-12-02T00:00:00.000Z' WHERE id = 't2'`)
	must(t, err)
	_, err = a.store.DB.Exec(`INSERT INTO team_member (team_id, user_id, role) VALUES ('t1', ?, 'owner'), ('t2', ?, 'owner')`, uid, uid)
	must(t, err)
	res, body := a.call(t, "GET", "/api/teams", nil, bearer(tok))
	want := `[{"id":"t1","name":"Ops","slug":"ops","keyVersion":3,"autoConfirm":true,"role":"owner","createdAt":"2026-12-01T00:00:00.000Z","members":1}]`
	if res.StatusCode != 200 || strings.TrimSpace(body) != want {
		t.Fatalf("teams = %d %s", res.StatusCode, body)
	}
}

func TestEveryPageHasAnID(t *testing.T) {
	seen := map[string]bool{}
	scr := regexp.MustCompile(`^SCR-[A-Z0-9]+(-[A-Z0-9]+)+$`)
	for _, pg := range (&Server{}).Pages() {
		if !scr.MatchString(pg.ID) || seen[pg.ID] {
			t.Errorf("page %q: ID %q missing or used twice", pg.Pattern, pg.ID)
		}
		seen[pg.ID] = true
	}
	// SCR-AUTH-APP-SIGNIN is shown by the route GET /app/sign-in
	// (API-AUTH-APP-SIGNIN), which can't be registered as a page too.
	seen["SCR-AUTH-APP-SIGNIN"] = true
	for _, p := range pages {
		if !seen[p.id] {
			t.Errorf("template %s has no page", p.id)
		}
	}
}
