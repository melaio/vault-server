// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/pair"
)

// errTooManyTries is the answer of API-EXT-TOKEN past its limit (AC8).
var errTooManyTries = errors.New("too many tries: wait a minute")

// pairView is what SCR-PAIR-CONNECT shows. HasPassword is false for an account
// without one: it creates a Melaio password before a browser pairs
// (US-P116.1.3). Error says why an Allow was refused; Next is this page with
// its fields, to come back to after creating one.
type pairView struct {
	Name, Fingerprint, Grouped, Problem  string
	Challenge, Redirect, PublicKey, Deny string
	HasPassword                          bool
	Error, Next                          string
}

// connectPage shows SCR-PAIR-CONNECT (US-SH1.3.1 AC1): the browser asking to
// pair, its fingerprint, Allow and Deny. Without a session it sends the user
// to sign in and back here.
func (s *Server) connectPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v := pairView{Name: q.Get("name"), Challenge: q.Get("challenge"), Redirect: q.Get("redirect"), PublicKey: q.Get("publicKey")}
	if v.Name == "" {
		v.Name = "Browser"
	}
	sess, err := s.session(w, r)
	if err != nil {
		next := url.Values{"challenge": {v.Challenge}, "redirect": {v.Redirect}, "name": {v.Name},
			"fingerprint": {q.Get("fingerprint")}, "publicKey": {v.PublicKey}}
		s.toSignIn(w, r, "/extension/connect?"+next.Encode(), err)
		return
	}
	target, err := s.pair.Target(v.Redirect)
	if err != nil {
		v.Problem = err.Error()
	} else {
		v.Deny = pair.WithQuery(target, "error", "denied")
		// Allow's redirect goes to this origin (AC9).
		AllowFormAction(w, pair.Origin(target))
	}
	if !pair.ValidPublicKey(v.PublicKey) {
		v.Problem = "The extension sent no usable key."
	}
	if v.Challenge == "" {
		v.Problem = "The extension sent no PKCE challenge."
	}
	// The code at the length the browser sent: 26 characters, or the 8 of a
	// client before P114 (US-SH1.3.1 AC11).
	v.Fingerprint = q.Get("fingerprint")
	if pair.ValidPublicKey(v.PublicKey) {
		v.Fingerprint = pair.Fingerprint(v.PublicKey, len(v.Fingerprint))
	}
	v.Grouped = pair.Group(v.Fingerprint)
	// A vault pairs only with a Melaio password (US-P116.1.3): an account
	// with none creates one first, and Allow always asks for it.
	if v.HasPassword, err = s.auth.HasPassword(r.Context(), sess.User.ID); err != nil {
		s.fail(w, r, input{}, err, "", pageData{})
		return
	}
	switch q.Get("error") {
	case "no-password":
		v.Error = "This account has no Melaio password yet: create one, and the browser pairs with it."
	case "password":
		v.Error = "That Melaio password isn't right."
	}
	v.Next = "/extension/connect?" + url.Values{
		"challenge": {q.Get("challenge")}, "redirect": {q.Get("redirect")}, "name": {q.Get("name")},
		"fingerprint": {q.Get("fingerprint")}, "publicKey": {q.Get("publicKey")},
	}.Encode()
	s.render(w, http.StatusOK, "connect", pageData{User: &sess.User, Pair: &v})
}

