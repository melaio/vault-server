// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

const adminPassword = "admin password 1"

// newService returns a Service on a new SQLite database and the clock it reads.
func newService(t *testing.T) (*Service, *time.Time) {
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
	s := New(st)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, &now
}

// withAdmin sets the server up with an admin and returns it.
func withAdmin(t *testing.T, s *Service) *User {
	t.Helper()
	ctx := context.Background()
	tok, err := s.StartSetup(ctx)
	if err != nil || tok == "" {
		t.Fatalf("StartSetup = %q, %v", tok, err)
	}
	u, err := s.Setup(ctx, tok, "Admin@Example.com", "Admin", adminPassword)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// member makes an account through an invite link.
func member(t *testing.T, s *Service, by *User, email, password string) *User {
	t.Helper()
	ctx := context.Background()
	inv, err := s.CreateInvite(ctx, by.ID, email)
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.SignUp(ctx, inv.Token, "", "", password, false)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func countUsers(t *testing.T, s *Service) int {
	t.Helper()
	var n int
	if err := s.st.DB.QueryRow(`SELECT count(*) FROM "user"`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSetup(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t)
	tok, err := s.StartSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) < 43 { // 256 bits in base64url
		t.Fatalf("setup token %q is shorter than 256 bits", tok)
	}
	tok2, _ := s.StartSetup(ctx) // a new start makes a new token
	if tok2 == tok || tok2 == "" {
		t.Fatalf("second start gave %q, first %q", tok2, tok)
	}
	for _, bad := range []string{"", tok, tok2 + "x"} {
		if _, err := s.Setup(ctx, bad, "a@example.com", "", adminPassword); !errors.Is(err, ErrBadSetupToken) {
			t.Errorf("Setup with token %q = %v, want ErrBadSetupToken", bad, err)
		}
	}
	if _, err := s.Setup(ctx, tok2, "a@example.com", "", "12345678901"); !errors.Is(err, ErrShortPassword) {
		t.Errorf("Setup with 11 characters = %v", err)
	}
	if n := countUsers(t, s); n != 0 {
		t.Fatalf("%d accounts after refused setups", n)
	}
	u, err := s.Setup(ctx, tok2, " A@Example.com ", "", adminPassword)
	if err != nil {
		t.Fatal(err)
	}
	if !u.Admin() || u.Email != "a@example.com" || u.Name != "a" {
		t.Fatalf("admin = %+v", u)
	}
	if _, err := s.Setup(ctx, tok2, "b@example.com", "", adminPassword); !errors.Is(err, ErrSetupDone) {
		t.Fatalf("second Setup = %v, want ErrSetupDone", err)
	}
	if need, _ := s.NeedsSetup(ctx); need {
		t.Fatal("NeedsSetup after the first admin")
	}
	if tok, _ := s.StartSetup(ctx); tok != "" {
		t.Fatal("a server with an account made a setup token")
	}
}

func TestPasswordStoredAsArgon2id(t *testing.T) {
	s, _ := newService(t)
	u := withAdmin(t, s)
	var hash string
	if err := s.st.DB.QueryRow(`SELECT password FROM account WHERE user_id = ? AND provider_id = 'credential'`, u.ID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, adminPassword) {
		t.Fatalf("stored password = %q", hash)
	}
}

func TestSignInLimit(t *testing.T) {
	ctx := context.Background()
	s, now := newService(t)
	withAdmin(t, s)
	for i := 0; i < MaxFailures; i++ {
		if _, err := s.SignIn(ctx, "admin@example.com", "wrong password!", "10.0.0.1", ""); !errors.Is(err, ErrBadCredentials) {
			t.Fatalf("failure %d = %v", i+1, err)
		}
	}
	if _, err := s.SignIn(ctx, "ADMIN@example.com", adminPassword, "10.0.0.1", ""); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("6th attempt = %v, want ErrTooManyAttempts", err)
	}
	if _, err := s.SignIn(ctx, "admin@example.com", adminPassword, "10.0.0.2", ""); err != nil {
		t.Fatalf("another IP = %v", err)
	}
	*now = now.Add(Window)
	if _, err := s.SignIn(ctx, "admin@example.com", adminPassword, "10.0.0.1", ""); err != nil {
		t.Fatalf("after 15 minutes = %v", err)
	}
	// Unknown emails count too, with the same message.
	for i := 0; i < MaxFailures; i++ {
		if _, err := s.SignIn(ctx, "nobody@example.com", "x", "10.0.0.1", ""); !errors.Is(err, ErrBadCredentials) {
			t.Fatalf("unknown email = %v", err)
		}
	}
	if _, err := s.SignIn(ctx, "nobody@example.com", "x", "10.0.0.1", ""); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("unknown email, 6th = %v", err)
	}
}

