// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// eachDB runs a check on a new SQLite database, and on Postgres too when
// TEST_DATABASE_URL is set; now is the clock the Service reads.
func eachDB(t *testing.T, run func(t *testing.T, s *Service, now *time.Time)) {
	t.Helper()
	urls := map[string]string{"sqlite": "sqlite://" + filepath.Join(t.TempDir(), "vault.db")}
	if pg := os.Getenv("TEST_DATABASE_URL"); pg != "" {
		urls["postgres"] = pg
	}
	for name, url := range urls {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			if name == "postgres" {
				store.ResetPostgres(t, url)
			}
			st, err := store.Open(ctx, url)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { st.Close() })
			if err := st.Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			s := New(st)
			now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
			s.now = func() time.Time { return now }
			run(t, s, &now)
		})
	}
}

// codeAt is the code an authenticator app shows at a time.
func codeAt(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	key, err := b32.DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	return totpCode(key, totpStep(at))
}

func turnOn(t *testing.T, s *Service, u *User) (secret string, codes []string) {
	t.Helper()
	ctx := context.Background()
	secret, err := s.BeginTwoFactor(ctx, u.ID, adminPassword)
	if err != nil {
		t.Fatal(err)
	}
	if codes, err = s.EnableTwoFactor(ctx, u.ID, secret, codeAt(t, secret, s.now())); err != nil {
		t.Fatal(err)
	}
	return secret, codes
}

func wantOn(t *testing.T, s *Service, u *User, want bool) {
	t.Helper()
	if on, err := s.TwoFactorOn(context.Background(), u.ID); err != nil || on != want {
		t.Fatalf("TwoFactorOn = %v, %v, want %v", on, err, want)
	}
}

// The test vectors of RFC 6238, appendix B (SHA-1), cut to 6 digits.
func TestTOTPVectors(t *testing.T) {
	key := []byte("12345678901234567890")
	for at, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471",
		1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got := totpCode(key, totpStep(time.Unix(at, 0))); got != want {
			t.Errorf("code at %d = %s, want %s", at, got, want)
		}
	}
}

// US-P122.3.1 AC1: a setup needs the password, and only a right first code
// turns two-step verification on.
func TestTwoFactorEnable(t *testing.T) {
	eachDB(t, func(t *testing.T, s *Service, now *time.Time) {
		ctx := context.Background()
		u := withAdmin(t, s)
		if _, err := s.BeginTwoFactor(ctx, u.ID, "not the password"); !errors.Is(err, ErrWrongPassword) {
			t.Fatalf("setup with a wrong password = %v", err)
		}
		if _, err := s.EnableTwoFactor(ctx, u.ID, "", "123456"); !errors.Is(err, ErrTwoFactorSetup) {
			t.Fatalf("a code without a setup = %v", err)
		}
		secret, err := s.BeginTwoFactor(ctx, u.ID, adminPassword)
		if err != nil || len(secret) != 32 {
			t.Fatalf("setup = %q, %v", secret, err)
		}
		wantOn(t, s, u, false)
		if _, err := s.EnableTwoFactor(ctx, u.ID, secret, wrongCode(codeAt(t, secret, *now))); !errors.Is(err, ErrBadCode) {
			t.Fatalf("wrong code = %v", err)
		}
		wantOn(t, s, u, false)
		// Without the secret the password step gave, a code is worth nothing.
		if _, err := s.EnableTwoFactor(ctx, u.ID, randomBase32(totpKeyLen), codeAt(t, secret, *now)); !errors.Is(err, ErrTwoFactorSetup) {
			t.Fatalf("another secret = %v", err)
		}
		*now = now.Add(TwoFactorSetupTTL)
		if _, err := s.EnableTwoFactor(ctx, u.ID, secret, codeAt(t, secret, *now)); !errors.Is(err, ErrTwoFactorSetup) {
			t.Fatalf("an expired setup = %v", err)
		}
		wantOn(t, s, u, false)
		turnOn(t, s, u)
		wantOn(t, s, u, true)
		if _, err := s.BeginTwoFactor(ctx, u.ID, adminPassword); !errors.Is(err, ErrTwoFactorOn) {
			t.Fatalf("a setup while on = %v", err)
		}
	})
}

// US-P122.3.1 AC2: 10 different backup codes, kept only as hashes; each works
// once.
func TestTwoFactorBackupCodes(t *testing.T) {
	eachDB(t, func(t *testing.T, s *Service, now *time.Time) {
		ctx := context.Background()
		u := withAdmin(t, s)
		_, codes := turnOn(t, s, u)
		if len(codes) != 10 {
			t.Fatalf("%d backup codes, want 10", len(codes))
		}
		hashes := map[string]bool{}
		form := regexp.MustCompile(`^[A-Z2-7]{4}(-[A-Z2-7]{4}){3}$`)
		for _, c := range codes {
			if !form.MatchString(c) {
				t.Errorf("backup code %q", c)
			}
			hashes[codeHash(u.ID, cleanCode(c))] = true
		}
		rows, err := s.st.DB.QueryContext(ctx, s.q(`SELECT code_hash FROM two_factor_backup_code WHERE user_id = ?`), u.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var h string
			if err := rows.Scan(&h); err != nil {
				t.Fatal(err)
			}
			if len(h) != 64 || !hashes[h] {
				t.Errorf("stored %q isn't the hash of a code", h)
			}
			n++
		}
		if err := rows.Err(); err != nil || n != 10 || len(hashes) != 10 {
			t.Fatalf("%d stored, %d different, %v: want 10", n, len(hashes), err)
		}
		rows.Close()
		if err := s.VerifyTwoFactor(ctx, u.ID, codes[0]); err != nil {
			t.Fatalf("a backup code = %v", err)
		}
		if err := s.VerifyTwoFactor(ctx, u.ID, codes[0]); !errors.Is(err, ErrBadCode) {
			t.Fatalf("a used backup code = %v", err)
		}
	})
}

