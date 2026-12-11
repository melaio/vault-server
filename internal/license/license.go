// SPDX-License-Identifier: AGPL-3.0-only

// Package license holds what the server knows about its license (SH2): the
// plan, the seat limit and when a key runs out. The core only defines the
// Checker and its free default; reading a signed key is the job of the
// separately licensed EE module, which registers its Checker at start-up
// (US-SH2.1.1). Nothing here touches the network.
package license

import (
	"errors"
	"strings"
	"sync"
	"time"
)

// FreeSeats is how many users a server may have without a key.
const FreeSeats = 5

// Plan is the plan a server runs under.
type Plan string

const (
	// PlanFree: no key, or a key that was refused.
	PlanFree Plan = "free"
	// PlanTeam: a valid key, still in date or in its grace period.
	PlanTeam Plan = "team"
	// PlanExpired: a key past its grace period (US-SH2.2.2).
	PlanExpired Plan = "expired"
)

// Status is the license the server runs under, in the shape the admin API
// returns (API-ADMIN-LICENSE-GET). A free server has only Plan and Seats.
type Status struct {
	Plan      Plan      `json:"plan"`
	Seats     int       `json:"seats"`
	LicenseID string    `json:"licenseId,omitempty"`
	Customer  string    `json:"customer,omitempty"`
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
	Grace     bool      `json:"grace"`
}

// Free is the status of a server without a valid key.
func Free() Status {
	return Status{Plan: PlanFree, Seats: FreeSeats}
}

// ErrNoReader is what a build without the EE module answers to any key
// (US-SH2.1.1 AC3). Its message is shown to the admin as is.
var ErrNoReader = errors.New("this build can't read license keys: use the official image")

// Checker reads license keys.
type Checker interface {
	// Edition is "core" for the AGPL build and "ee" with the EE module.
	Edition() string
	// Check reads key at now. An empty key is the free plan with no error.
	// A key it refuses returns Free() and an error whose message is shown to
	// the admin; the server then runs on the free limit.
	Check(key string, now time.Time) (Status, error)
}

// core is the Checker of a build without the EE module.
type core struct{}

func (core) Edition() string { return "core" }

func (core) Check(key string, _ time.Time) (Status, error) {
	if strings.TrimSpace(key) == "" {
		return Free(), nil
	}
	return Free(), ErrNoReader
}

var (
	mu      sync.RWMutex
	current Checker = core{}
)

// Register installs the EE module's Checker. The EE module calls it once,
// from its init. A nil Checker puts the core one back.
func Register(c Checker) {
	mu.Lock()
	defer mu.Unlock()
	if c == nil {
		c = core{}
	}
	current = c
}

// Current is the Checker in use.
func Current() Checker {
	mu.RLock()
	defer mu.RUnlock()
	return current
}