func TestSessionLifetime(t *testing.T) {
	ctx := context.Background()
	s, now := newService(t)
	u := withAdmin(t, s)
	sess, err := s.CreateSession(ctx, u.ID, "10.0.0.1", "test")
	if err != nil {
		t.Fatal(err)
	}
	if sess.ExpiresAt != "2026-12-16T10:00:00.000Z" || sess.User.ID != u.ID {
		t.Fatalf("session = %+v", sess)
	}
	*now = now.Add(30 * time.Minute)
	got, err := s.SessionByToken(ctx, sess.Token)
	if err != nil || got.Renewed {
		t.Fatalf("use after 30 minutes = %+v, %v (no renewal within an hour)", got, err)
	}
	// Used every 6 days, a session lives on.
	for i := 0; i < 3; i++ {
		*now = now.Add(6 * 24 * time.Hour)
		got, err := s.SessionByToken(ctx, sess.Token)
		if err != nil || !got.Renewed || got.ExpiresAt != store.Stamp(now.Add(SessionTTL)) {
			t.Fatalf("use %d = %+v, %v", i, got, err)
		}
	}
	// Unused for 7 days, it ends.
	*now = now.Add(SessionTTL + time.Millisecond)
	if _, err := s.SessionByToken(ctx, sess.Token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("after 7 idle days = %v", err)
	}

	sess, _ = s.CreateSession(ctx, u.ID, "", "")
	if err := s.DeleteSession(ctx, sess.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionByToken(ctx, sess.Token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("after sign-out = %v", err)
	}
	if _, err := s.SessionByToken(ctx, ""); !errors.Is(err, ErrNoSession) {
		t.Fatalf("empty token = %v", err)
	}
}

func TestLock(t *testing.T) {
	ctx := context.Background()
	s, now := newService(t)
	admin := withAdmin(t, s)
	m := member(t, s, admin, "m@example.com", "member password")
	sess, err := s.SignIn(ctx, "m@example.com", "member password", "10.0.0.1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.DB.Exec(`INSERT INTO vault_device (id, user_id, name, public_key, fingerprint, token_hash, token_expires_at) VALUES ('d1', ?, 'Chrome', 'pk', 'ABCDEFGH', ?, ?)`,
		m.ID, HashToken("device-token"), store.Stamp(now.Add(90*24*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if d, u, err := s.DeviceByToken(ctx, "device-token"); err != nil || d != "d1" || u != m.ID {
		t.Fatalf("DeviceByToken = %q %q %v", d, u, err)
	}
	if _, _, err := s.DeviceByToken(ctx, "other"); !errors.Is(err, ErrNoDevice) {
		t.Fatalf("unknown device token = %v", err)
	}

	if err := s.SetLocked(ctx, admin.ID, m.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionByToken(ctx, sess.Token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("session of a locked account = %v", err)
	}
	if _, _, err := s.DeviceByToken(ctx, "device-token"); !errors.Is(err, ErrNoDevice) {
		t.Fatalf("device token of a locked account = %v", err)
	}
	if _, err := s.SignIn(ctx, "m@example.com", "member password", "10.0.0.9", ""); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("sign-in of a locked account = %v", err)
	}
	if rows, _ := s.Users(ctx); len(rows) != 2 || !rows[1].Locked || rows[0].Locked {
		t.Fatalf("Users = %+v", rows)
	}

	if err := s.SetLocked(ctx, admin.ID, m.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.DeviceByToken(ctx, "device-token"); err != nil {
		t.Fatalf("device token after unlock = %v", err)
	}
	if _, err := s.SessionByToken(ctx, sess.Token); !errors.Is(err, ErrNoSession) {
		t.Fatal("locking must end sessions for good")
	}
	if err := s.SetLocked(ctx, admin.ID, admin.ID, true); !errors.Is(err, ErrLockSelf) {
		t.Fatalf("lock self = %v", err)
	}
	if err := s.SetLocked(ctx, admin.ID, "no-such-id", true); !errors.Is(err, ErrNoUser) {
		t.Fatalf("lock unknown = %v", err)
	}
}

func TestInvites(t *testing.T) {
	ctx := context.Background()
	s, now := newService(t)
	admin := withAdmin(t, s)
	inv, err := s.CreateInvite(ctx, admin.ID, "New@Example.com")
	if err != nil {
		t.Fatal(err)
	}
	if inv.ExpiresAt != "2026-12-16T10:00:00.000Z" || inv.Email != "new@example.com" {
		t.Fatalf("invite = %+v", inv)
	}
	var stored string
	if err := s.st.DB.QueryRow(`SELECT token_hash FROM signup_invite WHERE id = ?`, inv.ID).Scan(&stored); err != nil || stored != HashToken(inv.Token) {
		t.Fatalf("stored token = %q, %v", stored, err)
	}
	if email, err := s.InviteEmail(ctx, inv.Token); err != nil || email != "new@example.com" {
		t.Fatalf("InviteEmail = %q, %v", email, err)
	}
	if _, err := s.SignUp(ctx, inv.Token, "", "", "12345678901", false); !errors.Is(err, ErrShortPassword) {
		t.Fatalf("11 characters = %v", err)
	}
	u, err := s.SignUp(ctx, inv.Token, "other@example.com", "New", "new member password", false)
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "new@example.com" || u.Admin() {
		t.Fatalf("account = %+v: the invite's email, not an admin", u)
	}
	if _, err := s.SignUp(ctx, inv.Token, "", "", "new member password", false); !errors.Is(err, ErrBadInvite) {
		t.Fatalf("second use = %v", err)
	}
	if _, err := s.CreateInvite(ctx, admin.ID, "new@example.com"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("invite for an account = %v", err)
	}
	if _, err := s.CreateInvite(ctx, admin.ID, "not an email"); !errors.Is(err, ErrBadEmail) {
		t.Fatalf("bad email = %v", err)
	}

	late, _ := s.CreateInvite(ctx, admin.ID, "late@example.com")
	*now = now.Add(InviteTTL - time.Millisecond)
	if _, err := s.InviteEmail(ctx, late.Token); err != nil {
		t.Fatalf("invite just before 7 days = %v", err)
	}
	*now = now.Add(time.Millisecond)
	if _, err := s.SignUp(ctx, late.Token, "", "", "late member password", false); !errors.Is(err, ErrBadInvite) {
		t.Fatalf("invite after 7 days = %v", err)
	}

	if _, err := s.SignUp(ctx, "", "open@example.com", "", "open member password", false); !errors.Is(err, ErrInviteNeeded) {
		t.Fatalf("no invite, closed = %v", err)
	}
	if _, err := s.SignUp(ctx, "", "open@example.com", "", "12345678901", true); !errors.Is(err, ErrShortPassword) {
		t.Fatalf("open signup, 11 characters = %v", err)
	}
	if _, err := s.SignUp(ctx, "", "open@example.com", "", "open member password", true); err != nil {
		t.Fatalf("open signup = %v", err)
	}
	if _, err := s.SignUp(ctx, "", "open@example.com", "", "open member password", true); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("open signup twice = %v", err)
	}
}

func TestChangePassword(t *testing.T) {
	ctx := context.Background()
	s, _ := newService(t)
	u := withAdmin(t, s)
	if err := s.ChangePassword(ctx, u.ID, adminPassword, "12345678901"); !errors.Is(err, ErrShortPassword) {
		t.Fatalf("11 characters = %v", err)
	}
	if err := s.ChangePassword(ctx, u.ID, "not it at all", "a new password!"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong current = %v", err)
	}
	if err := s.ChangePassword(ctx, u.ID, adminPassword, "a new password!"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(ctx, "admin@example.com", adminPassword, "10.0.0.1", ""); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("old password = %v", err)
	}
	if _, err := s.SignIn(ctx, "admin@example.com", "a new password!", "10.0.0.1", ""); err != nil {
		t.Fatalf("new password = %v", err)
	}
}