// US-P122.3.1 AC3: turning it off and making new codes need the password; new
// codes end the old ones.
func TestTwoFactorDisableAndNewCodes(t *testing.T) {
	eachDB(t, func(t *testing.T, s *Service, now *time.Time) {
		ctx := context.Background()
		u := withAdmin(t, s)
		if _, err := s.NewBackupCodes(ctx, u.ID, adminPassword); !errors.Is(err, ErrTwoFactorOff) {
			t.Fatalf("new codes while off = %v", err)
		}
		if err := s.DisableTwoFactor(ctx, u.ID, adminPassword); !errors.Is(err, ErrTwoFactorOff) {
			t.Fatalf("off while off = %v", err)
		}
		_, old := turnOn(t, s, u)
		if _, err := s.NewBackupCodes(ctx, u.ID, "not the password"); !errors.Is(err, ErrWrongPassword) {
			t.Fatalf("new codes with a wrong password = %v", err)
		}
		fresh, err := s.NewBackupCodes(ctx, u.ID, adminPassword)
		if err != nil || len(fresh) != 10 {
			t.Fatalf("new codes = %d, %v", len(fresh), err)
		}
		for _, c := range old {
			if err := s.VerifyTwoFactor(ctx, u.ID, c); !errors.Is(err, ErrBadCode) {
				t.Fatalf("an old backup code = %v", err)
			}
		}
		if err := s.VerifyTwoFactor(ctx, u.ID, fresh[9]); err != nil {
			t.Fatalf("a new backup code = %v", err)
		}
		if err := s.DisableTwoFactor(ctx, u.ID, "not the password"); !errors.Is(err, ErrWrongPassword) {
			t.Fatalf("off with a wrong password = %v", err)
		}
		wantOn(t, s, u, true)
		if err := s.DisableTwoFactor(ctx, u.ID, adminPassword); err != nil {
			t.Fatal(err)
		}
		wantOn(t, s, u, false)
		var n int
		if err := s.st.DB.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM two_factor) + (SELECT count(*) FROM two_factor_backup_code)`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%d rows left after turning it off, %v", n, err)
		}
	})
}

// US-P122.3.1 AC5: codes one step off are right, two steps off wrong, and a
// used code never works again.
func TestTwoFactorWindowAndReuse(t *testing.T) {
	eachDB(t, func(t *testing.T, s *Service, now *time.Time) {
		ctx := context.Background()
		u := withAdmin(t, s)
		secret, _ := turnOn(t, s, u)
		if err := s.VerifyTwoFactor(ctx, u.ID, codeAt(t, secret, *now)); !errors.Is(err, ErrBadCode) {
			t.Fatalf("the code that turned it on, again = %v", err)
		}
		*now = now.Add(5 * time.Minute)
		for _, off := range []time.Duration{-60, 60} {
			if err := s.VerifyTwoFactor(ctx, u.ID, codeAt(t, secret, now.Add(off*time.Second))); !errors.Is(err, ErrBadCode) {
				t.Errorf("a code %d seconds off = %v", off, err)
			}
		}
		for _, off := range []time.Duration{-30, 0, 30} {
			code := codeAt(t, secret, now.Add(off*time.Second))
			if err := s.VerifyTwoFactor(ctx, u.ID, code); err != nil {
				t.Errorf("a code %d seconds off = %v", off, err)
			}
			if err := s.VerifyTwoFactor(ctx, u.ID, code); !errors.Is(err, ErrBadCode) {
				t.Errorf("a used code %d seconds off = %v", off, err)
			}
		}
	})
}

// Wrong passwords and wrong codes are limited like failed sign-ins.
func TestTwoFactorLimit(t *testing.T) {
	eachDB(t, func(t *testing.T, s *Service, now *time.Time) {
		ctx := context.Background()
		u := withAdmin(t, s)
		for range MaxFailures {
			if _, err := s.BeginTwoFactor(ctx, u.ID, "not the password"); !errors.Is(err, ErrWrongPassword) {
				t.Fatalf("wrong password = %v", err)
			}
		}
		if _, err := s.BeginTwoFactor(ctx, u.ID, adminPassword); !errors.Is(err, ErrTooManyAttempts) {
			t.Fatalf("after %d wrong passwords = %v", MaxFailures, err)
		}
		*now = now.Add(Window)
		secret, err := s.BeginTwoFactor(ctx, u.ID, adminPassword)
		if err != nil {
			t.Fatal(err)
		}
		good := codeAt(t, secret, *now)
		for range MaxFailures {
			if _, err := s.EnableTwoFactor(ctx, u.ID, secret, wrongCode(good)); !errors.Is(err, ErrBadCode) {
				t.Fatalf("wrong code = %v", err)
			}
		}
		if _, err := s.EnableTwoFactor(ctx, u.ID, secret, good); !errors.Is(err, ErrTooManyAttempts) {
			t.Fatalf("after %d wrong codes = %v", MaxFailures, err)
		}
		wantOn(t, s, u, false)
	})
}
