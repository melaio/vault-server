// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

func TestDecodeCursor(t *testing.T) {
	c, err := DecodeCursor("1765274400123|entry|with|bars")
	if err != nil || c.At.UnixMilli() != 1765274400123 || c.ID != "entry|with|bars" || c.Encode() != "1765274400123|entry|with|bars" {
		t.Fatalf("DecodeCursor = %+v, %v", c, err)
	}
	if c, err := DecodeCursor(""); c != nil || err != nil {
		t.Fatalf("empty cursor = %+v, %v", c, err)
	}
	for _, bad := range []string{"abc", "123", "|id", "x|id", "12.5|id", "123|", "9000000000000000|id"} {
		if _, err := DecodeCursor(bad); err != ErrBadCursor {
			t.Errorf("DecodeCursor(%q) = %v", bad, err)
		}
	}
	// Far times stay inside the years the database sorts as text.
	if c, _ := DecodeCursor("8000000000000000|id"); store.Stamp(c.At) != "9999-12-31T23:59:59.999Z" {
		t.Errorf("far cursor = %s", store.Stamp(c.At))
	}
}

func TestOwnerFrom(t *testing.T) {
	for q, want := range map[string]string{
		"": "user:u", "scope=personal": "user:u", "scope=team&teamId=t1": "team:t1",
		"scope=team": "teamId is required for a team vault", "scope=org&orgId=o": "organizations aren't supported on this server",
		"scope=": "scope is personal, team or org", "scope=Team": "scope is personal, team or org",
	} {
		v, _ := url.ParseQuery(q)
		o, err := OwnerFrom("u", v)
		got := o.Kind + ":" + o.ID
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("OwnerFrom(%q) = %q, want %q", q, got, want)
		}
	}
}

func TestParseBody(t *testing.T) {
	ok := `{"kind":"login","meta":{"name":"Mail","url":"https://a.example"},"ciphertext":"c","nonce":"n","keyVersion":1,"extra":true}`
	if b, err := ParseBody([]byte(ok)); err != nil || b.Kind != "login" || b.KeyVersion != 1 {
		t.Fatalf("ParseBody(ok) = %+v, %v", b, err)
	}
	for body, want := range map[string]error{
		`nope`: ErrNotJSON,
		``:     ErrNotJSON,
		`[]`:   ErrBadEntry,
		`null`: ErrBadEntry,
		`{"kind":"login","meta":null,"ciphertext":"c","nonce":"n","keyVersion":1}`:                             ErrBadEntry,
		`{"kind":"","meta":{},"ciphertext":"c","nonce":"n","keyVersion":1}`:                                    ErrBadEntry,
		`{"kind":"seventeen-chars-x","meta":{},"ciphertext":"c","nonce":"n","keyVersion":1}`:                   ErrBadEntry,
		`{"kind":"login","meta":{},"ciphertext":"","nonce":"n","keyVersion":1}`:                                ErrBadEntry,
		`{"kind":"login","meta":{},"ciphertext":"c","nonce":"` + strings.Repeat("n", 65) + `","keyVersion":1}`: ErrBadEntry,
		`{"kind":"login","meta":{},"ciphertext":"c","nonce":"n","keyVersion":0}`:                               ErrBadEntry,
		`{"kind":"login","meta":{},"ciphertext":"c","nonce":"n","keyVersion":1000001}`:                         ErrBadEntry,
		`{"kind":"login","meta":{},"ciphertext":"c","nonce":"n","keyVersion":"1"}`:                             ErrBadEntry,
		`{"kind":"login","meta":{"url":"data://x"},"ciphertext":"c","nonce":"n","keyVersion":1}`:               ErrBadEntry,
		`{"kind":"login","meta":{"url":"HTTPS://x"},"ciphertext":"c","nonce":"n","keyVersion":1}`:              ErrBadEntry,
		strings.Repeat(" ", MaxBodyBytes+1):                                                                    ErrTooLarge,
	} {
		if _, err := ParseBody([]byte(body)); err != want {
			t.Errorf("ParseBody(%.60q) = %v, want %v", body, err, want)
		}
	}
}

func TestCheckMeta(t *testing.T) {
	sealedOK := map[string]any{"v": float64(2), "enc": map[string]any{"c": "x", "n": "y"}}
	for _, tc := range []struct {
		kind string
		meta map[string]any
		want string
	}{
		{"folder", map[string]any{}, ""},
		{"folder", map[string]any{"name": "x"}, "a folder's meta must be empty"},
		{"folder", sealedOK, ""},
		{"login", map[string]any{"name": " Mail "}, ""},
		{"passkey", map[string]any{"name": "Site"}, ""},
		{"login", map[string]any{"name": strings.Repeat("é", 120)}, ""},
		{"login", map[string]any{"name": strings.Repeat("😀", 61)}, "an entry needs a name of at most 120 characters"},
		{"login", map[string]any{"name": 5}, "an entry needs a name of at most 120 characters"},
		{"login", sealedOK, ""},
		{"login", map[string]any{"v": float64(2), "enc": map[string]any{"c": "x", "n": "y"}, "name": "x"}, "that sealed meta isn't valid"},
		{"login", map[string]any{"v": float64(2), "enc": map[string]any{"c": "x"}}, "that sealed meta isn't valid"},
		{"login", map[string]any{"v": float64(2), "enc": map[string]any{"c": "x", "n": "y"}, "folderId": ""}, "that sealed meta isn't valid"},
	} {
		err := checkMeta(tc.kind, tc.meta)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("checkMeta(%s, %v) = %q, want %q", tc.kind, tc.meta, got, tc.want)
		}
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter(func() time.Time { return now })
	for i := range RatePerMinute {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("request %d refused", i+1)
		}
	}
	if ok, wait := l.Allow("a"); ok || wait != RateWindow {
		t.Fatalf("request 61 = %v, wait %v", ok, wait)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("another account refused")
	}
	now = now.Add(RateWindow)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("still refused in the next window")
	}
}

