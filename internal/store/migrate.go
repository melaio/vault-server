// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// The migrations: one SQL file per version and database, with the same file
// names under sqlite/ and postgres/.
//
//go:embed migrations
var migrations embed.FS

// Versions lists the migrations of d in the order they run.
func Versions(d Dialect) ([]string, error) {
	entries, err := fs.ReadDir(migrations, path.Join("migrations", string(d)))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			out = append(out, strings.TrimSuffix(e.Name(), ".sql"))
		}
	}
	sort.Strings(out)
	return out, nil
}

// Migrate runs, in order and each in its own transaction, the migrations that
// have not run yet. Running it again does nothing.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migration (
	version text PRIMARY KEY,
	applied_at text NOT NULL
)`); err != nil {
		return fmt.Errorf("store: create schema_migration: %w", err)
	}
	versions, err := Versions(s.Dialect)
	if err != nil {
		return err
	}
	for _, v := range versions {
		if err := s.apply(ctx, v); err != nil {
			return err
		}
	}
	s.migrated.Store(true)
	return nil
}

func (s *Store) apply(ctx context.Context, version string) error {
	body, err := migrations.ReadFile(path.Join("migrations", string(s.Dialect), version+".sql"))
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, s.Rebind(`SELECT count(*) FROM schema_migration WHERE version = ?`), version).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, string(body)); err != nil {
		return fmt.Errorf("store: migration %s/%s: %w", s.Dialect, version, err)
	}
	if _, err := tx.ExecContext(ctx, s.Rebind(`INSERT INTO schema_migration (version, applied_at) VALUES (?, ?)`), version, Now()); err != nil {
		return err
	}
	return tx.Commit()
}
