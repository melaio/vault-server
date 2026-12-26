// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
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
	"github.com/melaio/vault-server/internal/mailer"
	"github.com/melaio/vault-server/internal/pair"
	"github.com/melaio/vault-server/internal/teams"
)

// sessionCookie holds the session token in the browser (US-SH1.2.1 AC2).
const sessionCookie = "melaio_session"

var (
	errOtherSite       = errors.New("that request came from another site")
	errNotAdmin        = errors.New("only an admin can do that")
	errMailUnavailable = errors.New("couldn't send the code email: try again")
)

// errStatus is the HTTP status of an error; its text is the message sent.
func errStatus(err error) int {
	if pe := (*pair.Error)(nil); errors.As(err, &pe) {
		return pe.Status
	}
	if te := (*teams.Error)(nil); errors.As(err, &te) {
		return te.Status
	}
	if ke := (*license.KeyError)(nil); errors.As(err, &ke) {
		return http.StatusBadRequest
	}
	switch {
	case errors.Is(err, auth.ErrNoSession), errors.Is(err, auth.ErrNoDevice), errors.Is(err, auth.ErrBadCredentials):
		return http.StatusUnauthorized
	case errors.Is(err, auth.ErrTooManyAttempts), errors.Is(err, errTooManyTries), errors.Is(err, auth.ErrTooManyPending),
		errors.Is(err, auth.ErrTooManyCodes), errors.Is(err, auth.ErrTooManySignInCodes):
		return http.StatusTooManyRequests
	case errors.Is(err, auth.ErrShortPassword), errors.Is(err, auth.ErrBadEmail), errors.Is(err, auth.ErrBadName),
		errors.Is(err, auth.ErrBadRole), errors.Is(err, auth.ErrBadStatus), errors.Is(err, auth.ErrBadCursor),
		errors.Is(err, auth.ErrBadDate), errors.Is(err, auth.ErrBadSort), errors.Is(err, auth.ErrBadDir), errors.Is(err, errBadBulk),
		errors.Is(err, auth.ErrBadSource), errors.Is(err, auth.ErrBadLimit), errors.Is(err, auth.ErrBadAction),
		errors.Is(err, auth.ErrBadActivityTime), errors.Is(err, errBadStep):
		return http.StatusBadRequest
	case errors.Is(err, auth.ErrBadSetupToken), errors.Is(err, auth.ErrWrongPassword), errors.Is(err, auth.ErrInviteNeeded),
		errors.Is(err, errOtherSite), errors.Is(err, errNotAdmin), errors.Is(err, auth.ErrPending), errors.Is(err, auth.ErrBadCode):
		return http.StatusForbidden
	case errors.Is(err, auth.ErrSetupDone), errors.Is(err, auth.ErrNoUser), errors.Is(err, auth.ErrNoInvite), errors.Is(err, auth.ErrNoSessionRow):
		return http.StatusNotFound
	case errors.Is(err, auth.ErrEmailTaken), errors.Is(err, auth.ErrLockSelf), errors.Is(err, auth.ErrHasPassword),
		errors.Is(err, auth.ErrLastAdmin), errors.Is(err, auth.ErrNotPending), errors.Is(err, auth.ErrNotWaiting),
		errors.Is(err, auth.ErrApproveFirst), errors.Is(err, auth.ErrDeleteSelf),
		errors.Is(err, auth.ErrTwoFactorOn), errors.Is(err, auth.ErrTwoFactorOff):
		return http.StatusConflict
	case errors.Is(err, auth.ErrBadInvite), errors.Is(err, auth.ErrTwoFactorSetup), errors.Is(err, auth.ErrCodeStepOver),
		errors.Is(err, auth.ErrBadReset):
		return http.StatusGone
	case errors.Is(err, auth.ErrSeatsFull):
		return http.StatusPaymentRequired
	case errors.Is(err, license.ErrSetByEnv):
		return http.StatusConflict
	case errors.Is(err, errMailUnavailable), errors.Is(err, errNoMail):
		return http.StatusServiceUnavailable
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
	// Chrome's sign-in window (launchWebAuthFlow) drops any 4xx/5xx page with
	// "Authorization page could not be loaded.", so a step of the extension's
	// sign-in answers 200 and the page itself shows the message.
	if strings.HasPrefix(d.Next, "/extension/") {
		status = http.StatusOK
	}
	s.render(w, r, status, page, d)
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

// sessionFromCookie returns the session the browser's cookie carries,
// whatever Authorization says: a waiting browser sends its device token in
// Authorization too, and session would take that first (US-SH3.4.1).
func (s *Server) sessionFromCookie(w http.ResponseWriter, r *http.Request) (*auth.Session, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil, auth.ErrNoSession
	}
	sess, err := s.auth.SessionByToken(r.Context(), c.Value)
	if err == nil && sess.Renewed {
		s.setSessionCookie(w, c.Value)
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
// goes on to next. coded: the sign-in also went through the code step.
func (s *Server) signedIn(w http.ResponseWriter, r *http.Request, in input, sess *auth.Session, status int, next string, coded bool) {
	s.setSessionCookie(w, sess.Token)
	if in.json {
		writeJSON(w, status, map[string]any{"token": sess.Token, "user": sess.User})
		return
	}
	// The password was just typed: a pairing's connect page skips asking again.
	http.Redirect(w, r, s.cfg.URL(s.passedNext(next, sess.User.ID, coded)), http.StatusSeeOther)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, in input, userID string, status int, next string) {
	sess, err := s.auth.CreateSession(r.Context(), userID, s.cfg.ClientIP(r), r.UserAgent())
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	s.signedIn(w, r, in, sess, status, next, false)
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
	s.render(w, r, http.StatusOK, "setup", pageData{})
}

// noAdminYet sends a sign-up to the setup page while the server has no admin:
// an account made then would wait for an approval nobody can give. It reports
// whether it answered the request.
func (s *Server) noAdminYet(w http.ResponseWriter, r *http.Request, json bool) bool {
	need, err := s.auth.NeedsSetup(r.Context())
	if err != nil || !need {
		return false
	}
	if json {
		writeError(w, http.StatusConflict, "this server has no admin yet: create one on the setup page first")
		return true
	}
	http.Redirect(w, r, "/setup", http.StatusSeeOther)
	return true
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
	// ?email= fills the field in, for the approved sign-up's link.
	q := r.URL.Query()
	s.render(w, r, http.StatusOK, "signin", pageData{Email: strings.TrimSpace(q.Get("email")), Next: localPath(q.Get("next")), OpenSignup: s.cfg.SelfSignup()})
}

// signIn checks email and password (API-AUTH-SIGNIN, AC2). With two-step
// verification on, the answer is SCR-AUTH-SIGNIN-CODE and no session yet
// (US-P122.3.2).
func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	next := localPath(in.get("next"))
	d := pageData{Email: in.get("email"), Next: next, OpenSignup: s.cfg.SelfSignup()}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "signin", d)
		return
	}
	sess, err := s.auth.SignIn(r.Context(), in.get("email"), in.get("password"), s.cfg.ClientIP(r), r.UserAgent())
	if need := (*auth.CodeNeeded)(nil); errors.As(err, &need) {
		if in.json {
			writeJSON(w, http.StatusAccepted, map[string]any{"twoFactor": true, "id": need.ID})
			return
		}
		s.render(w, r, http.StatusOK, "codestep", pageData{PendingID: need.ID, Next: next})
		return
	}
	if err != nil {
		s.fail(w, r, in, err, "signin", d)
		return
	}
	s.signedIn(w, r, in, sess, http.StatusOK, next, false)
}

