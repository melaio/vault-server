// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"sync"
	"time"
)

// The limit of the vault entry routes (AC7): RatePerMinute requests per
// account in a window of RateWindow, counted in memory (one instance).
const (
	RatePerMinute = 60
	RateWindow    = time.Minute
	sweepAt       = 10000
)

// Limiter counts requests per account in fixed windows.
type Limiter struct {
	mu   sync.Mutex
	now  func() time.Time
	hits map[string]*window
}

type window struct {
	n     int
	reset time.Time
}

// NewLimiter returns an empty Limiter reading the time from now (time.Now
// when nil).
func NewLimiter(now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{now: now, hits: map[string]*window{}}
}

// Allow counts one request of userID and reports whether it may go on; when
// not, wait is how long until its window ends.
func (l *Limiter) Allow(userID string) (ok bool, wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	h := l.hits[userID]
	if h == nil || !now.Before(h.reset) {
		if len(l.hits) >= sweepAt {
			for k, v := range l.hits {
				if !now.Before(v.reset) {
					delete(l.hits, k)
				}
			}
		}
		l.hits[userID] = &window{n: 1, reset: now.Add(RateWindow)}
		return true, 0
	}
	h.n++
	if h.n <= RatePerMinute {
		return true, 0
	}
	return false, h.reset.Sub(now)
}
