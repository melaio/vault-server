// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// signInIDRE finds the step SCR-AUTH-SIGNIN-CODE sends back with the code.
var signInIDRE = regexp.MustCompile(`name="id" value="([A-Za-z0-9_-]{43})"`)

// turnOnTwoFactor turns two-step verification on and returns the app's key and
// the backup codes.
func turnOnTwoFactor(t *testing.T, tg target, token string) (key string, codes []string) {
	t.Helper()
	res, body, j := call(t, "POST", tg.base+"/auth/two-factor", map[string]string{"step": "setup", "password": adminPassword}, token)
	key, _ = j["secret"].(string)
	if res.StatusCode != 200 || key == "" {
		t.Fatalf("two-factor setup = %d %s", res.StatusCode, body)
	}
	res, body, j = call(t, "POST", tg.base+"/auth/two-factor", map[string]string{"step": "enable", "secret": key, "code": appCode(t, key)}, token)
	list, _ := j["backupCodes"].([]any)
	for _, c := range list {
		s, _ := c.(string)
		codes = append(codes, s)
	}
	if res.StatusCode != 200 || len(codes) != 10 {
		t.Fatalf("two-factor enable = %d %s", res.StatusCode, body)
	}
	return key, codes
}

// freshAppCode is the app's code now, usable even when this half minute's code
// was used before: the suite doesn't wait for the next one.
func freshAppCode(t *testing.T, tg target, key string) string {
	t.Helper()
	exec(t, tg, `UPDATE two_factor SET last_step = 0`)
	return appCode(t, key)
}

func wrongAppCode(t *testing.T, key string) string {
	t.Helper()
	if appCode(t, key) == "000000" {
		return "111111"
	}
	return "000000"
}

// formPost posts a form as a browser without a session.
func formPost(t *testing.T, tg target, path string, form url.Values) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest("POST", tg.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return withSession(t, req, "")
}

func sessionCookieIn(res *http.Response) string {
	for _, c := range res.Cookies() {
		if c.Name == "melaio_session" {
			return c.Value
		}
	}
	return ""
}

// API-AUTH-SIGNIN and API-AUTH-SIGNIN-CODE (US-P122.3.2 AC1, AC2, AC5): with
// two-step verification on, only a right code makes a session.
func TestSignInCode(t *testing.T) {
	selfHostOnly(t, "sign-in is the self-host server's own page")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			form := url.Values{"email": {adminEmail}, "password": {adminPassword}, "next": {"/auth/password"}}
			signedIn := func(what string, res *http.Response, body string) {
				t.Helper()
				if res.StatusCode != http.StatusSeeOther || !strings.HasSuffix(res.Header.Get("Location"), "/auth/password") || sessionCookieIn(res) == "" {
					t.Fatalf("%s = %d Location %q %s", what, res.StatusCode, res.Header.Get("Location"), body)
				}
				userID(t, tg, sessionCookieIn(res))
			}

			// AC5: off, the password is enough.
			res, body := formPost(t, tg, "/auth/sign-in", form)
			signedIn("sign-in while off", res, body)

			key, codes := turnOnTwoFactor(t, tg, admin)
			before := count(t, tg, `SELECT count(*) FROM session`)
			noSession := func(what string, res *http.Response) {
				t.Helper()
				if n := count(t, tg, `SELECT count(*) FROM session`); sessionCookieIn(res) != "" || n != before {
					t.Fatalf("%s made a session (%d, want %d)", what, n, before)
				}
			}
			res, body = formPost(t, tg, "/auth/sign-in", form)
			m := signInIDRE.FindStringSubmatch(body)
			if res.StatusCode != 200 || m == nil || !strings.Contains(body, `/auth/sign-in/code"`) || !strings.Contains(body, `name="code"`) {
				t.Fatalf("the right password = %d %s, want the code page", res.StatusCode, body)
			}
			noSession("the right password", res)

			step := url.Values{"id": {m[1]}, "next": {"/auth/password"}, "code": {wrongAppCode(t, key)}}
			res, body = formPost(t, tg, "/auth/sign-in/code", step)
			if again := signInIDRE.FindStringSubmatch(body); res.StatusCode != 403 || again == nil || again[1] != m[1] || !strings.Contains(body, `id="error"`) {
				t.Fatalf("wrong code = %d %s, want the code page again", res.StatusCode, body)
			}
			noSession("a wrong code", res)

			step.Set("code", freshAppCode(t, tg, key))
			res, body = formPost(t, tg, "/auth/sign-in/code", step)
			signedIn("right code", res, body)
			res, body, j := call(t, "POST", tg.base+"/auth/sign-in/code", map[string]string{"id": m[1], "code": freshAppCode(t, tg, key)}, "")
			wantError(t, "the same step again", res, body, j, 410, "that sign-in has expired: sign in again")

			// AC2, in JSON: a backup code signs in once.
			begin := func() string {
				t.Helper()
				res, body, j := call(t, "POST", tg.base+"/auth/sign-in", map[string]string{"email": adminEmail, "password": adminPassword}, "")
				id, _ := j["id"].(string)
				if res.StatusCode != 202 || j["twoFactor"] != true || id == "" || j["token"] != nil || sessionCookieIn(res) != "" {
					t.Fatalf("JSON sign-in = %d %s", res.StatusCode, body)
				}
				return id
			}
			res, body, j = call(t, "POST", tg.base+"/auth/sign-in/code", map[string]string{"id": begin(), "code": codes[0]}, "")
			tok, _ := j["token"].(string)
			if res.StatusCode != 200 || tok == "" {
				t.Fatalf("backup code = %d %s", res.StatusCode, body)
			}
			userID(t, tg, tok)
			res, body, j = call(t, "POST", tg.base+"/auth/sign-in/code", map[string]string{"id": begin(), "code": codes[0]}, "")
			wantError(t, "a used backup code", res, body, j, 403, "that code isn't right or has expired")

			if res, body, _ := call(t, "POST", tg.base+"/auth/two-factor", map[string]string{"step": "disable", "password": adminPassword}, admin); res.StatusCode != 200 {
				t.Fatalf("turn off = %d %s", res.StatusCode, body)
			}
			res, body = formPost(t, tg, "/auth/sign-in", form)
			signedIn("sign-in once off again", res, body)
		})
	}
}

