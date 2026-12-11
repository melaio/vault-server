// SPDX-License-Identifier: AGPL-3.0-only

// Command vault-server is the Melaio Vault self-host server.
//
//	vault-server [serve]   run the server (the default)
//	vault-server new-epoch set a new epoch after restoring a backup; run it
//	                       while the server is stopped
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/melaio/vault-server/internal/config"
	"github.com/melaio/vault-server/internal/store"
	"github.com/melaio/vault-server/internal/vault"
	"github.com/melaio/vault-server/internal/web"
)

// shutdownTimeout is how long running requests may finish after SIGTERM.
var shutdownTimeout = 10 * time.Second

// newHandler builds the HTTP handler; tests swap it for a slow one.
var newHandler = web.New

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr, nil); err != nil {
		fmt.Fprintln(os.Stderr, "vault-server:", err)
		os.Exit(1)
	}
}

// run runs one command. onListen, when set, learns the address the server
// listens on (tests use LISTEN_ADDR=127.0.0.1:0).
func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer, onListen func(net.Addr)) error {
	log := slog.New(slog.NewTextHandler(stderr, nil))
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	switch cmd {
	case "serve":
		return serve(ctx, cfg, log, onListen)
	case "new-epoch":
		return newEpoch(ctx, cfg, stdout)
	default:
		return fmt.Errorf("unknown command %q (want serve or new-epoch)", cmd)
	}
}

func openStore(ctx context.Context, cfg *config.Config) (*store.Store, error) {
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	if err := st.Migrate(ctx); err != nil {
		st.Close()
		return nil, err
	}
	if _, err := st.Epoch(ctx); err != nil { // the first run makes one
		st.Close()
		return nil, err
	}
	return st, nil
}

// serve runs the server until ctx is done (SIGTERM), then stops taking
// requests, gives running ones up to shutdownTimeout and returns nil.
func serve(ctx context.Context, cfg *config.Config, log *slog.Logger, onListen func(net.Addr)) error {
	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer st.Close()

	// The hourly purge of the trash and of deleted teams (US-SH1.4.1 AC8)
	// ends before the store closes.
	pctx, stopPurge := context.WithCancel(ctx)
	purged := make(chan struct{})
	go func() {
		defer close(purged)
		vault.RunPurge(pctx, st, vault.PurgeEvery, log)
	}()
	defer func() {
		stopPurge()
		<-purged
	}()

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           newHandler(cfg, st, log),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Info("listening", "addr", ln.Addr().String(), "public_url", cfg.PublicURL.String(), "database", string(st.Dialect))
	if onListen != nil {
		onListen(ln.Addr())
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down", "wait", shutdownTimeout.String())
	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		if !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		log.Warn("requests still running after the wait; closing them")
		srv.Close()
	}
	log.Info("stopped")
	return nil
}

// newEpoch sets a new epoch (US-SH1.1.1 AC9), so that clients drop the
// versions they remember from before a restored backup.
func newEpoch(ctx context.Context, cfg *config.Config, stdout io.Writer) error {
	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer st.Close()
	epoch, err := st.NewEpoch(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "new epoch: %s\n", epoch)
	return nil
}
