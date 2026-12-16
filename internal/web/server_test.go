// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/melaio/vault-server/internal/config"
	"github.com/melaio/vault-server/internal/store"
)

const indexHTML = "<!doctype html><title>Melaio Vault</title><div id=root></div>"

// testWebDir writes a small web vault build.
func testWebDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, "assets"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte(indexHTML), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "assets", "index-abc123.js"), []byte("console.log(1)"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "favicon.svg"), []byte("<svg/>"), 0o644))
	return dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type testServer struct {
	h     http.Handler
	store *store.Store
}

func newTestServer(t *testing.T, env map[string]string, migrate bool) *testServer {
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
	if migrate {
		must(t, st.Migrate(context.Background()))
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &testServer{h: New(cfg, st, log), store: st}
}

func (ts *testServer) do(t *testing.T, method, target string) (*http.Response, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	res := rec.Result()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

func TestHealth(t *testing.T) {
	ts := newTestServer(t, nil, true)
	res, body := ts.do(t, "GET", "/healthz")
	if res.StatusCode != 200 || strings.TrimSpace(body) != `{"ok":true}` {
		t.Fatalf("healthz = %d %s", res.StatusCode, body)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}

	ts.store.Close() // the database no longer answers
	res, body = ts.do(t, "GET", "/healthz")
	if res.StatusCode != 503 || strings.TrimSpace(body) != `{"ok":false}` {
		t.Fatalf("healthz with the database gone = %d %s", res.StatusCode, body)
	}
}

func TestHealthBeforeMigrations(t *testing.T) {
	ts := newTestServer(t, nil, false)
	if res, body := ts.do(t, "GET", "/healthz"); res.StatusCode != 503 {
		t.Fatalf("healthz before migrations = %d %s", res.StatusCode, body)
	}
}

func TestSPA(t *testing.T) {
	ts := newTestServer(t, nil, true)
	// "/s/<id>" is a P126 share link: the web vault's page opens it (US-P126.2.1 AC7).
	for _, p := range []string{"/", "/x/y", "/vault/entries/123", "/index.html", "/s/AbC_-12"} {
		res, body := ts.do(t, "GET", p)
		if res.StatusCode != 200 || body != indexHTML {
			t.Errorf("GET %s = %d %q, want index.html", p, res.StatusCode, body)
		}
		if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s Content-Type = %q", p, ct)
		}
		if cc := res.Header.Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("GET %s Cache-Control = %q", p, cc)
		}
	}
	res, body := ts.do(t, "GET", "/assets/index-abc123.js")
	if res.StatusCode != 200 || body != "console.log(1)" {
		t.Fatalf("asset = %d %q", res.StatusCode, body)
	}
	if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("asset Cache-Control = %q, want immutable", cc)
	}
	if res, body := ts.do(t, "GET", "/assets/missing.js"); res.StatusCode != 404 || strings.Contains(body, "<!doctype") {
		t.Errorf("missing asset = %d %q, want a 404 that is not index.html", res.StatusCode, body)
	}
	if res, body := ts.do(t, "GET", "/favicon.svg"); res.StatusCode != 200 || body != "<svg/>" {
		t.Errorf("favicon = %d %q", res.StatusCode, body)
	}
	// ServeMux redirects an unclean path to its clean form (301 on the Go
	// this module names, 307 on newer ones), and spa cleans it again, so
	// nothing outside WEB_DIR is ever read.
	for _, p := range []string{"/../../etc/passwd", "/assets/../../../etc/passwd"} {
		if res, body := ts.do(t, "GET", p); (res.StatusCode != http.StatusTemporaryRedirect && res.StatusCode != http.StatusMovedPermanently) || body == indexHTML {
			t.Errorf("GET %s = %d %q", p, res.StatusCode, body)
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.URL.Path = "/../../etc/passwd"
	(&spa{root: os.DirFS(testWebDir(t)), log: slog.New(slog.NewTextHandler(io.Discard, nil))}).ServeHTTP(rec, req)
	if rec.Body.String() != indexHTML {
		t.Errorf("spa served %q for a path outside WEB_DIR", rec.Body.String())
	}
}

func TestGoPathsNeverServeIndex(t *testing.T) {
	ts := newTestServer(t, nil, true)
	// US-SH3.1.1: GET /admin/* is the console's; a write there is Go's.
	if res, body := ts.do(t, "POST", "/admin/nope"); res.StatusCode != 404 || strings.Contains(body, "<!doctype") {
		t.Errorf("POST /admin/nope = %d %q, want a JSON 404", res.StatusCode, body)
	}
	for _, p := range []string{"/admin/teams", "/admin/license"} {
		if res, body := ts.do(t, "GET", p); res.StatusCode != 200 || body != indexHTML {
			t.Errorf("GET %s = %d %q, want the web vault", p, res.StatusCode, body)
		}
	}
	for _, p := range []string{"/api/khong-co", "/api", "/api/vault/x", "/auth/nope", "/setup/x", "/app/sign-in/x", "/extension/connect/x", "/extension/connect/approve/x"} {
		for _, m := range []string{"GET", "POST"} {
			res, body := ts.do(t, m, p)
			if res.StatusCode != 404 {
				t.Errorf("%s %s = %d, want 404", m, p, res.StatusCode)
			}
			if strings.Contains(body, "<!doctype") {
				t.Errorf("%s %s returned index.html", m, p)
			}
			var e map[string]any
			if err := json.Unmarshal([]byte(body), &e); err != nil || e["error"] == nil {
				t.Errorf("%s %s body = %q, want {\"error\":…}", m, p, body)
			}
			if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Errorf("%s %s Content-Type = %q", m, p, ct)
			}
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	want := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
	}
	paths := []string{"/", "/x/y", "/assets/index-abc123.js", "/api/khong-co", "/extension/connect", "/healthz", "/setup"}

	httpSrv := newTestServer(t, map[string]string{"PUBLIC_URL": "http://localhost:8080"}, true)
	for _, p := range paths {
		res, _ := httpSrv.do(t, "GET", p)
		for k, v := range want {
			if got := res.Header.Get(k); got != v {
				t.Errorf("GET %s %s = %q, want %q", p, k, got, v)
			}
		}
		if hsts := res.Header.Get("Strict-Transport-Security"); hsts != "" {
			t.Errorf("GET %s: HSTS %q on an http PUBLIC_URL", p, hsts)
		}
	}

	httpsSrv := newTestServer(t, map[string]string{"PUBLIC_URL": "https://vault.example.com"}, true)
	for _, p := range paths {
		res, _ := httpsSrv.do(t, "GET", p)
		if hsts := res.Header.Get("Strict-Transport-Security"); hsts != "max-age=31536000; includeSubDomains" {
			t.Errorf("GET %s HSTS = %q", p, hsts)
		}
		if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("GET %s nosniff = %q", p, got)
		}
	}
}

