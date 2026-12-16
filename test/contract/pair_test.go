// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// extRedirect is an extension's callback: https on *.chromiumapp.org.
const extRedirect = "https://abcdefghijklmnop.chromiumapp.org/cb"

// browser is a fake client of the pairing: its own X25519-sized public key
// and a real PKCE verifier and S256 challenge.
type browser struct {
	publicKey, fingerprint, verifier, challenge, redirect string
	// password goes in the connect page's password step (US-P116.1.3).
	password string
}

// webRedirect is the web vault's own address: PUBLIC_URL, which the
// in-process server leaves at its default.
func webRedirect(tg target) string {
	if tg.st != nil {
		return "http://localhost:8080/"
	}
	return tg.base + "/"
}

func randomB64url(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func newBrowser(redirect string) browser {
	pk := make([]byte, 32)
	_, _ = rand.Read(pk)
	// The suite's accounts are made with adminPassword; Allow is sent with it
	// (US-P116.1.3).
	b := browser{publicKey: base64.StdEncoding.EncodeToString(pk), verifier: randomB64url(32), redirect: redirect, password: adminPassword}
	d := sha256.Sum256(pk)
	// The 26-character code P114 clients send (US-SH1.3.1 AC11).
	b.fingerprint = base32.StdEncoding.EncodeToString(d[:])[:26]
	c := sha256.Sum256([]byte(b.verifier))
	b.challenge = base64.RawURLEncoding.EncodeToString(c[:])
	return b
}

func (b browser) form() url.Values {
	v := url.Values{"challenge": {b.challenge}, "redirect": {b.redirect}, "name": {"Chrome on test"},
		"publicKey": {b.publicKey}, "fingerprint": {b.fingerprint}}
	if b.password != "" {
		v.Set("password", b.password)
	}
	return v
}

// withSession sends req with the session cookie of session ("" for none) and
// returns the response and its body, without following redirects.
func withSession(t *testing.T, req *http.Request, session string) (*http.Response, string) {
	t.Helper()
	if session != "" {
		req.AddCookie(&http.Cookie{Name: "melaio_session", Value: session})
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res, string(raw)
}

// approve goes through the connect page as the browser does (US-P116.1.3):
// the password step, then, when it sends back a pass, Allow with it. A form
// that names its step is posted once.
func approve(t *testing.T, tg target, session string, f url.Values) (*http.Response, string) {
	t.Helper()
	res, body := approveOnce(t, tg, session, f)
	if f.Get("step") != "" {
		return res, body
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	if res.StatusCode != http.StatusSeeOther || loc == nil || loc.Path != "/extension/connect" || loc.Query().Get("pass") == "" {
		return res, body
	}
	allow := url.Values{}
	for k, v := range f {
		if k != "password" {
			allow[k] = v
		}
	}
	allow.Set("step", "allow")
	allow.Set("pass", loc.Query().Get("pass"))
	return approveOnce(t, tg, session, allow)
}

// approveOnce posts one step of the connect page (API-PAIR-APPROVE).
func approveOnce(t *testing.T, tg target, session string, f url.Values) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", tg.base+"/extension/connect/approve", strings.NewReader(f.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// melaio.com reads the session from a bearer too, so the suite runs
	// against it (BASE_URL); this server takes the bearer before the cookie.
	if session != "" {
		req.Header.Set("Authorization", "Bearer "+session)
	}
	return withSession(t, req, session)
}

// refusedWith returns the refusal of an Allow: this server shows it on the
// connect page (200, id="problem", no code: Chrome's sign-in window drops a
// 4xx page), melaio.com sends it back as ?error= (API-PAIR-APPROVE).
func refusedWith(t *testing.T, res *http.Response, body, redirect string) string {
	t.Helper()
	if res.StatusCode == http.StatusOK {
		const open = `id="problem">`
		i := strings.Index(body, open)
		if i < 0 || strings.Contains(res.Header.Get("Location"), "code=") || !strings.Contains(body, `id="deny" role="button" href="`+redirect+`?error=denied"`) {
			t.Fatalf("refused approve = %d %s, want the connect page with a problem and Close", res.StatusCode, body)
		}
		rest := body[i+len(open):]
		return html.UnescapeString(rest[:strings.Index(rest, "</p>")])
	}
	q := sentBack(t, res, body, redirect)
	if q.Get("code") != "" {
		t.Fatalf("refused approve sent a code: %v", q)
	}
	return q.Get("error")
}

// sentBack returns the query the Allow sent the browser back with.
func sentBack(t *testing.T, res *http.Response, body, redirect string) url.Values {
	t.Helper()
	loc := res.Header.Get("Location")
	// melaio.com answers 307, this server 302 (API-PAIR-APPROVE).
	if (res.StatusCode != 302 && res.StatusCode != 307) || !strings.HasPrefix(loc, redirect+"?") {
		t.Fatalf("approve = %d Location %q %s, want 302 to %s?…", res.StatusCode, loc, body, redirect)
	}
	u, _ := url.Parse(loc)
	return u.Query()
}

// startPairing allows b and returns its one-time code.
func startPairing(t *testing.T, tg target, session string, b browser) string {
	t.Helper()
	res, body := approve(t, tg, session, b.form())
	q := sentBack(t, res, body, b.redirect)
	if q.Get("code") == "" {
		t.Fatalf("no code: %s", res.Header.Get("Location"))
	}
	return q.Get("code")
}

func exchange(t *testing.T, tg target, body map[string]string) (*http.Response, string, map[string]any) {
	t.Helper()
	return call(t, "POST", tg.base+"/api/extension/token", body, "")
}

// pairDevice pairs b and returns its device token and device id.
func pairDevice(t *testing.T, tg target, session string, b browser) (token, deviceID string) {
	t.Helper()
	code := startPairing(t, tg, session, b)
	res, body, j := exchange(t, tg, map[string]string{"code": code, "verifier": b.verifier, "publicKey": b.publicKey, "redirect": b.redirect})
	token, _ = j["token"].(string)
	deviceID, _ = j["deviceId"].(string)
	if res.StatusCode != 200 || !strings.HasPrefix(token, "mld_") || deviceID == "" {
		t.Fatalf("token = %d %s", res.StatusCode, body)
	}
	return token, deviceID
}

func userID(t *testing.T, tg target, session string) string {
	t.Helper()
	_, body, j := call(t, "GET", tg.base+"/api/auth/get-session", nil, session)
	u, _ := j["user"].(map[string]any)
	id, _ := u["id"].(string)
	if id == "" {
		t.Fatalf("get-session %s", body)
	}
	return id
}

// me is a decoded GET /api/extension/me.
type me struct {
	Account struct {
		ID, Email, Name string
		SignIn          *struct {
			Password  bool     `json:"password"`
			Providers []string `json:"providers"`
		} `json:"signIn"`
		TwoFactor    *bool  `json:"twoFactor"`
		TwoFactorURL string `json:"twoFactorUrl"`
	} `json:"account"`
	Teams []struct {
		ID, Name, Role string
	} `json:"teams"`
	Device *struct {
		ID         string `json:"id"`
		Pending    bool   `json:"pending"`
		NewAccount bool   `json:"newAccount"`
	} `json:"device"`
	Recovered []struct {
		ID, DeviceID, Name, At string
	} `json:"recovered"`
	Epoch string `json:"epoch"`
}

func getMe(t *testing.T, tg target, token string) me {
	t.Helper()
	res, body, _ := call(t, "GET", tg.base+"/api/extension/me", nil, token)
	var m me
	if res.StatusCode != 200 || json.Unmarshal([]byte(body), &m) != nil || m.Recovered == nil || m.Teams == nil {
		t.Fatalf("me = %d %s", res.StatusCode, body)
	}
	return m
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// SCR-PAIR-CONNECT (US-SH1.3.1 AC1, AC9): sign in first and come back; then
// the browser's name, fingerprint, Allow and Deny, under a CSP whose
// form-action adds only the request's valid redirect origin.
func TestPairConnectPage(t *testing.T) {
	selfHostOnly(t, "the connect page's session cookie and CSP are the self-host server's own")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			b := newBrowser(extRedirect)
			page := tg.base + "/extension/connect?" + b.form().Encode()

			req, _ := http.NewRequest("GET", page, nil)
			res, _ := withSession(t, req, "")
			loc, _ := url.Parse(res.Header.Get("Location"))
			if res.StatusCode != 302 || loc == nil || loc.Path != "/auth/sign-in" {
				t.Fatalf("no session = %d Location %q", res.StatusCode, res.Header.Get("Location"))
			}
			next, _ := url.Parse(loc.Query().Get("next"))
			if next == nil || next.Path != "/extension/connect" || next.Query().Get("challenge") != b.challenge || next.Query().Get("publicKey") != b.publicKey {
				t.Fatalf("next = %q", loc.Query().Get("next"))
			}

			// Signed in just now: the page opens on Allow, no password (US-P116.1.3).
			req, _ = http.NewRequest("GET", page, nil)
			res, body := withSession(t, req, admin)
			if res.StatusCode != 200 || !strings.Contains(body, `id="allow">Allow</button>`) || strings.Contains(body, `name="password"`) {
				t.Fatalf("fresh session connect page = %d %s", res.StatusCode, body)
			}
			// A session signed in to an hour ago asks for the password again.
			exec(t, tg, `UPDATE session SET created_at = ? WHERE token = ?`, store.Stamp(time.Now().Add(-time.Hour)), hashHex(admin))

			req, _ = http.NewRequest("GET", page, nil)
			res, body = withSession(t, req, admin)
			// Step 1 (US-P116.1.3): the email and the password, no Allow yet.
			for _, want := range []string{"Chrome on test", `id="fingerprint">` + group(b.fingerprint) + "<", `id="continue">Continue</button>`,
				`name="step" value="signin"`, `type="password" name="password"`,
				`id="deny" role="button" href="` + extRedirect + `?error=denied"`, `/extension/connect/approve">`} {
				if !strings.Contains(body, want) {
					t.Fatalf("connect page = %d, no %q in %s", res.StatusCode, want, body)
				}
			}
			if strings.Contains(body, `id="allow"`) {
				t.Fatalf("Allow before the password: %s", body)
			}
			h := res.Header
			csp := h.Get("Content-Security-Policy")
			if res.StatusCode != 200 || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "no-referrer" ||
				!strings.Contains(csp, "default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self' https://abcdefghijklmnop.chromiumapp.org;") ||
				!strings.Contains(csp, "frame-ancestors 'none'") || h.Get("X-Frame-Options") != "DENY" {
				t.Fatalf("connect page headers = %d %v", res.StatusCode, h)
			}

			// The right password pairs nothing yet: the page comes back with a pass.
			step := b.form()
			step.Set("step", "signin")
			res, _ = approveOnce(t, tg, admin, step)
			loc, _ = url.Parse(res.Header.Get("Location"))
			if res.StatusCode != http.StatusSeeOther || loc == nil || loc.Path != "/extension/connect" ||
				loc.Query().Get("pass") == "" || loc.Query().Get("code") != "" {
				t.Fatalf("password step = %d Location %q", res.StatusCode, res.Header.Get("Location"))
			}
			// Step 2: Allow, and no password field.
			req, _ = http.NewRequest("GET", page+"&pass="+url.QueryEscape(loc.Query().Get("pass")), nil)
			res, body = withSession(t, req, admin)
			if res.StatusCode != 200 || !strings.Contains(body, `id="allow">Allow</button>`) ||
				!strings.Contains(body, `name="step" value="allow"`) || strings.Contains(body, `name="password"`) {
				t.Fatalf("Allow step = %d %s", res.StatusCode, body)
			}
			// Allow with a forged pass goes back to the password step.
			forged := b.form()
			forged.Del("password")
			forged.Set("step", "allow")
			forged.Set("pass", "9999999999.forged")
			res, _ = approveOnce(t, tg, admin, forged)
			loc, _ = url.Parse(res.Header.Get("Location"))
			if loc == nil || loc.Query().Get("error") != "expired" || loc.Query().Get("code") != "" {
				t.Fatalf("forged pass = %d Location %q", res.StatusCode, res.Header.Get("Location"))
			}

			bad := b.form()
			bad.Set("redirect", "https://evil.example.com/cb")
			req, _ = http.NewRequest("GET", tg.base+"/extension/connect?"+bad.Encode(), nil)
			res, body = withSession(t, req, admin)
			if res.StatusCode != 200 || !strings.Contains(body, "the redirect must be https on chromiumapp.org") || strings.Contains(body, `id="allow"`) ||
				!strings.Contains(res.Header.Get("Content-Security-Policy"), "form-action 'self'; ") {
				t.Fatalf("bad redirect page = %d %v %s", res.StatusCode, res.Header, body)
			}
		})
	}
}