// signInCodePage answers GET /auth/sign-in/code: SCR-AUTH-SIGNIN-CODE is only
// ever the answer to a right password, so a browser that opens its address
// starts at the password.
func (s *Server) signInCodePage(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, s.cfg.URL("/auth/sign-in"), http.StatusFound)
}

// signInCode ends the code step of a sign-in (API-AUTH-SIGNIN-CODE,
// US-P122.3.2): the app's code or a backup code starts the session.
func (s *Server) signInCode(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	next := localPath(in.get("next"))
	d := pageData{PendingID: in.get("id"), Next: next}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "codestep", d)
		return
	}
	ip := s.cfg.ClientIP(r)
	userID, err := s.auth.CompleteCodeStep(r.Context(), in.get("id"), in.get("code"), ip)
	if errors.Is(err, auth.ErrBadCode) {
		s.fail(w, r, in, err, "codestep", d)
		return
	}
	var sess *auth.Session
	if err == nil {
		sess, err = s.auth.CreateSession(r.Context(), userID, ip, r.UserAgent())
	}
	if err != nil {
		// The step is over: back to the password.
		s.fail(w, r, in, err, "signin", pageData{Next: next, OpenSignup: s.cfg.SelfSignup()})
		return
	}
	s.signedIn(w, r, in, sess, http.StatusOK, next, true)
}

