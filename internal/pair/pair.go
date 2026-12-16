// SPDX-License-Identifier: AGPL-3.0-only

// Package pair pairs browsers with an account (US-SH1.3.1), as melaio.com
// does: the connect page's Allow makes a pending device and a one-time code
// (60 s) bound to a PKCE challenge; the extension or the web vault trades the
// code and its verifier for a device token (`mld_…`, kept as its sha256) that
// lives 90 days after its last use. Vault keys reach a device wrapped for its
// X25519 public key; this package never sees one.
package pair

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/store"
	"github.com/melaio/vault-server/internal/teams"
)

const (
	// CodeTTL is how long a pairing code works.
	CodeTTL = 60 * time.Second
	// DeviceLimit is the number of browsers, not revoked, an account keeps.
	DeviceLimit = 5
	// RecoveredNotice is how long the account's other browsers are told that
	// the recovery key opened the vault on a new one.
	RecoveredNotice = 7 * 24 * time.Hour
	maxRecovered    = 10
	maxDeviceName   = 80
	// TokenPrefix starts every device token.
	TokenPrefix = "mld_"

	KindExtension = "extension"
	KindWeb       = "web"

	// The Melaio Vault app's sign-in callback on iOS and Android (P123,
	// US-P123.2.1). The app is stored as an extension: one more device with
	// its own X25519 key.
	MobileScheme   = "com.melaio.vault"
	MobileHost     = "pair"
	MobileRedirect = MobileScheme + "://" + MobileHost + "/"
)

// Error is a refusal; its text is the message clients get.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

func refuse(status int, msg string) error { return &Error{Status: status, Msg: msg} }

func badRequest(msg string) error { return refuse(400, msg) }

// Service pairs browsers.
type Service struct {
	st *store.Store
	// webOrigins are the web vault's origins (config.WebVaultOrigins).
	webOrigins []string
	// extensionIDs are the only extensions a code may go to; empty: any.
	extensionIDs []string
	now          func() time.Time
}

// SetExtensionIDs limits the extensions a pairing may send its code to
// (EXTENSION_IDS); empty lets any extension in.
func (s *Service) SetExtensionIDs(ids []string) { s.extensionIDs = ids }

// extensionAllowed reports whether a code may go to extension id.
func (s *Service) extensionAllowed(id string) bool {
	return len(s.extensionIDs) == 0 || slices.Contains(s.extensionIDs, id)
}

var errExtension = badRequest("that extension may not pair with this server")

// New returns the Service over st.
func New(st *store.Store, webOrigins []string) *Service {
	return &Service{st: st, webOrigins: webOrigins, now: time.Now}
}

func (s *Service) q(query string) string { return s.st.Rebind(query) }

func (s *Service) stamp(d time.Duration) string { return store.Stamp(s.now().Add(d)) }

var b64url = base64.RawURLEncoding.EncodeToString

// random is n random bytes, base64url.
func random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b64url(b)
}

