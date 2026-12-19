// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// backends returns the databases to test on: SQLite always, and Postgres when
// TEST_DATABASE_URL is set (CI runs a Postgres service for it).
func backends(t *testing.T) map[string]func(t *testing.T) string {
	t.Helper()
	b := map[string]func(t *testing.T) string{
		"sqlite": func(t *testing.T) string {
			return "sqlite://" + filepath.Join(t.TempDir(), "vault.db")
		},
	}
	if pg := os.Getenv("TEST_DATABASE_URL"); pg != "" {
		b["postgres"] = func(t *testing.T) string {
			ResetPostgres(t, pg)
			return pg
		}
	}
	return b
}

func open(t *testing.T, url string) *Store {
	t.Helper()
	s, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSameMigrationsOnBothDatabases(t *testing.T) {
	lite, err := Versions(SQLite)
	if err != nil {
		t.Fatal(err)
	}
	pg, err := Versions(Postgres)
	if err != nil {
		t.Fatal(err)
	}
	if len(lite) == 0 || !reflect.DeepEqual(lite, pg) {
		t.Fatalf("sqlite %v and postgres %v migrations differ", lite, pg)
	}
}

func TestSQLiteCreatesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.db")
	s := open(t, "sqlite://"+path)
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database file not created: %v", err)
	}
}

func TestOpenRejectsUnknownURL(t *testing.T) {
	for _, u := range []string{"mysql://x", "sqlite://", "/data/vault.db"} {
		if _, err := Open(context.Background(), u); err == nil {
			t.Errorf("Open(%q) succeeded", u)
		}
	}
}

func TestMigrateAndTables(t *testing.T) {
	want := []string{
		"user", "session", "account", "team", "team_member", "team_invite", "team_audit",
		"vault", "vault_entry", "vault_member_key", "vault_identity",
		"vault_device", "vault_device_key", "vault_device_code", "vault_audit", "vault_recovery",
		"vault_keyring", "vault_team_event", "server_meta", "signup_invite",
		"two_factor", "two_factor_backup_code", "vault_shares", "password_reset",
	}
	notWanted := []string{"organization", "department", "org_group", "resource_grant", "audit_event"}
	for name, url := range backends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			s := open(t, url(t))
			if err := s.Ready(ctx); err != ErrNotMigrated {
				t.Fatalf("Ready before Migrate = %v", err)
			}
			if err := s.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			if err := s.Migrate(ctx); err != nil {
				t.Fatalf("second Migrate: %v", err)
			}
			if err := s.Ready(ctx); err != nil {
				t.Fatalf("Ready after Migrate = %v", err)
			}
			for _, tbl := range want {
				if !tableExists(t, s, tbl) {
					t.Errorf("table %s missing", tbl)
				}
			}
			for _, tbl := range notWanted {
				if tableExists(t, s, tbl) {
					t.Errorf("table %s must not exist", tbl)
				}
			}
			for _, col := range [][2]string{
				{"vault", "key_version"}, {"vault_device", "kind"}, {"vault_audit", "actor_device_id"},
				{"vault_audit", "target_device_id"}, {"vault_keyring", "previous_wrapped_private_key"},
				{"vault_keyring", "previous_replaced_at"}, {"team", "auto_confirm"}, {"team", "organization_id"},
				{`"user"`, "disabled_at"}, {`"user"`, "pending_at"}, {`"user"`, "last_seen_at"},
			} {
				if _, err := s.DB.ExecContext(ctx, `SELECT `+col[1]+` FROM `+col[0]+` WHERE 1 = 0`); err != nil {
					t.Errorf("column %s.%s: %v", col[0], col[1], err)
				}
			}
			s.Close()
			if err := s.Ready(ctx); err == nil {
				t.Error("Ready on a closed database must fail")
			}
		})
	}
}

func tableExists(t *testing.T, s *Store, name string) bool {
	t.Helper()
	_, err := s.DB.ExecContext(context.Background(), `SELECT 1 FROM "`+name+`" WHERE 1 = 0`)
	return err == nil
}

