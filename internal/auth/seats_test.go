// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

// US-SH2.2.1 AC1–AC4 on a limit of 3 seats.
func TestSeatLimit(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	limit := 3
	s.SetSeatLimit(func(context.Context) (int, error) { return limit, nil })
	admin := withAdmin(t, s)
	m := member(t, s, admin, "m@example.com", "member password 1")
	if _, err := s.CreateInvite(ctx, admin.ID, "i@example.com"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Used(ctx); err != nil || n != 3 {
		t.Fatalf("Used = %d, %v; want 3", n, err)
	}
	if _, err := s.CreateInvite(ctx, admin.ID, "j@example.com"); !errors.Is(err, ErrSeatsFull) {
		t.Fatalf("4th invite: %v", err)
	}
	if _, err := s.SignUp(ctx, "", "o@example.com", "", "member password 2", true); !errors.Is(err, ErrSeatsFull) {
		t.Fatalf("open sign-up when full: %v", err)
	}

	// AC1: locking gives the seat back at once.
	if err := s.SetLocked(ctx, admin.ID, m.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignUp(ctx, "", "o@example.com", "", "member password 2", true); err != nil {
		t.Fatalf("open sign-up after a lock: %v", err)
	}
	// AC3: unlocking needs a seat.
	if err := s.SetLocked(ctx, admin.ID, m.ID, false); !errors.Is(err, ErrSeatsFull) {
		t.Fatalf("unlock when full: %v", err)
	}

	// AC4: over the limit, the users who are in still sign in.
	limit = 1
	if _, err := s.SignIn(ctx, "o@example.com", "member password 2", "127.0.0.1", "test"); err != nil {
		t.Fatalf("sign-in over the limit: %v", err)
	}
}

// US-SH2.2.1 AC1: only invite links that are live hold a seat, and a link
// stops counting as soon as it is used.
func TestUsedCountsLiveInvitesOnly(t *testing.T) {
	s, clock := newService(t)
	ctx := context.Background()
	admin := withAdmin(t, s)
	a, err := s.CreateInvite(ctx, admin.ID, "a@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.Used(ctx); err != nil || n != 2 {
		t.Fatalf("Used = %d, %v; want 2 (the admin and the live invite)", n, err)
	}
	if _, err := s.SignUp(ctx, a.Token, "", "", "member password 1", false); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Used(ctx); err != nil || n != 2 {
		t.Fatalf("Used = %d, %v; want 2: the account replaced its link, it isn't counted twice", n, err)
	}
	if _, err := s.CreateInvite(ctx, admin.ID, "b@example.com"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Used(ctx); err != nil || n != 3 {
		t.Fatalf("Used = %d, %v; want 3", n, err)
	}
	*clock = clock.Add(InviteTTL + time.Hour)
	if n, err := s.Used(ctx); err != nil || n != 2 {
		t.Fatalf("Used = %d, %v; want 2: the expired invite holds no seat", n, err)
	}
}
