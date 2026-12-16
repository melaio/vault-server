// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/melaio/vault-server/internal/pair"
	"github.com/melaio/vault-server/internal/store"
)

// US-SH1.4.2: wrapped vault keys, the account's identity and team key
// rotation, as melaio.com does. A vault key travels wrapped for an account's
// public key or for a browser's; the server never sees one in clear.

const (
	// MaxKeyBody bounds the body of a key request: one wrap, or a rotation of
	// MaxRotateWraps wraps.
	MaxKeyBody = 10 << 20
	// MaxRotateWraps is the number of wraps one rotation carries.
	MaxRotateWraps = 1000
	maxKeyVersion  = 1_000_000
	maxWrapped     = 8192
	// minWrapped: an X25519 public key (32), a nonce (12) and the AES-GCM tag
	// (16) around at least one byte.
	minWrapped = 61
	maxKeyID   = 64
)

var (
	// ErrBadRequest answers a body without the shape of the route.
	ErrBadRequest = refuse(400, "that request isn't valid")

	errOrg           = refuse(400, "organizations aren't supported on this server")
	errBadWrapped    = refuse(400, "that wrapped key isn't valid")
	errBrowserWrap   = refuse(403, "a browser can't wrap keys")
	errNoHeldKey     = refuse(403, "this browser holds no key of that vault at that version")
	errPersonalOther = refuse(403, "a personal key is wrapped only for its account")
	errNotYourVault  = refuse(403, "that vault isn't yours")
	errNotInTeam     = refuse(404, "that person isn't in the team")
	errNoBrowser     = refuse(404, "that browser isn't there")
	errFirstTaken    = refuse(409, "this account already has a personal vault key: sync to get it")
	errNoIdentity    = refuse(404, "this account has no vault key yet")
	errNoAddress     = refuse(404, "no vault key for that address")
	errRingIdentity  = refuse(409, "this account's identity is its keyring's: open the keyring with your passphrase")
	errTeamKeyed     = refuse(409, "this team's vault already has a key: ask an admin who holds it to share it with you")
	errTeamMoved     = refuse(409, "the team's key has already moved past that version")
)

// wrappedOK reports whether v is a wrapped key: standard base64 of at most
// 8192 characters that decodes to at least 61 bytes.
func wrappedOK(v string) bool {
	if v == "" || len(v) > maxWrapped {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(v)
	return err == nil && len(raw) >= minWrapped && base64.StdEncoding.EncodeToString(raw) == v
}

// b64Between reports whether v is standard padded base64 of lo to hi bytes.
func b64Between(v string, lo, hi int) bool {
	raw, err := base64.StdEncoding.DecodeString(v)
	return err == nil && len(raw) >= lo && len(raw) <= hi && base64.StdEncoding.EncodeToString(raw) == v
}

// WrapAuth is what P114 adds to a wrap (AC9): mac, the HMAC-SHA256 the
// account's keyring makes over the wrap's fields, and signature, an Ed25519
// signature by the account's signing key. Both are optional. The server checks
// their format only, never their value: it holds no key to check them with
// (../melaio-vault-extension/docs/wrap-mac.md).
type WrapAuth struct {
	Mac       *string `json:"mac"`
	Signature *string `json:"signature"`
}

// valid: each absent, or standard padded base64 of exactly 32 (mac) or 64
// (signature) bytes.
func (a WrapAuth) valid() bool {
	return (a.Mac == nil || (len(*a.Mac) <= 64 && b64Between(*a.Mac, 32, 32))) &&
		(a.Signature == nil || (len(*a.Signature) <= 128 && b64Between(*a.Signature, 64, 64)))
}

// sqlOpt is p's value for SQL: NULL when p is nil.
func sqlOpt(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

// optString is v as an optional string: nil for NULL.
func optString(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}

func idOK(v string) bool {
	n := utf8.RuneCountInString(v)
	return n >= 1 && n <= maxKeyID
}

type keyDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) count(ctx context.Context, db keyDB, query string, args ...any) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, s.q(query), args...).Scan(&n)
	return n, err
}

