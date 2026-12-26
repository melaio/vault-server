// SPDX-License-Identifier: AGPL-3.0-only

package teams

import (
	"context"
	"errors"
	"testing"
)

// US-P133.1.1 AC1, AC3, AC4: a member, then removed, rotated, back, and gone
// by themselves.
func TestOffboard(t *testing.T) {
	st, admin, owner, member := policyStore(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.DB.ExecContext(ctx, st.Rebind(q), args...); err != nil {
			t.Fatal(err)
		}
	}
	offboard := func(teams int) *Offboarding {
		t.Helper()
		out, err := Offboard(ctx, st, member)
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Teams) != teams {
			t.Fatalf("teams = %+v, want %d", out.Teams, teams)
		}
		return out
	}
	join := func(teamID string) {
		t.Helper()
		exec(`INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, 'member')`, teamID, member)
	}
	wrap := func(teamID, userID string, version int) {
		t.Helper()
		exec(`INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key) VALUES ('team', ?, ?, ?, 'wrapped')`, teamID, userID, version)
	}

	if got := offboard(0); got.Email != "other@example.com" || got.Locked || got.Teams == nil {
		t.Fatalf("no teams = %+v", got)
	}

	ops, err := Create(ctx, st, owner, "Ops")
	if err != nil {
		t.Fatal(err)
	}
	join(ops.ID)
	wrap(ops.ID, owner, 1)
	wrap(ops.ID, member, 1)
	const old, later = "2025-01-01T00:00:00.000Z", "2099-01-01T00:00:00.000Z"
	for _, e := range []struct {
		id, kind, created string
		deleted           any
	}{
		{"e-1-login", "login", old, nil},
		{"e-2-note", "note", old, nil},
		{"e-3-folder", "folder", old, nil},
		{"e-4-trash", "login", old, old},
		{"e-5-later", "login", later, nil},
	} {
		exec(`INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce, created_at, updated_at, deleted_at)
VALUES (?, 'team', ?, ?, '{}', 'sealed', 'nonce', ?, ?, ?)`, e.id, ops.ID, e.kind, e.created, e.created, e.deleted)
	}

	got := offboard(1).Teams[0]
	if got.Access != AccessMember || got.Role != "member" || got.EndedAt != nil || got.KeyState != KeyCurrent || got.ItemCount != 3 ||
		got.Owner == nil || *got.Owner != "user@example.com" {
		t.Fatalf("member = %+v", got)
	}

	// Removed: the key waits for a rotation, and later items don't count.
	if err := AdminRemove(ctx, st, admin, ops.ID, member); err != nil {
		t.Fatal(err)
	}
	got = offboard(1).Teams[0]
	if got.Access != AccessRemoved || got.Role != "" || got.EndedAt == nil || got.KeyState != KeyRotate || got.KeyVersion != 2 {
		t.Fatalf("removed = %+v", got)
	}
	if got.ItemCount != 2 || len(got.Items) != 2 || got.Items[0].ID != "e-1-login" || got.Items[1].Kind != "note" {
		t.Fatalf("items = %+v", got.Items)
	}
	wrap(ops.ID, owner, 2)
	if got = offboard(1).Teams[0]; got.KeyState != KeyCurrent {
		t.Fatalf("rotated = %+v", got)
	}

	// Back in the team, then gone by themselves: the last way out counts.
	exec(`UPDATE team_audit SET at = ? WHERE action = 'member.remove'`, old)
	join(ops.ID)
	if got = offboard(1).Teams[0]; got.Access != AccessMember {
		t.Fatalf("back = %+v", got)
	}
	if err := Leave(ctx, st, member, ops.ID); err != nil {
		t.Fatal(err)
	}
	if got = offboard(1).Teams[0]; got.Access != AccessLeft || got.KeyState != KeyRotate || *got.EndedAt == old {
		t.Fatalf("left = %+v", got)
	}

	// A team with no key and no item has nothing to rotate; teams go by name.
	empty, err := Create(ctx, st, owner, "empty")
	if err != nil {
		t.Fatal(err)
	}
	join(empty.ID)
	if err := AdminRemove(ctx, st, admin, empty.ID, member); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE "user" SET disabled_at = ? WHERE id = ?`, old, member)
	all := offboard(2)
	if !all.Locked || all.Teams[0].Name != "empty" || all.Teams[0].KeyState != KeyNone || all.Teams[1].Name != "Ops" {
		t.Fatalf("two teams = %+v", all)
	}

	// A deleted team is out of the list.
	if err := Delete(ctx, st, owner, ops.ID); err != nil {
		t.Fatal(err)
	}
	offboard(1)

	var refused *Error
	if _, err := Offboard(ctx, st, "nope"); !errors.As(err, &refused) || refused.Status != 404 {
		t.Fatalf("unknown account = %v", err)
	}
}
