// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"testing"
)

// ResetPostgres drops every table of the public schema of the Postgres
// database at url, so a test starts from an empty database. Tests only: it
// refuses to run outside `go test`.
func ResetPostgres(t testing.TB, url string) {
	t.Helper()
	if !testing.Testing() {
		panic("store: ResetPostgres outside tests")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatalf("reset postgres: %v", err)
	}
}
