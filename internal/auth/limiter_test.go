// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	l := NewLimiter(func() time.Time { return now })
	for i := 0; i < MaxFailures; i++ {
		if l.Blocked("a@x.org|10.0.0.1") {
			t.Fatalf("blocked after %d failures", i)
		}
		l.Fail("a@x.org|10.0.0.1")
		now = now.Add(time.Minute)
	}
	if !l.Blocked("a@x.org|10.0.0.1") {
		t.Fatal("not blocked after 5 failures in 15 minutes")
	}
	if l.Blocked("a@x.org|10.0.0.2") || l.Blocked("b@x.org|10.0.0.1") {
		t.Fatal("another email or IP is blocked too")
	}
	// The first failure was at 10:00; at 10:14:59 it still counts.
	now = time.Date(2026, 12, 9, 10, 14, 59, 0, time.UTC)
	if !l.Blocked("a@x.org|10.0.0.1") {
		t.Fatal("unblocked before the window ended")
	}
	// At 10:15 it is out of the window: 4 failures left.
	now = time.Date(2026, 12, 9, 10, 15, 0, 0, time.UTC)
	if l.Blocked("a@x.org|10.0.0.1") {
		t.Fatal("still blocked after the oldest failure left the window")
	}

	// Failures spread over more than 15 minutes never block.
	for i := 0; i < 10; i++ {
		l.Fail("c@x.org|10.0.0.1")
		now = now.Add(4 * time.Minute)
	}
	if l.Blocked("c@x.org|10.0.0.1") {
		t.Fatal("blocked by failures 4 minutes apart")
	}

	// A success resets the count.
	for i := 0; i < MaxFailures-1; i++ {
		l.Fail("d@x.org|10.0.0.1")
	}
	l.Reset("d@x.org|10.0.0.1")
	for i := 0; i < MaxFailures-1; i++ {
		l.Fail("d@x.org|10.0.0.1")
	}
	if l.Blocked("d@x.org|10.0.0.1") {
		t.Fatal("Reset did not forget the failures")
	}
}
