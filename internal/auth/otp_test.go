// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A team invitation's sign-up goes through the email code too, and keeps its
// pending state (API-AUTH-SIGNUP-VERIFY).
func TestSignUpCodeTeam(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	withAdmin(t, s)
	p, err := s.BeginTeamSignUp(ctx, "t@example.com", "", "a long enough password", true)
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.CompleteSignUp(ctx, p.ID, p.Code)
	if err != nil || !u.Pending || u.Email != "t@example.com" {
		t.Fatalf("team code sign-up = %+v, %v", u, err)
	}
}

func wrongCode(good string) string {
	if good == "000000" {
		return "111111"
	}
	return "000000"
}

func TestSignUpCode(t *testing.T) {
	s, now := newService(t)
	withAdmin(t, s)
	ctx := context.Background()
	p, err := s.BeginSignUp(ctx, "", "New@Example.com", "New", "a long enough password", SignupOpen)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Code) != 6 || p.Email != "new@example.com" {
		t.Fatalf("pending = %+v", p)
	}
	if _, err := s.CompleteSignUp(ctx, p.ID, wrongCode(p.Code)); !errors.Is(err, ErrBadCode) {
		t.Fatalf("wrong code = %v", err)
	}
	u, err := s.CompleteSignUp(ctx, p.ID, p.Code)
	if err != nil {
		t.Fatal(err)
	}
	if u.Pending || u.Email != "new@example.com" {
		t.Fatalf("user = %+v", u)
	}
	if _, err := s.SignIn(ctx, u.Email, "a long enough password", "203.0.113.1", "test"); err != nil {
		t.Fatalf("sign in = %v", err)
	}
	if _, err := s.CompleteSignUp(ctx, p.ID, p.Code); !errors.Is(err, ErrBadCode) {
		t.Fatalf("reused code = %v", err)
	}
	p2, err := s.BeginSignUp(ctx, "", "late@example.com", "", "another long password", SignupOpen)
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(OTPTTL + time.Minute)
	if _, err := s.CompleteSignUp(ctx, p2.ID, p2.Code); !errors.Is(err, ErrBadCode) {
		t.Fatalf("expired code = %v", err)
	}
}

func TestSignUpCodeAttempts(t *testing.T) {
	s, _ := newService(t)
	withAdmin(t, s)
	ctx := context.Background()
	p, err := s.BeginSignUp(ctx, "", "tries@example.com", "", "a long enough password", SignupOpen)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxOTPTries; i++ {
		if _, err := s.CompleteSignUp(ctx, p.ID, wrongCode(p.Code)); !errors.Is(err, ErrBadCode) {
			t.Fatalf("try %d = %v", i+1, err)
		}
	}
	if _, err := s.CompleteSignUp(ctx, p.ID, p.Code); !errors.Is(err, ErrTooManyCodes) {
		t.Fatalf("after %d tries = %v", MaxOTPTries, err)
	}
}

func TestSignUpCodeApprove(t *testing.T) {
	s, _ := newService(t)
	withAdmin(t, s)
	ctx := context.Background()
	p, err := s.BeginSignUp(ctx, "", "wait@example.com", "", "a long enough password", SignupApprove)
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.CompleteSignUp(ctx, p.ID, p.Code)
	if err != nil {
		t.Fatal(err)
	}
	if !u.Pending {
		t.Fatalf("approve sign-up = %+v, want pending", u)
	}
}
