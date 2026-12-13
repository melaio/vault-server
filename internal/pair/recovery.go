// SPDX-License-Identifier: AGPL-3.0-only

package pair

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/store"
)

// The recovery key (US-SH1.3.2), as melaio.com keeps it. The key never comes
// here: the app or an approved browser sends the personal vault key (blob v1)
// or, since P116, the account keyring's private key (blob v2), sealed
// with a key only the recovery key gives (the blob), and the verifier a
// browser shows to get the blob back. The verifier is kept as its sha256. One
// per account: a new one replaces the old.

const (
	verifierBytes = 32
	// blobBytes: version (1) || nonce (12) || AES-256-GCM of a 32-byte key
	// (32 + 16). Version 0x01 seals the personal vault key, 0x02 the account
	// keyring's private key (P116, US-P116.4.2): the same length, and the
	// server opens neither.
	blobBytes   = 61
	blobVersion = 1
	blobKeyring = 2
	// RecoverTries wrong recovery keys in RecoverWindow, counted in the audit,
	// and the account's recovery answers 429 until the window is over.
	RecoverTries  = 5
	RecoverWindow = time.Hour
)

// exactB64 is the bytes of v when v is the standard base64 of exactly n bytes.
func exactB64(v string, n int) []byte {
	raw, err := base64.StdEncoding.DecodeString(v)
	if err != nil || len(raw) != n || base64.StdEncoding.EncodeToString(raw) != v {
		return nil
	}
	return raw
}

// ValidVerifier: the standard base64 of 32 bytes.
func ValidVerifier(v string) bool { return len(v) <= 64 && exactB64(v, verifierBytes) != nil }

// ValidBlob: the standard base64 of 61 bytes whose first byte is 0x01 (the
// personal vault key) or 0x02 (the account keyring's private key).
func ValidBlob(v string) bool {
	raw := exactB64(v, blobBytes)
	return len(v) <= 128 && raw != nil && (raw[0] == blobVersion || raw[0] == blobKeyring)
}

// ValidKeyVersion: 1 to MaxKeyVersion.
func ValidKeyVersion(v int) bool { return v >= 1 && v <= MaxKeyVersion }

// RecoveryInfo is when the account's recovery key was made, and for which
// version of the personal key.
type RecoveryInfo struct {
	CreatedAt  string `json:"createdAt"`
	KeyVersion int    `json:"keyVersion"`
	// BlobVersion is the blob's first byte: 1 the personal vault key, 2 the
	// account keyring (P116), so a client asks for a new key over a v1
	// (US-P116.4.1 AC6).
	BlobVersion int `json:"blobVersion"`
}

// RecoveryOf is the account's recovery key, or nil (API-VAULT-RECOVERY-GET).
func (s *Service) RecoveryOf(ctx context.Context, userID string) (*RecoveryInfo, error) {
	var r RecoveryInfo
	var created any
	var blob string
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT created_at, key_version, blob FROM vault_recovery WHERE user_id = ?`), userID).Scan(&created, &r.KeyVersion, &blob)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.CreatedAt = store.TimeText(created)
	if raw := exactB64(blob, blobBytes); raw != nil {
		r.BlobVersion = int(raw[0])
	}
	return &r, nil
}

// SetRecovery replaces the account's recovery key, with a recovery.set audit
// line, and returns when (API-VAULT-RECOVERY-PUT). The app or an approved
// browser makes one; the web vault and a waiting browser don't.
func (s *Service) SetRecovery(ctx context.Context, c *Caller, verifier, blob string, keyVersion int, ip string) (string, error) {
	if c.DeviceID != "" && c.Web {
		return "", refuse(403, "the web vault can't make a recovery key")
	}
	if c.DeviceID != "" && c.Pending {
		return "", refuse(403, "a browser waiting for approval can't make a recovery key")
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	now := s.stamp(0)
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_recovery (user_id, verifier_hash, blob, key_version, created_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET verifier_hash = excluded.verifier_hash, blob = excluded.blob, key_version = excluded.key_version, created_at = excluded.created_at`),
		c.UserID, auth.HashToken(verifier), blob, keyVersion, now); err != nil {
		return "", err
	}
	if err := s.writeAudit(ctx, tx, auditLine{"user", c.UserID, c.UserID, "recovery.set", ip, c.DeviceID, ""}, now); err != nil {
		return "", err
	}
	return now, tx.Commit()
}

