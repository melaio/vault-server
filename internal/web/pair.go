// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/pair"
	"github.com/melaio/vault-server/internal/store"
)

// errTooManyTries is the answer of API-EXT-TOKEN past its limit (AC8).
var errTooManyTries = errors.New("too many tries: wait a minute")

// pairView is what SCR-PAIR-CONNECT shows. HasPassword is false for an account
// without one: it creates a Melaio password before a browser pairs
// (US-P116.1.3). Then two steps: the password, and Allow only once Passed,
// with the Pass the password step sent back. Error says why a step was
// refused; Next is this page with its fields, to come back to after creating
// a password.
type pairView struct {
	Name, Fingerprint, Grouped, Problem string
	Challenge, Redirect, PublicKey      string
	// Deny is built from a redirect Target accepted, so a chrome-extension:
	// link is kept as is instead of becoming #ZgotmplZ.
	Deny                template.URL
	HasPassword, Passed bool
	Error, Next, Pass   string
}

// pairPassTTL is how long the password step's pass lets Allow go through.
const pairPassTTL = 5 * time.Minute

// pairFreshSignIn is how long after signing in the connect page skips the
// password step: the password was typed that recently (US-P116.1.3).
const pairFreshSignIn = 10 * time.Minute

// freshSignIn reports whether sess was signed in to under pairFreshSignIn ago.
func freshSignIn(sess *auth.Session, now time.Time) bool {
	t, err := time.Parse(store.TimeLayout, sess.CreatedAt)
	return err == nil && now.Sub(t) < pairFreshSignIn
}

func (s *Server) passMac(userID, challenge string, until int64) string {
	m := hmac.New(sha256.New, s.pairKey)
	fmt.Fprintf(m, "vault-pair-pass\n%s\n%s\n%d", userID, challenge, until)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// pairPass is what the password step hands Allow: bound to this user and this
// pairing's challenge, good for pairPassTTL. The password is never carried.
func (s *Server) pairPass(userID, challenge string, now time.Time) string {
	until := now.Add(pairPassTTL).Unix()
	return strconv.FormatInt(until, 10) + "." + s.passMac(userID, challenge, until)
}

// pairPassOK reports whether pass came from the password step for this user
// and pairing, and is still good.
func (s *Server) pairPassOK(pass, userID, challenge string, now time.Time) bool {
	untilText, mac, ok := strings.Cut(pass, ".")
	if !ok || challenge == "" {
		return false
	}
	until, err := strconv.ParseInt(untilText, 10, 64)
	if err != nil || until < now.Unix() || until > now.Add(pairPassTTL).Unix() {
		return false
	}
	return hmac.Equal([]byte(mac), []byte(s.passMac(userID, challenge, until)))
}

// passedNext adds the password step's pass to next when next is the connect
// page of a pairing: the user has just typed the Melaio password (sign-in,
// sign-up, a new password), so the page opens on Allow instead of asking for
// it again. Any other next is returned as it is.
func (s *Server) passedNext(next, userID string) string {
	path, raw, ok := strings.Cut(next, "?")
	if !ok || path != "/extension/connect" {
		return next
	}
	q, err := url.ParseQuery(raw)
	if err != nil || q.Get("challenge") == "" {
		return next
	}
	q.Set("pass", s.pairPass(userID, q.Get("challenge"), time.Now()))
	return path + "?" + q.Encode()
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
		// Create account in the extension opens on sign-up (US-P116.1.1 AC3);
		// the sign-up page itself falls back to sign-in when invites only.
		if errors.Is(err, auth.ErrNoSession) && q.Get("signup") == "1" {
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, s.cfg.URL("/auth/sign-up?signup=1&next="+url.QueryEscape("/extension/connect?"+next.Encode())), http.StatusFound)
			return
		}
		s.toSignIn(w, r, "/extension/connect?"+next.Encode(), err)
		return
	}
	target, err := s.pair.Target(v.Redirect)
	if err != nil {
		v.Problem = err.Error()
	} else {
		v.Deny = template.URL(pair.WithQuery(target, "error", "denied"))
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
	// with none creates one first, and Allow asks for it unless it was typed
	// at sign-in under pairFreshSignIn ago.
	if v.HasPassword, err = s.auth.HasPassword(r.Context(), sess.User.ID); err != nil {
		s.fail(w, r, input{}, err, "", pageData{})
		return
	}
	now := time.Now()
	pass := q.Get("pass")
	if v.HasPassword && v.Problem == "" && !s.pairPassOK(pass, sess.User.ID, v.Challenge, now) && freshSignIn(sess, now) {
		// Signed in just now: the page opens on Allow with a pass of its own.
		pass = s.pairPass(sess.User.ID, v.Challenge, now)
	}
	v.Passed = v.HasPassword && v.Problem == "" && s.pairPassOK(pass, sess.User.ID, v.Challenge, now)
	if v.Passed {
		v.Pass = pass
	}
	switch q.Get("error") {
	case "no-password":
		v.Error = "This account has no Melaio password yet: create one, and the browser pairs with it."
	case "password":
		v.Error = "That Melaio password isn't right."
	case "expired":
		v.Error = "That took too long. Enter your password again."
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
		s.connectBack(w, r, in, "error", "no-password")
		return
	}
	// Two steps: anything but Allow is the password step. A right password
	// pairs nothing yet; the page comes back with the pass Allow needs.
	if in.get("step") != "allow" {
		if err := s.auth.VerifyUserPassword(r.Context(), sess.User.ID, in.get("password")); err != nil {
			if errors.Is(err, auth.ErrWrongPassword) {
				s.connectBack(w, r, in, "error", "password")
				return
			}
			s.fail(w, r, in, err, "", pageData{})
			return
		}
		s.connectBack(w, r, in, "pass", s.pairPass(sess.User.ID, in.get("challenge"), time.Now()))
		return
	}
	// Allow: only with the pass the password step gave this user for this pairing.
	if !s.pairPassOK(in.get("pass"), sess.User.ID, in.get("challenge"), time.Now()) {
		s.connectBack(w, r, in, "error", "expired")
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
		// The refusal shows in the sign-in window itself, where the user still
		// is, instead of closing it and leaving the extension to say it. Close
		// goes back with error=denied, which the extension takes as a cancel.
		// It answers 200: Chrome's sign-in window (launchWebAuthFlow) drops any
		// 4xx/5xx page with "Authorization page could not be loaded.".
		v := pairView{Name: in.get("name"), Problem: msg, Deny: template.URL(pair.WithQuery(target, "error", "denied"))}
		if v.Name == "" {
			v.Name = "Browser"
		}
		v.Grouped = pair.Group(in.get("fingerprint"))
		s.render(w, http.StatusOK, "connect", pageData{User: &sess.User, Pair: &v})
		return
	}
	s.log.Info("browser paired", "user_id", sess.User.ID, "device_id", started.DeviceID, "ip", ip)
	http.Redirect(w, r, pair.WithQuery(started.Target, "code", started.Code), http.StatusFound)
}

// connectBack sends a step back to SCR-PAIR-CONNECT with every field it came
// with and key=value: an error to create or type the Melaio password again, or
// the pass that shows Allow (US-P116.1.3).
func (s *Server) connectBack(w http.ResponseWriter, r *http.Request, in input, key, value string) {
	q := url.Values{
		"challenge": {in.get("challenge")}, "redirect": {in.get("redirect")},
		"name": {in.get("name")}, "fingerprint": {in.get("fingerprint")},
		"publicKey": {in.get("publicKey")}, key: {value},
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