// isMember reports whether userID is in the team teamID, not deleted.
func (s *Service) isMember(ctx context.Context, db keyDB, teamID, userID string) (bool, error) {
	if !uuidRE.MatchString(teamID) {
		return false, nil
	}
	n, err := s.count(ctx, db, `SELECT count(*) FROM team_member m JOIN team t ON t.id = m.team_id
WHERE m.team_id = ? AND m.user_id = ? AND t.deleted_at IS NULL`, teamID, userID)
	return n > 0, err
}

func (s *Service) hasKeyring(ctx context.Context, db keyDB, userID string) (bool, error) {
	n, err := s.count(ctx, db, `SELECT count(*) FROM vault_keyring WHERE user_id = ?`, userID)
	return n > 0, err
}

// keyAudit writes one key line of the vault's audit (AC7); targetDevice is
// the browser a key or an approval was for, if any.
func (s *Service) keyAudit(ctx context.Context, db keyDB, o Owner, actorID, action, ip, targetDevice, at string) error {
	var ipv, target any
	if ip != "" {
		if len(ip) > 64 {
			ip = ip[:64]
		}
		ipv = ip
	}
	if targetDevice != "" {
		target = targetDevice
	}
	_, err := db.ExecContext(ctx, s.q(`INSERT INTO vault_audit (id, owner_kind, owner_id, actor_id, action, ip, target_device_id, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`),
		newID(), o.Kind, o.ID, actorID, action, ipv, target, at)
	return err
}

// Key is one wrapped vault key (API-VAULT-KEYS-LIST): for the account
// ("account") or for the calling browser ("device").
type Key struct {
	OwnerKind  string `json:"ownerKind"`
	OwnerID    string `json:"ownerId"`
	KeyVersion int    `json:"keyVersion"`
	WrappedKey string `json:"wrappedKey"`
	CreatedAt  string `json:"createdAt"`
	WrappedFor string `json:"wrappedFor"`
	// mac and signature as stored, null when absent (P114, AC9).
	WrapAuth
}

// Keys lists the keys wrapped for the caller (AC1). A browser gets the
// account's keys and its own, whatever the query, and none while it waits for
// approval; the app gets the account's, of one vault when kind or id is set.
func (s *Service) Keys(ctx context.Context, c *pair.Caller, kind, id string) ([]Key, error) {
	out := []Key{}
	if c.DeviceID != "" {
		if c.Pending {
			return out, nil
		}
		kind, id = "", ""
	} else if err := s.keyOwner(ctx, c.UserID, kind, &id); err != nil {
		return nil, err
	}
	query, args := `SELECT owner_kind, owner_id, key_version, wrapped_key, created_at, mac, signature FROM vault_member_key WHERE user_id = ?`, []any{c.UserID}
	if kind != "" {
		query, args = query+` AND owner_kind = ?`, append(args, kind)
	}
	if id != "" {
		query, args = query+` AND owner_id = ?`, append(args, id)
	}
	out, err := s.appendKeys(ctx, out, "account", query+` ORDER BY owner_kind, owner_id, key_version`, args...)
	if err != nil || c.DeviceID == "" {
		return out, err
	}
	return s.appendKeys(ctx, out, "device", `SELECT owner_kind, owner_id, key_version, wrapped_key, created_at, mac, signature FROM vault_device_key
WHERE device_id = ? ORDER BY owner_kind, owner_id, key_version`, c.DeviceID)
}

