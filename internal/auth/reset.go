// SPDX-License-Identifier: AGPL-3.0-only

// Password reset by email (API-AUTH-FORGOT, API-AUTH-RESET): a one-time link
// mailed to the account's address sets a new Melaio password. The vault's
// master password and keys don't change: this server never had them.
package auth

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ResetTTL is how long a reset link works.
const ResetTTL = 30 * time.Minute

// ErrBadReset: the link is unknown, used or expired.
var ErrBadReset = errors.New("this reset link has expired or was already used: ask for a new one")

// ResetLink is a new reset link; Token is only known when it is made.
type ResetLink struct {
	Email, Token string
}

// BeginReset makes a reset link for the account of email when it has a Melaio
// password and is neither locked nor waiting for an admin; nil, nil otherwise,
// so the caller answers the same either way. A new link replaces the
// account's earlier ones.
func (s *Service) BeginReset(ctx context.Context, email string) (*ResetLink, error) {
	e, err := cleanEmail(email)
	if err != nil {
		return nil, err
	}
	var id string
	err = s.st.DB.QueryRowContext(ctx, s.q(`SELECT u.id FROM "user" u JOIN account a ON a.user_id = u.id AND a.provider_id = 'credential'
WHERE u.email = ? AND u.disabled_at IS NULL AND u.pending_at IS NULL AND a.password IS NOT NULL AND a.password != ''`), e).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tok := randomToken()
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, s.q(`DELETE FROM password_reset WHERE user_id = ? OR expires_at <= ?`), id, s.stamp(0)); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO password_reset (token_hash, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)`),
		HashToken(tok), id, s.stamp(ResetTTL), s.stamp(0)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &ResetLink{Email: e, Token: tok}, nil
}

// ResetEmail is the address a live reset link is for; ErrBadReset otherwise.
func (s *Service) ResetEmail(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", ErrBadReset
	}
	var email string
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT u.email FROM password_reset r JOIN "user" u ON u.id = r.user_id
WHERE r.token_hash = ? AND r.expires_at > ?`), HashToken(token), s.stamp(0)).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrBadReset
	}
	return email, err
}

// CompleteReset sets the new password of a live link's account, ends the
// link, the account's other links and every session of the account, and
// returns the account. Two-step verification and paired browsers stay.
func (s *Service) CompleteReset(ctx context.Context, token, password string) (string, error) {
	if _, err := s.ResetEmail(ctx, token); err != nil {
		return "", err
	}
	if err := CheckPassword(password); err != nil {
		return "", err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return "", err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var userID string
	err = tx.QueryRowContext(ctx, s.q(`SELECT user_id FROM password_reset WHERE token_hash = ? AND expires_at > ?`), HashToken(token), s.stamp(0)).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrBadReset
	}
	if err != nil {
		return "", err
	}
	// Only one use of the link gets through, even two at once.
	res, err := tx.ExecContext(ctx, s.q(`DELETE FROM password_reset WHERE token_hash = ?`), HashToken(token))
	if err != nil {
		return "", err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return "", ErrBadReset
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM password_reset WHERE user_id = ?`, []any{userID}},
		{`UPDATE account SET password = ?, updated_at = ? WHERE user_id = ? AND provider_id = 'credential'`, []any{hash, s.stamp(0), userID}},
		{`DELETE FROM session WHERE user_id = ?`, []any{userID}},
	} {
		if _, err := tx.ExecContext(ctx, s.q(q.sql), q.args...); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return userID, nil
}
