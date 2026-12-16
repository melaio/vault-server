// SPDX-License-Identifier: AGPL-3.0-only

// Package auth holds local accounts (US-SH1.2.1): password hashes, sessions,
// single-use invite links, the setup token of a new server, locked accounts
// and the sign-in rate limit. Sessions follow better-auth's session table: the
// session token is also the bearer token melaio-one sends. The table keeps
// only its sha256 (HashToken), so a copy of the database signs no one in.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/melaio/vault-server/internal/store"
)

const (
	// SessionTTL is how long a session lives after its last renewal.
	SessionTTL = 7 * 24 * time.Hour
	// sessionRenewEvery: a session used this long after its last renewal
	// gets a new SessionTTL, so a session in use doesn't end.
	sessionRenewEvery = time.Hour
	// InviteTTL is how long an invite link works.
	InviteTTL = 7 * 24 * time.Hour
	// DeviceTokenTTL is how long a device token lives after its last use
	// (US-SH1.3.1 AC5).
	DeviceTokenTTL = 90 * 24 * time.Hour

	// RoleAdmin is the user.role of the server's admins; RoleUser of the rest.
	RoleAdmin = "root"
	RoleUser  = "user"

	// The sign-up modes (SIGNUP_MODE, US-SH3.3.1); the same strings as
	// config's.
	SignupInvite  = "invite"
	SignupApprove = "approve"
	SignupOpen    = "open"
	// MaxPending is how many sign-ups may wait for an admin at once
	// (US-SH3.3.1 AC4).
	MaxPending = 100

	maxName      = 80
	maxUserAgent = 512
)

// The errors of this package. Their text is the message clients get.
var (
	ErrNoSession       = errors.New("sign in first")
	ErrNoDevice        = errors.New("sign in first")
	ErrBadCredentials  = errors.New("that email or password isn't right")
	ErrTooManyAttempts = errors.New("too many failed attempts: try again in 15 minutes")
	ErrWrongPassword   = errors.New("that password isn't right")
	ErrBadSetupToken   = errors.New("that setup token isn't valid")
	ErrSetupDone       = errors.New("this server already has an account")
	ErrBadEmail        = errors.New("enter a valid email address")
	ErrBadName         = errors.New("a name is at most 80 characters")
	ErrEmailTaken      = errors.New("there's already an account with that email")
	ErrInviteNeeded    = errors.New("you need an invite link to create an account")
	ErrBadInvite       = errors.New("this invite link has expired or was already used")
	ErrNoUser          = errors.New("that account doesn't exist")
	ErrLockSelf        = errors.New("you can't lock your own account")
	ErrHasPassword     = errors.New("this account already has a Melaio password")
	ErrPending         = errors.New("your account is waiting for an admin")
	ErrTooManyPending  = errors.New("too many sign-ups are waiting: try again later")
	ErrBadCode         = errors.New("that code isn't right or has expired")
	ErrTooManyCodes    = errors.New("too many wrong codes: start the sign-up again")
)

// User is an account.
type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
	Role  string `json:"role"` // RoleAdmin or RoleUser
	// Pending is true for a sign-up waiting for an admin (US-SH3.3.1).
	Pending bool `json:"pending,omitempty"`
}

// Admin reports whether u is one of the server's admins.
func (u User) Admin() bool { return u.Role == RoleAdmin }

// Session is a live session and its account.
type Session struct {
	ID        string
	Token     string
	ExpiresAt string
	// CreatedAt is when the session was signed in to, in store.TimeLayout.
	CreatedAt string
	// Renewed is true when this use gave the session a new SessionTTL.
	Renewed bool
	User    User
}

// UserRow is an account as the admin's account list shows it.
type UserRow struct {
	ID, Email, Name, Role string
	Locked                bool
	CreatedAt             string
}

// Invite is a new invite link; Token is only known when it is made.
type Invite struct {
	ID, Email, Token, ExpiresAt string
}