// keyOwner checks that the app may read the vault a key query names; the
// personal vault's id may be "me", the app's name for it.
func (s *Service) keyOwner(ctx context.Context, userID, kind string, id *string) error {
	switch kind {
	case "":
		if *id == "" {
			return nil
		}
	case "user":
		if *id == "me" {
			*id = userID
		}
		if *id != userID {
			return errNotYourVault
		}
		return s.Access(ctx, userID, Owner{"user", userID}, false)
	case "team":
		if *id == "" {
			return refuse(400, "ownerId is required")
		}
		return s.Access(ctx, userID, Owner{"team", *id}, false)
	case "org":
		return errOrg
	}
	return refuse(400, "ownerKind is user, team or org")
}

func (s *Service) appendKeys(ctx context.Context, out []Key, wrappedFor, query string, args ...any) ([]Key, error) {
	rows, err := s.st.DB.QueryContext(ctx, s.q(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		k := Key{WrappedFor: wrappedFor}
		var created any
		var mac, sig sql.NullString
		if err := rows.Scan(&k.OwnerKind, &k.OwnerID, &k.KeyVersion, &k.WrappedKey, &created, &mac, &sig); err != nil {
			return nil, err
		}
		k.CreatedAt = store.TimeText(created)
		k.Mac, k.Signature = optString(mac), optString(sig)
		out = append(out, k)
	}
	return out, rows.Err()
}

// KeyBody is the body of API-VAULT-KEYS-WRAP.
type KeyBody struct {
	OwnerKind  string  `json:"ownerKind"`
	OwnerID    string  `json:"ownerId"`
	UserID     *string `json:"userId"`
	DeviceID   *string `json:"deviceId"`
	KeyVersion int     `json:"keyVersion"`
	WrappedKey string  `json:"wrappedKey"`
	// First says the caller just made this key as the team's first one (P127):
	// refused when anyone holds a key there, the caller's own account included.
	// Without it, a second machine of the same account would replace the first
	// one's key as if it wrapped the same key again.
	First bool `json:"first"`
	WrapAuth
}

func (b *KeyBody) check() error {
	if (b.OwnerKind != "user" && b.OwnerKind != "team" && b.OwnerKind != "org") || !idOK(b.OwnerID) ||
		(b.UserID != nil && !idOK(*b.UserID)) || (b.DeviceID != nil && !uuidRE.MatchString(*b.DeviceID)) ||
		b.KeyVersion < 1 || b.KeyVersion > maxKeyVersion || b.WrappedKey == "" || len(b.WrappedKey) > maxWrapped {
		return ErrBadRequest
	}
	if b.OwnerKind == "org" {
		return errOrg
	}
	return nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// PutKey stores a vault key wrapped for an account, or for a browser with
// deviceId (API-VAULT-KEYS-WRAP, AC2). The app wraps a personal key for its
// own account or browsers, and a team admin the team's key for a member or a
// member's browser. A browser only wraps for its own account a key it already
// holds (or the account's first personal key or its team's first key), or
// Confirms a team member.
func (s *Service) PutKey(ctx context.Context, c *pair.Caller, b KeyBody, ip string) error {
	if err := b.check(); err != nil {
		return err
	}
	if !b.WrapAuth.valid() {
		return errBadWrapped
	}
	userID, deviceID := deref(b.UserID), deref(b.DeviceID)
	if b.First && (b.OwnerKind != "team" || deviceID != "" || (userID != "" && userID != c.UserID)) {
		return ErrBadRequest
	}
	if c.DeviceID != "" {
		ring, err := s.hasKeyring(ctx, s.st.DB, c.UserID)
		if err != nil {
			return err
		}
		if !c.Pending && !c.Web && deviceID == "" && (userID == "" || userID == c.UserID) && ring {
			return s.putOwnKey(ctx, c, b, ip)
		}
		// Otherwise only a Confirm (US-SH1.5.1): the team's key for a member
		// whose account has a keyring.
		if c.Pending || c.Web || b.OwnerKind != "team" || userID == "" || deviceID != "" {
			return errBrowserWrap
		}
		if ring, err := s.hasKeyring(ctx, s.st.DB, userID); err != nil {
			return err
		} else if !ring {
			return errBrowserWrap
		}
	}
	o := Owner{"user", c.UserID}
	if b.OwnerKind == "team" {
		o = Owner{"team", b.OwnerID}
	}
	if err := s.Access(ctx, c.UserID, o, true); err != nil {
		return err
	}
	if deviceID != "" {
		return s.putDeviceKey(ctx, c.UserID, o, deviceID, b, ip)
	}
	return s.putMemberKey(ctx, c.UserID, o, userID, b, ip)
}

// putMemberKey wraps a key for an account: a personal key for the caller's
// own, a team key for a member. A team's key is never made twice: an admin who
// holds no wrap at that version publishes only the team's first key.
func (s *Service) putMemberKey(ctx context.Context, actorID string, o Owner, userID string, b KeyBody, ip string) error {
	target := userID
	if target == "" {
		target = actorID
	}
	if o.Kind == "user" {
		if target != actorID {
			return errPersonalOther
		}
	} else {
		in, err := s.isMember(ctx, s.st.DB, o.ID, target)
		if err != nil {
			return err
		}
		if !in {
			return errNotInTeam
		}
		return s.storeMemberWrapIf(ctx, actorID, o, target, b.KeyVersion, b.WrappedKey, b.WrapAuth, ip, func(tx *sql.Tx) error {
			at := `SELECT count(*) FROM vault_member_key WHERE owner_kind = 'team' AND owner_id = ? AND key_version = ?`
			mine, err := s.count(ctx, tx, at+` AND user_id = ?`, o.ID, b.KeyVersion, actorID)
			if err != nil {
				return err
			}
			if mine > 0 && !b.First {
				return nil
			}
			current, err := s.lockTeam(ctx, tx, o.ID)
			if errors.Is(err, sql.ErrNoRows) {
				return refuse(404, "team not found")
			}
			if err != nil {
				return err
			}
			var held int
			if b.First {
				held, err = s.teamKeyHeld(ctx, tx, o.ID, b.KeyVersion)
			} else {
				held, err = s.count(ctx, tx, at, o.ID, b.KeyVersion)
			}
			if err != nil {
				return err
			}
			if held > 0 {
				return errTeamKeyed
			}
			if b.First && b.KeyVersion != current {
				return errTeamMoved
			}
			return nil
		})
	}
	return s.storeMemberWrap(ctx, actorID, o, target, b.KeyVersion, b.WrappedKey, b.WrapAuth, ip)
}

// lockTeam is the live team's key version, its row locked until tx ends, so
// what tx then reads about the team's keys still holds when it writes (P127).
// SQLite's transactions take the write lock at BEGIN (_txlock=immediate).
func (s *Service) lockTeam(ctx context.Context, tx *sql.Tx, teamID string) (int, error) {
	lock := ""
	if s.st.Dialect == store.Postgres {
		lock = " FOR UPDATE"
	}
	var current int
	err := tx.QueryRowContext(ctx, s.q(`SELECT key_version FROM team WHERE id = ? AND deleted_at IS NULL`+lock), teamID).Scan(&current)
	return current, err
}

// teamKeyHeld counts the wraps of the team's key at version, for accounts and
// for browsers.
func (s *Service) teamKeyHeld(ctx context.Context, db keyDB, teamID string, version int) (int, error) {
	return s.count(ctx, db, `SELECT
	(SELECT count(*) FROM vault_member_key WHERE owner_kind = 'team' AND owner_id = ? AND key_version = ?) +
	(SELECT count(*) FROM vault_device_key WHERE owner_kind = 'team' AND owner_id = ? AND key_version = ?)`,
		teamID, version, teamID, version)
}

// storeMemberWrap writes one wrap for an account, replacing the same
// version, with its key.wrap line.
func (s *Service) storeMemberWrap(ctx context.Context, actorID string, o Owner, userID string, version int, wrapped string, auth WrapAuth, ip string) error {
	return s.storeMemberWrapIf(ctx, actorID, o, userID, version, wrapped, auth, ip, nil)
}

// storeMemberWrapIf is storeMemberWrap once may, run first in the same
// transaction, allows it; a nil may allows it.
func (s *Service) storeMemberWrapIf(ctx context.Context, actorID string, o Owner, userID string, version int, wrapped string, auth WrapAuth, ip string, may func(*sql.Tx) error) error {
	if !wrappedOK(wrapped) {
		return errBadWrapped
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if may != nil {
		if err := may(tx); err != nil {
			return err
		}
	}
	now := store.Stamp(s.clock())
	// mac and signature go with the wrap: a rewrite replaces them (AC9).
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key, mac, signature, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (owner_kind, owner_id, user_id, key_version) DO UPDATE SET wrapped_key = excluded.wrapped_key, mac = excluded.mac, signature = excluded.signature`),
		o.Kind, o.ID, userID, version, wrapped, sqlOpt(auth.Mac), sqlOpt(auth.Signature), now); err != nil {
		return err
	}
	if err := s.keyAudit(ctx, tx, o, actorID, "key.wrap", ip, "", now); err != nil {
		return err
	}
	return tx.Commit()
}

// putOwnKey: an approved browser of an account with a keyring wraps for its
// account a key it already holds, personal or team, at a version the account
// or this browser holds, so it can't bring in a key nobody gave it. The one
// exception is the account's first personal key (P110).
func (s *Service) putOwnKey(ctx context.Context, c *pair.Caller, b KeyBody, ip string) error {
	o := Owner{"user", c.UserID}
	if b.OwnerKind == "team" {
		o = Owner{"team", b.OwnerID}
		in, err := s.isMember(ctx, s.st.DB, o.ID, c.UserID)
		if err != nil {
			return err
		}
		if !in {
			return refuse(404, "you aren't in that team")
		}
		if b.First {
			return s.firstTeamKey(ctx, c, o, b, ip)
		}
	}
	n, err := s.count(ctx, s.st.DB, `SELECT
	(SELECT count(*) FROM vault_member_key WHERE owner_kind = ? AND owner_id = ? AND user_id = ? AND key_version = ?) +
	(SELECT count(*) FROM vault_device_key WHERE owner_kind = ? AND owner_id = ? AND device_id = ? AND key_version = ?)`,
		o.Kind, o.ID, c.UserID, b.KeyVersion, o.Kind, o.ID, c.DeviceID, b.KeyVersion)
	if err != nil {
		return err
	}
	if n == 0 {
		if o.Kind == "user" && b.KeyVersion == 1 {
			return s.firstPersonalKey(ctx, c.UserID, b.WrappedKey, b.WrapAuth, ip)
		}
		if o.Kind == "team" {
			return s.firstTeamKey(ctx, c, o, b, ip)
		}
		return errNoHeldKey
	}
	return s.storeMemberWrap(ctx, c.UserID, o, c.UserID, b.KeyVersion, b.WrappedKey, b.WrapAuth, ip)
}

// firstTeamKey: an admin's or owner's browser publishes their team's first key
// (US-SH1.4.2 AC2), at the team's current version, while neither a member nor
// a browser holds one there. The browser made that key itself, so there is
// none to hijack, and it is how a team made in the web vault gets its key from
// the extension. Anyone else, a version the team isn't at, or a team that
// already holds a key stays refused.
func (s *Service) firstTeamKey(ctx context.Context, c *pair.Caller, o Owner, b KeyBody, ip string) error {
	if err := s.Access(ctx, c.UserID, o, true); err != nil {
		return errNoHeldKey
	}
	return s.storeMemberWrapIf(ctx, c.UserID, o, c.UserID, b.KeyVersion, b.WrappedKey, b.WrapAuth, ip, func(tx *sql.Tx) error {
		current, err := s.lockTeam(ctx, tx, o.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return errNoHeldKey
		}
		if err != nil {
			return err
		}
		held, err := s.teamKeyHeld(ctx, tx, o.ID, b.KeyVersion)
		if err != nil {
			return err
		}
		if held > 0 {
			return errTeamKeyed
		}
		if b.KeyVersion != current {
			return errNoHeldKey
		}
		return nil
	})
}

// firstPersonalKey stores the personal key of an account set up from one of
// its browsers (P110): version 1, only while the account has no personal key
// wrapped for it nor for one of its browsers and no item one sealed, and only
// inserted, never replacing one.
func (s *Service) firstPersonalKey(ctx context.Context, userID, wrapped string, auth WrapAuth, ip string) error {
	if !wrappedOK(wrapped) {
		return errBadWrapped
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	held, err := s.count(ctx, tx, `SELECT
	(SELECT count(*) FROM vault_member_key WHERE owner_kind = 'user' AND owner_id = ?) +
	(SELECT count(*) FROM vault_device_key WHERE owner_kind = 'user' AND owner_id = ?) +
	(SELECT count(*) FROM vault_entry WHERE owner_kind = 'user' AND owner_id = ? AND deleted_at IS NULL)`, userID, userID, userID)
	if err != nil {
		return err
	}
	if held > 0 {
		return errNoHeldKey
	}
	now := store.Stamp(s.clock())
	res, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key, mac, signature, created_at)
VALUES ('user', ?, ?, 1, ?, ?, ?, ?) ON CONFLICT (owner_kind, owner_id, user_id, key_version) DO NOTHING`),
		userID, userID, wrapped, sqlOpt(auth.Mac), sqlOpt(auth.Signature), now)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errFirstTaken
	}
	if err := s.keyAudit(ctx, tx, Owner{"user", userID}, userID, "key.wrap", ip, "", now); err != nil {
		return err
	}
	return tx.Commit()
}

