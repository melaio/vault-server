// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/melaio/vault-server/internal/store"
)

// US-SH3.3.1 AC2–AC4.
func TestApproveModeSignUp(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	withAdmin(t, s)
	// Every seat is taken: a pending sign-up still works (AC4).
	s.SetSeatLimit(func(context.Context) (int, error) { return 1, nil })
	const password = "pending password 1"
	u, err := s.SignUpMode(ctx, "", "P@Example.com", "", password, SignupApprove)
	if err != nil || !u.Pending || u.Email != "p@example.com" {
		t.Fatalf("approve sign-up = %+v, %v", u, err)
	}
	if n, err := s.Used(ctx); err != nil || n != 1 {
		t.Fatalf("seats used = %d, %v; want 1 (the admin)", n, err)
	}
	// AC3: the right password learns it waits; a wrong one doesn't.
	if _, err := s.SignIn(ctx, "p@example.com", "a wrong password", "10.0.0.1", ""); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("wrong password = %v", err)
	}
	if _, err := s.SignIn(ctx, "p@example.com", password, "10.0.0.1", ""); !errors.Is(err, ErrPending) {
		t.Fatalf("pending sign-in = %v", err)
	}
	// No session or admin right, whatever the way in.
	if _, err := s.CreateSession(ctx, u.ID, "", ""); !errors.Is(err, ErrNoSession) {
		t.Fatalf("session of a pending account = %v", err)
	}
	if _, err := s.st.DB.Exec(`UPDATE "user" SET role = ? WHERE id = ?`, RoleAdmin, u.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.IsAdmin(ctx, u.ID); err != nil || ok {
		t.Fatalf("pending admin = %v, %v", ok, err)
	}
	// The same email again is taken; invite mode still needs a link.
	if _, err := s.SignUpMode(ctx, "", "p@example.com", "", password, SignupApprove); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("second sign-up = %v", err)
	}
	if _, err := s.SignUpMode(ctx, "", "q@example.com", "", password, SignupInvite); !errors.Is(err, ErrInviteNeeded) {
		t.Fatalf("invite mode = %v", err)
	}
	// Open mode still takes a seat.
	if _, err := s.SignUpMode(ctx, "", "q@example.com", "", password, SignupOpen); !errors.Is(err, ErrSeatsFull) {
		t.Fatalf("open mode, no seat = %v", err)
	}
}

// A team invitation authorizes a sign-up whatever SIGNUP_MODE is; the account
// waits for an admin unless sign-up is open (API-AUTH-SIGNUP).
func TestTeamInviteSignUp(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	withAdmin(t, s)
	const password = "team invitation password"
	u, err := s.SignUpTeam(ctx, "T@Example.com", "", password, true)
	if err != nil || !u.Pending || u.Email != "t@example.com" {
		t.Fatalf("team sign-up = %+v, %v", u, err)
	}
	if _, err := s.SignIn(ctx, "t@example.com", password, "10.0.0.1", ""); !errors.Is(err, ErrPending) {
		t.Fatalf("pending sign-in = %v", err)
	}
	u, err = s.SignUpTeam(ctx, "o@example.com", "", password, false)
	if err != nil || u.Pending {
		t.Fatalf("open team sign-up = %+v, %v", u, err)
	}
}

// US-SH3.3.1 AC4: at most MaxPending sign-ups wait.
func TestTooManyPending(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	withAdmin(t, s)
	now := s.stamp(0)
	for i := 0; i < MaxPending; i++ {
		if _, err := s.st.DB.Exec(`INSERT INTO "user" (id, name, email, role, pending_at, created_at, updated_at) VALUES (?, 'p', ?, 'user', ?, ?, ?)`,
			fmt.Sprintf("p%d", i), fmt.Sprintf("p%d@example.com", i), now, now, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SignUpMode(ctx, "", "late@example.com", "", "pending password 1", SignupApprove); !errors.Is(err, ErrTooManyPending) {
		t.Fatalf("sign-up over the cap = %v", err)
	}
	if _, err := s.st.DB.Exec(`DELETE FROM "user" WHERE id = 'p0'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignUpMode(ctx, "", "late@example.com", "", "pending password 1", SignupApprove); err != nil {
		t.Fatalf("sign-up under the cap = %v", err)
	}
	_ = store.TimeLayout
}
