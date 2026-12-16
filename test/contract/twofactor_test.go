// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// appCode is the code an authenticator app shows now for key (RFC 6238).
func appCode(t *testing.T, key string) string {
	t.Helper()
	raw, err := base32.StdEncoding.DecodeString(key)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha1.New, raw)
	_ = binary.Write(mac, binary.BigEndian, uint64(time.Now().Unix()/30))
	sum := mac.Sum(nil)
	n := binary.BigEndian.Uint32(sum[sum[19]&15:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000)
}

// twoFactorPage gets SCR-AUTH-TWO-FACTOR, or posts one of its forms.
func twoFactorPage(t *testing.T, tg target, token string, form url.Values) (int, string) {
	t.Helper()
	method := "GET"
	if form != nil {
		method = "POST"
	}
	req, err := http.NewRequest(method, tg.base+"/auth/two-factor", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(body)
}

var (
	setupKeyRE   = regexp.MustCompile(`name="secret" value="([A-Z2-7]{32})"`)
	backupCodeRE = regexp.MustCompile(`[A-Z2-7]{4}(-[A-Z2-7]{4}){3}`)
)

// SCR-AUTH-TWO-FACTOR (US-P122.3.1 AC1, AC2): the password, then the QR code
// and the key, then the first code; the backup codes are shown once.
func TestTwoFactorPage(t *testing.T) {
	selfHostOnly(t, "the two-factor page is the self-hosted server's")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			tok := setup(t, tg)
			if status, _ := twoFactorPage(t, tg, "", nil); status != http.StatusFound {
				t.Fatalf("page without a session = %d, want the sign-in page", status)
			}
			if status, body := twoFactorPage(t, tg, tok, nil); status != 200 || !strings.Contains(body, "Two-step verification is off") || strings.Contains(body, "<svg") {
				t.Fatalf("page = %d %s", status, body)
			}
			status, body := twoFactorPage(t, tg, tok, url.Values{"step": {"setup"}, "password": {"not the password"}})
			if status != 403 || strings.Contains(body, "<svg") || setupKeyRE.MatchString(body) {
				t.Fatalf("setup with a wrong password = %d %s", status, body)
			}
			status, body = twoFactorPage(t, tg, tok, url.Values{"step": {"setup"}, "password": {adminPassword}})
			m := setupKeyRE.FindStringSubmatch(body)
			if status != 200 || m == nil || !strings.Contains(body, `<svg id="qr"`) {
				t.Fatalf("setup = %d %s", status, body)
			}
			key := m[1]
			if !strings.Contains(body, `<code id="key">`+key[:4]+" "+key[4:8]+" ") {
				t.Errorf("the page doesn't show the key as text: %s", body)
			}

			wrong := "000000"
			if appCode(t, key) == wrong {
				wrong = "111111"
			}
			status, body = twoFactorPage(t, tg, tok, url.Values{"step": {"enable"}, "secret": {key}, "code": {wrong}})
			if status != 403 || !strings.Contains(body, `<svg id="qr"`) || backupCodeRE.MatchString(body) {
				t.Fatalf("wrong code = %d %s", status, body)
			}
			if _, body := twoFactorPage(t, tg, tok, nil); !strings.Contains(body, "Two-step verification is off") || strings.Contains(body, key) {
				t.Fatalf("page after a wrong code = %s", body)
			}

			status, body = twoFactorPage(t, tg, tok, url.Values{"step": {"enable"}, "secret": {key}, "code": {appCode(t, key)}})
			if codes := backupCodeRE.FindAllString(body, -1); status != 200 || len(codes) != 10 {
				t.Fatalf("enable = %d, %d backup codes: %s", status, len(codes), body)
			}
			status, body = twoFactorPage(t, tg, tok, nil)
			if status != 200 || !strings.Contains(body, "Two-step verification is on") || backupCodeRE.MatchString(body) || strings.Contains(body, key) {
				t.Fatalf("page once on = %d %s", status, body)
			}
		})
	}
}

