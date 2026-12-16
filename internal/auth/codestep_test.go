// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

// signInForCode signs the admin in with the right password and returns the
// step that waits for a code.
func signInForCode(t *testing.T, s *Service) string {
	t.Helper()
	sess, err := s.SignIn(context.Background(), "admin@example.com", adminPassword, "10.0.0.1", "test")
	var need *CodeNeeded
	if sess != nil || !errors.As(err, &need) || need.ID == "" {
		t.Fatalf("sign-in with two-step verification on = %v, %v, want a code step", sess, err)
	}
	return need.ID
}

// US-P122.3.2 AC1, AC2, AC5: the password alone makes no session; a right code
// or a backup code ends the step once; an account without it signs in at once.
func TestCodeStep(t *testing.T) {
	eachDB(t, func(t *testing.T, s *Service, now *time.Time) {
		ctx := context.Background()
		u := withAdmin(t, s)
		if _, err := s.SignIn(ctx, u.Email, adminPassword, "10.0.0.1", "test"); err != nil {
			t.Fatalf("sign-in while off = %v", err)
		}
		secret, codes := turnOn(t, s, u)
		*now = now.Add(time.Minute)

		id := signInForCode(t, s)
		good := codeAt(t, secret, *now)
		if _, err := s.CompleteCodeStep(ctx, id, wrongCode(good), "10.0.0.1"); !errors.Is(err, ErrBadCode) {
			t.Fatalf("wrong code = %v", err)
		}
		if got, err := s.CompleteCodeStep(ctx, id, good, "10.0.0.1"); err != nil || got != u.ID {
			t.Fatalf("right code = %q, %v", got, err)
		}
		if _, err := s.CompleteCodeStep(ctx, id, codes[0], "10.0.0.1"); !errors.Is(err, ErrCodeStepOver) {
			t.Fatalf("a step used again = %v", err)
		}

		if got, err := s.CompleteCodeStep(ctx, signInForCode(t, s), codes[0], "10.0.0.1"); err != nil || got != u.ID {
			t.Fatalf("backup code = %q, %v", got, err)
		}
		if _, err := s.CompleteCodeStep(ctx, signInForCode(t, s), codes[0], "10.0.0.1"); !errors.Is(err, ErrBadCode) {
			t.Fatalf("a used backup code = %v", err)
		}
	})
}

// A step waits CodeStepTTL, and ends when two-step verification is turned off.
func TestCodeStepEnds(t *testing.T) {
	eachDB(t, func(t *testing.T, s *Service, now *time.Time) {
		ctx := context.Background()
		u := withAdmin(t, s)
		_, codes := turnOn(t, s, u)
		id := signInForCode(t, s)
		*now = now.Add(CodeStepTTL)
		if _, err := s.CompleteCodeStep(ctx, id, codes[0], "10.0.0.1"); !errors.Is(err, ErrCodeStepOver) {
			t.Fatalf("a step after 10 minutes = %v", err)
		}
		id = signInForCode(t, s)
		*now = now.Add(CodeStepTTL - time.Second)
		if _, err := s.CompleteCodeStep(ctx, id, codes[0], "10.0.0.1"); err != nil {
			t.Fatalf("a step just under 10 minutes = %v", err)
		}
		id = signInForCode(t, s)
		if err := s.DisableTwoFactor(ctx, u.ID, adminPassword); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CompleteCodeStep(ctx, id, codes[1], "10.0.0.1"); !errors.Is(err, ErrCodeStepOver) {
			t.Fatalf("a step once off = %v", err)
		}
	})
}

