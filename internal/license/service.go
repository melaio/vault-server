// SPDX-License-Identifier: AGPL-3.0-only

package license

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// GracePeriod is how long a key keeps its seats after its expiresAt
// (US-SH2.2.2 AC1).
const GracePeriod = 14 * 24 * time.Hour

// Where the key in use comes from (API-ADMIN-LICENSE-GET).
const (
	SourceEnv   = "env"   // LICENSE_KEY
	SourceAdmin = "admin" // pasted by an admin, kept in server_meta
	SourceNone  = "none"
)

// ErrSetByEnv: LICENSE_KEY wins, so the admin can't change the key
// (US-SH2.1.2 AC4).
var ErrSetByEnv = errors.New("the license is set by LICENSE_KEY")

var errNoKey = errors.New("paste a license key")

// KeyError is a key that was refused; its text is the Checker's and is shown
// to the admin as is.
type KeyError struct{ Err error }

func (e *KeyError) Error() string { return e.Err.Error() }
func (e *KeyError) Unwrap() error { return e.Err }

// The server_meta keys of the pasted key and of the license clock.
const (
	metaKey   = "license_key"
	metaClock = "license_clock"
	// clockStep: the clock is saved at most this often.
	clockStep = time.Minute
)

// At is st at now (US-SH2.2.2): a key keeps its plan and seats until
// expiresAt, then for GracePeriod with Grace set; after that its plan is
// expired and the seat limit is the free one. A Checker returns the key as it
// is; the core applies its dates.
func At(st Status, now time.Time) Status {
	if st.Plan == PlanFree || st.ExpiresAt.IsZero() {
		return st
	}
	st.Plan, st.Grace = PlanTeam, false
	switch {
	case now.Before(st.ExpiresAt):
	case now.Before(st.ExpiresAt.Add(GracePeriod)):
		st.Grace = true
	default:
		st.Plan, st.Seats = PlanExpired, FreeSeats
	}
	return st
}

// State is the license in use and where its key comes from.
type State struct {
	Status
	Source string `json:"source"`
	// Refused is why the Checker refused the key in use (a LICENSE_KEY, or a
	// pasted key on a build without the EE module); the server then runs on
	// the free plan. Nil otherwise.
	Refused error `json:"-"`
}

// Service keeps the license key, LICENSE_KEY first, else the one an admin
// pasted, and the license clock. It never touches the network.
type Service struct {
	st  *store.Store
	env string
	now func() time.Time
	mu  sync.Mutex
}

// NewService returns the Service over st; envKey is LICENSE_KEY.
func NewService(st *store.Store, envKey string) *Service {
	return &Service{st: st, env: strings.TrimSpace(envKey), now: time.Now}
}

func (s *Service) meta(ctx context.Context, key string) (string, error) {
	var v string
	err := s.st.DB.QueryRowContext(ctx, s.st.Rebind(`SELECT value FROM server_meta WHERE key = ?`), key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Service) setMeta(ctx context.Context, key, value string) error {
	_, err := s.st.DB.ExecContext(ctx, s.st.Rebind(`INSERT INTO server_meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`), key, value)
	return err
}

// Now is the license clock (US-SH2.2.2 AC4): the later of the system clock
// and the last time saved, so turning the system clock back doesn't make a
// key last longer.
func (s *Service) Now(ctx context.Context) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	saved, err := s.meta(ctx, metaClock)
	if err != nil {
		return time.Time{}, err
	}
	last, perr := time.Parse(store.TimeLayout, saved)
	if perr == nil && !now.After(last) {
		return last, nil
	}
	if perr != nil || now.Sub(last) >= clockStep {
		if err := s.setMeta(ctx, metaClock, store.Stamp(now)); err != nil {
			return time.Time{}, err
		}
	}
	return now, nil
}

// State reads the key in use with the registered Checker at the license
// clock. A refused key is the free plan, with the reason in Refused.
func (s *Service) State(ctx context.Context) (State, error) {
	key, source := s.env, SourceEnv
	if key == "" {
		v, err := s.meta(ctx, metaKey)
		if err != nil {
			return State{}, err
		}
		key, source = v, SourceAdmin
		if v == "" {
			source = SourceNone
		}
	}
	now, err := s.Now(ctx)
	if err != nil {
		return State{}, err
	}
	st, cerr := Current().Check(key, now)
	if cerr != nil {
		return State{Status: Free(), Source: source, Refused: cerr}, nil
	}
	return State{Status: At(st, now), Source: source}, nil
}

// Seats is the seat limit in use; auth checks it before it adds a user
// (US-SH2.2.1).
func (s *Service) Seats(ctx context.Context) (int, error) {
	st, err := s.State(ctx)
	return st.Seats, err
}

// Set checks key and, when the Checker takes it, saves it as the admin's
// (US-SH2.1.2 AC3); it is in use at once (US-SH2.2.2 AC3). A refused key
// returns a *KeyError and leaves the saved key as it was.
func (s *Service) Set(ctx context.Context, key string) (State, error) {
	if s.env != "" {
		return State{}, ErrSetByEnv
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return State{}, &KeyError{errNoKey}
	}
	now, err := s.Now(ctx)
	if err != nil {
		return State{}, err
	}
	if _, err := Current().Check(key, now); err != nil {
		return State{}, &KeyError{err}
	}
	if err := s.setMeta(ctx, metaKey, key); err != nil {
		return State{}, err
	}
	return s.State(ctx)
}

// Clear removes the admin's key (US-SH2.1.2 AC4).
func (s *Service) Clear(ctx context.Context) (State, error) {
	if s.env != "" {
		return State{}, ErrSetByEnv
	}
	if _, err := s.st.DB.ExecContext(ctx, s.st.Rebind(`DELETE FROM server_meta WHERE key = ?`), metaKey); err != nil {
		return State{}, err
	}
	return s.State(ctx)
}
