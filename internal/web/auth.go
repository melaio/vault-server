// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/license"
	"github.com/melaio/vault-server/internal/pair"
	"github.com/melaio/vault-server/internal/teams"
)

// sessionCookie holds the session token in the browser (US-SH1.2.1 AC2).
const sessionCookie = "melaio_session"

var (
	errOtherSite = errors.New("that request came from another site")
	errNotAdmin  = errors.New("only an admin can do that")
)

// errStatus is the HTTP status of an error; its text is the message sent.
func errStatus(err error) int {
	if pe := (*pair.Error)(nil); errors.As(err, &pe) {
		return pe.Status
	}
	if ke := (*license.KeyError)(nil); errors.As(err, &ke) {
		return http.StatusBadRequest
	}
	switch {
	case errors.Is(err, auth.ErrNoSession), errors.Is(err, auth.ErrNoDevice), errors.Is(err, auth.ErrBadCredentials):
		return http.StatusUnauthorized
	case errors.Is(err, auth.ErrTooManyAttempts), errors.Is(err, errTooManyTries):
		return http.StatusTooManyRequests
	case errors.Is(err, auth.ErrShortPassword), errors.Is(err, auth.ErrBadEmail), errors.Is(err, auth.ErrBadName):
		return http.StatusBadRequest
	case errors.Is(err, auth.ErrBadSetupToken), errors.Is(err, auth.ErrWrongPassword), errors.Is(err, auth.ErrInviteNeeded),
		errors.Is(err, errOtherSite), errors.Is(err, errNotAdmin):
		return http.StatusForbidden
	case errors.Is(err, auth.ErrSetupDone), errors.Is(err, auth.ErrNoUser):
		return http.StatusNotFound
	case errors.Is(err, auth.ErrEmailTaken), errors.Is(err, auth.ErrLockSelf), errors.Is(err, auth.ErrHasPassword):
		return http.StatusConflict
	case errors.Is(err, auth.ErrBadInvite):
		return http.StatusGone
	case errors.Is(err, auth.ErrSeatsFull):
		return http.StatusPaymentRequired
	case errors.Is(err, license.ErrSetByEnv):
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}

// input is the body of a form post or of a JSON request (string fields only).
type input struct {
	json   bool
	values map[string]string
}

func (in input) get(k string) string { return in.values[k] }

const maxBody = 64 << 10

func readInput(w http.ResponseWriter, r *http.Request) (input, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	in := input{values: map[string]string{}}
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt == "application/json" {
		in.json = true
		var raw map[string]any
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			return in, err
		}
		for k, v := range raw {
			if s, ok := v.(string); ok {
				in.values[k] = s
			}
		}
		return in, nil
	}
	if err := r.ParseForm(); err != nil {
		return in, err
	}
	for k := range r.PostForm {
		in.values[k] = r.PostForm.Get(k)
	}
	return in, nil
}

// readOrFail reads the input; on a bad body it answers 400 and returns false.
func readOrFail(w http.ResponseWriter, r *http.Request) (input, bool) {
	in, err := readInput(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "send a form or a JSON object")
		return in, false
	}
	return in, true
}

// fail answers err: {"error": …} to a JSON request or when there is no page,
// the page again with the message to a form.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, in input, err error, page string, d pageData) {
	status := errStatus(err)
	msg := err.Error()
	switch {
	case status == http.StatusInternalServerError:
		s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		msg = "something went wrong"
	case errors.Is(err, auth.ErrSetupDone):
		writeError(w, http.StatusNotFound, "Not found")
		return
	case status == http.StatusTooManyRequests && w.Header().Get("Retry-After") == "":
		w.Header().Set("Retry-After", strconv.Itoa(int(auth.Window/time.Second)))
	}
	if in.json || page == "" {
		writeError(w, status, msg)
		return
	}
	d.Error = msg
	s.render(w, status, page, d)
}