// Service is the account store of the server.
type Service struct {
	st      *store.Store
	now     func() time.Time
	limiter *Limiter
	// seats reads the seat limit of the license; nil: no limit (seats.go).
	seats func(context.Context) (int, error)

	setupMu    sync.Mutex
	setupToken string

	// seenAt is when each account's last_seen_at was last written (admin.go).
	seenMu sync.Mutex
	seenAt map[string]time.Time

	// steps are the sign-ins waiting for a code (codestep.go).
	stepMu sync.Mutex
	steps  map[string]*codeStep
}

// New returns the Service over st.
func New(st *store.Store) *Service {
	s := &Service{st: st, now: time.Now, seenAt: map[string]time.Time{}, steps: map[string]*codeStep{}}
	s.limiter = NewLimiter(func() time.Time { return s.now() })
	return s
}

func (s *Service) q(query string) string { return s.st.Rebind(query) }

// stamp is now + d in store.TimeLayout.
func (s *Service) stamp(d time.Duration) string { return store.Stamp(s.now().Add(d)) }

// randomToken is 256 random bits, base64url.
func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken is the sha256 (hex) a token is stored as, when it is not stored
// as it is: invite links and device tokens.
func HashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// newID is a random UUID (v4).
func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func cleanEmail(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 {
		return "", ErrBadEmail
	}
	return s, nil
}

// cleanName trims name; an empty name becomes the email's local part.
func cleanName(name, email string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return truncate(email[:strings.LastIndex(email, "@")], maxName), nil
	}
	if utf8.RuneCountInString(name) > maxName {
		return "", ErrBadName
	}
	return name, nil
}

// dummyHash is verified against when an email has no account, so a sign-in
// takes as long either way.
var dummyHash = sync.OnceValue(func() string {
	h, _ := HashPassword("not the password of any account")
	return h
})

// NeedsSetup reports whether the server has no admin yet. Accounts that wait
// for approval don't count: without an admin nobody could approve them, so
// the setup page must stay open.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	var n int
	if err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT count(*) FROM "user" WHERE role = ?`), RoleAdmin).Scan(&n); err != nil {
		return false, err
	}
	return n == 0, nil
}

// StartSetup makes the setup token of this start when the server has no
// account yet (AC1) and returns it; "" when there is an account.
func (s *Service) StartSetup(ctx context.Context) (string, error) {
	need, err := s.NeedsSetup(ctx)
	if err != nil || !need {
		return "", err
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	s.setupToken = randomToken()
	return s.setupToken, nil
}

// Setup creates the first admin with the setup token of this start. The token
// stops working once the admin exists.
func (s *Service) Setup(ctx context.Context, token, email, name, password string) (*User, error) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	need, err := s.NeedsSetup(ctx)
	if err != nil {
		return nil, err
	}
	if !need {
		s.setupToken = ""
		return nil, ErrSetupDone
	}
	if s.setupToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.setupToken)) != 1 {
		return nil, ErrBadSetupToken
	}
	u, err := s.createUser(ctx, email, name, password, RoleAdmin, false, nil)
	if err != nil {
		return nil, err
	}
	s.setupToken = ""
	return u, nil
}

// createUser makes an account with a password (a better-auth "credential"
// account row); pending makes it wait for an admin (US-SH3.3.1). inTx, when
// set, runs in the same transaction first.
func (s *Service) createUser(ctx context.Context, email, name, password, role string, pending bool, inTx func(*sql.Tx) error) (*User, error) {
	email, err := cleanEmail(email)
	if err != nil {
		return nil, err
	}
	if name, err = cleanName(name, email); err != nil {
		return nil, err
	}
	if err := CheckPassword(password); err != nil {
		return nil, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	return s.createUserHash(ctx, email, name, hash, role, pending, inTx)
}

// createUserHash inserts an account with its password already hashed: the
// email-code sign-up holds it that way until its code is right.
func (s *Service) createUserHash(ctx context.Context, email, name, hash, role string, pending bool, inTx func(*sql.Tx) error) (*User, error) {
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, s.q(`SELECT count(*) FROM "user" WHERE email = ?`), email).Scan(&n); err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, ErrEmailTaken
	}
	if inTx != nil {
		if err := inTx(tx); err != nil {
			return nil, err
		}
	}
	u := &User{ID: newID(), Email: email, Name: name, Role: role, Pending: pending}
	now := s.stamp(0)
	var pendingAt any
	if pending {
		pendingAt = now
	}
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO "user" (id, name, email, role, pending_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`),
		u.ID, u.Name, u.Email, u.Role, pendingAt, now, now); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO account (id, account_id, provider_id, user_id, password, created_at, updated_at) VALUES (?, ?, 'credential', ?, ?, ?, ?)`),
		newID(), u.ID, u.ID, hash, now, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return u, nil
}

// CreateInvite makes a single-use invite link for email, valid for InviteTTL
// (AC4). Only the token's hash is stored.
func (s *Service) CreateInvite(ctx context.Context, byUserID, email string) (*Invite, error) {
	// Without an email the link lets whoever gets it type theirs, once
	// (US-SH3.2.1 AC2).
	email = strings.TrimSpace(email)
	var err error
	if email != "" {
		if email, err = cleanEmail(email); err != nil {
			return nil, err
		}
	}
	// An invite link takes a seat while it is live (US-SH2.2.1 AC1, AC2).
	limit, err := s.seatLimit(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, s.q(`SELECT count(*) FROM "user" WHERE email = ?`), email).Scan(&n); err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, ErrEmailTaken
	}
	if err := s.takeSeat(ctx, tx, limit); err != nil {
		return nil, err
	}
	inv := &Invite{ID: newID(), Email: email, Token: randomToken(), ExpiresAt: s.stamp(InviteTTL)}
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO signup_invite (id, email, token_hash, invited_by, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?)`),
		inv.ID, inv.Email, HashToken(inv.Token), byUserID, inv.ExpiresAt, s.stamp(0)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return inv, nil
}