// newID is a random UUID (v4): vault_device.id is a uuid on Postgres.
func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// ValidPublicKey reports whether v is the standard base64 of exactly 32 bytes.
func ValidPublicKey(v string) bool {
	if v == "" || len(v) > 64 {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(v)
	return err == nil && len(raw) == 32 && base64.StdEncoding.EncodeToString(raw) == v
}

// The lengths of a key's code: 26 characters (128 bits, P114), or the 8 of a
// client before it.
const (
	CodeLen       = 26
	LegacyCodeLen = 8
)

// Fingerprint is the first n base32 characters of sha256(public key), the
// code the app and the extension show too: LegacyCodeLen when n is that,
// CodeLen otherwise (US-SH1.3.1 AC11).
func Fingerprint(publicKey string, n int) string {
	raw, _ := base64.StdEncoding.DecodeString(publicKey)
	d := sha256.Sum256(raw)
	if n != LegacyCodeLen {
		n = CodeLen
	}
	return base32.StdEncoding.EncodeToString(d[:])[:n]
}

// Group writes a code in groups of four characters, as the clients show it.
func Group(code string) string {
	var b strings.Builder
	for i := 0; i < len(code); i++ {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteByte(code[i])
	}
	return b.String()
}

// ChallengeOf is the PKCE S256 challenge of verifier.
func ChallengeOf(verifier string) string {
	d := sha256.Sum256([]byte(verifier))
	return b64url(d[:])
}

// Target checks a pairing redirect: https on *.chromiumapp.org (the
// extension's callback) or a web vault origin, without user info.
func (s *Service) Target(redirect string) (*url.URL, error) {
	u, err := url.Parse(redirect)
	if err != nil || u.Scheme == "" || u.Host == "" || u.Opaque != "" {
		return nil, badRequest("the redirect isn't a URL")
	}
	if u.User != nil {
		return nil, badRequest("the redirect must be https on chromiumapp.org")
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	if u.Path == "" {
		u.Path = "/"
	}
	u.Fragment, u.RawFragment = "", ""
	// The Melaio Vault app (US-P123.2.1 AC2): its own callback only. Another
	// app that claims the scheme gets a code it can't trade: PKCE binds the
	// code to the verifier only the app that started holds.
	if u.Scheme == MobileScheme {
		if u.Host != MobileHost || u.Path != "/" || u.RawQuery != "" {
			return nil, badRequest("the redirect must be " + MobileRedirect)
		}
		return u, nil
	}
	if s.Kind(u) == KindWeb {
		return u, nil
	}
	// The extension's own page (connected.html): its sign-in runs in a normal
	// tab, since Chrome runs one web auth flow per extension id at a time
	// across every profile.
	if u.Scheme == "chrome-extension" && extensionID(u.Host) {
		if !s.extensionAllowed(u.Host) {
			return nil, errExtension
		}
		return u, nil
	}
	if u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".chromiumapp.org") {
		return nil, badRequest("the redirect must be https on chromiumapp.org")
	}
	if !s.extensionAllowed(strings.TrimSuffix(u.Hostname(), ".chromiumapp.org")) {
		return nil, errExtension
	}
	return u, nil
}

// extensionID reports whether s is a Chrome extension id: 32 letters a–p.
func extensionID(s string) bool {
	if len(s) != 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 'a' || s[i] > 'p' {
			return false
		}
	}
	return true
}

// Origin is scheme://host of u.
func Origin(u *url.URL) string { return u.Scheme + "://" + u.Host }

// Kind is web when u is on a web vault origin, extension otherwise.
func (s *Service) Kind(u *url.URL) string {
	if slices.Contains(s.webOrigins, Origin(u)) {
		return KindWeb
	}
	return KindExtension
}

// WithQuery is u with key=value set in its query.
func WithQuery(u *url.URL, key, value string) string {
	out := *u
	q := out.Query()
	q.Set(key, value)
	out.RawQuery = q.Encode()
	return out.String()
}

func truncate(v string, n int) string {
	if utf8.RuneCountInString(v) <= n {
		return v
	}
	return string([]rune(v)[:n])
}

// StartOpts is what the connect page's Allow posts, and who posts it.
type StartOpts struct {
	UserID, Name, PublicKey, Fingerprint, Challenge, Redirect, IP string
}

// Started is a new pending device and its one-time code.
type Started struct {
	Code, DeviceID string
	Target         *url.URL
}

