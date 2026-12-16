// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/melaio/vault-server/internal/store"
)

// US-P129.1.1: signing in inside the extension.

// extBody is b's body for API-EXT-SIGNIN and API-EXT-SIGNIN-CODE, with the
// key, value pairs of kv.
func extBody(b browser, kv ...string) map[string]string {
	m := map[string]string{"name": "Chrome on test", "publicKey": b.publicKey, "fingerprint": b.fingerprint}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

func extSignIn(t *testing.T, tg target, b browser, email, password string) (*http.Response, string, map[string]any) {
	t.Helper()
	return call(t, "POST", tg.base+"/api/extension/sign-in", extBody(b, "email", email, "password", password), "")
}

func extCode(t *testing.T, tg target, b browser, step, code string) (*http.Response, string, map[string]any) {
	t.Helper()
	return call(t, "POST", tg.base+"/api/extension/sign-in/code", extBody(b, "step", step, "code", code), "")
}

// wantCode checks a refusal of the extension's sign-in: {"error", "code"}.
func wantCode(t *testing.T, what string, res *http.Response, body string, j map[string]any, status int, code string) {
	t.Helper()
	if msg, _ := j["error"].(string); res.StatusCode != status || j["code"] != code || msg == "" {
		t.Fatalf("%s = %d %s, want %d code %q", what, res.StatusCode, body, status, code)
	}
	if retry := res.Header.Get("Retry-After"); status == http.StatusTooManyRequests && retry != "900" {
		t.Fatalf("%s: Retry-After %q", what, retry)
	}
}

// wantToken checks a sign-in that went through and returns its device token.
func wantToken(t *testing.T, tg target, what string, res *http.Response, body string, j map[string]any) string {
	t.Helper()
	token, _ := j["token"].(string)
	deviceID, _ := j["deviceId"].(string)
	account, _ := j["account"].(map[string]any)
	if res.StatusCode != 200 || !strings.HasPrefix(token, "mld_") || deviceID == "" || account["email"] != adminEmail {
		t.Fatalf("%s = %d %s, want a device token", what, res.StatusCode, body)
	}
	if len(res.Cookies()) != 0 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%s: headers %v", what, res.Header)
	}
	if m := getMe(t, tg, token); m.Device == nil || m.Device.ID != deviceID || m.Account.Email != adminEmail {
		t.Fatalf("%s: me = %+v", what, m)
	}
	return token
}

func deviceCount(t *testing.T, tg target) int {
	t.Helper()
	return count(t, tg, `SELECT count(*) FROM vault_device`)
}

