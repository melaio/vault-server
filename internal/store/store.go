// SPDX-License-Identifier: AGPL-3.0-only

// Package store opens the database (SQLite by default, Postgres through
// DATABASE_URL), runs the migrations and holds server-wide values.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver
	_ "modernc.org/sqlite"             // registers the "sqlite" driver
)

// Dialect is the kind of database behind a Store.
type Dialect string

const (
	SQLite   Dialect = "sqlite"
	Postgres Dialect = "postgres"
)

// ErrNotMigrated is returned by Ready until Migrate has finished.
var ErrNotMigrated = errors.New("store: migrations have not run")

// Store is the database of the server.
type Store struct {
	DB       *sql.DB
	Dialect  Dialect
	migrated atomic.Bool
}

// Open connects to databaseURL (sqlite://<path> or postgres://…) and checks
// that the database answers. SQLite creates the file when it is missing.
func Open(ctx context.Context, databaseURL string) (*Store, error) {
	dialect, driver, dsn, err := parseURL(databaseURL)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: open %s database: %w", dialect, err)
	}
	return &Store{DB: db, Dialect: dialect}, nil
}

func parseURL(s string) (dialect Dialect, driver, dsn string, err error) {
	switch {
	case strings.HasPrefix(s, "sqlite://"):
		path := strings.TrimPrefix(s, "sqlite://")
		if path == "" {
			return "", "", "", errors.New("DATABASE_URL: sqlite:// needs a file path, e.g. sqlite:///data/vault.db")
		}
		q := url.Values{}
		q.Add("_pragma", "foreign_keys(1)")
		q.Add("_pragma", "journal_mode(WAL)")
		q.Add("_pragma", "busy_timeout(5000)")
		q.Set("_txlock", "immediate")
		return SQLite, "sqlite", "file:" + path + "?" + q.Encode(), nil
	case strings.HasPrefix(s, "postgres://"), strings.HasPrefix(s, "postgresql://"):
		return Postgres, "pgx", s, nil
	}
	return "", "", "", errors.New("DATABASE_URL must start with sqlite:// or postgres://")
}

// Ready reports whether the migrations have run and the database answers; it
// backs GET /healthz (API-SYS-HEALTH).
func (s *Store) Ready(ctx context.Context) error {
	if !s.migrated.Load() {
		return ErrNotMigrated
	}
	return s.DB.PingContext(ctx)
}

// Close closes the database.
func (s *Store) Close() error { return s.DB.Close() }

// Rebind turns the ? placeholders of q into $1, $2, … for Postgres, so one
// query text serves both databases. q must not hold a literal "?".
func (s *Store) Rebind(q string) string {
	if s.Dialect != Postgres {
		return q
	}
	var b strings.Builder
	n := 0
	for _, r := range q {
		if r == '?' {
			n++
			b.WriteString("$" + strconv.Itoa(n))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