// US-P129.1.1 AC4: a bound step ends only with its own bind and within
// CodeStepTTL; another bind uses up neither a try nor the code.
func TestBoundCodeStep(t *testing.T) {
	eachDB(t, func(t *testing.T, s *Service, now *time.Time) {
		ctx := context.Background()
		u := withAdmin(t, s)
		_, codes := turnOn(t, s, u)
		begin := func() string {
			t.Helper()
			id, err := s.BeginBoundCodeStep(u.ID, u.Email, "10.0.0.1", "key-a")
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		id := begin()
		for range MaxCodeTries + 1 {
			if _, err := s.CompleteBoundCodeStep(ctx, id, "key-b", codes[0], "10.0.0.1"); !errors.Is(err, ErrCodeStepOver) {
				t.Fatalf("another bind = %v", err)
			}
		}
		if _, err := s.CompleteCodeStep(ctx, id, codes[0], "10.0.0.1"); !errors.Is(err, ErrCodeStepOver) {
			t.Fatalf("no bind = %v", err)
		}
		if got, err := s.CompleteBoundCodeStep(ctx, id, "key-a", codes[0], "10.0.0.1"); err != nil || got != u.ID {
			t.Fatalf("its own bind = %q, %v", got, err)
		}
		if _, err := s.CompleteBoundCodeStep(ctx, signInForCode(t, s), "key-a", codes[1], "10.0.0.1"); !errors.Is(err, ErrCodeStepOver) {
			t.Fatalf("a web sign-in's step with a bind = %v", err)
		}
		id = begin()
		*now = now.Add(CodeStepTTL)
		if _, err := s.CompleteBoundCodeStep(ctx, id, "key-a", codes[1], "10.0.0.1"); !errors.Is(err, ErrCodeStepOver) {
			t.Fatalf("a bound step after 10 minutes = %v", err)
		}
	})
}

// US-P122.3.2 AC3: the fifth wrong code ends the step and blocks the email and
// IP like wrong passwords do; the right password in between resets nothing.
func TestCodeStepLimit(t *testing.T) {
	eachDB(t, func(t *testing.T, s *Service, now *time.Time) {
		ctx := context.Background()
		u := withAdmin(t, s)
		secret, codes := turnOn(t, s, u)
		*now = now.Add(time.Minute)
		wrong := wrongCode(codeAt(t, secret, *now))

		id := signInForCode(t, s)
		for i := 1; i < MaxCodeTries; i++ {
			if _, err := s.CompleteCodeStep(ctx, id, wrong, "10.0.0.1"); !errors.Is(err, ErrBadCode) {
				t.Fatalf("wrong code %d = %v", i, err)
			}
		}
		second := signInForCode(t, s)
		if _, err := s.CompleteCodeStep(ctx, second, wrong, "10.0.0.1"); !errors.Is(err, ErrTooManySignInCodes) {
			t.Fatalf("fifth wrong code, on a new step = %v", err)
		}
		if _, err := s.CompleteCodeStep(ctx, second, codes[0], "10.0.0.1"); !errors.Is(err, ErrCodeStepOver) {
			t.Fatalf("a right code after the fifth wrong one = %v", err)
		}
		if _, err := s.CompleteCodeStep(ctx, id, codes[0], "10.0.0.1"); !errors.Is(err, ErrTooManyAttempts) {
			t.Fatalf("the other step while blocked = %v", err)
		}
		if _, err := s.SignIn(ctx, u.Email, adminPassword, "10.0.0.1", ""); !errors.Is(err, ErrTooManyAttempts) {
			t.Fatalf("the password while blocked = %v", err)
		}
		*now = now.Add(Window)
		if got, err := s.CompleteCodeStep(ctx, signInForCode(t, s), codeAt(t, secret, *now), "10.0.0.1"); err != nil || got != u.ID {
			t.Fatalf("after 15 minutes = %q, %v", got, err)
		}
	})
}

// One step takes MaxCodeTries wrong codes even from different client IPs.
func TestCodeStepTries(t *testing.T) {
	eachDB(t, func(t *testing.T, s *Service, now *time.Time) {
		ctx := context.Background()
		u := withAdmin(t, s)
		_, codes := turnOn(t, s, u)
		id := signInForCode(t, s)
		for i, ip := range []string{"10.0.1.1", "10.0.1.2", "10.0.1.3", "10.0.1.4", "10.0.1.5"} {
			want := ErrBadCode
			if i == MaxCodeTries-1 {
				want = ErrTooManySignInCodes
			}
			if _, err := s.CompleteCodeStep(ctx, id, "not a code", ip); !errors.Is(err, want) {
				t.Fatalf("wrong code %d = %v, want %v", i+1, err, want)
			}
		}
		if _, err := s.CompleteCodeStep(ctx, id, codes[0], "10.0.1.6"); !errors.Is(err, ErrCodeStepOver) {
			t.Fatalf("a right code after five wrong ones = %v", err)
		}
	})
}