// API-PAIR-APPROVE (AC2, AC3, AC8): the checks of startPairing, the device
// kind, the device.connect audit, the 5-browser limit and a 256-bit code.
func TestPairApprove(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			b := newBrowser(extRedirect)
			for _, redirect := range []string{"http://abcdefghijklmnop.chromiumapp.org/cb", "https://user@abcdefghijklmnop.chromiumapp.org/cb", "https://evil.example.com/cb", "not a url"} {
				f := b.form()
				f.Set("redirect", redirect)
				if res, body := approve(t, tg, admin, f); res.StatusCode != 400 || body != "Bad redirect" {
					t.Fatalf("redirect %q = %d %s", redirect, res.StatusCode, body)
				}
			}
			res, body := approve(t, tg, "", b.form())
			if q := sentBack(t, res, body, extRedirect); q.Get("error") != "signin" {
				t.Fatalf("no session: %v", q)
			}
			for _, c := range []struct{ key, value, msg string }{
				{"publicKey", base64.StdEncoding.EncodeToString(make([]byte, 31)), "the extension sent no usable key"},
				{"publicKey", strings.TrimRight(b.publicKey, "="), "the extension sent no usable key"},
				{"challenge", strings.Repeat("a", 42), "the PKCE challenge isn't valid"},
				{"challenge", strings.Repeat("a", 129), "the PKCE challenge isn't valid"},
				{"fingerprint", "AAAAAAAA", "the fingerprint doesn't match the key"},
			} {
				f := b.form()
				f.Set(c.key, c.value)
				res, body := approve(t, tg, admin, f)
				if got := refusedWith(t, res, body, extRedirect); got != c.msg {
					t.Fatalf("%s=%q: %q, want error %q", c.key, c.value, got, c.msg)
				}
			}

			f := b.form()
			f.Set("fingerprint", strings.ToLower(b.fingerprint))
			res, body = approve(t, tg, admin, f)
			code := sentBack(t, res, body, extRedirect).Get("code")
			if raw, err := base64.RawURLEncoding.DecodeString(code); err != nil || len(raw) < 16 {
				t.Fatalf("code %q has %d random bytes, want ≥ 16 (128 bit)", code, len(raw))
			}
			web := newBrowser(webRedirect(tg))
			webCode := startPairing(t, tg, admin, web)
			if webCode == code {
				t.Fatal("two pairings got one code")
			}
			if tg.st != nil {
				uid := userID(t, tg, admin)
				var kinds string
				rows, err := tg.st.DB.Query(tg.st.Rebind(`SELECT kind FROM vault_device WHERE user_id = ? ORDER BY created_at`), uid)
				if err != nil {
					t.Fatal(err)
				}
				for rows.Next() {
					var k string
					_ = rows.Scan(&k)
					kinds += k + " "
				}
				rows.Close()
				var audits int
				_ = tg.st.DB.QueryRow(tg.st.Rebind(`SELECT count(*) FROM vault_audit WHERE owner_kind = 'user' AND owner_id = ? AND actor_id = ? AND action = 'device.connect'`), uid, uid).Scan(&audits)
				if kinds != "extension web " || audits != 2 {
					t.Fatalf("kinds %q, %d device.connect audit lines", kinds, audits)
				}
			}
			for i := 0; i < 3; i++ {
				startPairing(t, tg, admin, newBrowser(extRedirect))
			}
			res, body = approve(t, tg, admin, newBrowser(extRedirect).form())
			if got := refusedWith(t, res, body, extRedirect); got != "an account keeps 5 browsers — revoke one first" {
				t.Fatalf("sixth browser: %q", got)
			}
		})
	}
}