// putDeviceKey wraps a key for a paired browser. The first wrap approves it.
func (s *Service) putDeviceKey(ctx context.Context, actorID string, o Owner, deviceID string, b KeyBody, ip string) error {
	var owner string
	var approved, revoked int
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT user_id, CASE WHEN approved_at IS NULL THEN 0 ELSE 1 END, CASE WHEN revoked_at IS NULL THEN 0 ELSE 1 END
FROM vault_device WHERE id = ?`), deviceID).Scan(&owner, &approved, &revoked)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && revoked == 1) {
		return errNoBrowser
	}
	if err != nil {
		return err
	}
	if o.Kind == "user" {
		if owner != actorID {
			return errPersonalOther
		}
	} else {
		in, err := s.isMember(ctx, s.st.DB, o.ID, owner)
		if err != nil {
			return err
		}
		if !in {
			return refuse(404, "the browser's account isn't in the team")
		}
	}
	if !wrappedOK(b.WrappedKey) {
		return errBadWrapped
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := store.Stamp(s.clock())
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_device_key (owner_kind, owner_id, device_id, key_version, wrapped_key, mac, signature, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (owner_kind, owner_id, device_id, key_version) DO UPDATE SET wrapped_key = excluded.wrapped_key, mac = excluded.mac, signature = excluded.signature`),
		o.Kind, o.ID, deviceID, b.KeyVersion, b.WrappedKey, sqlOpt(b.Mac), sqlOpt(b.Signature), now); err != nil {
		return err
	}
	if approved == 0 {
		res, err := tx.ExecContext(ctx, s.q(`UPDATE vault_device SET approved_at = ? WHERE id = ? AND approved_at IS NULL AND revoked_at IS NULL`), now, deviceID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 1 {
			if err := s.keyAudit(ctx, tx, Owner{"user", owner}, actorID, "device.approve", ip, deviceID, now); err != nil {
				return err
			}
		}
	}
	if err := s.keyAudit(ctx, tx, o, actorID, "key.wrap", ip, deviceID, now); err != nil {
		return err
	}
	return tx.Commit()
}