func TestAllowFormAction(t *testing.T) {
	rec := httptest.NewRecorder()
	securityHeaders(false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		AllowFormAction(w, "https://abcdefghijklmnop.chromiumapp.org")
	})).ServeHTTP(rec, httptest.NewRequest("GET", "/extension/connect", nil))
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "form-action 'self' https://abcdefghijklmnop.chromiumapp.org;") ||
		!strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("CSP = %q", csp)
	}
	for _, bad := range []string{"", "https://x.org/path", "https://x.org; script-src *", "javascript:alert(1)", "https://x.org 'unsafe-inline'"} {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Security-Policy", pageCSP)
		AllowFormAction(rec, bad)
		if got := rec.Header().Get("Content-Security-Policy"); got != pageCSP {
			t.Errorf("AllowFormAction(%q) changed the CSP to %q", bad, got)
		}
	}
}

var apiIDPattern = regexp.MustCompile(`^API-[A-Z0-9]+(-[A-Z0-9]+)+$`)

func TestEveryRouteHasAnID(t *testing.T) {
	seen := map[string]bool{}
	for _, rt := range (&Server{}).Routes() {
		if !apiIDPattern.MatchString(rt.ID) {
			t.Errorf("route %q has no valid API-… ID: %q", rt.Pattern, rt.ID)
		}
		if seen[rt.ID] {
			t.Errorf("ID %s used twice", rt.ID)
		}
		seen[rt.ID] = true
	}
}

// CORS_ORIGINS (SH1 NFR): an allowed origin gets the headers, a preflight is
// answered without a route, and any other origin gets none.
func TestCORS(t *testing.T) {
	ts := newTestServer(t, map[string]string{"CORS_ORIGINS": "https://Web.example.com/"}, true)
	pre := httptest.NewRequest("OPTIONS", "/api/vault", nil)
	pre.Header.Set("Origin", "https://web.example.com")
	pre.Header.Set("Access-Control-Request-Method", "GET")
	w := httptest.NewRecorder()
	ts.h.ServeHTTP(w, pre)
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight = %d, want 204", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://web.example.com" {
		t.Errorf("Allow-Origin = %q", got)
	}
	for _, h := range []string{"Authorization", "Content-Type", "If-Match", "If-None-Match"} {
		if !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), h) {
			t.Errorf("Allow-Headers lacks %s: %q", h, w.Header().Get("Access-Control-Allow-Headers"))
		}
	}
	req := httptest.NewRequest("GET", "/api/vault", nil)
	req.Header.Set("Origin", "https://other.example.com")
	w = httptest.NewRecorder()
	ts.h.ServeHTTP(w, req)
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Allow-Origin for an unlisted origin = %q", got)
	}
}