// Start checks the connect page's input as melaio.com's startPairing does,
// then makes a pending device and a one-time code bound to the challenge,
// with a device.connect audit line (AC2, AC3).
func (s *Service) Start(ctx context.Context, o StartOpts) (*Started, error) {
	fp, err := CheckKey(o.PublicKey, o.Fingerprint)
	if err != nil {
		return nil, err
	}
	if len(o.Challenge) < 43 || len(o.Challenge) > 128 {
		return nil, badRequest("the PKCE challenge isn't valid")
	}
	target, err := s.Target(o.Redirect)
	if err != nil {
		return nil, err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := s.stamp(0)
	out := &Started{Code: random(32), Target: target}
	b := ConnectOpts{UserID: o.UserID, Name: o.Name, PublicKey: o.PublicKey, Fingerprint: fp, IP: o.IP}
	if out.DeviceID, err = s.addDevice(ctx, tx, b, s.Kind(target), now); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_device_code (id, device_id, code_hash, challenge, redirect, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`),
		newID(), out.DeviceID, auth.HashToken(out.Code), o.Challenge, target.String(), s.stamp(CodeTTL), now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// CheckKey checks the public key a browser sent and its code: 26 characters
// (P114) or the 8 of a client before it, each checked at the length sent
// (US-SH1.3.1 AC11). It returns all 26, which the device keeps.
func CheckKey(publicKey, sent string) (string, error) {
	if !ValidPublicKey(publicKey) {
		return "", badRequest("the extension sent no usable key")
	}
	fp := Fingerprint(publicKey, CodeLen)
	if sent = strings.ToUpper(sent); sent != "" &&
		((len(sent) != CodeLen && len(sent) != LegacyCodeLen) || !strings.HasPrefix(fp, sent)) {
		return "", badRequest("the fingerprint doesn't match the key")
	}
	return fp, nil
}

// CheckOrigin refuses a Chrome extension EXTENSION_IDS leaves out, by the
// Origin its requests carry (API-EXT-SIGNIN has no redirect to check). A
// client that isn't a Chrome extension passes.
func (s *Service) CheckOrigin(origin string) error {
	id, ok := strings.CutPrefix(strings.ToLower(origin), "chrome-extension://")
	if ok && !s.extensionAllowed(id) {
		return errExtension
	}
	return nil
}

// ConnectOpts is a browser to add to an account.
type ConnectOpts struct {
	UserID, Name, PublicKey, Fingerprint, IP string
}

// addDevice adds b as a pending device, within DeviceLimit, with its
// device.connect audit line. b.Fingerprint is what CheckKey returned.
func (s *Service) addDevice(ctx context.Context, tx *sql.Tx, b ConnectOpts, kind, now string) (string, error) {
	// Two pairings at once must not both pass the count: Postgres locks the
	// account's row; SQLite already runs one writer at a time.
	if s.st.Dialect == store.Postgres {
		if _, err := tx.ExecContext(ctx, `SELECT id FROM "user" WHERE id = $1 FOR UPDATE`, b.UserID); err != nil {
			return "", err
		}
	}
	var live int
	if err := tx.QueryRowContext(ctx, s.q(`SELECT count(*) FROM vault_device WHERE user_id = ? AND revoked_at IS NULL`), b.UserID).Scan(&live); err != nil {
		return "", err
	}
	if live >= DeviceLimit {
		return "", refuse(409, fmt.Sprintf("an account keeps %d browsers — revoke one first", DeviceLimit))
	}
	name := strings.TrimSpace(b.Name)
	if name == "" {
		name = "Browser"
	}
	id := newID()
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_device (id, user_id, name, public_key, fingerprint, kind, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`),
		id, b.UserID, truncate(name, maxDeviceName), b.PublicKey, b.Fingerprint, kind, now); err != nil {
		return "", err
	}
	return id, s.audit(ctx, tx, b.UserID, "device.connect", b.IP, now)
}