func (s *Service) inviteByToken(ctx context.Context, token string) (id, email string, err error) {
	if token == "" {
		return "", "", ErrBadInvite
	}
	err = s.st.DB.QueryRowContext(ctx, s.q(`SELECT id, email FROM signup_invite WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`),
		HashToken(token), s.stamp(0)).Scan(&id, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrBadInvite
	}
	return id, email, err
}

// InviteEmail returns the email of a live invite link; ErrBadInvite when it is
// unknown, used or expired.
func (s *Service) InviteEmail(ctx context.Context, token string) (string, error) {
	_, email, err := s.inviteByToken(ctx, token)
	return email, err
}

// SignUp creates an account from an invite link, which it uses up, or, when
// open (OPEN_SIGNUP) and there is no invite, from the given email.
func (s *Service) SignUp(ctx context.Context, invite, email, name, password string, open bool) (*User, error) {
	if invite == "" && !open {
		return nil, ErrInviteNeeded
	}
	var inTx func(*sql.Tx) error
	if invite == "" {
		// An open sign-up takes a seat; an invite link took its seat when it
		// was made (US-SH2.2.1 AC2).
		limit, err := s.seatLimit(ctx)
		if err != nil {
			return nil, err
		}
		inTx = func(tx *sql.Tx) error { return s.takeSeat(ctx, tx, limit) }
	} else {
		id, invited, err := s.inviteByToken(ctx, invite)
		if err != nil {
			return nil, err
		}
		if invited != "" {
			email = invited
		}
		inTx = func(tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, s.q(`UPDATE signup_invite SET used_at = ? WHERE id = ? AND used_at IS NULL`), s.stamp(0), id)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n != 1 {
				return ErrBadInvite
			}
			return nil
		}
	}
	return s.createUser(ctx, email, name, password, RoleUser, false, inTx)
}

// SignUpMode creates an account under SIGNUP_MODE (US-SH3.3.1). An invite
// link always works; without one, SignupInvite refuses, SignupOpen lets the
// account in at once and SignupApprove makes it pending: it takes no seat, so
// it never gets ErrSeatsFull, and can't sign in until an admin approves it. At
// most MaxPending sign-ups wait at once (AC4).
func (s *Service) SignUpMode(ctx context.Context, invite, email, name, password, mode string) (*User, error) {
	if invite != "" || mode != SignupApprove {
		return s.SignUp(ctx, invite, email, name, password, mode == SignupOpen)
	}
	return s.signUpPending(ctx, email, name, password)
}

