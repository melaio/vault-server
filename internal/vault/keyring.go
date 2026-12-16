// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"time"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/pair"
	"github.com/melaio/vault-server/internal/store"
)

// US-SH1.4.2: the account's keyring (P106). The account's X25519 identity: the
// public key in clear, the private key sealed with a key only the vault
// passphrase gives. The server checks lengths and never opens it. Personal and
// team keys are wrapped for this public key, so any browser or app of the
// account opens them with the passphrase.

// PreviousWrapTTL is how long a replaced wrap stays readable as `previous`: a
// leaked token that rewrites the wrap can't lock the owner out.
const PreviousWrapTTL = 30 * 24 * time.Hour

var (
	// ErrBadKeyring answers a keyring without the shape of AC5.
	ErrBadKeyring = refuse(400, "that keyring isn't valid")

	errNoKeyring    = refuse(404, "this account has no keyring yet")
	errOtherKeyring = refuse(409, "this account has another keyring: read it again and open it with your passphrase")
	errWebKeyring   = refuse(403, "the web vault can't set up a keyring")
	errWaitKeyring  = refuse(403, "a browser waiting for approval can't set up a keyring")

	// A reset with the recovery key (US-P116.4.1 AC5), as API-EXT-RECOVER answers.
	errWrongRecovery   = refuse(403, "that recovery key doesn't open this vault")
	errRecoveryTries   = refuse(429, "too many wrong recovery keys: try again in an hour")
	errRecoveryChanged = refuse(409, "the recovery key changed meanwhile: type it again")
)

// Keyring is the body of API-VAULT-KEYRING-GET.
type Keyring struct {
	PublicKey         string        `json:"publicKey"`
	WrappedPrivateKey string        `json:"wrappedPrivateKey"`
	Salt              string        `json:"salt"`
	Iterations        int           `json:"iterations"`
	Version           int           `json:"version"`
	CreatedAt         string        `json:"createdAt"`
	UpdatedAt         string        `json:"updatedAt"`
	Previous          *PreviousWrap `json:"previous"`
	// SigningKey is the account's Ed25519 public key, null until a client
	// sends one (P114, AC10).
	SigningKey *string `json:"signingKey"`
}

// PreviousWrap is the wrap a rewrap replaced, for 30 days.
type PreviousWrap struct {
	WrappedPrivateKey string `json:"wrappedPrivateKey"`
	Salt              string `json:"salt"`
	Iterations        int    `json:"iterations"`
	ReplacedAt        string `json:"replacedAt"`
	ExpiresAt         string `json:"expiresAt"`
}

