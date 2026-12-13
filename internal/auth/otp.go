// SPDX-License-Identifier: AGPL-3.0-only

// Email-code sign-ups (API-AUTH-SIGNUP, API-AUTH-SIGNUP-VERIFY): a sign-up is
// held, with its password hashed, until the 6-digit code mailed to its
// address is right. The admin of API-AUTH-SETUP never goes through here.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

const (
	// OTPTTL is how long a sign-up code works.
	OTPTTL = 10 * time.Minute
	// MaxOTPTries is how many wrong codes one sign-up takes.
	MaxOTPTries = 5
)

// PendingSignup is a sign-up held for its email code; Code is only known
// when it is made.
type PendingSignup struct {
	ID, Email, Code string
	// Taken: the address already has an account. The sign-up is held like
	// any other so the answer doesn't tell; it gets a note, never its code.
	Taken bool
}

// otpCode is 6 random digits.
func otpCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return fmt.Sprintf("%06d", n.Int64())
}

func codeHash(id, code string) string { return HashToken(id + ":" + code) }

// BeginSignUp checks a sign-up under SIGNUP_MODE without making the account:
// it holds it with a one-time code for CompleteSignUp.
func (s *Service) BeginSignUp(ctx context.Context, invite, email, name, password, mode string) (*PendingSignup, error) {
	pending := false
	switch {
	case invite != "":
		_, invited, err := s.inviteByToken(ctx, invite)
		if err != nil {
			return nil, err
		}
		if invited != "" {
			email = invited
		}
	case mode == SignupApprove:
		pending = true
	case mode != SignupOpen:
		return nil, ErrInviteNeeded
	}
	return s.holdSignUp(ctx, email, name, password, invite, pending)
}

// BeginTeamSignUp holds a sign-up an open team invitation authorizes
// (API-AUTH-SIGNUP): it stands for a server invite, so invite mode accepts it;
// pending makes the account wait for an admin, as approve mode has it.
func (s *Service) BeginTeamSignUp(ctx context.Context, email, name, password string, pending bool) (*PendingSignup, error) {
	return s.holdSignUp(ctx, email, name, password, "", pending)
}

// holdSignUp checks a sign-up and keeps it, with its password hashed and a
// one-time code, until CompleteSignUp; invite is the server invite it came
// from, if any.
func (s *Service) holdSignUp(ctx context.Context, email, name, password, invite string, pending bool) (*PendingSignup, error) {
	e, err := cleanEmail(email)
	if err != nil {
		return nil, err
	}
	n, err := cleanName(name, e)
	if err != nil {
		return nil, err
	}
	if err := CheckPassword(password); err != nil {
		return nil, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	var taken int
	if err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT count(*) FROM "user" WHERE email = ?`), e).Scan(&taken); err != nil {
		return nil, err
	}
	// An address that has an account is held like any other, so the answer
	// doesn't tell who has one; the caller mails it a note instead of the
	// code, and CompleteSignUp could only fail on the taken address.
	code := otpCode()
	p := &PendingSignup{ID: newID(), Email: e, Code: code, Taken: taken > 0}
	if _, err := s.st.DB.ExecContext(ctx, s.q(`DELETE FROM signup_otp WHERE email = ? OR expires_at <= ?`), e, s.stamp(0)); err != nil {
		return nil, err
	}
	if _, err := s.st.DB.ExecContext(ctx, s.q(`INSERT INTO signup_otp (id, email, name, password_hash, invite, pending, code_hash, attempts, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`),
		p.ID, e, n, hash, invite, pending, codeHash(p.ID, code), s.stamp(OTPTTL), s.stamp(0)); err != nil {
		return nil, err
	}
	return p, nil
}

// SignupEmail is the address a held sign-up waits for, while its code works.
func (s *Service) SignupEmail(ctx context.Context, id string) (string, error) {
	var email string
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT email FROM signup_otp WHERE id = ? AND expires_at > ?`), id, s.stamp(0)).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrBadCode
	}
	return email, err
}

// CancelSignUp drops a held sign-up, when its code mail could not go out.
func (s *Service) CancelSignUp(ctx context.Context, id string) {
	_, _ = s.st.DB.ExecContext(ctx, s.q(`DELETE FROM signup_otp WHERE id = ?`), id)
}

// CompleteSignUp makes the account of a held sign-up once its code is right,
// with the same invite, seat and approve rules as SignUpMode.
func (s *Service) CompleteSignUp(ctx context.Context, id, code string) (*User, error) {
	if id == "" || code == "" {
		return nil, ErrBadCode
	}
	var email, name, hash, invite, want, expires string
	var pending bool
	var attempts int
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT email, name, password_hash, invite, pending, code_hash, attempts, expires_at FROM signup_otp WHERE id = ?`), id).
		Scan(&email, &name, &hash, &invite, &pending, &want, &attempts, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBadCode
	}
	if err != nil {
		return nil, err
	}
	if store.TimeText(expires) <= s.stamp(0) {
		s.CancelSignUp(ctx, id)
		return nil, ErrBadCode
	}
	if attempts >= MaxOTPTries {
		s.CancelSignUp(ctx, id)
		return nil, ErrTooManyCodes
	}
	if subtle.ConstantTimeCompare([]byte(codeHash(id, code)), []byte(want)) != 1 {
		_, _ = s.st.DB.ExecContext(ctx, s.q(`UPDATE signup_otp SET attempts = attempts + 1 WHERE id = ?`), id)
		return nil, ErrBadCode
	}
	if _, err := s.st.DB.ExecContext(ctx, s.q(`DELETE FROM signup_otp WHERE id = ?`), id); err != nil {
		return nil, err
	}
	var inTx func(*sql.Tx) error
	if invite == "" {
		if pending {
			inTx = func(tx *sql.Tx) error {
				var n int
				if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM "user" WHERE pending_at IS NOT NULL`).Scan(&n); err != nil {
					return err
				}
				if n >= MaxPending {
					return ErrTooManyPending
				}
				return nil
			}
		} else {
			limit, err := s.seatLimit(ctx)
			if err != nil {
				return nil, err
			}
			inTx = func(tx *sql.Tx) error { return s.takeSeat(ctx, tx, limit) }
		}
	} else {
		invID, invited, err := s.inviteByToken(ctx, invite)
		if err != nil {
			return nil, err
		}
		if invited != "" {
			email = invited
		}
		inTx = func(tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, s.q(`UPDATE signup_invite SET used_at = ? WHERE id = ? AND used_at IS NULL`), s.stamp(0), invID)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n != 1 {
				return ErrBadInvite
			}
			return nil
		}
	}
	return s.createUserHash(ctx, email, name, hash, RoleUser, pending, inTx)
}