// signUpPage shows SCR-AUTH-SIGNUP for an invite link, or for anyone when
// SIGNUP_MODE is approve or open (AC4, US-SH3.3.1 AC5). In invite mode the
// extension's ?signup=1 (P116) gets the sign-in page instead.
func (s *Server) signUpPage(w http.ResponseWriter, r *http.Request) {
	if s.noAdminYet(w, r, false) {
		return
	}
	invite := r.URL.Query().Get("invite")
	team := r.URL.Query().Get("team")
	next := localPath(r.URL.Query().Get("next"))
	d := pageData{Invite: invite, Team: team, EmailFixed: invite != "", Next: next}
	// A team invitation the person followed lets them sign up whatever
	// SIGNUP_MODE is, and names the address the account gets (US-SH3.4.1).
	if team != "" {
		email, err := teams.LinkEmail(r.Context(), s.store, team)
		if err != nil {
			d.Closed = true
			s.fail(w, r, input{}, err, "signup", d)
			return
		}
		d.Email, d.EmailFixed = email, true
		s.render(w, r, http.StatusOK, "signup", d)
		return
	}
	if invite == "" {
		if !s.cfg.SelfSignup() && r.URL.Query().Get("signup") == "1" {
			s.render(w, r, http.StatusOK, "signin", pageData{Next: next, Notice: "Sign-up needs an invite from your admin."})
			return
		}
		if !s.cfg.SelfSignup() {
			d.Closed = true
			s.fail(w, r, input{}, auth.ErrInviteNeeded, "signup", d)
			return
		}
		s.render(w, r, http.StatusOK, "signup", d)
		return
	}
	email, err := s.auth.InviteEmail(r.Context(), invite)
	if err != nil {
		d.Closed = true
		s.fail(w, r, input{}, err, "signup", d)
		return
	}
	// A link made without an email lets the person type theirs.
	d.Email, d.EmailFixed = email, email != ""
	s.render(w, r, http.StatusOK, "signup", d)
}

// signUp creates an account (API-AUTH-SIGNUP, AC4, AC8).
func (s *Server) signUp(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	if s.noAdminYet(w, r, in.json) {
		return
	}
	invite := in.get("invite")
	team := in.get("team")
	fixed := false
	if invite != "" {
		// A link made without an email lets the person type theirs.
		if e, err := s.auth.InviteEmail(r.Context(), invite); err == nil && e != "" {
			fixed = true
		}
	}
	next := localPath(in.get("next"))
	d := pageData{Invite: invite, Team: team, EmailFixed: fixed, Email: in.get("email"), Name: in.get("name"), Next: next}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "signup", d)
		return
	}
	// A team invitation the person followed names the account's address and
	// stands for a server invite (API-TEAM-INVITE-CREATE): the form's email is
	// ignored, and the account waits for an admin unless sign-up is open.
	email, pending := in.get("email"), false
	if team != "" {
		e, err := teams.LinkEmail(r.Context(), s.store, team)
		if err != nil {
			d.Closed = true
			s.fail(w, r, in, err, "signup", d)
			return
		}
		email, fixed, pending = e, true, s.cfg.SignupMode != auth.SignupOpen
		d.Email, d.EmailFixed = email, true
	}
	if !s.allowSignUp(s.cfg.ClientIP(r), email) {
		s.fail(w, r, in, auth.ErrTooManyAttempts, "signup", d)
		return
	}
	// With SMTP, the account is made only after the code mailed here
	// (SCR-AUTH-VERIFY); the setup token's admin account is the exception.
	if s.mailer != nil {
		var p *auth.PendingSignup
		var err error
		if team != "" {
			p, err = s.auth.BeginTeamSignUp(r.Context(), email, in.get("name"), in.get("password"), pending)
		} else {
			p, err = s.auth.BeginSignUp(r.Context(), invite, in.get("email"), in.get("name"), in.get("password"), s.cfg.SignupMode)
		}
		if err != nil {
			d.Closed = errors.Is(err, auth.ErrBadInvite) || errors.Is(err, auth.ErrInviteNeeded)
			s.fail(w, r, in, err, "signup", d)
			return
		}
		msg := signUpCodeMail(p)
		if p.Taken {
			msg = accountExistsMail(p, s.cfg.URL("/auth/sign-in"))
		}
		if !s.mail(r.Context(), "sign-up code", msg) {
			s.auth.CancelSignUp(r.Context(), p.ID)
			s.fail(w, r, in, errMailUnavailable, "signup", d)
			return
		}
		if in.json {
			writeJSON(w, http.StatusAccepted, map[string]any{"otp": true, "id": p.ID, "email": p.Email})
			return
		}
		s.render(w, r, http.StatusOK, "verify", pageData{PendingID: p.ID, Email: p.Email, Invite: invite, Team: team, Next: next})
		return
	}
	var u *auth.User
	var err error
	if team != "" {
		u, err = s.auth.SignUpTeam(r.Context(), email, in.get("name"), in.get("password"), pending)
	} else {
		u, err = s.auth.SignUpMode(r.Context(), invite, in.get("email"), in.get("name"), in.get("password"), s.cfg.SignupMode)
	}
	if err != nil {
		d.Closed = errors.Is(err, auth.ErrBadInvite) || errors.Is(err, auth.ErrInviteNeeded)
		s.fail(w, r, in, err, "signup", d)
		return
	}
	if u.Pending {
		// US-SH3.3.1 AC2: no session until an admin approves the account.
		s.log.Info("sign-up waiting for an admin", "user_id", u.ID, "ip", s.cfg.ClientIP(r))
		s.notifySignup(r.Context())
		if in.json {
			writeJSON(w, http.StatusAccepted, map[string]any{"pending": true, "user": u})
			return
		}
		d.Pending, d.Email = true, u.Email
		d.WaitToken = s.signupWaitToken(u.ID, time.Now())
		s.render(w, r, http.StatusAccepted, "signup", d)
		return
	}
	s.log.Info("account created", "user_id", u.ID, "invite", invite != "", "ip", s.cfg.ClientIP(r))
	s.startSession(w, r, in, u.ID, http.StatusCreated, next)
}

