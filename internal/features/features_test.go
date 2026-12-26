// SPDX-License-Identifier: AGPL-3.0-only

package features

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/melaio/vault-server/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "vault.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestDefaultsApplyUntilSaved(t *testing.T) {
	st, ctx := newStore(t), context.Background()
	if f, err := Of(ctx, st, Defaults()); err != nil || f != Defaults() {
		t.Fatalf("Of = %+v, %v; want every feature on", f, err)
	}
	env := Defaults()
	env.Teams = false
	if f, err := Of(ctx, st, env); err != nil || f != env {
		t.Fatalf("Of = %+v, %v; want the settings %+v", f, err, env)
	}
	// An empty change saves nothing: the settings still apply.
	if f, err := Set(ctx, st, env, map[string]any{}); err != nil || f != env {
		t.Fatalf("empty Set = %+v, %v", f, err)
	}
	if f, _ := Of(ctx, st, Defaults()); f != Defaults() {
		t.Fatalf("an empty Set saved %+v", f)
	}
}

func TestSavedWinsOverSettings(t *testing.T) {
	st, ctx := newStore(t), context.Background()
	if _, err := Set(ctx, st, Defaults(), map[string]any{SSHSync: false}); err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.SSHSync = false
	if f, err := Of(ctx, st, Flags{}); err != nil || f != want {
		t.Fatalf("with every setting off: %+v, %v; want the saved %+v", f, err, want)
	}
	// A second change keeps the first.
	want.ShareLinks = false
	if f, err := Set(ctx, st, Flags{}, map[string]any{ShareLinks: false}); err != nil || f != want {
		t.Fatalf("second Set = %+v, %v; want %+v", f, err, want)
	}
}

// A value saved before a feature existed leaves that feature to the settings.
func TestSavedWithoutAFeature(t *testing.T) {
	st, ctx := newStore(t), context.Background()
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO server_meta (key, value) VALUES ('features', '{"teams":false}')`); err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.Teams = false
	if f, err := Of(ctx, st, Defaults()); err != nil || f != want {
		t.Fatalf("Of = %+v, %v; want %+v", f, err, want)
	}
}

func TestSetRefusesBadInput(t *testing.T) {
	st, ctx := newStore(t), context.Background()
	for _, patch := range []map[string]any{
		{"nope": true},
		{"SSHSync": true},
		{SSHSync: "false"},
		{SSHSync: nil},
		{SSHSync: 0.0},
		{Teams: false, "nope": false},
	} {
		var fe *Error
		if _, err := Set(ctx, st, Defaults(), patch); !errors.As(err, &fe) || fe.Status != 400 || fe.Feature != "" {
			t.Errorf("Set(%v) = %v, want a 400 error", patch, err)
		}
	}
	if f, _ := Of(ctx, st, Defaults()); f != Defaults() {
		t.Errorf("a refused change was saved: %+v", f)
	}
}

func TestCheckKind(t *testing.T) {
	for kind, feature := range map[string]string{
		"ssh": SSHSync, "key": SSHSync, "snippet": SSHSync, "db": DBSync, "broker": DBSync,
	} {
		if err := Defaults().CheckKind(kind); err != nil {
			t.Errorf("%s while on: %v", kind, err)
		}
		var fe *Error
		if err := (Flags{}).CheckKind(kind); !errors.As(err, &fe) || fe.Status != 403 || fe.Feature != feature || fe.Msg == "" {
			t.Errorf("%s while off = %v, want a 403 for %s", kind, err, feature)
		}
	}
	for _, kind := range []string{"login", "note", "env", "folder", "passkey"} {
		if err := (Flags{}).CheckKind(kind); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
}
