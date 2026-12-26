// SPDX-License-Identifier: AGPL-3.0-only

// Package config reads the server's settings from the environment. README.md
// and .env.example list every variable; keep them in sync with this file.
package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/melaio/vault-server/internal/features"
)

// Config is the server's configuration.
type Config struct {
	// PublicURL is the URL users reach the server at, behind the reverse
	// proxy. Redirects and the Secure flag of cookies are built from it, never
	// from the request's Host header.
	PublicURL *url.URL
	// ListenAddr is the address the HTTP server listens on.
	ListenAddr string
	// DatabaseURL is sqlite://<path> or postgres://….
	DatabaseURL string
	// WebDir holds the static build of the web vault (index.html, assets/).
	WebDir string
	// TrustProxy lists the reverse proxies whose X-Forwarded-* headers are
	// believed. Empty means none.
	TrustProxy []netip.Prefix
	// OpenSignup lets anyone create an account without an invite link: true
	// when SignupMode is SignupOpen.
	OpenSignup bool
	// SignupMode is SIGNUP_MODE (US-SH3.3.1): SignupInvite, SignupApprove or
	// SignupOpen.
	SignupMode string
	// WebOrigins lists extra web vault origins, besides PUBLIC_URL's, that a
	// pairing may send its code back to (US-SH1.3.1).
	WebOrigins []string
	// ExtensionIDs are EXTENSION_IDS: the only Chrome extensions a pairing
	// may send its code to. Empty means any.
	ExtensionIDs []string
	// CORSOrigins lists the origins allowed to call the API from another
	// origin (SH1 NFR). Empty means CORS off.
	CORSOrigins []string
	// OrgName is ORG_NAME: the organization this server belongs to. Clients
	// show it under the app's title. Empty means no name.
	OrgName string
	// SMTP emails team invitations; off when SMTP_URL is empty (US-SH1.5.1).
	SMTP SMTP
	// LicenseKey is LICENSE_KEY (SH2): it wins over a key pasted at
	// /admin/license. Never logged.
	LicenseKey string
	// Features are the FEATURE_* settings: they apply until an admin saves the
	// features in the console (API-ADMIN-FEATURES-PUT).
	Features features.Flags
}

// Defaults, as documented in README.md and .env.example.
const (
	DefaultPublicURL   = "http://localhost:8080"
	DefaultListenAddr  = ":8080"
	DefaultDatabaseURL = "sqlite:///data/vault.db"
	DefaultWebDir      = "web/dist"
)

// The values of SIGNUP_MODE (US-SH3.3.1).
const (
	// SignupInvite: accounts only come from invite links (the default).
	SignupInvite = "invite"
	// SignupApprove: anyone signs up, and an admin approves the account.
	SignupApprove = "approve"
	// SignupOpen: anyone signs up and is in at once.
	SignupOpen = "open"
)

// Load reads the configuration through getenv (os.Getenv in production).
func Load(getenv func(string) string) (*Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	c := &Config{
		ListenAddr:  get("LISTEN_ADDR", DefaultListenAddr),
		DatabaseURL: get("DATABASE_URL", DefaultDatabaseURL),
		WebDir:      get("WEB_DIR", DefaultWebDir),
	}
	pu, err := parsePublicURL(get("PUBLIC_URL", DefaultPublicURL))
	if err != nil {
		return nil, err
	}
	c.PublicURL = pu
	if c.TrustProxy, err = parseTrustProxy(getenv("TRUST_PROXY")); err != nil {
		return nil, err
	}
	if c.SignupMode, err = parseSignupMode(getenv("SIGNUP_MODE"), getenv("OPEN_SIGNUP")); err != nil {
		return nil, err
	}
	c.OpenSignup = c.SignupMode == SignupOpen
	if c.WebOrigins, err = parseOrigins("WEB_ORIGINS", getenv("WEB_ORIGINS")); err != nil {
		return nil, err
	}
	if c.CORSOrigins, err = parseOrigins("CORS_ORIGINS", getenv("CORS_ORIGINS")); err != nil {
		return nil, err
	}
	if c.ExtensionIDs, err = parseExtensionIDs(getenv("EXTENSION_IDS")); err != nil {
		return nil, err
	}
	c.OrgName = strings.TrimSpace(getenv("ORG_NAME"))
	if c.SMTP, err = parseSMTP(strings.TrimSpace(getenv("SMTP_URL")), strings.TrimSpace(getenv("SMTP_FROM"))); err != nil {
		return nil, err
	}
	c.LicenseKey = strings.TrimSpace(getenv("LICENSE_KEY"))
	for _, f := range []struct {
		key string
		on  *bool
	}{
		{"FEATURE_SSH_SYNC", &c.Features.SSHSync},
		{"FEATURE_DB_SYNC", &c.Features.DBSync},
		{"FEATURE_TEAMS", &c.Features.Teams},
		{"FEATURE_SHARE_LINKS", &c.Features.ShareLinks},
		{"FEATURE_EXTENSION_PAIRING", &c.Features.ExtensionPairing},
	} {
		if *f.on, err = parseFeature(f.key, getenv(f.key)); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// parseExtensionIDs reads EXTENSION_IDS: comma-separated Chrome extension
// ids, 32 letters a–p each.
func parseExtensionIDs(s string) ([]string, error) {
	var out []string
	for _, part := range strings.Split(s, ",") {
		id := strings.ToLower(strings.TrimSpace(part))
		if id == "" {
			continue
		}
		ok := len(id) == 32
		for i := 0; ok && i < len(id); i++ {
			ok = id[i] >= 'a' && id[i] <= 'p'
		}
		if !ok {
			return nil, fmt.Errorf("EXTENSION_IDS: %q is not a Chrome extension id (32 letters a-p)", part)
		}
		out = append(out, id)
	}
	return out, nil
}

// parseBool reads a true/false variable; empty is false.
func parseBool(key, s string) (bool, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return false, nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false, got %q", key, s)
	}
	return b, nil
}

// parseFeature reads a FEATURE_* variable: on when empty; besides what
// parseBool takes, yes, no, on and off, in any case.
func parseFeature(key, s string) (bool, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "yes", "on":
		return true, nil
	case "no", "off":
		return false, nil
	}
	return parseBool(key, s)
}

