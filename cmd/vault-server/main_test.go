// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/config"
	"github.com/melaio/vault-server/internal/store"
)

// slowHandler answers /slow only when release is closed; it tells started
// when a request is in.
func slowHandler(t *testing.T, started chan<- struct{}, release <-chan struct{}) {
	t.Helper()
	old := newHandler
	newHandler = func(cfg *config.Config, st *store.Store, log *slog.Logger) http.Handler {
		inner := old(cfg, st, log)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/slow" {
				inner.ServeHTTP(w, r)
				return
			}
			started <- struct{}{}
			<-release
			w.WriteHeader(http.StatusOK)
		})
	}
	t.Cleanup(func() { newHandler = old })
}

// syncBuffer is a log sink the server goroutine and the test share.
type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func testEnv(t *testing.T, dbPath string) func(string) string {
	env := map[string]string{
		"LISTEN_ADDR":  "127.0.0.1:0",
		"DATABASE_URL": "sqlite://" + dbPath,
		"WEB_DIR":      t.TempDir(),
	}
	return func(k string) string { return env[k] }
}

// start runs the server in the background and returns its base URL and the
// channel run's error arrives on.
func start(t *testing.T, ctx context.Context, getenv func(string) string) (string, <-chan error) {
	t.Helper()
	addrc := make(chan net.Addr, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, nil, getenv, io.Discard, &syncBuffer{}, func(a net.Addr) { addrc <- a })
	}()
	select {
	case a := <-addrc:
		return "http://" + a.String(), done
	case err := <-done:
		t.Fatalf("server did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("server did not start in 10 s")
	}
	return "", nil
}

func TestServeCreatesDatabaseAndAnswersHealth(t *testing.T) {
	db := filepath.Join(t.TempDir(), "vault.db")
	ctx, cancel := context.WithCancel(context.Background())
	base, done := start(t, ctx, testEnv(t, db))
	res, err := http.Get(base + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || strings.TrimSpace(string(body)) != `{"ok":true}` {
		t.Fatalf("healthz = %d %s", res.StatusCode, body)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("run returned %v, want nil (exit 0)", err)
	}
}

// After SIGTERM the server stops taking new connections, lets a running
// request finish and returns nil.
func TestGracefulShutdown(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	slowHandler(t, started, release)
	ctx, cancel := context.WithCancel(context.Background())
	base, done := start(t, ctx, testEnv(t, filepath.Join(t.TempDir(), "vault.db")))

	slow := make(chan int, 1)
	go func() {
		res, err := http.Get(base + "/slow")
		if err != nil {
			slow <- -1
			return
		}
		res.Body.Close()
		slow <- res.StatusCode
	}()
	<-started
	cancel() // SIGTERM

	// New connections are refused once the listener is closed.
	deadline := time.Now().Add(3 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", strings.TrimPrefix(base, "http://"), 200*time.Millisecond)
		if err != nil {
			break
		}
		c.Close()
		if time.Now().After(deadline) {
			t.Fatal("still accepting connections after SIGTERM")
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("run returned (%v) while a request was still running", err)
	default:
	}

	close(release) // the request finishes
	if code := <-slow; code != http.StatusOK {
		t.Fatalf("running request got %d, want 200", code)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned %v, want nil (exit 0)", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop after its last request")
	}
}

// A request that runs past the wait is cut off and the server still exits 0.
func TestShutdownWaitIsBounded(t *testing.T) {
	old := shutdownTimeout
	shutdownTimeout = 300 * time.Millisecond // stands for the 10 s of production
	t.Cleanup(func() { shutdownTimeout = old })

	started, release := make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	slowHandler(t, started, release)
	ctx, cancel := context.WithCancel(context.Background())
	base, done := start(t, ctx, testEnv(t, filepath.Join(t.TempDir(), "vault.db")))
	go func() {
		if res, err := http.Get(base + "/slow"); err == nil {
			res.Body.Close()
		}
	}()
	<-started
	began := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned %v, want nil", err)
		}
		if waited := time.Since(began); waited < 250*time.Millisecond || waited > 3*time.Second {
			t.Fatalf("waited %v, want about %v", waited, shutdownTimeout)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server kept waiting past shutdownTimeout")
	}
}

func TestDefaultShutdownTimeoutIs10s(t *testing.T) {
	if shutdownTimeout != 10*time.Second {
		t.Fatalf("shutdownTimeout = %v", shutdownTimeout)
	}
}

// The first run makes an epoch; restarts keep it; new-epoch replaces it and
// the next start keeps the new one.
func TestNewEpoch(t *testing.T) {
	db := filepath.Join(t.TempDir(), "vault.db")
	getenv := testEnv(t, db)
	epoch := func() string {
		st, err := store.Open(context.Background(), "sqlite://"+db)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		if err := st.Migrate(context.Background()); err != nil {
			t.Fatal(err)
		}
		e, err := st.Epoch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	serveOnce := func() {
		ctx, cancel := context.WithCancel(context.Background())
		_, done := start(t, ctx, getenv)
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}

	serveOnce()
	first := epoch()
	serveOnce()
	if got := epoch(); got != first {
		t.Fatalf("epoch changed across a restart: %q → %q", first, got)
	}

	var out strings.Builder
	if err := run(context.Background(), []string{"new-epoch"}, getenv, &out, io.Discard, nil); err != nil {
		t.Fatal(err)
	}
	second := epoch()
	if second == first || !strings.Contains(out.String(), second) {
		t.Fatalf("new-epoch printed %q; epoch %q → %q", out.String(), first, second)
	}
	serveOnce()
	if got := epoch(); got != second {
		t.Fatalf("epoch after new-epoch and a restart = %q, want %q", got, second)
	}
}

func TestUnknownCommand(t *testing.T) {
	if err := run(context.Background(), []string{"nope"}, testEnv(t, filepath.Join(t.TempDir(), "v.db")), io.Discard, io.Discard, nil); err == nil {
		t.Fatal("unknown command accepted")
	}
}
