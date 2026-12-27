// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"net/http/httptest"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// US-SH3.3.1 AC1.
func TestSignupMode(t *testing.T) {
	for _, c := range []struct {
		mode, open, want string
		bad              bool
	}{
		{"", "", SignupInvite, false},
		{"invite", "false", SignupInvite, false},
		{"approve", "", SignupApprove, false},
		{" OPEN ", "", SignupOpen, false},
		{"", "true", SignupOpen, false},
		{"open", "true", SignupOpen, false},
		{"approve", "true", "", true},
		{"invite", "true", "", true},
		{"maybe", "", "", true},
		{"", "yes", "", true},
	} {
		got, err := Load(env(map[string]string{"SIGNUP_MODE": c.mode, "OPEN_SIGNUP": c.open}))
		if c.bad {
			if err == nil {
				t.Errorf("SIGNUP_MODE=%q OPEN_SIGNUP=%q accepted", c.mode, c.open)
			}
			continue
		}
		if err != nil || got.SignupMode != c.want || got.OpenSignup != (c.want == SignupOpen) || got.SelfSignup() != (c.want != SignupInvite) {
			t.Errorf("SIGNUP_MODE=%q OPEN_SIGNUP=%q = %+v, %v", c.mode, c.open, got, err)
		}
	}
}

// ORG_NAME names the organization; surrounding space is dropped.
func TestOrgName(t *testing.T) {
	c, err := Load(env(map[string]string{"ORG_NAME": "  Acme Corp  "}))
	if err != nil || c.OrgName != "Acme Corp" {
		t.Fatalf("ORG_NAME: %+v, %v", c, err)
	}
	if c, _ := Load(env(nil)); c.OrgName != "" {
		t.Fatalf("ORG_NAME default = %q", c.OrgName)
	}
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.ListenAddr != ":8080" || c.DatabaseURL != "sqlite:///data/vault.db" || c.WebDir != "web/dist" {
		t.Fatalf("defaults: %+v", c)
	}
	if c.Origin() != "http://localhost:8080" || c.SecureCookies() || len(c.TrustProxy) != 0 {
		t.Fatalf("public url defaults: %s secure=%v trust=%v", c.Origin(), c.SecureCookies(), c.TrustProxy)
	}
}

// Every FEATURE_* setting is on when unset and takes the usual spellings.
func TestFeatures(t *testing.T) {
	read := map[string]func(*Config) bool{
		"FEATURE_SSH_SYNC":          func(c *Config) bool { return c.Features.SSHSync },
		"FEATURE_DB_SYNC":           func(c *Config) bool { return c.Features.DBSync },
		"FEATURE_TEAMS":             func(c *Config) bool { return c.Features.Teams },
		"FEATURE_SHARE_LINKS":       func(c *Config) bool { return c.Features.ShareLinks },
		"FEATURE_EXTENSION_PAIRING": func(c *Config) bool { return c.Features.ExtensionPairing },
	}
	for key := range read {
		for _, c := range []struct {
			value string
			want  bool
		}{
			{"", true}, {"true", true}, {"1", true}, {" YES ", true}, {"on", true},
			{"false", false}, {"0", false}, {"False", false}, {"no", false}, {"Off", false},
		} {
			cfg, err := Load(env(map[string]string{key: c.value}))
			if err != nil {
				t.Errorf("%s=%q: %v", key, c.value, err)
				continue
			}
			for other, on := range read {
				want := true
				if other == key {
					want = c.want
				}
				if on(cfg) != want {
					t.Errorf("%s=%q gives %s = %v", key, c.value, other, !want)
				}
			}
		}
		if _, err := Load(env(map[string]string{key: "maybe"})); err == nil {
			t.Errorf("%s=maybe accepted", key)
		}
	}
}

func TestPublicURL(t *testing.T) {
	c, err := Load(env(map[string]string{"PUBLIC_URL": "https://vault.example.com/"}))
	if err != nil {
		t.Fatal(err)
	}
	if !c.SecureCookies() {
		t.Error("https PUBLIC_URL must give Secure cookies")
	}
	if got := c.URL("/app/sign-in?x=1"); got != "https://vault.example.com/app/sign-in?x=1" {
		t.Errorf("URL = %q", got)
	}
	for _, bad := range []string{"vault.example.com", "ftp://x", "https://u:p@x", "https://x/?a=1", "https://"} {
		if _, err := Load(env(map[string]string{"PUBLIC_URL": bad})); err == nil {
			t.Errorf("PUBLIC_URL %q accepted", bad)
		}
	}
}