// connectApprove is the connect page's Allow (API-PAIR-APPROVE, AC2, AC3): a
// pending device and a one-time code, sent back to the redirect.
func (s *Server) connectApprove(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	target, err := s.pair.Target(in.get("redirect"))
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("Bad redirect"))
		return
	}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "", pageData{})
		return
	}
	AllowFormAction(w, pair.Origin(target))
	w.Header().Set("Cache-Control", "no-store")
	sess, err := s.session(w, r)
	if errors.Is(err, auth.ErrNoSession) {
		http.Redirect(w, r, pair.WithQuery(target, "error", "signin"), http.StatusFound)
		return
	}
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	// A vault pairs only with a Melaio email + password (US-P116.1.3): any
	// session must say the Melaio password here. An account with none creates
	// one on the connect page first.
	hasPassword, err := s.auth.HasPassword(r.Context(), sess.User.ID)
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	if !hasPassword {
		s.connectBack(w, r, in, "no-password")
		return
	}
	if err := s.auth.VerifyUserPassword(r.Context(), sess.User.ID, in.get("password")); err != nil {
		if errors.Is(err, auth.ErrWrongPassword) {
			s.connectBack(w, r, in, "password")
			return
		}
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	ip := s.cfg.ClientIP(r)
	started, err := s.pair.Start(r.Context(), pair.StartOpts{
		UserID: sess.User.ID, Name: in.get("name"), PublicKey: in.get("publicKey"),
		Fingerprint: in.get("fingerprint"), Challenge: in.get("challenge"), Redirect: in.get("redirect"), IP: ip,
	})
	if err != nil {
		var pe *pair.Error
		if !errors.As(err, &pe) {
			s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
			err = errors.New("something went wrong")
		}
		msg := err.Error()
		if len([]rune(msg)) > 120 {
			msg = string([]rune(msg)[:120])
		}
		http.Redirect(w, r, pair.WithQuery(target, "error", msg), http.StatusFound)
		return
	}
	s.log.Info("browser paired", "user_id", sess.User.ID, "device_id", started.DeviceID, "ip", ip)
	http.Redirect(w, r, pair.WithQuery(started.Target, "code", started.Code), http.StatusFound)
}

// connectBack sends a refused Allow back to SCR-PAIR-CONNECT with every field
// it came with, so the user creates or types the Melaio password and allows
// the browser again (US-P116.1.3).
func (s *Server) connectBack(w http.ResponseWriter, r *http.Request, in input, why string) {
	q := url.Values{
		"challenge": {in.get("challenge")}, "redirect": {in.get("redirect")},
		"name": {in.get("name")}, "fingerprint": {in.get("fingerprint")},
		"publicKey": {in.get("publicKey")}, "error": {why},
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.cfg.URL("/extension/connect")+"?"+q.Encode(), http.StatusSeeOther)
}

// extensionToken trades a pairing code and its verifier for a device token
// (API-EXT-TOKEN, AC4, AC8). No auth; failures count per client IP.
func (s *Server) extensionToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ip := s.cfg.ClientIP(r)
	if s.tokenLimiter.Blocked(ip) {
		w.Header().Set("Retry-After", strconv.Itoa(int(pair.TokenWindow.Seconds())))
		writeError(w, http.StatusTooManyRequests, errTooManyTries.Error())
		return
	}
	in, _ := readInput(w, r)
	tok, err := s.pair.Exchange(r.Context(), pair.ExchangeOpts{
		Code: in.get("code"), Verifier: in.get("verifier"), PublicKey: in.get("publicKey"), Redirect: in.get("redirect"),
	})
	if err != nil {
		if errStatus(err) == http.StatusBadRequest {
			s.tokenLimiter.Fail(ip)
		}
		s.fail(w, r, input{json: true}, err, "", pageData{})
		return
	}
	writeJSON(w, http.StatusOK, tok)
}

// caller is who calls /api/extension/*: a device token first, then a session.
func (s *Server) caller(w http.ResponseWriter, r *http.Request) (*pair.Caller, error) {
	if tok := bearerToken(r); tok != "" {
		deviceID, userID, err := s.auth.DeviceByToken(r.Context(), tok)
		if err == nil {
			return s.pair.DeviceCaller(r.Context(), deviceID, userID)
		}
		if !errors.Is(err, auth.ErrNoDevice) {
			return nil, err
		}
	}
	sess, err := s.session(w, r)
	if err != nil {
		return nil, err
	}
	return &pair.Caller{UserID: sess.User.ID}, nil
}

// extensionMe answers who the browser is (API-EXT-ME, AC6), with the
// server's epoch (AC10; not in the original protocol).
func (s *Server) extensionMe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	c, err := s.caller(w, r)
	if err != nil {
		s.fail(w, r, input{json: true}, err, "", pageData{})
		return
	}
	me, err := s.pair.Me(r.Context(), c)
	if err != nil {
		s.fail(w, r, input{json: true}, err, "", pageData{})
		return
	}
	epoch, err := s.store.Epoch(r.Context())
	if err != nil {
		s.fail(w, r, input{json: true}, err, "", pageData{})
		return
	}
	writeJSON(w, http.StatusOK, struct {
		*pair.Me
		Epoch string `json:"epoch"`
	}{me, epoch})
}