// fromThisSite reports whether a state-changing request may be served: a
// browser's Origin must be PUBLIC_URL's origin. Clients that aren't browsers
// (melaio-one, scripts) send no Origin. Our pages send Referrer-Policy:
// no-referrer, so a browser posts their forms with "Origin: null" even on
// this origin; then only Sec-Fetch-Site: same-origin, which a page can't set,
// lets it through.
func (s *Server) fromThisSite(r *http.Request) bool {
	switch o := r.Header.Get("Origin"); o {
	case "":
		return r.Header.Get("Sec-Fetch-Site") != "cross-site"
	case "null":
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	default:
		return o == s.cfg.Origin()
	}
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// sessionToken is the caller's token: `Authorization: Bearer` first, then the
// session cookie.
func sessionToken(r *http.Request) (tok string, fromCookie bool) {
	if tok = bearerToken(r); tok != "" {
		return tok, false
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		return c.Value, true
	}
	return "", false
}

// session returns the caller's session (AC6); auth.ErrNoSession when there is
// none. A renewed cookie session gets a fresh cookie.
func (s *Server) session(w http.ResponseWriter, r *http.Request) (*auth.Session, error) {
	tok, fromCookie := sessionToken(r)
	sess, err := s.auth.SessionByToken(r.Context(), tok)
	if err == nil && fromCookie && sess.Renewed {
		s.setSessionCookie(w, tok)
	}
	return sess, err
}

// requireSession answers 401 {"error":"sign in first"} without a session.
func (s *Server) requireSession(h func(http.ResponseWriter, *http.Request, *auth.Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, err := s.session(w, r)
		if err != nil {
			s.fail(w, r, input{json: true}, err, "", pageData{})
			return
		}
		h(w, r, sess)
	}
}

// setSessionCookie: HttpOnly, SameSite=Lax, Secure when PUBLIC_URL is https
// (AC2, AC9).
func (s *Server) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/",
		MaxAge: int(auth.SessionTTL / time.Second), HttpOnly: true,
		Secure: s.cfg.SecureCookies(), SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
		Secure: s.cfg.SecureCookies(), SameSite: http.SameSiteLaxMode,
	})
}

// localPath returns p when it is a path on this server, "/" otherwise, so a
// sign-in never sends the browser to another site.
func localPath(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") || strings.ContainsAny(p, "\r\n\t\\") {
		return "/"
	}
	if u, err := url.Parse(p); err != nil || u.Scheme != "" || u.Host != "" {
		return "/"
	}
	return p
}

// toSignIn sends a browser without a session to the sign-in page, and back
// to next afterwards.
func (s *Server) toSignIn(w http.ResponseWriter, r *http.Request, next string, err error) {
	if !errors.Is(err, auth.ErrNoSession) {
		s.fail(w, r, input{}, err, "", pageData{})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.cfg.URL("/auth/sign-in?next="+url.QueryEscape(next)), http.StatusFound)
}

// signedIn sets the session cookie; a JSON request gets {token, user}, a form
// goes on to next.
func (s *Server) signedIn(w http.ResponseWriter, r *http.Request, in input, sess *auth.Session, status int, next string) {
	s.setSessionCookie(w, sess.Token)
	if in.json {
		writeJSON(w, status, map[string]any{"token": sess.Token, "user": sess.User})
		return
	}
	http.Redirect(w, r, s.cfg.URL(next), http.StatusSeeOther)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, in input, userID string, status int, next string) {
	sess, err := s.auth.CreateSession(r.Context(), userID, s.cfg.ClientIP(r), r.UserAgent())
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	s.signedIn(w, r, in, sess, status, next)
}

// setupPage shows SCR-AUTH-SETUP while the server has no account (AC1).
func (s *Server) setupPage(w http.ResponseWriter, r *http.Request) {
	need, err := s.auth.NeedsSetup(r.Context())
	if err != nil {
		s.fail(w, r, input{}, err, "", pageData{})
		return
	}
	if !need {
		writeError(w, http.StatusNotFound, "Not found")
		return
	}
	s.render(w, http.StatusOK, "setup", pageData{})
}