// KeyringOf is the caller's own keyring (AC4).
func (s *Service) KeyringOf(ctx context.Context, userID string) (*Keyring, error) {
	var k Keyring
	var created, updated, replaced any
	var prevWrap, prevSalt sql.NullString
	var prevIter sql.NullInt64
	var signing sql.NullString
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT public_key, wrapped_private_key, salt, iterations, version, created_at, updated_at,
	previous_wrapped_private_key, previous_salt, previous_iterations, previous_replaced_at, signing_key
FROM vault_keyring WHERE user_id = ?`), userID).Scan(&k.PublicKey, &k.WrappedPrivateKey, &k.Salt, &k.Iterations, &k.Version,
		&created, &updated, &prevWrap, &prevSalt, &prevIter, &replaced, &signing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNoKeyring
	}
	if err != nil {
		return nil, err
	}
	k.CreatedAt, k.UpdatedAt = store.TimeText(created), store.TimeText(updated)
	k.SigningKey = optString(signing)
	if prevWrap.Valid && prevSalt.Valid && prevIter.Valid && replaced != nil {
		at, err := time.Parse(store.TimeLayout, store.TimeText(replaced))
		if err == nil && at.Add(PreviousWrapTTL).After(s.clock()) {
			k.Previous = &PreviousWrap{WrappedPrivateKey: prevWrap.String, Salt: prevSalt.String, Iterations: int(prevIter.Int64),
				ReplacedAt: store.Stamp(at), ExpiresAt: store.Stamp(at.Add(PreviousWrapTTL))}
		}
	}
	return &k, nil
}

// KeyringBody is the body of API-VAULT-KEYRING-PUT.
type KeyringBody struct {
	PublicKey         string `json:"publicKey"`
	WrappedPrivateKey string `json:"wrappedPrivateKey"`
	Salt              string `json:"salt"`
	Iterations        int    `json:"iterations"`
	Version           int    `json:"version"`
	// SigningKey is optional: without it the stored one stays (AC10).
	SigningKey *string `json:"signingKey"`
	// RecoveryVerifier and PersonalKey replace the keyring with another public
	// key (US-P116.4.1 AC5): a forgotten master password on an account whose
	// recovery key holds the personal vault key only (a blob v1).
	RecoveryVerifier *string    `json:"recoveryVerifier"`
	PersonalKey      *ResetWrap `json:"personalKey"`
}

// ResetWrap is the personal vault key wrapped for the new keyring, with its
// MAC, at the version the recovery key holds.
type ResetWrap struct {
	KeyVersion int     `json:"keyVersion"`
	WrappedKey string  `json:"wrappedKey"`
	Mac        *string `json:"mac"`
}

// valid: a 32-byte public key; a wrap of 60–512 bytes (a nonce, AES-GCM of
// the 32-byte private key and room for a header); a salt of 16–64 bytes;
// 100000–10000000 iterations; a version of at least 1; a signing key, when
// sent, of 32 bytes.
func (b *KeyringBody) valid() bool {
	return (b.SigningKey == nil || (len(*b.SigningKey) <= 64 && b64Between(*b.SigningKey, 32, 32))) &&
		len(b.PublicKey) <= 64 && b64Between(b.PublicKey, 32, 32) &&
		len(b.WrappedPrivateKey) <= 1024 && b64Between(b.WrappedPrivateKey, 60, 512) &&
		len(b.Salt) <= 128 && b64Between(b.Salt, 16, 64) &&
		b.Iterations >= 100_000 && b.Iterations <= 10_000_000 &&
		b.Version >= 1 && b.Version <= maxKeyVersion &&
		(b.RecoveryVerifier == nil || b.resetValid())
}

// resetValid: a verifier of 32 bytes and the personal key wrapped with its MAC.
func (b *KeyringBody) resetValid() bool {
	p := b.PersonalKey
	return len(*b.RecoveryVerifier) <= 64 && b64Between(*b.RecoveryVerifier, 32, 32) &&
		p != nil && p.KeyVersion >= 1 && p.KeyVersion <= maxKeyVersion && wrappedOK(p.WrappedKey) &&
		p.Mac != nil && WrapAuth{Mac: p.Mac}.valid()
}

// unset reports whether an account was never set up: no keyring and no
// personal key wrapped for it nor for one of its browsers, and no recovery key
// or personal item either (as US-SH1.3.1's newAccount). Revoking an old
// account's last browser deletes the only wrap of its key: a new key would hide
// its items, which the recovery key still opens.
func (s *Service) unset(ctx context.Context, userID string) (bool, error) {
	n, err := s.count(ctx, s.st.DB, `SELECT
	(SELECT count(*) FROM vault_keyring WHERE user_id = ?) +
	(SELECT count(*) FROM vault_member_key WHERE user_id = ? AND owner_kind = 'user') +
	(SELECT count(*) FROM vault_device_key k JOIN vault_device d ON d.id = k.device_id WHERE d.user_id = ? AND k.owner_kind = 'user') +
	(SELECT count(*) FROM vault_recovery WHERE user_id = ?) +
	(SELECT count(*) FROM vault_entry WHERE owner_kind = 'user' AND owner_id = ? AND deleted_at IS NULL)`,
		userID, userID, userID, userID, userID)
	return n == 0, err
}

// PutKeyring stores the caller's keyring (API-VAULT-KEYRING-PUT, AC5) and
// returns its version. The first write makes it; a later one replaces only the
// wrap, salt and iterations, and must name the same version and public key,
// so two devices setting one up at once never replace each other's identity.
// The account's identity follows the keyring.
func (s *Service) PutKeyring(ctx context.Context, c *pair.Caller, b KeyringBody, ip string) (int, error) {
	if !b.valid() {
		return 0, ErrBadKeyring
	}
	if c.DeviceID != "" && c.Web {
		return 0, errWebKeyring
	}
	// US-P116.4.1 AC5: the recovery key proves the owner, waiting browser or not.
	if b.RecoveryVerifier != nil {
		return s.resetKeyring(ctx, c, b, ip)
	}
	// A browser still waiting makes the keyring only for an account not set
	// up yet (P110). One that another browser just made is a 409, as a lost
	// race is; a personal key held elsewhere is a 403.
	if c.DeviceID != "" && c.Pending {
		unset, err := s.unset(ctx, c.UserID)
		if err != nil {
			return 0, err
		}
		if !unset {
			ring, err := s.hasKeyring(ctx, s.st.DB, c.UserID)
			if err != nil {
				return 0, err
			}
			if ring {
				return 0, errOtherKeyring
			}
			return 0, errWaitKeyring
		}
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := s.clock()
	stamp, cutoff := store.Stamp(now), store.Stamp(now.Add(-PreviousWrapTTL))
	// Postgres tells a fresh row by xmax; SQLite's transactions take the write
	// lock at BEGIN (_txlock=immediate), so a read before the upsert is exact.
	fresh, freshSQL := false, "0"
	if s.st.Dialect == store.Postgres {
		freshSQL = "(xmax = 0)"
	} else {
		ring, err := s.hasKeyring(ctx, tx, c.UserID)
		if err != nil {
			return 0, err
		}
		fresh = !ring
	}
	// The wrap being replaced becomes `previous` unless an earlier one is
	// still within its 30 days, so a leaked token rewriting twice can't push
	// the owner's wrap out. Sending the same wrap again moves nothing.
	moves := `(vault_keyring.wrapped_private_key <> excluded.wrapped_private_key OR vault_keyring.salt <> excluded.salt OR vault_keyring.iterations <> excluded.iterations)
	AND (vault_keyring.previous_replaced_at IS NULL OR vault_keyring.previous_replaced_at <= ?)`
	// The signing key before this write, to tell a new one (AC10).
	rowLock := ""
	if s.st.Dialect == store.Postgres {
		rowLock = " FOR UPDATE"
	}
	var oldSigning sql.NullString
	err = tx.QueryRowContext(ctx, s.q(`SELECT signing_key FROM vault_keyring WHERE user_id = ?`+rowLock), c.UserID).Scan(&oldSigning)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	var pgFresh bool
	err = tx.QueryRowContext(ctx, s.q(`INSERT INTO vault_keyring (user_id, public_key, wrapped_private_key, salt, iterations, version, created_at, updated_at, signing_key)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET
	signing_key = COALESCE(excluded.signing_key, vault_keyring.signing_key),
	previous_wrapped_private_key = CASE WHEN `+moves+` THEN vault_keyring.wrapped_private_key ELSE vault_keyring.previous_wrapped_private_key END,
	previous_salt = CASE WHEN `+moves+` THEN vault_keyring.salt ELSE vault_keyring.previous_salt END,
	previous_iterations = CASE WHEN `+moves+` THEN vault_keyring.iterations ELSE vault_keyring.previous_iterations END,
	previous_replaced_at = CASE WHEN `+moves+` THEN excluded.updated_at ELSE vault_keyring.previous_replaced_at END,
	wrapped_private_key = excluded.wrapped_private_key, salt = excluded.salt, iterations = excluded.iterations, updated_at = excluded.updated_at
WHERE vault_keyring.version = excluded.version AND vault_keyring.public_key = excluded.public_key
RETURNING `+freshSQL),
		c.UserID, b.PublicKey, b.WrappedPrivateKey, b.Salt, b.Iterations, b.Version, stamp, stamp, sqlOpt(b.SigningKey), cutoff, cutoff, cutoff, cutoff).Scan(&pgFresh)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errOtherKeyring
	}
	if err != nil {
		return 0, err
	}
	if s.st.Dialect == store.Postgres {
		fresh = pgFresh
	}
	// A keyring with another public key than the old identity: the team keys
	// wrapped for that identity go, and the account waits for a Confirm in
	// each of its teams (US-SH1.5.1).
	lock := ""
	if s.st.Dialect == store.Postgres {
		lock = " FOR UPDATE"
	}
	var prior string
	err = tx.QueryRowContext(ctx, s.q(`SELECT public_key FROM vault_identity WHERE user_id = ?`+lock), c.UserID).Scan(&prior)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if err == nil && prior != b.PublicKey {
		if _, err := tx.ExecContext(ctx, s.q(`DELETE FROM vault_member_key WHERE user_id = ? AND owner_kind = 'team'`), c.UserID); err != nil {
			return 0, err
		}
	}
	if err := s.putIdentity(ctx, tx, c.UserID, b.PublicKey, stamp); err != nil {
		return 0, err
	}
	action := "keyring.rewrap"
	if fresh {
		action = "keyring.set"
		// A new keyring puts the account on the waiting list of each team
		// whose current key it doesn't hold.
		if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_team_event (team_id, kind, user_id)
SELECT m.team_id, 'member.keyring', m.user_id FROM team_member m JOIN team t ON t.id = m.team_id
WHERE m.user_id = ? AND t.deleted_at IS NULL AND NOT EXISTS (SELECT 1 FROM vault_member_key k
	WHERE k.owner_kind = 'team' AND k.owner_id = CAST(m.team_id AS text) AND k.user_id = m.user_id AND k.key_version = t.key_version)`), c.UserID); err != nil {
			return 0, err
		}
	}
	if err := s.keyAudit(ctx, tx, Owner{"user", c.UserID}, c.UserID, action, ip, "", stamp); err != nil {
		return 0, err
	}
	// Another signing key on a keyring that was there: its own line (AC10).
	if !fresh && b.SigningKey != nil && (!oldSigning.Valid || oldSigning.String != *b.SigningKey) {
		if err := s.keyAudit(ctx, tx, Owner{"user", c.UserID}, c.UserID, "keyring.signing", ip, "", stamp); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return b.Version, nil
}

