// SPDX-License-Identifier: AGPL-3.0-only

// Package contract is the contract suite: it speaks HTTP to a server and
// checks status codes and bodies of every API-… endpoint.
//
// Targets:
//   - BASE_URL set: that server only (a running vault-server, or melaio-web's
//     dev server with CONTRACT_UPSTREAM=1, which skips the checks marked as
//     differences from the original protocol).
//   - otherwise: an in-process server on SQLite, and on Postgres too when
//     TEST_DATABASE_URL is set (CI runs a Postgres service). The Postgres
//     database is emptied before the run.
package contract

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"

	"github.com/melaio/vault-server/internal/config"
	"github.com/melaio/vault-server/internal/store"
	"github.com/melaio/vault-server/internal/web"
)

// target is one server under test.
type target struct {
	name string
	base string
	// setupToken is the setup token of this start (US-SH1.2.1 AC1): read
	// from the in-process server's log, or SETUP_TOKEN for BASE_URL.
	setupToken func() string
	// st is the in-process server's database, for checks that need a state
	// no endpoint makes yet; nil with BASE_URL (see needStore).
	st *store.Store
	// logs is the in-process server's log so far; nil with BASE_URL.
	logs func() string
}

// targets starts the servers the suite runs against.
func targets(t *testing.T) []target {
	t.Helper()
	return targetsWith(t, nil)
}

// targetsWith starts in-process servers with extra configuration (env);
// a check that needs it is skipped with BASE_URL, whose configuration the
// suite can't set.
func targetsWith(t *testing.T, env map[string]string) []target {
	t.Helper()
	if base := os.Getenv("BASE_URL"); base != "" {
		if env != nil {
			t.Skip("needs a server configured by the suite; BASE_URL is set")
		}
		return []target{{"remote", base, func() string { return os.Getenv("SETUP_TOKEN") }, nil, nil}}
	}
	out := []target{startServer(t, "sqlite", "sqlite://"+filepath.Join(t.TempDir(), "vault.db"), env)}
	if pg := os.Getenv("TEST_DATABASE_URL"); pg != "" {
		store.ResetPostgres(t, pg)
		out = append(out, startServer(t, "postgres", pg, env))
	}
	return out
}

// logBuffer keeps a server's log; the server writes from its goroutines.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

var setupTokenRE = regexp.MustCompile(`setup_token=(\S+)`)

func startServer(t *testing.T, name, databaseURL string, extra map[string]string) target {
	t.Helper()
	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<!doctype html><div id=root></div>"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"DATABASE_URL": databaseURL, "WEB_DIR": webDir}
	for k, v := range extra {
		env[k] = v
	}
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	logs := &logBuffer{}
	srv := httptest.NewServer(web.New(cfg, st, slog.New(slog.NewTextHandler(logs, nil))))
	t.Cleanup(func() {
		srv.Close()
		st.Close()
	})
	return target{name, srv.URL, func() string {
		if m := setupTokenRE.FindStringSubmatch(logs.String()); m != nil {
			return m[1]
		}
		return ""
	}, st, logs.String}
}

// needStore returns the in-process server's database, or skips the check
// with BASE_URL.
func needStore(t *testing.T, tg target) *store.Store {
	t.Helper()
	if tg.st == nil {
		t.Skip("needs the server's database; BASE_URL is set")
	}
	return tg.st
}

// exec runs a statement on the in-process server's database.
func exec(t *testing.T, tg target, query string, args ...any) {
	t.Helper()
	st := needStore(t, tg)
	if _, err := st.DB.ExecContext(context.Background(), st.Rebind(query), args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// selfHostOnly marks a check that differs from the original protocol on
// purpose; it is skipped when the suite runs against the original.
func selfHostOnly(t *testing.T, why string) {
	t.Helper()
	if os.Getenv("CONTRACT_UPSTREAM") != "" {
		t.Skip("differs from the original protocol: " + why)
	}
}

// get does a GET and returns the response and its body.
func get(t *testing.T, url string) (*http.Response, []byte) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, body
}