// setup creates the first admin with the setup token (API-AUTH-SETUP, AC1).
func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	d := pageData{Email: in.get("email"), Name: in.get("name")}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "setup", d)
		return
	}
	u, err := s.auth.Setup(r.Context(), in.get("token"), in.get("email"), in.get("name"), in.get("password"))
	if err != nil {
		s.fail(w, r, in, err, "setup", d)
		return
	}
	s.log.Info("first admin created", "user_id", u.ID, "ip", s.cfg.ClientIP(r))
	s.startSession(w, r, in, u.ID, http.StatusCreated, "/admin/users")
}

// signInPage shows SCR-AUTH-SIGNIN.
func (s *Server) signInPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, http.StatusOK, "signin", pageData{Next: localPath(r.URL.Query().Get("next")), OpenSignup: s.cfg.OpenSignup})
}

// signIn checks email and password (API-AUTH-SIGNIN, AC2).
func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	next := localPath(in.get("next"))
	d := pageData{Email: in.get("email"), Next: next, OpenSignup: s.cfg.OpenSignup}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "signin", d)
		return
	}
	sess, err := s.auth.SignIn(r.Context(), in.get("email"), in.get("password"), s.cfg.ClientIP(r), r.UserAgent())
	if err != nil {
		s.fail(w, r, in, err, "signin", d)
		return
	}
	s.signedIn(w, r, in, sess, http.StatusOK, next)
}

// signUpPage shows SCR-AUTH-SIGNUP for an invite link, or for anyone with
// OPEN_SIGNUP (AC4).
func (s *Server) signUpPage(w http.ResponseWriter, r *http.Request) {
	invite := r.URL.Query().Get("invite")
	d := pageData{Invite: invite, EmailFixed: invite != ""}
	if invite == "" {
		if !s.cfg.OpenSignup {
			d.Closed = true
			s.fail(w, r, input{}, auth.ErrInviteNeeded, "signup", d)
			return
		}
		s.render(w, http.StatusOK, "signup", d)
		return
	}
	email, err := s.auth.InviteEmail(r.Context(), invite)
	if err != nil {
		d.Closed = true
		s.fail(w, r, input{}, err, "signup", d)
		return
	}
	d.Email = email
	s.render(w, http.StatusOK, "signup", d)
}

// signUp creates an account (API-AUTH-SIGNUP, AC4, AC8).
func (s *Server) signUp(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	invite := in.get("invite")
	d := pageData{Invite: invite, EmailFixed: invite != "", Email: in.get("email"), Name: in.get("name")}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "signup", d)
		return
	}
	u, err := s.auth.SignUp(r.Context(), invite, in.get("email"), in.get("name"), in.get("password"), s.cfg.OpenSignup)
	if err != nil {
		d.Closed = errors.Is(err, auth.ErrBadInvite) || errors.Is(err, auth.ErrInviteNeeded)
		s.fail(w, r, in, err, "signup", d)
		return
	}
	s.log.Info("account created", "user_id", u.ID, "invite", invite != "", "ip", s.cfg.ClientIP(r))
	s.startSession(w, r, in, u.ID, http.StatusCreated, "/")
}

// passwordPage shows SCR-AUTH-PASSWORD: change the password, or create the
// first one for an account that has none (US-P116.1.3).
func (s *Server) passwordPage(w http.ResponseWriter, r *http.Request) {
	sess, err := s.session(w, r)
	if err != nil {
		s.toSignIn(w, r, "/auth/password", err)
		return
	}
	next := r.URL.Query().Get("next")
	if next != "" {
		next = localPath(next)
	}
	d := pageData{User: &sess.User, Next: next}
	if d.HasPassword, err = s.auth.HasPassword(r.Context(), sess.User.ID); err != nil {
		s.fail(w, r, input{}, err, "", pageData{})
		return
	}
	s.render(w, http.StatusOK, "password", d)
}

