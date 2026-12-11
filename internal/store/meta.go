// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

// TimeLayout is the form the server stores and returns times in: ISO 8601 UTC
// with milliseconds.
const TimeLayout = "2006-01-02T15:04:05.000Z"

// Now is the current time in TimeLayout.
func Now() string { return Stamp(time.Now()) }

// Stamp is t in TimeLayout, for query parameters: SQLite compares these as
// text, Postgres reads them as timestamptz.
func Stamp(t time.Time) string { return t.UTC().Format(TimeLayout) }

// TimeText returns a time column read into an any in TimeLayout: SQLite gives
// the stored text, Postgres a time.Time.
func TimeText(v any) string {
	switch t := v.(type) {
	case time.Time:
		return Stamp(t)
	case string:
		return t
	case []byte:
		return string(t)
	}
	return ""
}

const epochKey = "epoch"

func newEpochValue() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return hex.EncodeToString(b)
}

// Epoch returns the server's epoch (US-SH1.1.1 AC9), creating one the first
// time. The epoch only changes through NewEpoch, after a backup is restored,
// so that clients learn their remembered versions may be ahead of the data.
func (s *Store) Epoch(ctx context.Context) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, s.Rebind(`SELECT value FROM server_meta WHERE key = ?`), epochKey).Scan(&v)
	if err == nil {
		return v, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if _, err := s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO server_meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO NOTHING`), epochKey, newEpochValue()); err != nil {
		return "", err
	}
	err = s.DB.QueryRowContext(ctx, s.Rebind(`SELECT value FROM server_meta WHERE key = ?`), epochKey).Scan(&v)
	return v, err
}

// NewEpoch replaces the epoch with a new random one and returns it
// (`vault-server new-epoch`).
func (s *Store) NewEpoch(ctx context.Context) (string, error) {
	v := newEpochValue()
	_, err := s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO server_meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`), epochKey, v)
	if err != nil {
		return "", err
	}
	return v, nil
}