// API-EXT-ME (US-P122.3.3 AC2, AC4): the account's two-step verification, on
// only after the first right code, and the page that turns it on.
func TestExtMeTwoFactor(t *testing.T) {
	selfHostOnly(t, "the two-factor page is the self-hosted server's")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			tok := setup(t, tg)
			device, _ := pairDevice(t, tg, tok, newBrowser(extRedirect))
			want := func(when string, on bool) {
				t.Helper()
				for who, token := range map[string]string{"browser": device, "session": tok} {
					acc := getMe(t, tg, token).Account
					if acc.TwoFactor == nil || *acc.TwoFactor != on {
						t.Fatalf("%s, %s: account = %+v, want twoFactor %v", when, who, acc, on)
					}
					if !strings.HasSuffix(acc.TwoFactorURL, "/auth/two-factor") ||
						(tg.st != nil && acc.TwoFactorURL != "http://localhost:8080/auth/two-factor") {
						t.Fatalf("%s, %s: twoFactorUrl = %q, want /auth/two-factor on PUBLIC_URL", when, who, acc.TwoFactorURL)
					}
				}
			}
			step := func(in map[string]string) map[string]any {
				t.Helper()
				res, body, j := call(t, "POST", tg.base+"/auth/two-factor", in, tok)
				if res.StatusCode != 200 {
					t.Fatalf("%s = %d %s", in["step"], res.StatusCode, body)
				}
				return j
			}

			want("never set up", false)
			key, _ := step(map[string]string{"step": "setup", "password": adminPassword})["secret"].(string)
			want("waiting for the first code", false)
			step(map[string]string{"step": "enable", "secret": key, "code": appCode(t, key)})
			want("turned on", true)
			step(map[string]string{"step": "disable", "password": adminPassword})
			want("turned off", false)
		})
	}
}

// API-AUTH-TWO-FACTOR (US-P122.3.1 AC1, AC2, AC3), in JSON.
func TestTwoFactorAPI(t *testing.T) {
	selfHostOnly(t, "the two-factor endpoint is the self-hosted server's")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			tok := setup(t, tg)
			step := func(token string, in map[string]string) (*http.Response, string, map[string]any) {
				t.Helper()
				return call(t, "POST", tg.base+"/auth/two-factor", in, token)
			}
			codesOf := func(what string, res *http.Response, body string, j map[string]any) []any {
				t.Helper()
				codes, _ := j["backupCodes"].([]any)
				if res.StatusCode != 200 || len(codes) != 10 {
					t.Fatalf("%s = %d %s", what, res.StatusCode, body)
				}
				return codes
			}

			res, body, j := step("", map[string]string{"step": "setup", "password": adminPassword})
			wantError(t, "no session", res, body, j, 401, "sign in first")
			res, body, j = step(tok, map[string]string{"step": "other"})
			wantError(t, "unknown step", res, body, j, 400, "step must be setup, enable, disable or backup-codes")
			res, body, j = step(tok, map[string]string{"step": "disable", "password": adminPassword})
			wantError(t, "off while off", res, body, j, 409, "two-step verification is off")
			res, body, j = step(tok, map[string]string{"step": "enable", "code": "123456"})
			wantError(t, "a code without a setup", res, body, j, 410, "that setup has expired: start again")

			res, body, j = step(tok, map[string]string{"step": "setup", "password": adminPassword})
			key, _ := j["secret"].(string)
			if uri, _ := j["uri"].(string); res.StatusCode != 200 || len(key) != 32 || !strings.HasPrefix(uri, "otpauth://totp/") {
				t.Fatalf("setup = %d %s", res.StatusCode, body)
			}
			res, body, j = step(tok, map[string]string{"step": "enable", "secret": key, "code": appCode(t, key)})
			old := codesOf("enable", res, body, j)
			res, body, j = step(tok, map[string]string{"step": "setup", "password": adminPassword})
			wantError(t, "a setup while on", res, body, j, 409, "two-step verification is already on")

			res, body, j = step(tok, map[string]string{"step": "backup-codes", "password": "not the password"})
			wantError(t, "new codes with a wrong password", res, body, j, 403, "that password isn't right")
			res, body, j = step(tok, map[string]string{"step": "backup-codes", "password": adminPassword})
			fresh := codesOf("new codes", res, body, j)
			for _, c := range fresh {
				for _, o := range old {
					if c == o {
						t.Fatalf("an old backup code came back: %v", c)
					}
				}
			}
			if tg.st != nil {
				if n := count(t, tg, `SELECT count(*) FROM two_factor_backup_code`); n != 10 {
					t.Fatalf("%d backup codes stored, want only the 10 new ones", n)
				}
			}

			res, body, j = step(tok, map[string]string{"step": "disable", "password": "not the password"})
			wantError(t, "off with a wrong password", res, body, j, 403, "that password isn't right")
			if res, body, j = step(tok, map[string]string{"step": "disable", "password": adminPassword}); res.StatusCode != 200 || j["ok"] != true {
				t.Fatalf("off = %d %s", res.StatusCode, body)
			}
			res, body, j = step(tok, map[string]string{"step": "backup-codes", "password": adminPassword})
			wantError(t, "new codes once off", res, body, j, 409, "two-step verification is off")
		})
	}
}