// API-AUTH-SIGNIN-CODE (US-P122.3.2 AC3): the fifth wrong code ends the step
// and blocks the sign-in like five wrong passwords.
func TestSignInCodeLimit(t *testing.T) {
	selfHostOnly(t, "sign-in is the self-host server's own page")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			key, codes := turnOnTwoFactor(t, tg, setup(t, tg))
			signIn := map[string]string{"email": adminEmail, "password": adminPassword}
			res, body, j := call(t, "POST", tg.base+"/auth/sign-in", signIn, "")
			id, _ := j["id"].(string)
			if res.StatusCode != 202 || id == "" {
				t.Fatalf("sign-in = %d %s", res.StatusCode, body)
			}
			try := func(code string) (*http.Response, string, map[string]any) {
				t.Helper()
				return call(t, "POST", tg.base+"/auth/sign-in/code", map[string]string{"id": id, "code": code}, "")
			}
			for range 4 {
				res, body, j = try(wrongAppCode(t, key))
				wantError(t, "wrong code", res, body, j, 403, "that code isn't right or has expired")
			}
			res, body, j = try(wrongAppCode(t, key))
			wantError(t, "fifth wrong code", res, body, j, 429, "too many wrong codes: sign in again")
			if res.Header.Get("Retry-After") != "900" {
				t.Errorf("Retry-After = %q", res.Header.Get("Retry-After"))
			}
			res, body, j = try(codes[0])
			wantError(t, "a right code after that", res, body, j, 410, "that sign-in has expired: sign in again")
			res, body, j = call(t, "POST", tg.base+"/auth/sign-in", signIn, "")
			wantError(t, "the password after that", res, body, j, 429, "too many failed attempts: try again in 15 minutes")
		})
	}
}