// changePassword sets a new password (API-AUTH-PASSWORD, AC8), or the first
// one for an account that has none: a vault pairs only with a Melaio
// password (US-P116.1.3). A form's `next`, when set, is where it goes back.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "", pageData{})
		return
	}
	sess, err := s.session(w, r)
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	next := in.get("next")
	if next != "" {
		next = localPath(next)
	}
	d := pageData{User: &sess.User, Next: next}
	if d.HasPassword, err = s.auth.HasPassword(r.Context(), sess.User.ID); err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	if d.HasPassword {
		err = s.auth.ChangePassword(r.Context(), sess.User.ID, in.get("current"), in.get("password"))
	} else {
		err = s.auth.SetFirstPassword(r.Context(), sess.User.ID, in.get("password"))
	}
	if err != nil {
		s.fail(w, r, in, err, "password", d)
		return
	}
	s.log.Info("password changed", "user_id", sess.User.ID, "ip", s.cfg.ClientIP(r))
	if in.json {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if next != "" {
		http.Redirect(w, r, s.cfg.URL(next), http.StatusSeeOther)
		return
	}
	d.Notice = "Your password is changed."
	d.HasPassword = true
	s.render(w, http.StatusOK, "password", d)
}

// signOut ends the caller's session (API-AUTH-SIGNOUT, AC6). melaio-one
// calls it with its bearer token; the pages post a form.
func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	if !s.fromThisSite(r) {
		writeError(w, http.StatusForbidden, errOtherSite.Error())
		return
	}
	if tok, _ := sessionToken(r); tok != "" {
		if err := s.auth.DeleteSession(r.Context(), tok); err != nil {
			s.fail(w, r, input{json: true}, err, "", pageData{})
			return
		}
	}
	s.clearSessionCookie(w)
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt == "application/x-www-form-urlencoded" {
		http.Redirect(w, r, s.cfg.URL("/auth/sign-in"), http.StatusSeeOther)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// getSession answers who the session is (API-AUTH-SESSION), as better-auth's
// /api/auth/get-session does for melaio-one: {session, user}, or null.
func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	sess, err := s.session(w, r)
	if errors.Is(err, auth.ErrNoSession) {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	if err != nil {
		s.fail(w, r, input{json: true}, err, "", pageData{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session": map[string]string{"id": sess.ID, "userId": sess.User.ID, "expiresAt": sess.ExpiresAt},
		"user":    sess.User,
	})
}

// appState is the state melaio-one sends to /app/sign-in, as the original.
var appState = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// appSignIn signs melaio-one in (API-AUTH-APP-SIGNIN, AC5): the app listens on
// 127.0.0.1:<port>; once the browser has a session, a session of the app's own
// goes back to the app. The token only ever goes to 127.0.0.1.
func (s *Server) appSignIn(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	port, err := strconv.Atoi(q.Get("port"))
	state := q.Get("state")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil || port < 1024 || port > 65535 || !appState.MatchString(state) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "This sign-in link is not valid. Start again from Melaio.\n")
		return
	}
	sess, err := s.session(w, r)
	if err != nil {
		s.toSignIn(w, r, fmt.Sprintf("/app/sign-in?port=%d&state=%s", port, state), err)
		return
	}
	// A session of the app's own: signing out in the browser doesn't sign the
	// app out.
	app, err := s.auth.CreateSession(r.Context(), sess.User.ID, s.cfg.ClientIP(r), "Melaio app")
	if err != nil {
		s.fail(w, r, input{json: true}, err, "", pageData{})
		return
	}
	http.Redirect(w, r, fmt.Sprintf("http://127.0.0.1:%d/callback?token=%s&state=%s", port, url.QueryEscape(app.Token), url.QueryEscape(state)), http.StatusFound)
}

