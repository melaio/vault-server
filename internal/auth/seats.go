// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"context"
	"database/sql"
	"errors"

	"github.com/melaio/vault-server/internal/store"
)

// ErrSeatsFull is the answer of the routes that add a user when every seat of
// the license is taken (US-SH2.2.1 AC2, AC3).
var ErrSeatsFull = errors.New("this server has reached its user limit: ask your admin to add seats")

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// SetSeatLimit sets how the seat limit is read (the license, SH2). Without
// one there is no limit.
func (s *Service) SetSeatLimit(limit func(context.Context) (int, error)) { s.seats = limit }

// Used counts the seats in use (US-SH2.2.1 AC1): accounts that aren't locked
// or pending (US-SH3.3.1 AC4), and invite links that are still live.
func (s *Service) Used(ctx context.Context) (int, error) { return s.used(ctx, s.st.DB) }

func (s *Service) used(ctx context.Context, q queryer) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, s.q(`SELECT (SELECT count(*) FROM "user" WHERE disabled_at IS NULL AND pending_at IS NULL) + (SELECT count(*) FROM signup_invite WHERE used_at IS NULL AND expires_at > ?)`),
		s.stamp(0)).Scan(&n)
	return n, err
}

// seatLimit is the seat limit now; -1 when there is none. It is read before
// the transaction that adds the user: reading it may write the license clock.
func (s *Service) seatLimit(ctx context.Context) (int, error) {
	if s.seats == nil {
		return -1, nil
	}
	return s.seats(ctx)
}

// takeSeat refuses with ErrSeatsFull when the seats in use have reached limit
// (-1: no limit). It runs in the transaction that adds the user or the invite,
// so two requests can't both take the last seat: Postgres takes a lock first,
// SQLite transactions already run one at a time (_txlock=immediate).
func (s *Service) takeSeat(ctx context.Context, tx *sql.Tx, limit int) error {
	if limit < 0 {
		return nil
	}
	if s.st.Dialect == store.Postgres {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7302114401)`); err != nil {
			return err
		}
	}
	n, err := s.used(ctx, tx)
	if err != nil {
		return err
	}
	if n >= limit {
		return ErrSeatsFull
	}
	return nil
}

// IsAdmin reports whether userID is an admin whose account isn't locked.
func (s *Service) IsAdmin(ctx context.Context, userID string) (bool, error) {
	var n int
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT count(*) FROM "user" WHERE id = ? AND role = ? AND disabled_at IS NULL AND pending_at IS NULL`), userID, RoleAdmin).Scan(&n)
	return n > 0, err
}
