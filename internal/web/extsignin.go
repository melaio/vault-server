// SPDX-License-Identifier: AGPL-3.0-only

// Signing in inside the extension (US-P129.1.1): email, password and, with
// two-step verification on, a code, sent by the extension itself instead of
// typed on this server's pages. The answer is a device token as API-EXT-TOKEN
// gives; no session and no cookie are made.
package web

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/features"
	"github.com/melaio/vault-server/internal/pair"
)

// extSignInInfo tells the extension this server takes a password from it
// (API-EXT-SIGNIN-INFO). A server before P129 answers 404, and the extension
// signs in through the connect page.
func (s *Server) extSignInInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"password": true})
}

// extSignIn checks email and password (API-EXT-SIGNIN) and connects the
// browser, or answers the step that waits for a code.
func (s *Server) extSignIn(w http.ResponseWriter, r *http.Request) {
	in, err := s.extSignInInput(w, r, "email", "password")
	if err != nil {
		s.extSignInFail(w, r, err)
		return
	}
	ip := s.cfg.ClientIP(r)
	userID, twoFactor, err := s.auth.CheckSignIn(r.Context(), in.get("email"), in.get("password"), ip)
	if err != nil {
		s.extSignInFail(w, r, err)
		return
	}
	if !twoFactor {
		s.extConnect(w, r, in, userID, ip)
		return
	}
	step, err := s.auth.BeginBoundCodeStep(userID, in.get("email"), ip, in.get("publicKey"))
	if err != nil {
		s.extSignInFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"step": step})
}

// extSignInCode ends that step with a code of the app or a backup code
// (API-EXT-SIGNIN-CODE) and connects the browser.
func (s *Server) extSignInCode(w http.ResponseWriter, r *http.Request) {
	in, err := s.extSignInInput(w, r, "step", "code")
	if err != nil {
		s.extSignInFail(w, r, err)
		return
	}
	ip := s.cfg.ClientIP(r)
	userID, err := s.auth.CompleteBoundCodeStep(r.Context(), in.get("step"), in.get("publicKey"), in.get("code"), ip)
	if err != nil {
		s.extSignInFail(w, r, err)
		return
	}
	s.extConnect(w, r, in, userID, ip)
}

func (s *Server) extConnect(w http.ResponseWriter, r *http.Request, in input, userID, ip string) {
	tok, err := s.pair.Connect(r.Context(), pair.ConnectOpts{
		UserID: userID, Name: in.get("name"), PublicKey: in.get("publicKey"), Fingerprint: in.get("fingerprint"), IP: ip,
	})
	if err != nil {
		s.extSignInFail(w, r, err)
		return
	}
	s.log.Info("browser signed in", "user_id", userID, "device_id", tok.DeviceID, "ip", ip)
	writeJSON(w, http.StatusOK, tok)
}

// extSignInInput reads the body and checks all of it but the secrets, so a
// malformed request never counts as a failed sign-in. Only JSON is taken: a
// page of another site can't send that without CORS, as it can a form.
func (s *Server) extSignInInput(w http.ResponseWriter, r *http.Request, fields ...string) (input, error) {
	// Signing in here connects a new browser, as the connect page does.
	if err := s.pairingOff(r.Context(), ""); err != nil {
		return input{}, err
	}
	in, err := readInput(w, r)
	if err != nil || !in.json {
		return in, &pair.Error{Status: http.StatusBadRequest, Msg: "send a JSON object"}
	}
	if err := s.pair.CheckOrigin(r.Header.Get("Origin")); err != nil {
		return in, err
	}
	for _, f := range append(fields, "publicKey", "fingerprint") {
		if in.get(f) == "" {
			return in, &pair.Error{Status: http.StatusBadRequest, Msg: f + " is missing"}
		}
	}
	_, err = pair.CheckKey(in.get("publicKey"), in.get("fingerprint"))
	return in, err
}

// extSignInFail answers {"error", "code"}: the extension picks its own words
// by code, the same codes as melaio.com's.
func (s *Server) extSignInFail(w http.ResponseWriter, r *http.Request, err error) {
	var fe *features.Error
	if errors.As(err, &fe) {
		writeFeatureError(w, fe)
		return
	}
	status, code, msg := http.StatusInternalServerError, "server", err.Error()
	var pe *pair.Error
	switch {
	case errors.As(err, &pe) && pe.Status == http.StatusConflict:
		status, code = http.StatusConflict, "device-limit"
	case errors.As(err, &pe):
		status, code = http.StatusBadRequest, "bad-request"
	case errors.Is(err, auth.ErrBadCredentials):
		status, code = http.StatusUnauthorized, "bad-credentials"
	case errors.Is(err, auth.ErrBadCode):
		status, code = http.StatusUnauthorized, "bad-code"
	case errors.Is(err, auth.ErrPending):
		status, code = http.StatusForbidden, "pending"
	case errors.Is(err, auth.ErrCodeStepOver), errors.Is(err, auth.ErrTooManySignInCodes):
		status, code = http.StatusGone, "step-over"
	case errors.Is(err, auth.ErrTooManyAttempts):
		status, code = http.StatusTooManyRequests, "too-many"
		w.Header().Set("Retry-After", strconv.Itoa(int(auth.Window/time.Second)))
	default:
		s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		msg = "something went wrong"
	}
	writeJSON(w, status, map[string]string{"error": msg, "code": code})
}