// API-EXT-TOKEN (AC4): each refusal is a 400 with the original's message; the
// answer is {token:"mld_…", deviceId, account}.
func TestExtTokenErrors(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			b := newBrowser(extRedirect)
			code := startPairing(t, tg, admin, b)
			ok := map[string]string{"code": code, "verifier": b.verifier, "publicKey": b.publicKey, "redirect": b.redirect}
			with := func(k, v string) map[string]string {
				m := map[string]string{}
				for kk, vv := range ok {
					m[kk] = vv
				}
				m[k] = v
				return m
			}
			for _, c := range []struct {
				body map[string]string
				msg  string
			}{
				{map[string]string{}, "the pairing code or verifier is missing"},
				{with("verifier", ""), "the pairing code or verifier is missing"},
				{with("code", randomB64url(32)), "that pairing code isn't valid"},
				{with("verifier", randomB64url(32)), "the PKCE verifier doesn't match"},
				{with("publicKey", newBrowser(extRedirect).publicKey), "the key doesn't match the pairing"},
				{with("redirect", "https://other.chromiumapp.org/cb"), "the redirect doesn't match the pairing"},
			} {
				res, body, j := exchange(t, tg, c.body)
				wantError(t, c.msg, res, body, j, 400, c.msg)
			}
			res, body, j := exchange(t, tg, ok)
			account, _ := j["account"].(map[string]any)
			if tok, _ := j["token"].(string); res.StatusCode != 200 || !strings.HasPrefix(tok, "mld_") || j["deviceId"] == "" ||
				account["email"] != adminEmail || account["id"] != userID(t, tg, admin) {
				t.Fatalf("token = %d %s", res.StatusCode, body)
			}
			res, body, j = exchange(t, tg, ok)
			wantError(t, "used code", res, body, j, 400, "that pairing code was used already")

			late := newBrowser(extRedirect)
			lateCode := startPairing(t, tg, admin, late)
			exec(t, tg, `UPDATE vault_device_code SET expires_at = ? WHERE code_hash = ?`, store.Stamp(time.Now().Add(-time.Second)), hashHex(lateCode))
			res, body, j = exchange(t, tg, map[string]string{"code": lateCode, "verifier": late.verifier})
			wantError(t, "expired code", res, body, j, 400, "the pairing code expired — connect again")

			gone := newBrowser(extRedirect)
			goneCode := startPairing(t, tg, admin, gone)
			exec(t, tg, `UPDATE vault_device SET revoked_at = ? WHERE public_key = ?`, store.Now(), gone.publicKey)
			res, body, j = exchange(t, tg, map[string]string{"code": goneCode, "verifier": gone.verifier})
			wantError(t, "revoked browser", res, body, j, 400, "that browser was revoked")
		})
	}
}