// parseSignupMode reads SIGNUP_MODE (US-SH3.3.1 AC1). An unset mode is invite:
// only invite links make accounts, as a vault of secrets should start closed.
// OPEN_SIGNUP=true, the older setting, means
// open; set with another mode, the server won't start.
func parseSignupMode(mode, openSignup string) (string, error) {
	open, err := parseBool("OPEN_SIGNUP", openSignup)
	if err != nil {
		return "", err
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "", SignupInvite, SignupApprove, SignupOpen:
	default:
		return "", fmt.Errorf("SIGNUP_MODE must be invite, approve or open, got %q", mode)
	}
	if open {
		if mode != "" && mode != SignupOpen {
			return "", fmt.Errorf("OPEN_SIGNUP=true and SIGNUP_MODE=%s disagree: set only SIGNUP_MODE", mode)
		}
		return SignupOpen, nil
	}
	if mode == "" {
		return SignupInvite, nil
	}
	return mode, nil
}

func parsePublicURL(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("PUBLIC_URL must be an http(s) URL without user, query or fragment, got %q", s)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u, nil
}

// parseOrigins reads a comma-separated list of http(s) origins, such as
// https://vault.example.com; a trailing slash is dropped.
func parseOrigins(key, s string) ([]string, error) {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimRight(strings.TrimSpace(part), "/")
		if part == "" {
			continue
		}
		u, err := url.Parse(part)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("%s: %q is not an http(s) origin", key, part)
		}
		out = append(out, strings.ToLower(u.Scheme+"://"+u.Host))
	}
	return out, nil
}

func parseTrustProxy(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "/") {
			p, err := netip.ParsePrefix(part)
			if err != nil {
				return nil, fmt.Errorf("TRUST_PROXY: %q is not an IP or CIDR", part)
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("TRUST_PROXY: %q is not an IP or CIDR", part)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

// SelfSignup reports whether people may sign up without an invite link, to
// get in at once (open) or after an admin approves them (approve).
func (c *Config) SelfSignup() bool { return c.SignupMode != SignupInvite }

// SecureCookies reports whether cookies get the Secure flag: only when
// PUBLIC_URL is https.
func (c *Config) SecureCookies() bool { return c.PublicURL.Scheme == "https" }

// Origin is PUBLIC_URL's origin, e.g. https://vault.example.com.
func (c *Config) Origin() string { return c.PublicURL.Scheme + "://" + c.PublicURL.Host }

// WebVaultOrigins are the origins of the web vault: PUBLIC_URL's, where the
// image serves it, and WEB_ORIGINS.
func (c *Config) WebVaultOrigins() []string {
	return append([]string{strings.ToLower(c.Origin())}, c.WebOrigins...)
}

// URL returns the absolute URL of path on PUBLIC_URL, for redirects and links.
// path starts with "/" and may carry a query.
func (c *Config) URL(path string) string {
	return c.Origin() + c.PublicURL.Path + path
}