// Connect adds a browser whose user just gave the account's password, and code
// if it has one, in the extension itself (API-EXT-SIGNIN), and returns its
// device token at once: no redirect carries a code here, so there is none.
// auth.ErrBadCredentials when the account was locked meanwhile.
func (s *Service) Connect(ctx context.Context, b ConnectOpts) (*Token, error) {
	fp, err := CheckKey(b.PublicKey, b.Fingerprint)
	if err != nil {
		return nil, err
	}
	b.Fingerprint = fp
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := s.stamp(0)
	deviceID, err := s.addDevice(ctx, tx, b, KindExtension, now)
	if err != nil {
		return nil, err
	}
	var active int
	if err := tx.QueryRowContext(ctx, s.q(`SELECT count(*) FROM "user" WHERE id = ? AND disabled_at IS NULL AND pending_at IS NULL`), b.UserID).Scan(&active); err != nil {
		return nil, err
	}
	if active == 0 {
		return nil, auth.ErrBadCredentials
	}
	out, err := s.issueToken(ctx, tx, deviceID, b.UserID, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// issueToken gives a device its token; the database keeps only the hash.
func (s *Service) issueToken(ctx context.Context, tx *sql.Tx, deviceID, userID, now string) (*Token, error) {
	out := &Token{Token: TokenPrefix + random(32), DeviceID: deviceID}
	if _, err := tx.ExecContext(ctx, s.q(`UPDATE vault_device SET token_hash = ?, token_expires_at = ?, last_used_at = ? WHERE id = ?`),
		auth.HashToken(out.Token), s.stamp(auth.DeviceTokenTTL), now, deviceID); err != nil {
		return nil, err
	}
	if err := tx.QueryRowContext(ctx, s.q(`SELECT id, email, name FROM "user" WHERE id = ?`), userID).
		Scan(&out.Account.ID, &out.Account.Email, &out.Account.Name); err != nil {
		return nil, err
	}
	return out, nil
}

// audit writes one device audit line of the account: never a key or a token.
func (s *Service) audit(ctx context.Context, tx *sql.Tx, userID, action, ip, at string) error {
	return s.writeAudit(ctx, tx, auditLine{ownerKind: "user", ownerID: userID, actorID: userID, action: action, ip: ip}, at)
}

// auditLine is one vault_audit line; an empty ip or device is NULL.
type auditLine struct {
	ownerKind, ownerID, actorID, action, ip, actorDevice, targetDevice string
}

// execer is a *sql.DB or a *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func orNull(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func (s *Service) writeAudit(ctx context.Context, db execer, a auditLine, at string) error {
	_, err := db.ExecContext(ctx, s.q(`INSERT INTO vault_audit (id, owner_kind, owner_id, actor_id, action, ip, actor_device_id, target_device_id, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		newID(), a.ownerKind, a.ownerID, a.actorID, a.action, orNull(truncate(a.ip, 64)), orNull(a.actorDevice), orNull(a.targetDevice), at)
	return err
}

// ExchangeOpts is the body of POST /api/extension/token.
type ExchangeOpts struct {
	Code, Verifier, PublicKey, Redirect string
}

// Account is who a device belongs to.
type Account struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
}

// Token is a new device token.
type Token struct {
	Token    string  `json:"token"`
	DeviceID string  `json:"deviceId"`
	Account  Account `json:"account"`
}

// Exchange trades a pairing code and its PKCE verifier for a device token
// (API-EXT-TOKEN, AC4). Every refusal is a 400 Error.
func (s *Service) Exchange(ctx context.Context, o ExchangeOpts) (*Token, error) {
	if o.Code == "" || o.Verifier == "" {
		return nil, badRequest("the pairing code or verifier is missing")
	}
	var codeID, deviceID, challenge, redirect string
	var used, expired int
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT id, device_id, challenge, redirect,
	CASE WHEN used_at IS NULL THEN 0 ELSE 1 END, CASE WHEN expires_at > ? THEN 0 ELSE 1 END
FROM vault_device_code WHERE code_hash = ?`), s.stamp(0), auth.HashToken(o.Code)).
		Scan(&codeID, &deviceID, &challenge, &redirect, &used, &expired)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, badRequest("that pairing code isn't valid")
	}
	if err != nil {
		return nil, err
	}
	if used != 0 {
		return nil, badRequest("that pairing code was used already")
	}
	if expired != 0 {
		return nil, badRequest("the pairing code expired — connect again")
	}
	if subtle.ConstantTimeCompare([]byte(ChallengeOf(o.Verifier)), []byte(challenge)) != 1 {
		return nil, badRequest("the PKCE verifier doesn't match")
	}
	var userID, publicKey string
	var revoked int
	err = s.st.DB.QueryRowContext(ctx, s.q(`SELECT user_id, public_key, CASE WHEN revoked_at IS NULL THEN 0 ELSE 1 END FROM vault_device WHERE id = ?`), deviceID).
		Scan(&userID, &publicKey, &revoked)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && revoked != 0) {
		return nil, badRequest("that browser was revoked")
	}
	if err != nil {
		return nil, err
	}
	if o.PublicKey != "" && o.PublicKey != publicKey {
		return nil, badRequest("the key doesn't match the pairing")
	}
	if o.Redirect != "" {
		t, err := s.Target(o.Redirect)
		if err != nil {
			return nil, err
		}
		if t.String() != redirect {
			return nil, badRequest("the redirect doesn't match the pairing")
		}
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := s.stamp(0)
	res, err := tx.ExecContext(ctx, s.q(`UPDATE vault_device_code SET used_at = ? WHERE id = ? AND used_at IS NULL`), now, codeID)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return nil, badRequest("that pairing code was used already")
	}
	out, err := s.issueToken(ctx, tx, deviceID, userID, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// Caller is who calls /api/extension/*: a paired browser, or a session (the
// app). DeviceID is "" for a session.
type Caller struct {
	UserID, DeviceID string
	// Pending: a browser not approved yet, of an account without a keyring.
	Pending bool
	// Web: the web vault.
	Web bool
}

// DeviceCaller is the Caller of a device that auth.DeviceByToken let in.
func (s *Service) DeviceCaller(ctx context.Context, deviceID, userID string) (*Caller, error) {
	var approved int
	var kind string
	if err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT CASE WHEN approved_at IS NULL THEN 0 ELSE 1 END, kind FROM vault_device WHERE id = ?`), deviceID).
		Scan(&approved, &kind); err != nil {
		return nil, err
	}
	c := &Caller{UserID: userID, DeviceID: deviceID, Web: kind == KindWeb}
	if approved == 0 {
		ring, err := s.count(ctx, `SELECT count(*) FROM vault_keyring WHERE user_id = ?`, userID)
		if err != nil {
			return nil, err
		}
		// With a keyring the passphrase opens the vault: no browser waits.
		c.Pending = ring == 0
	}
	return c, nil
}

func (s *Service) count(ctx context.Context, query string, args ...any) (int, error) {
	var n int
	err := s.st.DB.QueryRowContext(ctx, s.q(query), args...).Scan(&n)
	return n, err
}

// unset reports whether an account was never set up: no keyring and no
// personal key wrapped for it nor for one of its browsers, and no recovery key
// or personal item, which a key no longer here may have sealed. A team key or
// an identity alone doesn't count.
func (s *Service) unset(ctx context.Context, userID string) (bool, error) {
	n, err := s.count(ctx, `SELECT
	(SELECT count(*) FROM vault_keyring WHERE user_id = ?) +
	(SELECT count(*) FROM vault_member_key WHERE user_id = ? AND owner_kind = 'user') +
	(SELECT count(*) FROM vault_device_key k JOIN vault_device d ON d.id = k.device_id WHERE d.user_id = ? AND k.owner_kind = 'user') +
	(SELECT count(*) FROM vault_recovery WHERE user_id = ?) +
	(SELECT count(*) FROM vault_entry WHERE owner_kind = 'user' AND owner_id = ? AND deleted_at IS NULL)`,
		userID, userID, userID, userID, userID)
	return n == 0, err
}

// SignIn is how the account signs in.
type SignIn struct {
	Password  bool     `json:"password"`
	Providers []string `json:"providers"`
}

// MeAccount is the account in /api/extension/me.
type MeAccount struct {
	Account
	SignIn SignIn `json:"signIn"`
	// TwoFactor is whether two-step verification is on; the web layer sets it.
	TwoFactor bool `json:"twoFactor"`
	// TwoFactorURL is the page that turns it on (SCR-AUTH-TWO-FACTOR).
	TwoFactorURL string `json:"twoFactorUrl"`
}

// MeTeam is one team the account may read.
type MeTeam struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Role        string `json:"role"`
	AutoConfirm bool   `json:"autoConfirm"`
}

// MeDevice is the calling browser.
type MeDevice struct {
	ID         string `json:"id"`
	Pending    bool   `json:"pending"`
	NewAccount bool   `json:"newAccount"`
}

// Recovered is a browser the recovery key opened the vault on.
type Recovered struct {
	ID       string `json:"id"`
	DeviceID string `json:"deviceId"`
	Name     string `json:"name"`
	At       string `json:"at"`
}

// Me is the body of GET /api/extension/me.
type Me struct {
	Account   MeAccount   `json:"account"`
	Teams     []MeTeam    `json:"teams"`
	Device    *MeDevice   `json:"device,omitempty"`
	Recovered []Recovered `json:"recovered"`
}

// Me answers who the caller is and which teams it may read (API-EXT-ME, AC6).
func (s *Service) Me(ctx context.Context, c *Caller) (*Me, error) {
	out := &Me{Account: MeAccount{SignIn: SignIn{Providers: []string{}}}, Teams: []MeTeam{}, Recovered: []Recovered{}}
	if err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT id, email, name FROM "user" WHERE id = ?`), c.UserID).
		Scan(&out.Account.ID, &out.Account.Email, &out.Account.Name); err != nil {
		return nil, err
	}
	list, err := teams.List(ctx, s.st, c.UserID)
	if err != nil {
		return nil, err
	}
	for _, t := range list {
		out.Teams = append(out.Teams, MeTeam{ID: t.ID, Name: t.Name, Role: t.Role, AutoConfirm: t.AutoConfirm})
	}
	if out.Account.SignIn, err = s.signIn(ctx, c.UserID); err != nil {
		return nil, err
	}
	if c.DeviceID != "" {
		out.Device = &MeDevice{ID: c.DeviceID, Pending: c.Pending}
		if c.Pending && !c.Web {
			if out.Device.NewAccount, err = s.unset(ctx, c.UserID); err != nil {
				return nil, err
			}
		}
	}
	if !c.Pending {
		if out.Recovered, err = s.recovered(ctx, c); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// signIn: password when the account has a local password; providers are the
// other ways in, once each ("oidc" for an OIDC link).
func (s *Service) signIn(ctx context.Context, userID string) (SignIn, error) {
	out := SignIn{Providers: []string{}}
	rows, err := s.st.DB.QueryContext(ctx, s.q(`SELECT provider_id, CASE WHEN password IS NULL THEN 0 ELSE 1 END FROM account WHERE user_id = ?`), userID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var provider string
		var hasPassword int
		if err := rows.Scan(&provider, &hasPassword); err != nil {
			return out, err
		}
		if provider == "credential" {
			out.Password = out.Password || hasPassword != 0
			continue
		}
		if p, _, ok := strings.Cut(provider, ":"); ok {
			provider = p
		}
		if !slices.Contains(out.Providers, provider) {
			out.Providers = append(out.Providers, provider)
		}
	}
	return out, rows.Err()
}

// recovered lists the device.recover audit lines of the last RecoveredNotice,
// newest first, at most 10, leaving out the caller's own browser.
func (s *Service) recovered(ctx context.Context, c *Caller) ([]Recovered, error) {
	rows, err := s.st.DB.QueryContext(ctx, s.q(`SELECT a.id, a.target_device_id, d.name, a.at
FROM vault_audit a LEFT JOIN vault_device d ON d.id = a.target_device_id
WHERE a.owner_kind = 'user' AND a.owner_id = ? AND a.action = 'device.recover' AND a.at > ?
ORDER BY a.at DESC LIMIT ?`), c.UserID, s.stamp(-RecoveredNotice), maxRecovered)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Recovered{}
	for rows.Next() {
		var r Recovered
		var device, name sql.NullString
		var at any
		if err := rows.Scan(&r.ID, &device, &name, &at); err != nil {
			return nil, err
		}
		if !device.Valid || device.String == c.DeviceID {
			continue
		}
		r.DeviceID, r.Name, r.At = device.String, name.String, store.TimeText(at)
		out = append(out, r)
	}
	return out, rows.Err()
}
