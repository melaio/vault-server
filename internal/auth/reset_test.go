// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPasswordReset(t *testing.T) {
	s, now := newService(t)
	admin := withAdmin(t, s)
	ctx := context.Background()

	// No account: no link, and no error either.
	if l, err := s.BeginReset(ctx, "nobody@example.com"); err != nil || l != nil {
		t.Fatalf("no account = %+v, %v", l, err)
	}
	sess, err := s.CreateSession(ctx, admin.ID, "203.0.113.1", "test")
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.BeginReset(ctx, "Admin@Example.com")
	if err != nil || l == nil || l.Email != "admin@example.com" || l.Token == "" {
		t.Fatalf("link = %+v, %v", l, err)
	}
	if e, err := s.ResetEmail(ctx, l.Token); err != nil || e != "admin@example.com" {
		t.Fatalf("ResetEmail = %q, %v", e, err)
	}
	if _, err := s.CompleteReset(ctx, l.Token, "short"); !errors.Is(err, ErrShortPassword) {
		t.Fatalf("short password = %v", err)
	}
	id, err := s.CompleteReset(ctx, l.Token, "a brand new password")
	if err != nil || id != admin.ID {
		t.Fatalf("CompleteReset = %q, %v", id, err)
	}
	if _, err := s.SessionByToken(ctx, sess.Token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("old session after reset = %v", err)
	}
	if _, err := s.SignIn(ctx, admin.Email, adminPassword, "203.0.113.2", "test"); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("old password = %v", err)
	}
	if _, err := s.SignIn(ctx, admin.Email, "a brand new password", "203.0.113.2", "test"); err != nil {
		t.Fatalf("new password = %v", err)
	}
	// A link works once.
	if _, err := s.CompleteReset(ctx, l.Token, "another new password"); !errors.Is(err, ErrBadReset) {
		t.Fatalf("reused link = %v", err)
	}
	// A new link replaces the earlier one.
	first, _ := s.BeginReset(ctx, admin.Email)
	second, _ := s.BeginReset(ctx, admin.Email)
	if _, err := s.ResetEmail(ctx, first.Token); !errors.Is(err, ErrBadReset) {
		t.Fatalf("replaced link = %v", err)
	}
	// A link ends after ResetTTL.
	*now = now.Add(ResetTTL + time.Second)
	if _, err := s.CompleteReset(ctx, second.Token, "another new password"); !errors.Is(err, ErrBadReset) {
		t.Fatalf("expired link = %v", err)
	}
}
