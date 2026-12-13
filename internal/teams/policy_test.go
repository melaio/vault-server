// SPDX-License-Identifier: AGPL-3.0-only

package teams

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/melaio/vault-server/internal/store"
)

// policyStore is a migrated database with an admin and a plain account.
func policyStore(t *testing.T) (st *store.Store, admin, user, other string) {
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
	admin, user, other = newID(), newID(), newID()
	for _, u := range []struct{ id, email, role string }{
		{admin, "admin@example.com", "root"},
		{user, "user@example.com", "user"},
		{other, "other@example.com", "user"},
	} {
		if _, err := st.DB.ExecContext(ctx, st.Rebind(`INSERT INTO "user" (id, name, email, role) VALUES (?, ?, ?, ?)`), u.id, u.email, u.email, u.role); err != nil {
			t.Fatal(err)
		}
	}
	return st, admin, user, other
}

func TestPolicyDefaultsToEveryone(t *testing.T) {
	st, admin, user, _ := policyStore(t)
	ctx := context.Background()
	p, err := PolicyOf(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != PolicyAll || len(p.Users) != 0 {
		t.Fatalf("default policy = %+v, want all with no accounts", p)
	}
	for _, id := range []string{admin, user} {
		if ok, err := CanCreate(ctx, st, id); err != nil || !ok {
			t.Errorf("CanCreate(%s) = %v, %v; want true", id, ok, err)
		}
	}
}

func TestPolicyList(t *testing.T) {
	st, admin, user, other := policyStore(t)
	ctx := context.Background()
	p, err := SetPolicy(ctx, st, PolicyList, []string{user, user})
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != PolicyList || len(p.Users) != 1 || p.Users[0].ID != user {
		t.Fatalf("policy = %+v, want list with %s once", p, user)
	}
	if ok, _ := CanCreate(ctx, st, user); !ok {
		t.Error("a listed account may not create a team")
	}
	if ok, _ := CanCreate(ctx, st, other); ok {
		t.Error("an account outside the list may create a team")
	}
	if ok, _ := CanCreate(ctx, st, admin); !ok {
		t.Error("an admin may not create a team")
	}
	var te *Error
	if _, err := Create(ctx, st, other, "Ops"); !errors.As(err, &te) || te.Status != 403 {
		t.Fatalf("Create by an unlisted account = %v, want a 403 team error", err)
	}
	if _, err := SetPolicy(ctx, st, PolicyAll, nil); err != nil {
		t.Fatal(err)
	}
	if ok, _ := CanCreate(ctx, st, other); !ok {
		t.Error("after switching back to all, an account may not create a team")
	}
}

func TestPolicyRefusesBadInput(t *testing.T) {
	st, _, _, _ := policyStore(t)
	ctx := context.Background()
	var te *Error
	if _, err := SetPolicy(ctx, st, "nobody", nil); !errors.As(err, &te) || te.Status != 400 {
		t.Errorf("a bad mode = %v, want a 400 team error", err)
	}
	if _, err := SetPolicy(ctx, st, PolicyList, []string{newID()}); !errors.As(err, &te) || te.Status != 400 {
		t.Errorf("an unknown account = %v, want a 400 team error", err)
	}
}