// SCR-PAIR-CONNECT and API-PAIR-APPROVE (US-P122.3.2 AC4): with two-step
// verification on, Allow comes only after a code, signed in or not.
func TestPairCode(t *testing.T) {
	selfHostOnly(t, "the connect page's steps are the self-host server's own")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			location := func(res *http.Response) *url.URL {
				t.Helper()
				u, err := url.Parse(res.Header.Get("Location"))
				if err != nil || u.Path != "/extension/connect" {
					t.Fatalf("%d Location %q, want the connect page", res.StatusCode, res.Header.Get("Location"))
				}
				return u
			}
			open := func(u *url.URL, session string) (*http.Response, string) {
				t.Helper()
				req, err := http.NewRequest("GET", tg.base+u.RequestURI(), nil)
				if err != nil {
					t.Fatal(err)
				}
				return withSession(t, req, session)
			}
			// post sends one step of b's connect page.
			post := func(b browser, session, step string, more url.Values) (*http.Response, string) {
				t.Helper()
				f := b.form()
				f.Set("step", step)
				for k, v := range more {
					f[k] = v
				}
				return approveOnce(t, tg, session, f)
			}
			allow := func(b browser, session, pass string) {
				t.Helper()
				res, body := post(b, session, "allow", url.Values{"pass": {pass}})
				if sentBack(t, res, body, b.redirect).Get("code") == "" {
					t.Fatalf("Allow gave no pairing code: %q", res.Header.Get("Location"))
				}
			}

			// A pass from the password alone, made before it was turned on.
			b := newBrowser(extRedirect)
			res, _ := post(b, admin, "signin", nil)
			old := location(res).Query().Get("pass")
			if old == "" {
				t.Fatal("no pass while two-step verification is off")
			}
			key, codes := turnOnTwoFactor(t, tg, admin)
			res, _ = post(b, admin, "allow", url.Values{"pass": {old}})
			if got := location(res).Query().Get("error"); got != "expired" {
				t.Fatalf("Allow with a pass without a code: error %q", got)
			}

			// Signed in just now, but without a code: the password, then the code.
			page := &url.URL{Path: "/extension/connect", RawQuery: b.form().Encode()}
			res, body := open(page, admin)
			if res.StatusCode != 200 || strings.Contains(body, `id="allow"`) || !strings.Contains(body, `name="password"`) {
				t.Fatalf("connect page = %d %s, want the password step", res.StatusCode, body)
			}
			res, _ = post(b, admin, "signin", nil)
			at := location(res)
			step := at.Query().Get("codeStep")
			if step == "" || at.Query().Get("pass") != "" {
				t.Fatalf("password step went to %q, want the code step", at)
			}
			res, body = open(at, admin)
			if res.StatusCode != 200 || strings.Contains(body, `id="allow"`) || !strings.Contains(body, `name="code"`) {
				t.Fatalf("code step = %d %s", res.StatusCode, body)
			}
			res, _ = post(b, admin, "code", url.Values{"codeStep": {step}, "code": {wrongAppCode(t, key)}})
			if q := location(res).Query(); q.Get("error") != "code" || q.Get("codeStep") != step || q.Get("pass") != "" {
				t.Fatalf("wrong code went to %v", q)
			}
			res, _ = post(b, admin, "code", url.Values{"codeStep": {step}, "code": {codes[0]}})
			at = location(res)
			if _, body = open(at, admin); !strings.Contains(body, `id="allow"`) {
				t.Fatalf("after the code: %s, want Allow", body)
			}
			allow(b, admin, at.Query().Get("pass"))

			// Not signed in: the sign-in asks for the code and comes back to Allow.
			b = newBrowser(extRedirect)
			page.RawQuery = b.form().Encode()
			res, _ = open(page, "")
			to, err := url.Parse(res.Header.Get("Location"))
			if err != nil || to.Path != "/auth/sign-in" {
				t.Fatalf("no session went to %q", res.Header.Get("Location"))
			}
			next := to.Query().Get("next")
			res, body = formPost(t, tg, "/auth/sign-in", url.Values{"email": {adminEmail}, "password": {adminPassword}, "next": {next}})
			m := signInIDRE.FindStringSubmatch(body)
			if res.StatusCode != 200 || m == nil || sessionCookieIn(res) != "" {
				t.Fatalf("sign-in = %d %s, want the code page", res.StatusCode, body)
			}
			// 200, not 403: Chrome's sign-in window drops a 4xx page.
			res, body = formPost(t, tg, "/auth/sign-in/code", url.Values{"id": {m[1]}, "next": {next}, "code": {wrongAppCode(t, key)}})
			if res.StatusCode != 200 || !strings.Contains(body, `id="error"`) || sessionCookieIn(res) != "" {
				t.Fatalf("wrong code = %d %s", res.StatusCode, body)
			}
			res, _ = formPost(t, tg, "/auth/sign-in/code", url.Values{"id": {m[1]}, "next": {next}, "code": {freshAppCode(t, tg, key)}})
			at = location(res)
			session := sessionCookieIn(res)
			if _, body = open(at, session); session == "" || !strings.Contains(body, `id="allow"`) {
				t.Fatalf("after signing in with a code: %s, want Allow", body)
			}
			allow(b, session, at.Query().Get("pass"))

			// Five wrong codes end the step, and the password opens no other.
			b = newBrowser(extRedirect)
			res, _ = post(b, admin, "signin", nil)
			step = location(res).Query().Get("codeStep")
			for i := 1; i <= 5; i++ {
				want := "code"
				if i == 5 {
					want = "attempts"
				}
				res, _ = post(b, admin, "code", url.Values{"codeStep": {step}, "code": {wrongAppCode(t, key)}})
				if got := location(res).Query().Get("error"); got != want {
					t.Fatalf("wrong code %d: error %q, want %q", i, got, want)
				}
			}
			res, _ = post(b, admin, "code", url.Values{"codeStep": {step}, "code": {codes[1]}})
			if q := location(res).Query(); q.Get("error") != "expired" || q.Get("pass") != "" {
				t.Fatalf("a right code after five wrong ones went to %v", q)
			}
			res, _ = post(b, admin, "signin", nil)
			if q := location(res).Query(); q.Get("error") != "attempts" || q.Get("codeStep") != "" {
				t.Fatalf("the password after five wrong codes went to %v", q)
			}
		})
	}
}