// Identity is an account's public key (API-VAULT-IDENTITY-GET).
type Identity struct {
	Email     string `json:"email"`
	PublicKey string `json:"publicKey"`
}

// identitySQL: the keyring's public key wins over an identity a device made.
const identitySQL = `SELECT u.email, COALESCE(r.public_key, i.public_key) FROM "user" u
LEFT JOIN vault_keyring r ON r.user_id = u.id LEFT JOIN vault_identity i ON i.user_id = u.id`

// MyIdentity is the caller's own public key (AC3).
func (s *Service) MyIdentity(ctx context.Context, userID string) (*Identity, error) {
	var out Identity
	var pk sql.NullString
	err := s.st.DB.QueryRowContext(ctx, s.q(identitySQL+` WHERE u.id = ?`), userID).Scan(&out.Email, &pk)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !pk.Valid) {
		return nil, errNoIdentity
	}
	out.PublicKey = pk.String
	return &out, err
}

// IdentityOf is a public key by email, any case (AC3), so an admin can wrap a
// key for a member: only for the caller, a teammate, or an address with a
// live invite to one of the caller's teams. For anyone else it is a 404, as an
// address without a key is, so the lookup can't tell which addresses have one.
func (s *Service) IdentityOf(ctx context.Context, callerID, email string) (*Identity, error) {
	wanted := strings.ToLower(strings.TrimSpace(email))
	var out Identity
	var pk sql.NullString
	err := s.st.DB.QueryRowContext(ctx, s.q(identitySQL+` WHERE lower(u.email) = ? AND (u.id = ?
	OR EXISTS (SELECT 1 FROM team_member mine JOIN team_member theirs ON theirs.team_id = mine.team_id WHERE mine.user_id = ? AND theirs.user_id = u.id)
	OR EXISTS (SELECT 1 FROM team_invite inv JOIN team_member mine ON mine.team_id = inv.team_id
		WHERE mine.user_id = ? AND lower(inv.email) = ? AND inv.accepted_at IS NULL AND inv.expires_at > ?))
LIMIT 1`), wanted, callerID, callerID, callerID, wanted, store.Stamp(s.clock())).Scan(&out.Email, &pk)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !pk.Valid) {
		return nil, errNoAddress
	}
	out.PublicKey = pk.String
	return &out, err
}

