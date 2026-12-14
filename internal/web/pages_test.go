// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// US-SH3.1.1 AC4: the Go pages link the console's stylesheet, from this
// origin only, and wear its classes.
func TestPagesShareTheStylesheet(t *testing.T) {
	const origin = "https://vault.example.com"
	a := newAuthServer(t, map[string]string{"PUBLIC_URL": origin})
	// Sign-up sends to the setup page until there is an admin.
	if res, body := a.call(t, "GET", "/auth/sign-up?signup=1", nil, nil); res.StatusCode != 303 || res.Header.Get("Location") != "/setup" {
		t.Fatalf("GET /auth/sign-up before setup = %d %q %s", res.StatusCode, res.Header.Get("Location"), body)
	}
	for _, p := range []string{"/setup", "/auth/sign-in", "/auth/sign-up?signup=1"} {
		if p == "/auth/sign-in" {
			a.setupAdmin(t)
		}
		res, body := a.call(t, "GET", p, nil, nil)
		if res.StatusCode != 200 {
			t.Fatalf("GET %s = %d %s", p, res.StatusCode, body)
		}
		if !strings.Contains(body, `<link rel="stylesheet" href="`+origin+`/base.css">`) {
			t.Errorf("GET %s doesn't link %s/base.css:\n%s", p, origin, body)
		}
		if n, ours := strings.Count(body, "://"), strings.Count(body, origin); n != ours {
			t.Errorf("GET %s links another host (%d URLs, %d on %s):\n%s", p, n, ours, origin, body)
		}
		if !strings.Contains(body, `<body class="go-page">`) || !strings.Contains(body, `<main class="screen`) {
			t.Errorf("GET %s doesn't use the shared classes:\n%s", p, body)
		}
	}

	// The build serves the stylesheet from this origin.
	dir := a.cfg.WebDir
	must(t, os.WriteFile(filepath.Join(dir, "base.css"), []byte(":root{--brand:#2b8861}"), 0o644))
	res, body := a.call(t, "GET", "/base.css", nil, nil)
	if res.StatusCode != 200 || !strings.Contains(body, "--brand") || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/css") {
		t.Fatalf("GET /base.css = %d %q %s", res.StatusCode, res.Header.Get("Content-Type"), body)
	}

	// The one source of the tokens, light and dark, with the Go pages' rules.
	src, err := os.ReadFile(filepath.Join("..", "..", "web", "public", "base.css"))
	must(t, err)
	for _, want := range []string{"--brand:", "--danger:", "prefers-color-scheme: dark", ".problem", ".go-page"} {
		if !strings.Contains(string(src), want) {
			t.Errorf("web/public/base.css has no %q", want)
		}
	}
}

// SCR-AUTH-SIGNIN centers its logo and title, and shows ORG_NAME under the
// app's name; the other pages keep their left-aligned brand.
func TestSignInCenteredWithOrgName(t *testing.T) {
	a := newAuthServer(t, map[string]string{"ORG_NAME": "Acme Corp"})
	res, body := a.call(t, "GET", "/auth/sign-in", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("GET /auth/sign-in = %d %s", res.StatusCode, body)
	}
	for _, want := range []string{`<main class="screen centered"`, `<span class="brand-org">Acme Corp</span>`, `<h1>Sign in</h1>`} {
		if !strings.Contains(body, want) {
			t.Errorf("sign-in page has no %q:\n%s", want, body)
		}
	}
	if _, setup := a.call(t, "GET", "/setup", nil, nil); strings.Contains(setup, "screen centered") {
		t.Errorf("the setup page is centered too:\n%s", setup)
	}
}
