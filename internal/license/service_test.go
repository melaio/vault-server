// SPDX-License-Identifier: AGPL-3.0-only

package license

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

var (
	expiry = time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	later  = time.Date(2028, 6, 1, 0, 0, 0, 0, time.UTC)
)

// fakeChecker stands in for the EE module: "good" and "later" are keys for
// 20 users, every other key is refused.
type fakeChecker struct{}

func (fakeChecker) Edition() string { return "ee" }

func (fakeChecker) Check(key string, _ time.Time) (Status, error) {
	switch key {
	case "":
		return Free(), nil
	case "good":
		return Status{Plan: PlanTeam, Seats: 20, LicenseID: "lic-1", Customer: "Example", ExpiresAt: expiry}, nil
	case "later":
		return Status{Plan: PlanTeam, Seats: 30, LicenseID: "lic-2", Customer: "Example", ExpiresAt: later}, nil
	}
	return Free(), errors.New("that license key isn't valid")
}

func newTestService(t *testing.T, env string) (*Service, *time.Time) {
	t.Helper()
	Register(fakeChecker{})
	t.Cleanup(func() { Register(nil) })
	ctx := context.Background()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "vault.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	s := NewService(st, env)
	now := expiry.Add(-60 * 24 * time.Hour)
	s.now = func() time.Time { return now }
	return s, &now
}

func state(t *testing.T, s *Service) State {
	t.Helper()
	st, err := s.State(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// US-SH2.2.2 AC1, AC2.
func TestAt(t *testing.T) {
	key := Status{Plan: PlanTeam, Seats: 20, ExpiresAt: expiry}
	day := 24 * time.Hour
	for name, c := range map[string]struct {
		now   time.Time
		plan  Plan
		seats int
		grace bool
	}{
		"before":          {expiry.Add(-day), PlanTeam, 20, false},
		"in grace":        {expiry.Add(day), PlanTeam, 20, true},
		"last grace day":  {expiry.Add(GracePeriod - time.Second), PlanTeam, 20, true},
		"after the grace": {expiry.Add(GracePeriod), PlanExpired, FreeSeats, false},
	} {
		got := At(key, c.now)
		if got.Plan != c.plan || got.Seats != c.seats || got.Grace != c.grace {
			t.Errorf("%s: At = %+v", name, got)
		}
	}
	if got := At(Free(), expiry); got != Free() {
		t.Errorf("free: At = %+v", got)
	}
}

// US-SH2.1.2 AC3, AC4.
func TestServiceKey(t *testing.T) {
	s, _ := newTestService(t, "")
	ctx := context.Background()
	if st := state(t, s); st.Plan != PlanFree || st.Seats != FreeSeats || st.Source != SourceNone {
		t.Fatalf("no key: %+v", st)
	}
	var ke *KeyError
	if _, err := s.Set(ctx, "nope"); !errors.As(err, &ke) || err.Error() != "that license key isn't valid" {
		t.Fatalf("bad key: %v", err)
	}
	if _, err := s.Set(ctx, "  "); !errors.As(err, &ke) {
		t.Fatalf("empty key: %v", err)
	}
	if st, err := s.Set(ctx, "good"); err != nil || st.Plan != PlanTeam || st.Seats != 20 || st.Source != SourceAdmin || st.LicenseID != "lic-1" {
		t.Fatalf("good key: %+v %v", st, err)
	}
	if _, err := s.Set(ctx, "nope"); err == nil {
		t.Fatal("bad key after a good one was taken")
	}
	if st := state(t, s); st.Seats != 20 {
		t.Fatalf("a refused key replaced the saved one: %+v", st)
	}
	if st, err := s.Clear(ctx); err != nil || st.Plan != PlanFree || st.Source != SourceNone {
		t.Fatalf("clear: %+v %v", st, err)
	}

	env := NewService(s.st, "good")
	env.now = s.now
	if st := state(t, env); st.Source != SourceEnv || st.Seats != 20 {
		t.Fatalf("LICENSE_KEY: %+v", st)
	}
	if _, err := env.Set(ctx, "later"); !errors.Is(err, ErrSetByEnv) {
		t.Fatalf("Set with LICENSE_KEY: %v", err)
	}
	if _, err := env.Clear(ctx); !errors.Is(err, ErrSetByEnv) {
		t.Fatalf("Clear with LICENSE_KEY: %v", err)
	}
	if st := state(t, NewService(s.st, "nope")); st.Plan != PlanFree || st.Refused == nil {
		t.Fatalf("refused LICENSE_KEY: %+v", st)
	}
}

// US-SH2.2.2 AC1–AC3.
func TestServiceExpiry(t *testing.T) {
	s, now := newTestService(t, "")
	ctx := context.Background()
	if _, err := s.Set(ctx, "good"); err != nil {
		t.Fatal(err)
	}
	*now = expiry.Add(24 * time.Hour)
	if st := state(t, s); st.Plan != PlanTeam || !st.Grace || st.Seats != 20 {
		t.Fatalf("in grace: %+v", st)
	}
	*now = expiry.Add(GracePeriod + time.Hour)
	if n, _ := s.Seats(ctx); n != FreeSeats {
		t.Fatalf("after the grace: %d seats", n)
	}
	if st := state(t, s); st.Plan != PlanExpired || st.Grace {
		t.Fatalf("after the grace: %+v", st)
	}
	if st, err := s.Set(ctx, "later"); err != nil || st.Plan != PlanTeam || st.Seats != 30 {
		t.Fatalf("new key: %+v %v", st, err)
	}
}

// US-SH2.2.2 AC4: turning the clock back doesn't bring an expired key back.
func TestServiceClockBack(t *testing.T) {
	s, now := newTestService(t, "")
	ctx := context.Background()
	if _, err := s.Set(ctx, "good"); err != nil {
		t.Fatal(err)
	}
	*now = expiry.Add(GracePeriod + time.Hour)
	if st := state(t, s); st.Plan != PlanExpired {
		t.Fatalf("expired: %+v", st)
	}
	*now = expiry.Add(-365 * 24 * time.Hour)
	if st := state(t, s); st.Plan != PlanExpired || st.Seats != FreeSeats {
		t.Fatalf("clock turned back: %+v", st)
	}
	if got, err := s.Now(ctx); err != nil || got.Before(expiry.Add(GracePeriod)) {
		t.Fatalf("Now = %v, %v", got, err)
	}
}