// ValidIdentityBody: the public key of API-VAULT-IDENTITY-PUT is a string of
// 1 to 64 characters before it is checked as a key.
func ValidIdentityBody(publicKey *string) bool {
	return publicKey != nil && *publicKey != "" && len(*publicKey) <= 64
}

// SetIdentity stores the caller's public key (API-VAULT-IDENTITY-PUT, AC3):
// 32 bytes, and the keyring's when the account has one.
func (s *Service) SetIdentity(ctx context.Context, userID, publicKey, ip string) error {
	if !b64Between(publicKey, 32, 32) {
		return refuse(400, "that public key isn't valid")
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ring string
	err = tx.QueryRowContext(ctx, s.q(`SELECT public_key FROM vault_keyring WHERE user_id = ?`), userID).Scan(&ring)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && ring != publicKey {
		return errRingIdentity
	}
	now := store.Stamp(s.clock())
	if err := s.putIdentity(ctx, tx, userID, publicKey, now); err != nil {
		return err
	}
	if err := s.keyAudit(ctx, tx, Owner{"user", userID}, userID, "identity.update", ip, "", now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) putIdentity(ctx context.Context, db keyDB, userID, publicKey, now string) error {
	_, err := db.ExecContext(ctx, s.q(`INSERT INTO vault_identity (user_id, public_key, created_at, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET public_key = excluded.public_key, updated_at = excluded.updated_at`), userID, publicKey, now, now)
	return err
}

// RotateWrap is the new team key wrapped for one member.
type RotateWrap struct {
	UserID     string `json:"userId"`
	WrappedKey string `json:"wrappedKey"`
	WrapAuth
}

// RotateBody is the body of API-VAULT-ROTATE.
type RotateBody struct {
	OwnerKind  string       `json:"ownerKind"`
	OwnerID    string       `json:"ownerId"`
	KeyVersion int          `json:"keyVersion"`
	Wraps      []RotateWrap `json:"wraps"`
}

func (b *RotateBody) valid() bool {
	if b.OwnerKind != "team" || !idOK(b.OwnerID) || b.KeyVersion < 2 || b.KeyVersion > maxKeyVersion ||
		len(b.Wraps) < 1 || len(b.Wraps) > MaxRotateWraps {
		return false
	}
	for _, w := range b.Wraps {
		if !idOK(w.UserID) || w.WrappedKey == "" || len(w.WrappedKey) > maxWrapped {
			return false
		}
	}
	return true
}

// Rotate publishes a new team key (API-VAULT-ROTATE, AC6): one wrap per
// member at a new version, then the team's and its vault's key_version. Older
// versions stay, so entries not sealed again still open. Every wrap is checked
// before anything is written, in one transaction.
func (s *Service) Rotate(ctx context.Context, actorID string, b RotateBody, ip string) (int, error) {
	if !b.valid() {
		return 0, ErrBadRequest
	}
	o := Owner{"team", b.OwnerID}
	if err := s.Access(ctx, actorID, o, true); err != nil {
		return 0, err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var current int
	err = tx.QueryRowContext(ctx, s.q(`SELECT key_version FROM team WHERE id = ? AND deleted_at IS NULL`), o.ID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, refuse(404, "team not found")
	}
	if err != nil {
		return 0, err
	}
	if b.KeyVersion < current {
		return 0, refuse(409, "the team's key has already moved past that version")
	}
	if b.KeyVersion == current {
		// Removing a member moves the version on with nothing wrapped there
		// yet: the first rotation publishes at it, a second may not.
		n, err := s.count(ctx, tx, `SELECT count(*) FROM vault_member_key WHERE owner_kind = 'team' AND owner_id = ? AND key_version = ?`, o.ID, b.KeyVersion)
		if err != nil {
			return 0, err
		}
		if n > 0 {
			return 0, refuse(409, "the team's key is already at that version")
		}
	}
	for _, w := range b.Wraps {
		if !wrappedOK(w.WrappedKey) {
			return 0, refuse(400, "a wrapped key isn't valid")
		}
		if !w.WrapAuth.valid() {
			return 0, errBadWrapped
		}
		in, err := s.isMember(ctx, tx, o.ID, w.UserID)
		if err != nil {
			return 0, err
		}
		if !in {
			return 0, refuse(404, "a wrapped key is for someone outside the team")
		}
	}
	now := store.Stamp(s.clock())
	for _, w := range b.Wraps {
		if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key, mac, signature, created_at)
VALUES ('team', ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (owner_kind, owner_id, user_id, key_version) DO UPDATE SET wrapped_key = excluded.wrapped_key, mac = excluded.mac, signature = excluded.signature`),
			o.ID, w.UserID, b.KeyVersion, w.WrappedKey, sqlOpt(w.Mac), sqlOpt(w.Signature), now); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, s.q(`UPDATE team SET key_version = ?, updated_at = ? WHERE id = ?`), b.KeyVersion, now, o.ID); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, s.q(`UPDATE vault SET key_version = ?, updated_at = ? WHERE owner_kind = 'team' AND owner_id = ?`), b.KeyVersion, now, o.ID); err != nil {
		return 0, err
	}
	if err := s.keyAudit(ctx, tx, o, actorID, "key.rotate", ip, "", now); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return b.KeyVersion, nil
}