// API-EXT-SIGNIN-INFO, API-EXT-SIGNIN (AC1, AC2, AC8): the password alone gives
// a device token while two-step verification is off, and no session.
func TestExtSignIn(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			needStore(t, tg)
			setup(t, tg)
			res, body, j := call(t, "GET", tg.base+"/api/extension/sign-in", nil, "")
			if res.StatusCode != 200 || j["password"] != true {
				t.Fatalf("GET sign-in = %d %s", res.StatusCode, body)
			}
			sessions := count(t, tg, `SELECT count(*) FROM session`)
			res, body, j = extSignIn(t, tg, newBrowser(extRedirect), " "+strings.ToUpper(adminEmail)+" ", adminPassword)
			token := wantToken(t, tg, "the right password", res, body, j)
			if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE action = 'device.connect'`); n != 1 {
				t.Fatalf("%d device.connect audit lines, want 1", n)
			}
			if n := count(t, tg, `SELECT count(*) FROM vault_device WHERE kind = 'extension' AND name = 'Chrome on test'`); n != 1 {
				t.Fatalf("%d devices, want 1", n)
			}
			if n := count(t, tg, `SELECT count(*) FROM session`); n != sessions {
				t.Fatalf("%d sessions, want %d", n, sessions)
			}
			if logs := tg.logs(); strings.Contains(logs, adminPassword) || strings.Contains(logs, token) {
				t.Fatal("the log has the password or the token")
			}
		})
	}
}

// API-EXT-SIGNIN-CODE (AC3, AC4, AC8): with two-step verification on, only a
// right code, from the browser that sent the password, adds the device.
func TestExtSignInCode(t *testing.T) {
	selfHostOnly(t, "two-step verification is turned on through the self-host server's own page")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			key, codes := turnOnTwoFactor(t, tg, setup(t, tg))
			sessions := count(t, tg, `SELECT count(*) FROM session`)
			b := newBrowser(extRedirect)
			begin := func() string {
				t.Helper()
				res, body, j := extSignIn(t, tg, b, adminEmail, adminPassword)
				step, _ := j["step"].(string)
				if res.StatusCode != 200 || step == "" || j["token"] != nil || len(res.Cookies()) != 0 {
					t.Fatalf("the right password = %d %s, want a step", res.StatusCode, body)
				}
				return step
			}
			step := begin()
			res, body, j := extCode(t, tg, b, step, wrongAppCode(t, key))
			wantCode(t, "a wrong code", res, body, j, 401, "bad-code")
			res, body, j = extCode(t, tg, newBrowser(extRedirect), step, codes[0])
			wantCode(t, "another browser's key", res, body, j, 410, "step-over")
			res, body, j = call(t, "POST", tg.base+"/auth/sign-in/code", map[string]string{"id": step, "code": codes[0]}, "")
			wantError(t, "the step on the web page", res, body, j, 410, "that sign-in has expired: sign in again")
			if n := deviceCount(t, tg); n != 0 {
				t.Fatalf("%d devices before a right code", n)
			}
			res, body, j = extCode(t, tg, b, step, codes[0])
			token := wantToken(t, tg, "a backup code", res, body, j)
			res, body, j = extCode(t, tg, b, step, codes[1])
			wantCode(t, "the same step again", res, body, j, 410, "step-over")
			if n := deviceCount(t, tg); n != 1 {
				t.Fatalf("%d devices after one sign-in", n)
			}
			res, body, j = extCode(t, tg, b, begin(), freshAppCode(t, tg, key))
			wantToken(t, tg, "the app's code", res, body, j)
			if n := count(t, tg, `SELECT count(*) FROM session`); n != sessions {
				t.Fatalf("%d sessions, want %d", n, sessions)
			}
			logs := tg.logs()
			for what, secret := range map[string]string{"password": adminPassword, "step": step, "code": codes[0], "token": token} {
				if strings.Contains(logs, secret) {
					t.Fatalf("the log has the %s", what)
				}
			}

			// The fifth wrong code ends the step; the password is then blocked.
			step = begin()
			for range 4 {
				res, body, j = extCode(t, tg, b, step, wrongAppCode(t, key))
				wantCode(t, "a wrong code", res, body, j, 401, "bad-code")
			}
			res, body, j = extCode(t, tg, b, step, wrongAppCode(t, key))
			wantCode(t, "the fifth wrong code", res, body, j, 410, "step-over")
			res, body, j = extSignIn(t, tg, b, adminEmail, adminPassword)
			wantCode(t, "the password after that", res, body, j, 429, "too-many")
		})
	}
}

// API-EXT-SIGNIN (AC5, AC7): every account the password doesn't open answers
// the same; a waiting account and a full one add no device.
func TestExtSignInRefusals(t *testing.T) {
	selfHostOnly(t, "locked and waiting accounts are the self-host server's own")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			setup(t, tg)
			b := newBrowser(extRedirect)
			for range 5 {
				res, body, j := extSignIn(t, tg, newBrowser(extRedirect), adminEmail, adminPassword)
				wantToken(t, tg, "a browser within the limit", res, body, j)
			}
			res, body, j := extSignIn(t, tg, b, adminEmail, adminPassword)
			wantCode(t, "the sixth browser", res, body, j, 409, "device-limit")

			exec(t, tg, `UPDATE "user" SET pending_at = ?`, store.Now())
			res, body, j = extSignIn(t, tg, b, adminEmail, adminPassword)
			wantCode(t, "a waiting account", res, body, j, 403, "pending")
			exec(t, tg, `UPDATE "user" SET pending_at = NULL`)

			res, want, j := extSignIn(t, tg, b, adminEmail, "not the password")
			wantCode(t, "a wrong password", res, want, j, 401, "bad-credentials")
			same := func(what, email string) {
				t.Helper()
				res, body, j := extSignIn(t, tg, b, email, adminPassword)
				wantCode(t, what, res, body, j, 401, "bad-credentials")
				if body != want {
					t.Fatalf("%s answers %s, a wrong password %s", what, body, want)
				}
			}
			same("an unknown email", "nobody@example.com")
			exec(t, tg, `UPDATE "user" SET disabled_at = ?`, store.Now())
			same("a locked account", adminEmail)
			exec(t, tg, `UPDATE "user" SET disabled_at = NULL`)
			exec(t, tg, `UPDATE account SET password = NULL`)
			same("an account without a password", adminEmail)

			if n := deviceCount(t, tg); n != 5 {
				t.Fatalf("%d devices, want the first 5", n)
			}
		})
	}
}

// API-EXT-SIGNIN (AC6): failures count together with the web sign-in page's.
func TestExtSignInLimit(t *testing.T) {
	selfHostOnly(t, "the web sign-in page is the self-host server's own")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			setup(t, tg)
			b := newBrowser(extRedirect)
			for range 5 {
				res, body, j := extSignIn(t, tg, b, adminEmail, "not the password")
				wantCode(t, "a wrong password", res, body, j, 401, "bad-credentials")
			}
			res, body, j := extSignIn(t, tg, b, adminEmail, adminPassword)
			wantCode(t, "the right password after five wrong ones", res, body, j, 429, "too-many")
			res, body, j = signInWith(t, tg, adminEmail, adminPassword)
			wantError(t, "the web page after that", res, body, j, 429, "too many failed attempts: try again in 15 minutes")

			const other = "nobody@example.com"
			for range 5 {
				if res, body, _ := signInWith(t, tg, other, "not the password"); res.StatusCode != 401 {
					t.Fatalf("web sign-in = %d %s", res.StatusCode, body)
				}
			}
			res, body, j = extSignIn(t, tg, b, other, "not the password")
			wantCode(t, "the extension after five failures on the web page", res, body, j, 429, "too-many")
		})
	}
}

// API-EXT-SIGNIN: a malformed request is a 400 and isn't a failed sign-in.
func TestExtSignInBadRequest(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			setup(t, tg)
			b := newBrowser(extRedirect)
			for _, c := range [][2]string{
				{"email", ""}, {"password", ""}, {"publicKey", ""}, {"fingerprint", ""},
				{"publicKey", base64.StdEncoding.EncodeToString(make([]byte, 31))}, {"fingerprint", "AAAAAAAA"},
			} {
				body := extBody(b, "email", adminEmail, "password", adminPassword, c[0], c[1])
				res, text, j := call(t, "POST", tg.base+"/api/extension/sign-in", body, "")
				wantCode(t, c[0]+"="+c[1], res, text, j, 400, "bad-request")
			}
			res, text, j := extCode(t, tg, b, "", "123456")
			wantCode(t, "no step", res, text, j, 400, "bad-request")
			form := url.Values{}
			for k, v := range extBody(b, "email", adminEmail, "password", adminPassword) {
				form.Set(k, v)
			}
			if res, text := formPost(t, tg, "/api/extension/sign-in", form); res.StatusCode != 400 || !strings.Contains(text, `"code":"bad-request"`) {
				t.Fatalf("a form = %d %s", res.StatusCode, text)
			}
			res, text, j = extSignIn(t, tg, b, adminEmail, adminPassword)
			wantToken(t, tg, "a good request after those", res, text, j)
		})
	}
}

// EXTENSION_IDS holds for API-EXT-SIGNIN too, by the Origin of the request.
func TestExtSignInExtensionIDs(t *testing.T) {
	ours := strings.Repeat("a", 32)
	for _, tg := range targetsWith(t, map[string]string{"EXTENSION_IDS": ours}) {
		t.Run(tg.name, func(t *testing.T) {
			setup(t, tg)
			send := func(id string) (*http.Response, string, map[string]any) {
				t.Helper()
				body := asJSON(extBody(newBrowser(extRedirect), "email", adminEmail, "password", adminPassword))
				return callWith(t, "POST", tg.base+"/api/extension/sign-in", body, "", map[string]string{"Origin": "chrome-extension://" + id})
			}
			res, body, j := send(strings.Repeat("b", 32))
			wantCode(t, "another extension", res, body, j, 400, "bad-request")
			res, body, j = send(ours)
			wantToken(t, tg, "the listed extension", res, body, j)
		})
	}
}