// admin returns the caller's session when they are the server's admin.
func (s *Server) admin(w http.ResponseWriter, r *http.Request) (*auth.Session, error) {
	sess, err := s.session(w, r)
	if err != nil {
		return nil, err
	}
	if !sess.User.Admin() {
		return nil, errNotAdmin
	}
	return sess, nil
}

// adminUsersPage shows SCR-ADMIN-USERS: the accounts and the invite form.
func (s *Server) adminUsersPage(w http.ResponseWriter, r *http.Request) {
	sess, err := s.session(w, r)
	if err != nil {
		s.toSignIn(w, r, "/admin/users", err)
		return
	}
	d := pageData{User: &sess.User}
	if !sess.User.Admin() {
		d.Denied = true
		s.fail(w, r, input{}, errNotAdmin, "users", d)
		return
	}
	s.renderUsers(w, r, http.StatusOK, d)
}

func (s *Server) renderUsers(w http.ResponseWriter, r *http.Request, status int, d pageData) {
	users, err := s.auth.Users(r.Context())
	if err != nil {
		s.fail(w, r, input{}, err, "", pageData{})
		return
	}
	d.Users = users
	s.render(w, status, "users", d)
}

// adminInvite makes a single-use invite link (API-ADMIN-INVITE, AC4).
func (s *Server) adminInvite(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "", pageData{})
		return
	}
	sess, err := s.admin(w, r)
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	d := pageData{User: &sess.User}
	inv, err := s.auth.CreateInvite(r.Context(), sess.User.ID, in.get("email"))
	if err != nil {
		if in.json || errStatus(err) == http.StatusInternalServerError {
			s.fail(w, r, in, err, "", d)
			return
		}
		d.Error, d.Email = err.Error(), in.get("email")
		s.renderUsers(w, r, errStatus(err), d)
		return
	}
	link := s.cfg.URL("/auth/sign-up?invite=" + url.QueryEscape(inv.Token))
	s.log.Info("invite link created", "invite_id", inv.ID, "by", sess.User.ID, "ip", s.cfg.ClientIP(r))
	if in.json {
		writeJSON(w, http.StatusCreated, map[string]string{"id": inv.ID, "email": inv.Email, "expiresAt": inv.ExpiresAt, "link": link})
		return
	}
	d.InviteLink, d.InviteEmail = link, inv.Email
	s.renderUsers(w, r, http.StatusCreated, d)
}

// adminSetLock locks or unlocks an account (API-ADMIN-USER-LOCK,
// API-ADMIN-USER-UNLOCK, AC7).
func (s *Server) adminSetLock(locked bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		in, ok := readOrFail(w, r)
		if !ok {
			return
		}
		if !s.fromThisSite(r) {
			s.fail(w, r, in, errOtherSite, "", pageData{})
			return
		}
		sess, err := s.admin(w, r)
		if err != nil {
			s.fail(w, r, in, err, "", pageData{})
			return
		}
		id := r.PathValue("id")
		if err := s.auth.SetLocked(r.Context(), sess.User.ID, id, locked); err != nil {
			if in.json || errStatus(err) == http.StatusInternalServerError {
				s.fail(w, r, in, err, "", pageData{})
				return
			}
			// The form of SCR-ADMIN-USERS shows why, e.g. no seat to unlock.
			s.renderUsers(w, r, errStatus(err), pageData{User: &sess.User, Error: err.Error()})
			return
		}
		s.log.Info("account lock changed", "user_id", id, "locked", locked, "by", sess.User.ID, "ip", s.cfg.ClientIP(r))
		if in.json {
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
		http.Redirect(w, r, s.cfg.URL("/admin/users"), http.StatusSeeOther)
	}
}

// listTeams answers GET /api/teams (API-TEAM-LIST): the caller's teams.
func (s *Server) listTeams(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	list, err := teams.List(r.Context(), s.store, sess.User.ID)
	if err != nil {
		s.fail(w, r, input{json: true}, err, "", pageData{})
		return
	}
	writeJSON(w, http.StatusOK, list)
}