// signUpCodeMail is the code mail of a sign-up (API-AUTH-SIGNUP).
func signUpCodeMail(p *auth.PendingSignup) mailer.Message {
	mins := int(auth.OTPTTL / time.Minute)
	return mailer.Message{
		To:      p.Email,
		Subject: "Your Melaio Vault code / Mã xác nhận Melaio Vault",
		Text: fmt.Sprintf("Your code to finish creating your Melaio Vault account is %s. It works for %d minutes.\n\nMã để hoàn tất tạo tài khoản Melaio Vault là %s. Mã dùng trong %d phút.\n",
			p.Code, mins, p.Code, mins),
		HTML: fmt.Sprintf("<p>Your code to finish creating your Melaio Vault account is <strong>%s</strong>. It works for %d minutes.</p><p>Mã để hoàn tất tạo tài khoản Melaio Vault là <strong>%s</strong>. Mã dùng trong %d phút.</p>",
			p.Code, mins, p.Code, mins),
	}
}

// accountExistsMail goes, instead of a code, to an address that already has
// an account (API-AUTH-SIGNUP): the sign-up's answer doesn't tell.
func accountExistsMail(p *auth.PendingSignup, signIn string) mailer.Message {
	link := html.EscapeString(signIn)
	return mailer.Message{
		To:      p.Email,
		Subject: "Your Melaio Vault account / Tài khoản Melaio Vault",
		Text: fmt.Sprintf("Someone tried to create a Melaio Vault account with this address, which already has one. Sign in at %s. If it wasn't you, nothing changed.\n\nAi đó vừa thử tạo tài khoản Melaio Vault bằng địa chỉ này, nhưng địa chỉ đã có tài khoản. Đăng nhập tại %s. Nếu không phải bạn, không có gì thay đổi.\n",
			signIn, signIn),
		HTML: fmt.Sprintf("<p>Someone tried to create a Melaio Vault account with this address, which already has one. <a href=\"%s\">Sign in</a>. If it wasn't you, nothing changed.</p><p>Ai đó vừa thử tạo tài khoản Melaio Vault bằng địa chỉ này, nhưng địa chỉ đã có tài khoản. <a href=\"%s\">Đăng nhập</a>. Nếu không phải bạn, không có gì thay đổi.</p>",
			link, link),
	}
}

// verifySignUpPage shows SCR-AUTH-VERIFY for a sign-up waiting for its code.
func (s *Server) verifySignUpPage(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Redirect(w, r, s.cfg.URL("/auth/sign-up"), http.StatusFound)
		return
	}
	email, err := s.auth.SignupEmail(r.Context(), id)
	if err != nil {
		s.fail(w, r, input{}, err, "", pageData{})
		return
	}
	s.render(w, r, http.StatusOK, "verify", pageData{PendingID: id, Email: email})
}

