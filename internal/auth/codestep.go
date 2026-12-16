// SPDX-License-Identifier: AGPL-3.0-only

// The code step of a sign-in (API-AUTH-SIGNIN-CODE, US-P122.3.2): an account
// with two-step verification on gets no session from its password alone. The
// right password opens a step, held for CodeStepTTL, that a code of the app or
// a backup code ends. Pairing a browser (API-PAIR-APPROVE) uses it too.
package auth

import (
	"context"
	"errors"
	"time"
)

const (
	// CodeStepTTL is how long a sign-in waits for its code.
	CodeStepTTL = 10 * time.Minute
	// MaxCodeTries is how many wrong codes one step takes.
	MaxCodeTries = 5
)

var (
	ErrCodeStepOver       = errors.New("that sign-in has expired: sign in again")
	ErrTooManySignInCodes = errors.New("too many wrong codes: sign in again")
)

// CodeNeeded is SignIn's answer to a right password when two-step verification
// is on: no session yet, and ID is the step CompleteCodeStep ends.
type CodeNeeded struct{ ID string }

func (*CodeNeeded) Error() string { return "enter the code from your authenticator app" }

// codeStep is a right password waiting for its code. Steps are kept in memory,
// like the Limiter's counts: after a restart the user signs in again. bind is
// what BeginBoundCodeStep tied the step to, "" for a sign-in on the web pages.
type codeStep struct {
	userID, email string
	bind          string
	expires       time.Time
	tries         int
}

// BeginCodeStep opens a code step for an account whose password was just
// checked, and returns its id, which stands for that password: keep it secret.
// ErrTooManyAttempts while the email and client IP are blocked.
func (s *Service) BeginCodeStep(userID, email, ip string) (string, error) {
	return s.BeginBoundCodeStep(userID, email, ip, "")
}

// BeginBoundCodeStep is BeginCodeStep for a step only CompleteBoundCodeStep
// with the same bind ends: the extension's sign-in binds it to the browser's
// public key (API-EXT-SIGNIN).
func (s *Service) BeginBoundCodeStep(userID, email, ip, bind string) (string, error) {
	if s.limiter.Blocked(signInKey(email, ip)) {
		return "", ErrTooManyAttempts
	}
	id, now := randomToken(), s.now()
	s.stepMu.Lock()
	defer s.stepMu.Unlock()
	for k, st := range s.steps {
		if !now.Before(st.expires) {
			delete(s.steps, k)
		}
	}
	s.steps[id] = &codeStep{userID: userID, email: email, bind: bind, expires: now.Add(CodeStepTTL)}
	return id, nil
}

// tryCodeStep counts one try of a live step before its code is checked, so
// requests sent at once can't get more than MaxCodeTries.
func (s *Service) tryCodeStep(id, bind string) (codeStep, bool) {
	s.stepMu.Lock()
	defer s.stepMu.Unlock()
	st := s.steps[id]
	if st == nil || st.bind != bind {
		return codeStep{}, false
	}
	if !s.now().Before(st.expires) || st.tries >= MaxCodeTries {
		delete(s.steps, id)
		return codeStep{}, false
	}
	st.tries++
	return *st, true
}

func (s *Service) dropCodeStep(id string) {
	s.stepMu.Lock()
	defer s.stepMu.Unlock()
	delete(s.steps, id)
}

// CompleteCodeStep checks the code of a step and returns its account; the step
// is then over. Wrong codes count with the wrong passwords of the same email
// and client IP, and only a right code forgets them: a right password doesn't,
// or it would give who knows it any number of tries.
func (s *Service) CompleteCodeStep(ctx context.Context, id, code, ip string) (userID string, err error) {
	return s.CompleteBoundCodeStep(ctx, id, "", code, ip)
}

// CompleteBoundCodeStep is CompleteCodeStep for a step of BeginBoundCodeStep.
// Another bind gets ErrCodeStepOver, and uses up neither a try nor the code.
func (s *Service) CompleteBoundCodeStep(ctx context.Context, id, bind, code, ip string) (userID string, err error) {
	st, ok := s.tryCodeStep(id, bind)
	if !ok {
		return "", ErrCodeStepOver
	}
	key := signInKey(st.email, ip)
	if s.limiter.Blocked(key) {
		s.dropCodeStep(id)
		return "", ErrTooManyAttempts
	}
	err = s.VerifyTwoFactor(ctx, st.userID, code)
	switch {
	case errors.Is(err, ErrBadCode):
		s.limiter.Fail(key)
		if st.tries >= MaxCodeTries || s.limiter.Blocked(key) {
			s.dropCodeStep(id)
			return "", ErrTooManySignInCodes
		}
		return "", ErrBadCode
	case errors.Is(err, ErrTwoFactorOff):
		// Turned off meanwhile, or the account is gone: the password is enough.
		s.dropCodeStep(id)
		return "", ErrCodeStepOver
	case err != nil:
		return "", err
	}
	s.dropCodeStep(id)
	s.limiter.Reset(key)
	return st.userID, nil
}
