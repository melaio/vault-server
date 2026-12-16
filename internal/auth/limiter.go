// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"strings"
	"sync"
	"time"
)

// The sign-in rate limit (US-SH1.2.1 AC2): after MaxFailures failed sign-ins
// within Window for one email and client IP, further attempts are refused
// until the oldest failure is out of the window.
const (
	MaxFailures = 5
	Window      = 15 * time.Minute
	// limiterSweepAt is the number of keys at which old ones are dropped.
	limiterSweepAt = 10000
)

// signInKey is the limiter's key of a sign-in: its wrong passwords and its
// wrong codes count together.
func signInKey(email, ip string) string {
	return strings.ToLower(strings.TrimSpace(email)) + "|" + ip
}

// Limiter counts failures per key, in memory: the server runs as one instance.
type Limiter struct {
	mu    sync.Mutex
	now   func() time.Time
	max   int
	fails map[string][]time.Time
}

// NewLimiter returns an empty Limiter reading the time from now, blocking a
// key at MaxFailures.
func NewLimiter(now func() time.Time) *Limiter {
	return NewLimiterMax(now, MaxFailures)
}

// NewLimiterMax returns an empty Limiter that blocks a key once it has max
// failures within Window.
func NewLimiterMax(now func() time.Time, max int) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{now: now, max: max, fails: map[string][]time.Time{}}
}

// recent drops the failures of key older than Window and returns the rest.
// l.mu is held.
func (l *Limiter) recent(key string, now time.Time) []time.Time {
	list := l.fails[key]
	i := 0
	for i < len(list) && now.Sub(list[i]) >= Window {
		i++
	}
	list = list[i:]
	if len(list) == 0 {
		delete(l.fails, key)
	} else {
		l.fails[key] = list
	}
	return list
}

// Blocked reports whether key has the limiter's max failures within Window.
func (l *Limiter) Blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(key, l.now())) >= l.max
}

// Fail counts one failure of key.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.fails) >= limiterSweepAt {
		for k := range l.fails {
			l.recent(k, now)
		}
	}
	list := l.recent(key, now)
	if len(list) >= l.max {
		return
	}
	l.fails[key] = append(list, now)
}

// Reset forgets the failures of key, after a successful sign-in.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}