// RecoverOpts is the body of POST /api/extension/recovery.
type RecoverOpts struct {
	Verifier   string
	KeyVersion *int
	WrappedKey *string
	IP         string
}

// RecoverResult is the blob, or the browser approved with its own wrap.
type RecoverResult struct {
	Blob       string `json:"blob,omitempty"`
	KeyVersion int    `json:"keyVersion,omitempty"`
	OK         bool   `json:"ok,omitempty"`
	DeviceID   string `json:"deviceId,omitempty"`
}

// Recover opens the personal vault on a browser with the recovery key
// (API-EXT-RECOVER): a waiting browser, or an approved one of an account with
// a keyring. Without a wrapped key it answers the blob; with the browser's own
// wrap of the personal key it stores it and approves the browser. A wrong
// verifier is a 403 and a recovery.fail audit line; RecoverTries of them in
// RecoverWindow and every try is a 429.
func (s *Service) Recover(ctx context.Context, c *Caller, o RecoverOpts) (*RecoverResult, error) {
	if c.DeviceID == "" {
		return nil, refuse(403, "only a browser waiting for approval uses a recovery key")
	}
	if !c.Pending {
		// With a keyring a paired browser is never pending, yet it may need its
		// personal key back, e.g. after too many wrong master passwords.
		ring, err := s.hasKeyring(ctx, c.UserID)
		if err != nil {
			return nil, err
		}
		if !ring {
			return nil, refuse(409, "this browser is approved already")
		}
	}
	wrong, err := s.count(ctx, `SELECT count(*) FROM vault_audit WHERE owner_kind = 'user' AND owner_id = ? AND action = 'recovery.fail' AND at > ?`,
		c.UserID, s.stamp(-RecoverWindow))
	if err != nil {
		return nil, err
	}
	if wrong >= RecoverTries {
		return nil, refuse(429, "too many wrong recovery keys: try again in an hour")
	}
	var hash, blob string
	var version int
	err = s.st.DB.QueryRowContext(ctx, s.q(`SELECT verifier_hash, blob, key_version FROM vault_recovery WHERE user_id = ?`), c.UserID).Scan(&hash, &blob, &version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err != nil || subtle.ConstantTimeCompare([]byte(hash), []byte(auth.HashToken(o.Verifier))) != 1 {
		if err := s.writeAudit(ctx, s.st.DB, auditLine{"user", c.UserID, c.UserID, "recovery.fail", o.IP, c.DeviceID, c.DeviceID}, s.stamp(0)); err != nil {
			return nil, err
		}
		return nil, refuse(403, "that recovery key doesn't open this vault")
	}
	if o.WrappedKey == nil {
		return &RecoverResult{Blob: blob, KeyVersion: version}, nil
	}
	if o.KeyVersion == nil || *o.KeyVersion != version {
		return nil, refuse(409, "the recovery key changed meanwhile: type it again")
	}
	if !WrappedKeyOK(*o.WrappedKey) {
		return nil, errBadWrapped
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := s.stamp(0)
	if err := s.putDeviceKey(ctx, tx, "user", c.UserID, c.DeviceID, version, *o.WrappedKey, now); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, s.q(`UPDATE vault_device SET approved_at = ? WHERE id = ? AND approved_at IS NULL AND revoked_at IS NULL`), now, c.DeviceID); err != nil {
		return nil, err
	}
	for _, action := range []string{"key.wrap", "device.recover"} {
		if err := s.writeAudit(ctx, tx, auditLine{"user", c.UserID, c.UserID, action, o.IP, c.DeviceID, c.DeviceID}, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &RecoverResult{OK: true, DeviceID: c.DeviceID}, nil
}