func TestTimestampsHaveMilliseconds(t *testing.T) {
	for name, url := range backends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			s := open(t, url(t))
			if err := s.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			at := "2026-12-09T10:00:00.123Z"
			if _, err := s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO "user" (id, name, email, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`),
				"u1", "U", "u@example.com", at, at); err != nil {
				t.Fatal(err)
			}
			q := `SELECT updated_at FROM "user" WHERE id = 'u1'`
			if s.Dialect == Postgres {
				q = `SELECT to_char(updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') FROM "user" WHERE id = 'u1'`
			}
			var got string
			if err := s.DB.QueryRowContext(ctx, q).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != at {
				t.Fatalf("updated_at = %q, want %q", got, at)
			}
		})
	}
}

func TestEpoch(t *testing.T) {
	for name, url := range backends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			u := url(t)
			s := open(t, u)
			if err := s.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			first, err := s.Epoch(ctx)
			if err != nil || len(first) != 32 {
				t.Fatalf("Epoch = %q, %v", first, err)
			}
			again, _ := s.Epoch(ctx)
			if again != first {
				t.Fatalf("epoch changed without NewEpoch: %q → %q", first, again)
			}
			s.Close()

			s2 := open(t, u) // a restart
			if err := s2.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			if got, _ := s2.Epoch(ctx); got != first {
				t.Fatalf("epoch after restart = %q, want %q", got, first)
			}
			next, err := s2.NewEpoch(ctx)
			if err != nil || next == first {
				t.Fatalf("NewEpoch = %q, %v (old %q)", next, err, first)
			}
			if got, _ := s2.Epoch(ctx); got != next {
				t.Fatalf("Epoch after NewEpoch = %q, want %q", got, next)
			}
		})
	}
}

// US-P122.3.1 AC4: the two-factor tables take rows on both databases, keep
// them when the migrations run again, and lose them with the account.
func TestTwoFactorMigrateAgain(t *testing.T) {
	for name, url := range backends(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			u := url(t)
			s := open(t, u)
			if err := s.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			at := Now()
			for _, in := range []struct {
				q    string
				args []any
			}{
				{`INSERT INTO "user" (id, name, email, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, []any{"u1", "U", "u@example.com", at, at}},
				{`INSERT INTO two_factor (user_id, secret, last_step, enabled_at, created_at) VALUES (?, ?, ?, ?, ?)`, []any{"u1", "SECRET", int64(59000000), at, at}},
				{`INSERT INTO two_factor_backup_code (user_id, code_hash) VALUES (?, ?)`, []any{"u1", "hash"}},
			} {
				if _, err := s.DB.ExecContext(ctx, s.Rebind(in.q), in.args...); err != nil {
					t.Fatalf("%s: %v", in.q, err)
				}
			}
			s.Close()

			s2 := open(t, u) // a restart
			if err := s2.Migrate(ctx); err != nil {
				t.Fatalf("Migrate again: %v", err)
			}
			rows := func(table string) int {
				t.Helper()
				var n int
				if err := s2.DB.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}
			if a, b := rows("two_factor"), rows("two_factor_backup_code"); a != 1 || b != 1 {
				t.Fatalf("rows after Migrate again = %d, %d, want 1, 1", a, b)
			}
			if _, err := s2.DB.ExecContext(ctx, `DELETE FROM "user" WHERE id = 'u1'`); err != nil {
				t.Fatal(err)
			}
			if a, b := rows("two_factor"), rows("two_factor_backup_code"); a != 0 || b != 0 {
				t.Fatalf("rows after the account went = %d, %d, want 0, 0", a, b)
			}
		})
	}
}

func TestRebind(t *testing.T) {
	pg := &Store{Dialect: Postgres}
	if got := pg.Rebind("a = ? AND b = ?"); got != "a = $1 AND b = $2" {
		t.Errorf("postgres Rebind = %q", got)
	}
	lite := &Store{Dialect: SQLite}
	if got := lite.Rebind("a = ?"); got != "a = ?" {
		t.Errorf("sqlite Rebind = %q", got)
	}
}