// verifySignUp makes the account once the code mailed to it is right
// (API-AUTH-SIGNUP-VERIFY).
func (s *Server) verifySignUp(w http.ResponseWriter, r *http.Request) {
	in, okIn := readOrFail(w, r)
	if !okIn {
		return
	}
	id := in.get("id")
	next := localPath(in.get("next"))
	d := pageData{PendingID: id, Next: next, Team: in.get("team")}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "verify", d)
		return
	}
	if email, err := s.auth.SignupEmail(r.Context(), id); err == nil {
		d.Email = email
	}
	u, err := s.auth.CompleteSignUp(r.Context(), id, in.get("code"))
	if err != nil {
		s.fail(w, r, in, err, "verify", d)
		return
	}
	if u.Pending {
		s.log.Info("sign-up waiting for an admin", "user_id", u.ID, "ip", s.cfg.ClientIP(r))
		s.notifySignup(r.Context())
		if in.json {
			writeJSON(w, http.StatusAccepted, map[string]any{"pending": true, "user": u})
			return
		}
		d.Pending, d.Email = true, u.Email
		d.WaitToken = s.signupWaitToken(u.ID, time.Now())
		s.render(w, r, http.StatusAccepted, "signup", d)
		return
	}
	s.log.Info("account created", "user_id", u.ID, "otp", true, "ip", s.cfg.ClientIP(r))
	s.startSession(w, r, in, u.ID, http.StatusCreated, next)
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
	s.render(w, r, http.StatusOK, "password", d)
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
		http.Redirect(w, r, s.cfg.URL(s.passedNext(next, sess.User.ID, false)), http.StatusSeeOther)
		return
	}
	d.Notice = "Your password is changed."
	d.HasPassword = true
	s.render(w, r, http.StatusOK, "password", d)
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
		// A form's next (the connect page's "Not you?") is where the next
		// sign-in goes back to.
		to := "/auth/sign-in"
		if next := r.PostFormValue("next"); next != "" {
			to += "?next=" + url.QueryEscape(localPath(next))
		}
		http.Redirect(w, r, s.cfg.URL(to), http.StatusSeeOther)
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
	port, state, ok := appParams(r.URL.Query().Get)
	w.Header().Set("Cache-Control", "no-store")
	if !ok {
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
	// A browser another site sent here asks first (SCR-AUTH-APP-SIGNIN):
	// otherwise any page could send a signed-in browser here and a token to
	// whatever listens on 127.0.0.1. The app opening the browser (none) and
	// the sign-in page (same-origin) go straight on.
	if _, fromCookie := sessionToken(r); fromCookie && crossSite(r) {
		AllowFormAction(w, appOrigin(port))
		s.render(w, r, http.StatusOK, "appsignin", pageData{User: &sess.User, AppPort: port, AppState: state})
		return
	}
	s.toApp(w, r, sess.User.ID, port, state, http.StatusFound)
}

// appSignInConfirm is SCR-AUTH-APP-SIGNIN's Allow (API-AUTH-APP-SIGNIN-CONFIRM):
// the app's session, once the user said yes on this site.
func (s *Server) appSignInConfirm(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "", pageData{})
		return
	}
	port, state, valid := appParams(in.get)
	if !valid {
		writeError(w, http.StatusBadRequest, "this sign-in link is not valid: start again from Melaio")
		return
	}
	sess, err := s.session(w, r)
	if err != nil {
		s.toSignIn(w, r, fmt.Sprintf("/app/sign-in?port=%d&state=%s", port, state), err)
		return
	}
	s.toApp(w, r, sess.User.ID, port, state, http.StatusSeeOther)
}

// appParams reads and checks the port and state of an app sign-in.
func appParams(get func(string) string) (port int, state string, ok bool) {
	port, err := strconv.Atoi(get("port"))
	state = get("state")
	return port, state, err == nil && port >= 1024 && port <= 65535 && appState.MatchString(state)
}

// crossSite reports whether a browser came here from another site.
func crossSite(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site", "same-site":
		return true
	}
	return false
}

func appOrigin(port int) string { return fmt.Sprintf("http://127.0.0.1:%d", port) }

// toApp makes a session of the app's own (signing out in the browser doesn't
// sign the app out) and sends its token to the app on 127.0.0.1.
func (s *Server) toApp(w http.ResponseWriter, r *http.Request, userID string, port int, state string, status int) {
	app, err := s.auth.CreateSession(r.Context(), userID, s.cfg.ClientIP(r), "Melaio app")
	if err != nil {
		s.fail(w, r, input{json: true}, err, "", pageData{})
		return
	}
	http.Redirect(w, r, fmt.Sprintf("%s/callback?token=%s&state=%s", appOrigin(port), url.QueryEscape(app.Token), url.QueryEscape(state)), status)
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