// SignUpTeam creates an account an open team invitation authorizes
// (API-AUTH-SIGNUP): the invitation stands for a server invite, so sign-up
// works in every SIGNUP_MODE. pending makes the account wait for an admin, as
// approve mode does; otherwise sign-up is open and the account takes a seat at
// once.
func (s *Service) SignUpTeam(ctx context.Context, email, name, password string, pending bool) (*User, error) {
	if pending {
		return s.signUpPending(ctx, email, name, password)
	}
	return s.SignUp(ctx, "", email, name, password, true)
}

// signUpPending creates an account that waits for an admin: it takes no seat,
// at most MaxPending wait at once, and it can't sign in until it is approved
// (US-SH3.3.1 AC4).
func (s *Service) signUpPending(ctx context.Context, email, name, password string) (*User, error) {
	return s.createUser(ctx, email, name, password, RoleUser, true, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM "user" WHERE pending_at IS NOT NULL`).Scan(&n); err != nil {
			return err
		}
		if n >= MaxPending {
			return ErrTooManyPending
		}
		return nil
	})
}

// SignIn checks email and password and starts a session (AC2). Failures count
// per email and client IP; a locked account fails like a wrong password. With
// two-step verification on, the right password gets a *CodeNeeded error
// instead of a session (US-P122.3.2).
func (s *Service) SignIn(ctx context.Context, email, password, ip, userAgent string) (*Session, error) {
	id, twoFactor, err := s.CheckSignIn(ctx, email, password, ip)
	if err != nil {
		return nil, err
	}
	if twoFactor {
		step, err := s.BeginCodeStep(id, email, ip)
		if err != nil {
			return nil, err
		}
		return nil, &CodeNeeded{ID: step}
	}
	return s.CreateSession(ctx, id, ip, userAgent)
}

// CheckSignIn is SignIn's check of email and password, with the same count of
// failures, and starts nothing: API-EXT-SIGNIN makes a device token of it, not
// a session. twoFactor says the account still needs a code.
func (s *Service) CheckSignIn(ctx context.Context, email, password, ip string) (userID string, twoFactor bool, err error) {
	email = strings.ToLower(strings.TrimSpace(email))
	key := signInKey(email, ip)
	if s.limiter.Blocked(key) {
		return "", false, ErrTooManyAttempts
	}
	var id, hash string
	var locked, pending int
	err = s.st.DB.QueryRowContext(ctx, s.q(`SELECT u.id, CASE WHEN u.disabled_at IS NULL THEN 0 ELSE 1 END,
	CASE WHEN u.pending_at IS NULL THEN 0 ELSE 1 END, a.password
FROM "user" u JOIN account a ON a.user_id = u.id AND a.provider_id = 'credential'
WHERE u.email = ? AND a.password IS NOT NULL`), email).Scan(&id, &locked, &pending, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		VerifyPassword(dummyHash(), password)
		s.limiter.Fail(key)
		return "", false, ErrBadCredentials
	}
	if err != nil {
		return "", false, err
	}
	if !VerifyPassword(hash, password) || locked != 0 {
		s.limiter.Fail(key)
		return "", false, ErrBadCredentials
	}
	if twoFactor, err = s.TwoFactorOn(ctx, id); err != nil {
		return "", false, err
	}
	// With two-step verification on, only a right code forgets the failures
	// (CompleteCodeStep).
	if !twoFactor {
		s.limiter.Reset(key)
	}
	// Only the right password learns the account waits (US-SH3.3.1 AC3).
	if pending != 0 {
		return "", false, ErrPending
	}
	return id, twoFactor, nil
}

// CreateSession starts a session of SessionTTL for userID.
func (s *Service) CreateSession(ctx context.Context, userID, ip, userAgent string) (*Session, error) {
	tok := randomToken()
	now := s.stamp(0)
	if _, err := s.st.DB.ExecContext(ctx, s.q(`INSERT INTO session (id, expires_at, token, created_at, updated_at, ip_address, user_agent, user_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`),
		newID(), s.stamp(SessionTTL), HashToken(tok), now, now, ip, truncate(userAgent, maxUserAgent), userID); err != nil {
		return nil, err
	}
	return s.SessionByToken(ctx, tok)
}

// SessionByToken returns the live session of token, renewing it when it was
// last renewed over sessionRenewEvery ago (AC6). ErrNoSession when the token
// is unknown, expired or its account is locked (AC7).
func (s *Service) SessionByToken(ctx context.Context, token string) (*Session, error) {
	if token == "" {
		return nil, ErrNoSession
	}
	var se Session
	var expires, created any
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT s.id, s.expires_at, s.created_at, u.id, u.email, u.name, u.role
FROM session s JOIN "user" u ON u.id = s.user_id
WHERE s.token = ? AND s.expires_at > ? AND u.disabled_at IS NULL AND u.pending_at IS NULL`), HashToken(token), s.stamp(0)).
		Scan(&se.ID, &expires, &created, &se.User.ID, &se.User.Email, &se.User.Name, &se.User.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	se.Token = token
	se.ExpiresAt = store.TimeText(expires)
	se.CreatedAt = store.TimeText(created)
	newExpiry := s.stamp(SessionTTL)
	res, err := s.st.DB.ExecContext(ctx, s.q(`UPDATE session SET expires_at = ?, updated_at = ? WHERE id = ? AND updated_at < ?`),
		newExpiry, s.stamp(0), se.ID, s.stamp(-sessionRenewEvery))
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		se.ExpiresAt, se.Renewed = newExpiry, true
	}
	s.seen(ctx, se.User.ID)
	return &se, nil
}