// resetKeyring replaces the caller's keyring with another public key, proven by
// the recovery key's verifier (US-P116.4.1 AC5). The verifier is checked as
// API-EXT-RECOVER checks it: a wrong one is a 403 and a recovery.fail line, and
// pair.RecoverTries of them in pair.RecoverWindow make every try a 429. The
// personal key comes wrapped for the new keyring at the version the recovery key
// holds. In one transaction: the keyring at the next version (1 when there was
// none), with no previous wrap; the account's identity; the team keys wrapped for
// the old keyring go and each team gets a member.keyring event, so its admin
// Confirms the account again; the personal key with its MAC.
func (s *Service) resetKeyring(ctx context.Context, c *pair.Caller, b KeyringBody, ip string) (int, error) {
	since := store.Stamp(s.clock().Add(-pair.RecoverWindow))
	wrong, err := s.count(ctx, s.st.DB, `SELECT count(*) FROM vault_audit WHERE owner_kind = 'user' AND owner_id = ? AND action = 'recovery.fail' AND at > ?`, c.UserID, since)
	if err != nil {
		return 0, err
	}
	if wrong >= pair.RecoverTries {
		return 0, errRecoveryTries
	}
	var hash string
	var held int
	err = s.st.DB.QueryRowContext(ctx, s.q(`SELECT verifier_hash, key_version FROM vault_recovery WHERE user_id = ?`), c.UserID).Scan(&hash, &held)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if err != nil || subtle.ConstantTimeCompare([]byte(hash), []byte(auth.HashToken(*b.RecoveryVerifier))) != 1 {
		if err := s.keyAudit(ctx, s.st.DB, Owner{"user", c.UserID}, c.UserID, "recovery.fail", ip, "", store.Stamp(s.clock())); err != nil {
			return 0, err
		}
		return 0, errWrongRecovery
	}
	p := b.PersonalKey
	if p.KeyVersion != held {
		return 0, errRecoveryChanged
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rowLock := ""
	if s.st.Dialect == store.Postgres {
		rowLock = " FOR UPDATE"
	}
	var old int
	if err := tx.QueryRowContext(ctx, s.q(`SELECT version FROM vault_keyring WHERE user_id = ?`+rowLock), c.UserID).Scan(&old); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if b.Version != old+1 {
		return 0, errOtherKeyring
	}
	stamp := store.Stamp(s.clock())
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_keyring (user_id, public_key, wrapped_private_key, salt, iterations, version, created_at, updated_at, signing_key)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET public_key = excluded.public_key, wrapped_private_key = excluded.wrapped_private_key,
	salt = excluded.salt, iterations = excluded.iterations, version = excluded.version, updated_at = excluded.updated_at,
	signing_key = excluded.signing_key, previous_wrapped_private_key = NULL, previous_salt = NULL, previous_iterations = NULL,
	previous_replaced_at = NULL`),
		c.UserID, b.PublicKey, b.WrappedPrivateKey, b.Salt, b.Iterations, b.Version, stamp, stamp, sqlOpt(b.SigningKey)); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, s.q(`DELETE FROM vault_member_key WHERE user_id = ? AND owner_kind = 'team'`), c.UserID); err != nil {
		return 0, err
	}
	if err := s.putIdentity(ctx, tx, c.UserID, b.PublicKey, stamp); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key, mac, signature, created_at)
VALUES ('user', ?, ?, ?, ?, ?, NULL, ?)
ON CONFLICT (owner_kind, owner_id, user_id, key_version) DO UPDATE SET wrapped_key = excluded.wrapped_key, mac = excluded.mac, signature = NULL`),
		c.UserID, c.UserID, p.KeyVersion, p.WrappedKey, sqlOpt(p.Mac), stamp); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_team_event (team_id, kind, user_id)
SELECT m.team_id, 'member.keyring', m.user_id FROM team_member m JOIN team t ON t.id = m.team_id
WHERE m.user_id = ? AND t.deleted_at IS NULL AND NOT EXISTS (SELECT 1 FROM vault_member_key k
	WHERE k.owner_kind = 'team' AND k.owner_id = CAST(m.team_id AS text) AND k.user_id = m.user_id AND k.key_version = t.key_version)`), c.UserID); err != nil {
		return 0, err
	}
	for _, action := range []string{"keyring.reset", "key.wrap"} {
		if err := s.keyAudit(ctx, tx, Owner{"user", c.UserID}, c.UserID, action, ip, "", stamp); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return b.Version, nil
}
