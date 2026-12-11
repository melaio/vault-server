// SPDX-License-Identifier: AGPL-3.0-only

package pair

import (
	"sync"
	"time"
)

// The limit of API-EXT-TOKEN (AC8): TokenTries failed exchanges per client IP
// within TokenWindow; further ones are refused until the oldest leaves it.
const (
	TokenTries  = 10
	TokenWindow = time.Minute
	sweepAt     = 10000
)

// Limiter counts failed code exchanges per client IP, in memory: the server
// runs as one instance.
type Limiter struct {
	mu    sync.Mutex
	now   func() time.Time
	fails map[string][]time.Time
}

// NewLimiter returns an empty Limiter reading the time from now (time.Now
// when nil).
func NewLimiter(now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{now: now, fails: map[string][]time.Time{}}
}

// recent drops the failures of key older than TokenWindow. l.mu is held.
func (l *Limiter) recent(key string, now time.Time) []time.Time {
	list := l.fails[key]
	i := 0
	for i < len(list) && now.Sub(list[i]) >= TokenWindow {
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

// Blocked reports whether key has TokenTries failures within TokenWindow.
func (l *Limiter) Blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(key, l.now())) >= TokenTries
}

// Fail counts one failure of key.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.fails) >= sweepAt {
		for k := range l.fails {
			l.recent(k, now)
		}
	}
	if list := l.recent(key, now); len(list) < TokenTries {
		l.fails[key] = append(list, now)
	}
}