// DeleteSession ends the session of token (sign-out).
func (s *Service) DeleteSession(ctx context.Context, token string) error {
	_, err := s.st.DB.ExecContext(ctx, s.q(`DELETE FROM session WHERE token = ?`), HashToken(token))
	return err
}

// ChangePassword sets a new password after checking the current one (AC8).
func (s *Service) ChangePassword(ctx context.Context, userID, current, next string) error {
	if err := CheckPassword(next); err != nil {
		return err
	}
	var hash string
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT password FROM account WHERE user_id = ? AND provider_id = 'credential' AND password IS NOT NULL`), userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWrongPassword
	}
	if err != nil {
		return err
	}
	if !VerifyPassword(hash, current) {
		return ErrWrongPassword
	}
	newHash, err := HashPassword(next)
	if err != nil {
		return err
	}
	_, err = s.st.DB.ExecContext(ctx, s.q(`UPDATE account SET password = ?, updated_at = ? WHERE user_id = ? AND provider_id = 'credential'`), newHash, s.stamp(0), userID)
	return err
}

// HasPassword reports whether userID signs in with a Melaio password.
func (s *Service) HasPassword(ctx context.Context, userID string) (bool, error) {
	var n int
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT count(*) FROM account
WHERE user_id = ? AND provider_id = 'credential' AND password IS NOT NULL AND password != ''`), userID).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// VerifyUserPassword checks password against the Melaio password of userID.
// ErrWrongPassword when the account has none, as when the password is wrong.
func (s *Service) VerifyUserPassword(ctx context.Context, userID, password string) error {
	var hash string
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT password FROM account
WHERE user_id = ? AND provider_id = 'credential' AND password IS NOT NULL`), userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrWrongPassword
	}
	if err != nil {
		return err
	}
	if !VerifyPassword(hash, password) {
		return ErrWrongPassword
	}
	return nil
}

// SetFirstPassword gives an account that has no Melaio password one, so a
// browser pairs with a password (US-P116.1.3). ErrHasPassword when it has one
// already: use ChangePassword.
func (s *Service) SetFirstPassword(ctx context.Context, userID, next string) error {
	if err := CheckPassword(next); err != nil {
		return err
	}
	hash, err := HashPassword(next)
	if err != nil {
		return err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.stamp(0)
	var existing sql.NullString
	err = tx.QueryRowContext(ctx, s.q(`SELECT password FROM account WHERE user_id = ? AND provider_id = 'credential'`), userID).Scan(&existing)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.ExecContext(ctx, s.q(`INSERT INTO account (id, account_id, provider_id, user_id, password, created_at, updated_at) VALUES (?, ?, 'credential', ?, ?, ?, ?)`),
			newID(), userID, userID, hash, now, now)
	case err != nil:
		return err
	case existing.Valid && existing.String != "":
		return ErrHasPassword
	default:
		_, err = tx.ExecContext(ctx, s.q(`UPDATE account SET password = ?, updated_at = ? WHERE user_id = ? AND provider_id = 'credential'`), hash, now, userID)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Users lists every account, by email.
func (s *Service) Users(ctx context.Context) ([]UserRow, error) {
	rows, err := s.st.DB.QueryContext(ctx, `SELECT id, email, name, role, CASE WHEN disabled_at IS NULL THEN 0 ELSE 1 END, created_at FROM "user" ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserRow
	for rows.Next() {
		var u UserRow
		var locked int
		var created any
		if err := rows.Scan(&u.ID, &u.Email, &u.Name, &u.Role, &locked, &created); err != nil {
			return nil, err
		}
		u.Locked, u.CreatedAt = locked != 0, store.TimeText(created)
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetLocked locks or unlocks userID (AC7). Locking ends every session of the
// account; its sessions and device tokens stay refused while it is locked.
func (s *Service) SetLocked(ctx context.Context, actorID, userID string, locked bool) error {
	if locked && actorID == userID {
		return ErrLockSelf
	}
	limit := -1
	if !locked {
		var err error
		if limit, err = s.seatLimit(ctx); err != nil {
			return err
		}
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if locked {
		// Never lock the last admin (US-SH3.2.1 AC4).
		if err := s.keepAnAdmin(ctx, tx, userID); err != nil {
			return err
		}
	}
	if !locked {
		// Unlocking takes the seat back (US-SH2.2.1 AC3).
		var n int
		if err := tx.QueryRowContext(ctx, s.q(`SELECT count(*) FROM "user" WHERE id = ? AND disabled_at IS NOT NULL`), userID).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			if err := s.takeSeat(ctx, tx, limit); err != nil {
				return err
			}
		}
	}
	now := s.stamp(0)
	var at any
	if locked {
		at = now
	}
	res, err := tx.ExecContext(ctx, s.q(`UPDATE "user" SET disabled_at = ?, updated_at = ? WHERE id = ?`), at, now, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNoUser
	}
	if locked {
		if _, err := tx.ExecContext(ctx, s.q(`DELETE FROM session WHERE user_id = ?`), userID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeviceByToken returns the device and account of a device token (the
// extension's `Authorization: Bearer`, US-SH1.3.1). ErrNoDevice when the token
// is unknown, revoked or expired, or the account is locked (AC7). Each use
// pushes the token's expiry to DeviceTokenTTL from now (US-SH1.3.1 AC5).
func (s *Service) DeviceByToken(ctx context.Context, token string) (deviceID, userID string, err error) {
	if token == "" {
		return "", "", ErrNoDevice
	}
	err = s.st.DB.QueryRowContext(ctx, s.q(`SELECT d.id, d.user_id FROM vault_device d JOIN "user" u ON u.id = d.user_id
WHERE d.token_hash = ? AND d.revoked_at IS NULL AND d.token_expires_at > ? AND u.disabled_at IS NULL AND u.pending_at IS NULL`),
		HashToken(token), s.stamp(0)).Scan(&deviceID, &userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNoDevice
	}
	if err != nil {
		return "", "", err
	}
	if _, err := s.st.DB.ExecContext(ctx, s.q(`UPDATE vault_device SET last_used_at = ?, token_expires_at = ? WHERE id = ?`),
		s.stamp(0), s.stamp(DeviceTokenTTL), deviceID); err != nil {
		return "", "", err
	}
	s.seen(ctx, userID)
	return deviceID, userID, nil
}