func hashHex(s string) string {
	d := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", d[:])
}

// API-EXT-TOKEN (AC8): 10 failures a minute per client IP, then 429.
func TestExtTokenLimit(t *testing.T) {
	selfHostOnly(t, "the original has no limit on API-EXT-TOKEN")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			b := newBrowser(extRedirect)
			code := startPairing(t, tg, admin, b)
			for i := 1; i <= 10; i++ {
				res, body, j := exchange(t, tg, map[string]string{"code": randomB64url(32), "verifier": b.verifier})
				wantError(t, fmt.Sprintf("try %d", i), res, body, j, 400, "that pairing code isn't valid")
			}
			res, body, j := exchange(t, tg, map[string]string{"code": code, "verifier": b.verifier})
			wantError(t, "try 11", res, body, j, 429, "too many tries: wait a minute")
			if res.Header.Get("Retry-After") != "60" {
				t.Fatalf("Retry-After %q", res.Header.Get("Retry-After"))
			}
		})
	}
}

// The whole pairing with a fake client (AC4, AC5): connect page → Allow →
// token → API-EXT-ME; each use pushes the token to 90 days; a revoked or
// expired token gets 401 "sign in first".
func TestPairFullChain(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			b := newBrowser(extRedirect)
			token, deviceID := pairDevice(t, tg, admin, b)
			m := getMe(t, tg, token)
			if m.Device == nil || m.Device.ID != deviceID || m.Account.Email != adminEmail {
				t.Fatalf("me = %+v", m)
			}
			st := needStore(t, tg)
			hash := hashHex(token)
			exec(t, tg, `UPDATE vault_device SET token_expires_at = ? WHERE token_hash = ?`, store.Stamp(time.Now().Add(time.Hour)), hash)
			before := time.Now()
			getMe(t, tg, token)
			var raw any
			if err := st.DB.QueryRowContext(context.Background(), st.Rebind(`SELECT token_expires_at FROM vault_device WHERE token_hash = ?`), hash).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			exp, err := time.Parse(store.TimeLayout, store.TimeText(raw))
			want := before.Add(90 * 24 * time.Hour)
			if err != nil || exp.Before(want.Add(-time.Second)) || exp.After(want.Add(time.Minute)) {
				t.Fatalf("token_expires_at %v, want about %v", exp, want)
			}

			exec(t, tg, `UPDATE vault_device SET token_expires_at = ? WHERE token_hash = ?`, store.Stamp(time.Now().Add(-time.Second)), hash)
			res, body, j := call(t, "GET", tg.base+"/api/extension/me", nil, token)
			wantError(t, "expired token", res, body, j, 401, "sign in first")
			exec(t, tg, `UPDATE vault_device SET token_expires_at = ?, revoked_at = ? WHERE token_hash = ?`, store.Stamp(time.Now().Add(time.Hour)), store.Now(), hash)
			res, body, j = call(t, "GET", tg.base+"/api/extension/me", nil, token)
			wantError(t, "revoked token", res, body, j, 401, "sign in first")
			res, body, j = call(t, "GET", tg.base+"/api/extension/me", nil, "mld_unknown")
			wantError(t, "unknown token", res, body, j, 401, "sign in first")
		})
	}
}