func TestTrustProxyParse(t *testing.T) {
	c, err := Load(env(map[string]string{"TRUST_PROXY": "10.0.0.1, 172.16.0.0/12,::1"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.TrustProxy) != 3 {
		t.Fatalf("TrustProxy = %v", c.TrustProxy)
	}
	if _, err := Load(env(map[string]string{"TRUST_PROXY": "proxy.local"})); err == nil {
		t.Error("a host name must be refused")
	}
}

func TestOpenSignup(t *testing.T) {
	// Unset or false leaves SIGNUP_MODE alone; true is the older form of
	// SIGNUP_MODE=open and opens sign-up on its own.
	for v, want := range map[string]bool{"": false, "false": false} {
		c, err := Load(env(map[string]string{"SIGNUP_MODE": "invite", "OPEN_SIGNUP": v}))
		if err != nil || c.OpenSignup != want {
			t.Errorf("OPEN_SIGNUP=%q: %v, %v", v, c, err)
		}
	}
	for _, v := range []string{"true", "TRUE", "1"} {
		c, err := Load(env(map[string]string{"OPEN_SIGNUP": v}))
		if err != nil || !c.OpenSignup {
			t.Errorf("OPEN_SIGNUP=%q: %v, %v", v, c, err)
		}
	}
	if _, err := Load(env(map[string]string{"OPEN_SIGNUP": "yes"})); err == nil {
		t.Error("OPEN_SIGNUP=yes accepted")
	}
}

func TestClientIPAndScheme(t *testing.T) {
	trusting, _ := Load(env(map[string]string{"TRUST_PROXY": "10.0.0.1,172.16.0.0/12"}))
	none, _ := Load(env(nil))
	cases := []struct {
		name   string
		cfg    *Config
		remote string
		xff    string
		real   string
		proto  string
		ip     string
		scheme string
	}{
		{"no proxy configured: header ignored", none, "203.0.113.9:4000", "198.51.100.1", "", "https", "203.0.113.9", "http"},
		{"untrusted peer: header ignored", trusting, "203.0.113.9:4000", "198.51.100.1", "", "https", "203.0.113.9", "http"},
		{"trusted proxy", trusting, "10.0.0.1:4000", "198.51.100.1", "", "https", "198.51.100.1", "https"},
		{"spoofed left entry skipped", trusting, "10.0.0.1:4000", "1.2.3.4, 198.51.100.1", "", "", "198.51.100.1", "http"},
		{"chain of trusted proxies", trusting, "10.0.0.1:4000", "198.51.100.1, 172.17.0.5", "", "http", "198.51.100.1", "http"},
		{"trusted proxy without header", trusting, "10.0.0.1:4000", "", "", "", "10.0.0.1", "http"},
		{"garbage header", trusting, "10.0.0.1:4000", "not-an-ip", "", "", "10.0.0.1", "http"},
		{"ipv4-mapped peer", trusting, "[::ffff:10.0.0.1]:4000", "198.51.100.1", "", "", "198.51.100.1", "http"},
		{"trusted proxy uses X-Real-IP", trusting, "10.0.0.1:4000", "", "198.51.100.7", "", "198.51.100.7", "http"},
		{"untrusted peer ignores X-Real-IP", trusting, "203.0.113.9:4000", "", "198.51.100.7", "", "203.0.113.9", "http"},
		{"X-Forwarded-For wins over X-Real-IP", trusting, "10.0.0.1:4000", "198.51.100.1", "198.51.100.7", "", "198.51.100.1", "http"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tc.remote
			if tc.xff != "" {
				r.Header.Set("X-Forwarded-For", tc.xff)
			}
			if tc.real != "" {
				r.Header.Set("X-Real-IP", tc.real)
			}
			if tc.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			if got := tc.cfg.ClientIP(r); got != tc.ip {
				t.Errorf("ClientIP = %q, want %q", got, tc.ip)
			}
			if got := tc.cfg.Scheme(r); got != tc.scheme {
				t.Errorf("Scheme = %q, want %q", got, tc.scheme)
			}
		})
	}
}

// WEB_ORIGINS: extra web vault origins for pairing redirects (US-SH1.3.1 AC2).
func TestWebOrigins(t *testing.T) {
	c, err := Load(env(map[string]string{"PUBLIC_URL": "https://Vault.example.com/x", "WEB_ORIGINS": " https://Web.example.com/ ,http://localhost:5173"}))
	if err != nil {
		t.Fatal(err)
	}
	got := c.WebVaultOrigins()
	if len(got) != 3 || got[0] != "https://vault.example.com" || got[1] != "https://web.example.com" || got[2] != "http://localhost:5173" {
		t.Fatalf("WebVaultOrigins = %q", got)
	}
	for _, bad := range []string{"vault.example.com", "https://a.example.com/path", "https://u@a.example.com", "ftp://a.example.com"} {
		if _, err := Load(env(map[string]string{"WEB_ORIGINS": bad})); err == nil {
			t.Errorf("WEB_ORIGINS=%q accepted", bad)
		}
	}
}

// CORS_ORIGINS: the origins allowed to call the API from another origin (NFR).
func TestCORSOrigins(t *testing.T) {
	c, err := Load(env(map[string]string{"CORS_ORIGINS": "https://Web.example.com/, http://localhost:5173"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.CORSOrigins; len(got) != 2 || got[0] != "https://web.example.com" || got[1] != "http://localhost:5173" {
		t.Fatalf("CORSOrigins = %q", got)
	}
	if _, err := Load(env(map[string]string{"CORS_ORIGINS": "web.example.com"})); err == nil {
		t.Error("CORS_ORIGINS without a scheme accepted")
	}
}