// openStore is a migrated SQLite store, and a Postgres one too when
// TEST_DATABASE_URL is set.
func openStores(t *testing.T) map[string]*store.Store {
	t.Helper()
	urls := map[string]string{"sqlite": "sqlite://" + filepath.Join(t.TempDir(), "vault.db")}
	if pg := os.Getenv("TEST_DATABASE_URL"); pg != "" {
		store.ResetPostgres(t, pg)
		urls["postgres"] = pg
	}
	out := map[string]*store.Store{}
	for name, u := range urls {
		st, err := store.Open(context.Background(), u)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		if err := st.Migrate(context.Background()); err != nil {
			t.Fatal(err)
		}
		out[name] = st
	}
	return out
}

func mustExec(t *testing.T, st *store.Store, q string, args ...any) {
	t.Helper()
	if _, err := st.DB.ExecContext(context.Background(), st.Rebind(q), args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func countRows(t *testing.T, st *store.Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := st.DB.QueryRowContext(context.Background(), st.Rebind(q), args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// AC8: tombstones and soft-deleted teams older than 30 days go; newer ones
// and live entries stay.
func TestPurgeExpired(t *testing.T) {
	for name, st := range openStores(t) {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			ago := func(d time.Duration) string { return store.Stamp(now.Add(-d)) }
			const day = 24 * time.Hour
			uid := "user-1"
			oldTeam, newTeam := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
			mustExec(t, st, `INSERT INTO "user" (id, name, email) VALUES (?, 'U', 'u@example.com')`, uid)
			mustExec(t, st, `INSERT INTO team (id, name, slug, deleted_at) VALUES (?, 'Old', 'old', ?), (?, 'New', 'new', ?)`, oldTeam, ago(31*day), newTeam, ago(29*day))
			for _, team := range []string{oldTeam, newTeam} {
				mustExec(t, st, `INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, 'owner')`, team, uid)
				mustExec(t, st, `INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key) VALUES ('team', ?, ?, 1, 'w')`, team, uid)
				mustExec(t, st, `INSERT INTO vault (id, owner_kind, owner_id) VALUES (?, 'team', ?)`, newID(), team)
				mustExec(t, st, `INSERT INTO vault_audit (id, owner_kind, owner_id, action) VALUES (?, 'team', ?, 'entry.create')`, newID(), team)
				mustExec(t, st, `INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce) VALUES (?, 'team', ?, 'login', '{}', 'c', 'n')`, "entry-"+team[:8], team)
			}
			for id, deleted := range map[string]any{"gone-0001": ago(30*day + time.Minute), "kept-0001": ago(29 * day), "live-0001": nil} {
				mustExec(t, st, `INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce, deleted_at) VALUES (?, 'user', ?, 'login', '{}', 'c', 'n', ?)`, id, uid, deleted)
			}
			p, err := PurgeExpired(context.Background(), st, now)
			if err != nil || p != (Purged{Entries: 1, Teams: 1}) {
				t.Fatalf("PurgeExpired = %+v, %v", p, err)
			}
			for q, want := range map[string]int{
				`SELECT count(*) FROM vault_entry WHERE owner_kind = 'user'`:                                  2,
				`SELECT count(*) FROM vault_entry WHERE id = 'gone-0001'`:                                     0,
				`SELECT count(*) FROM team`:                                                                   1,
				`SELECT count(*) FROM team_member`:                                                            1,
				`SELECT count(*) FROM vault_entry WHERE owner_kind = 'team'`:                                  1,
				`SELECT count(*) FROM vault_member_key`:                                                       1,
				`SELECT count(*) FROM vault WHERE owner_kind = 'team'`:                                        1,
				`SELECT count(*) FROM vault_audit WHERE owner_kind = 'team'`:                                  1,
				`SELECT count(*) FROM vault_entry WHERE owner_kind = 'team' AND owner_id = '` + newTeam + `'`: 1,
			} {
				if n := countRows(t, st, q); n != want {
					t.Errorf("%s = %d, want %d", q, n, want)
				}
			}
		})
	}
}

// AC8: the job purges at once, then every interval, until stopped.
func TestRunPurge(t *testing.T) {
	st := openStores(t)["sqlite"]
	mustExec(t, st, `INSERT INTO "user" (id, name, email) VALUES ('u', 'U', 'u@example.com')`)
	mustExec(t, st, `INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce, deleted_at) VALUES ('gone-0001', 'user', 'u', 'login', '{}', 'c', 'n', ?)`,
		store.Stamp(time.Now().Add(-31*24*time.Hour)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunPurge(ctx, st, 20*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	deadline := time.Now().Add(5 * time.Second)
	for countRows(t, st, `SELECT count(*) FROM vault_entry`) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the first run didn't purge")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// A tombstone that ages while the job runs goes at a later tick.
	mustExec(t, st, `INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce, deleted_at) VALUES ('gone-0002', 'user', 'u', 'login', '{}', 'c', 'n', ?)`,
		store.Stamp(time.Now().Add(-31*24*time.Hour)))
	for countRows(t, st, `SELECT count(*) FROM vault_entry`) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("a later tick didn't purge")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RunPurge didn't stop")
	}
}