// API-EXT-ME (AC6): pending, newAccount (an empty account, a team key only,
// a device key only, a personal key, a keyring), signIn and recovered.
func TestExtMe(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			a, aID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			w, wID := pairDevice(t, tg, admin, newBrowser(webRedirect(tg)))
			state := func(token string) (pending, newAccount bool) {
				t.Helper()
				m := getMe(t, tg, token)
				return m.Device.Pending, m.Device.NewAccount
			}

			m := getMe(t, tg, a)
			if m.Account.ID != uid || m.Account.Email != adminEmail || m.Account.SignIn == nil || !m.Account.SignIn.Password ||
				m.Account.SignIn.Providers == nil || len(m.Account.SignIn.Providers) != 0 || len(m.Teams) != 0 {
				t.Fatalf("me = %+v", m)
			}
			if p, n := state(a); !p || !n {
				t.Fatalf("empty account, extension: pending %v newAccount %v, want true true", p, n)
			}
			if p, n := state(w); !p || n {
				t.Fatalf("empty account, web vault: pending %v newAccount %v, want true false", p, n)
			}

			team := newUUID()
			exec(t, tg, `INSERT INTO team (id, name, slug) VALUES (?, 'Ops', 'ops')`, team)
			exec(t, tg, `INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, 'owner')`, team, uid)
			exec(t, tg, `INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key) VALUES ('team', ?, ?, 1, 'wrapped')`, team, uid)
			if p, n := state(a); !p || !n {
				t.Fatalf("team key only: pending %v newAccount %v, want true true", p, n)
			}
			if m := getMe(t, tg, a); len(m.Teams) != 1 || m.Teams[0].ID != team || m.Teams[0].Name != "Ops" || m.Teams[0].Role != "owner" {
				t.Fatalf("teams = %+v", m.Teams)
			}
			exec(t, tg, `INSERT INTO vault_device_key (owner_kind, owner_id, device_id, key_version, wrapped_key) VALUES ('user', ?, ?, 1, 'wrapped')`, uid, wID)
			if p, n := state(a); !p || n {
				t.Fatalf("a device key only: pending %v newAccount %v, want true false", p, n)
			}
			exec(t, tg, `DELETE FROM vault_device_key WHERE device_id = ?`, wID)
			exec(t, tg, `INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key) VALUES ('user', ?, ?, 1, 'wrapped')`, uid, uid)
			if p, n := state(a); !p || n {
				t.Fatalf("a personal key: pending %v newAccount %v, want true false", p, n)
			}

			// recovered: never told to a waiting browser.
			for _, r := range []struct {
				device string
				ago    time.Duration
			}{{wID, time.Hour}, {aID, 2 * time.Hour}, {wID, 8 * 24 * time.Hour}} {
				exec(t, tg, `INSERT INTO vault_audit (id, owner_kind, owner_id, actor_id, action, target_device_id, at) VALUES (?, 'user', ?, ?, 'device.recover', ?, ?)`,
					newUUID(), uid, uid, r.device, store.Stamp(time.Now().Add(-r.ago)))
			}
			if m := getMe(t, tg, a); len(m.Recovered) != 0 {
				t.Fatalf("recovered told to a waiting browser: %+v", m.Recovered)
			}

			exec(t, tg, `INSERT INTO vault_keyring (user_id, public_key, wrapped_private_key, salt, iterations, version) VALUES (?, 'pk', 'wrapped', 'salt', 600000, 1)`, uid)
			if p, n := state(a); p || n {
				t.Fatalf("keyring: pending %v newAccount %v, want false false", p, n)
			}
			if m := getMe(t, tg, a); len(m.Recovered) != 1 || m.Recovered[0].DeviceID != wID || m.Recovered[0].Name != "Chrome on test" || m.Recovered[0].ID == "" || m.Recovered[0].At == "" {
				t.Fatalf("recovered for a = %+v", m.Recovered)
			}
			if m := getMe(t, tg, w); len(m.Recovered) != 1 || m.Recovered[0].DeviceID != aID {
				t.Fatalf("recovered for w = %+v", m.Recovered)
			}
			app := getMe(t, tg, admin)
			if app.Device != nil || len(app.Recovered) != 2 || app.Recovered[0].DeviceID != wID {
				t.Fatalf("me by session = %+v", app)
			}
			for i := 0; i < 12; i++ {
				exec(t, tg, `INSERT INTO vault_audit (id, owner_kind, owner_id, actor_id, action, target_device_id, at) VALUES (?, 'user', ?, ?, 'device.recover', ?, ?)`,
					newUUID(), uid, uid, wID, store.Stamp(time.Now().Add(-time.Minute)))
			}
			if app := getMe(t, tg, admin); len(app.Recovered) != 10 {
				t.Fatalf("recovered has %d lines, want at most 10", len(app.Recovered))
			}
		})
	}
}

// API-EXT-ME (AC10): the server's epoch, which `vault-server new-epoch`
// changes. Not in the original protocol.
func TestExtMeEpoch(t *testing.T) {
	selfHostOnly(t, "the epoch is the self-host server's own (P115)")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			token, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			first := getMe(t, tg, token).Epoch
			if first == "" || getMe(t, tg, admin).Epoch != first {
				t.Fatalf("epoch %q", first)
			}
			st := needStore(t, tg)
			next, err := st.NewEpoch(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got := getMe(t, tg, token).Epoch; got != next || got == first {
				t.Fatalf("epoch after new-epoch = %q, want %q", got, next)
			}
		})
	}
}
