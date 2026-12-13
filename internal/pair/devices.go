// SPDX-License-Identifier: AGPL-3.0-only

package pair

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"regexp"
	"unicode/utf8"

	"github.com/melaio/vault-server/internal/store"
)

// Approving, denying and revoking browsers (US-SH1.3.2), as melaio.com does:
// the app lists and revokes the account's browsers; an approved extension
// approves another browser of the account, still waiting, by sending the vault
// keys it holds wrapped for that browser's public key. The server never sees a
// key in clear.

const (
	// MaxWraps is the number of keys one approval carries.
	MaxWraps = 64
	// MaxKeyVersion is the highest key version a client may send.
	MaxKeyVersion = 1_000_000
	maxWrapped    = 8192
	// minWrapped: an X25519 public key (32), a nonce (12) and the AES-GCM tag
	// (16) around at least one byte.
	minWrapped = 61
	maxOwnerID = 64
)

var (
	// ErrNotPaired answers a browser still waiting for approval on the vault's
	// entry routes (US-SH1.4.1).
	ErrNotPaired error = &Error{Status: 403, Msg: "this browser isn't paired yet — unlock the Melaio app to approve it"}

	errNotThere   = refuse(404, "that browser isn't there")
	errNotYours   = refuse(403, "that browser isn't yours")
	errBadWrapped = badRequest("that wrapped key isn't valid")
	errNoTeam     = refuse(403, "you don't have access to that team")
)

// RequirePaired refuses a browser still waiting for approval.
func (c *Caller) RequirePaired() error {
	if c.Pending {
		return ErrNotPaired
	}
	return nil
}

// uuidRE: device and team ids are uuids (a uuid column on Postgres).
var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// WrappedKeyOK reports whether v is a wrapped key: standard base64 of at most
// 8192 characters that decodes to at least 61 bytes.
func WrappedKeyOK(v string) bool {
	if v == "" || len(v) > maxWrapped {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(v)
	return err == nil && len(raw) >= minWrapped && base64.StdEncoding.EncodeToString(raw) == v
}

// Wrap is one vault key wrapped for a browser's public key.
type Wrap struct {
	OwnerKind  string `json:"ownerKind"`
	OwnerID    string `json:"ownerId"`
	KeyVersion int    `json:"keyVersion"`
	WrappedKey string `json:"wrappedKey"`
}

// ValidWraps checks the shape of an approval's keys: 1 to 64, each of a
// personal or team vault, with an owner id of 1–64 characters, a key version
// of 1–1000000 and a wrapped key of 1–8192 characters. Its content is checked
// by WrappedKeyOK later, as melaio.com does.
func ValidWraps(keys []Wrap) bool {
	if len(keys) < 1 || len(keys) > MaxWraps {
		return false
	}
	for _, k := range keys {
		n := utf8.RuneCountInString(k.OwnerID)
		if (k.OwnerKind != "user" && k.OwnerKind != "team") || n < 1 || n > maxOwnerID ||
			k.KeyVersion < 1 || k.KeyVersion > MaxKeyVersion || k.WrappedKey == "" || len(k.WrappedKey) > maxWrapped {
			return false
		}
	}
	return true
}

// Device is one browser of the account (API-VAULT-DEVICES).
type Device struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	PublicKey   string  `json:"publicKey"`
	Fingerprint string  `json:"fingerprint"`
	CreatedAt   string  `json:"createdAt"`
	ApprovedAt  *string `json:"approvedAt"`
}

// PendingDevice is a browser waiting for approval (API-EXT-PENDING).
type PendingDevice struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PublicKey   string `json:"publicKey"`
	Fingerprint string `json:"fingerprint"`
	CreatedAt   string `json:"createdAt"`
}

// Browser is one browser of the account as an extension sees it (P117,
// US-P117.1.1): metadata only, never its public key.
type Browser struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Fingerprint string  `json:"fingerprint"`
	CreatedAt   string  `json:"createdAt"`
	ApprovedAt  *string `json:"approvedAt"`
	This        bool    `json:"this"`
}

// BrowserList is API-EXT-PENDING's answer with ?all=1 (P117, US-P117.1.1).
type BrowserList struct {
	Keyring bool      `json:"keyring"`
	Devices []Browser `json:"devices"`
}

// Devices lists the account's browsers not revoked, pending and approved,
// oldest first.
func (s *Service) Devices(ctx context.Context, userID string) ([]Device, error) {
	rows, err := s.st.DB.QueryContext(ctx, s.q(`SELECT id, name, public_key, fingerprint, created_at, approved_at
FROM vault_device WHERE user_id = ? AND revoked_at IS NULL ORDER BY created_at, id`), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		var d Device
		var created, approved any
		if err := rows.Scan(&d.ID, &d.Name, &d.PublicKey, &d.Fingerprint, &created, &approved); err != nil {
			return nil, err
		}
		d.CreatedAt = store.TimeText(created)
		if approved != nil {
			at := store.TimeText(approved)
			d.ApprovedAt = &at
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// deviceRow is what the checks need of a browser.
type deviceRow struct {
	userID            string
	approved, revoked bool
}

func (s *Service) deviceOf(ctx context.Context, id string) (*deviceRow, error) {
	if !uuidRE.MatchString(id) {
		return nil, errNotThere
	}
	var d deviceRow
	var approved, revoked int
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT user_id, CASE WHEN approved_at IS NULL THEN 0 ELSE 1 END,
	CASE WHEN revoked_at IS NULL THEN 0 ELSE 1 END FROM vault_device WHERE id = ?`), id).Scan(&d.userID, &approved, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotThere
	}
	if err != nil {
		return nil, err
	}
	d.approved, d.revoked = approved != 0, revoked != 0
	return &d, nil
}

// cutOff revokes a browser: its token, pairing codes and wrapped keys go.
func (s *Service) cutOff(ctx context.Context, tx *sql.Tx, deviceID, now string) error {
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`UPDATE vault_device SET revoked_at = COALESCE(revoked_at, ?), token_hash = NULL, token_expires_at = NULL WHERE id = ?`, []any{now, deviceID}},
		{`DELETE FROM vault_device_code WHERE device_id = ?`, []any{deviceID}},
		{`DELETE FROM vault_device_key WHERE device_id = ?`, []any{deviceID}},
	} {
		if _, err := tx.ExecContext(ctx, s.q(q.query), q.args...); err != nil {
			return err
		}
	}
	return nil
}

// Revoke revokes one of the account's browsers, with a device.revoke audit
// line (API-VAULT-DEVICE-REVOKE, and API-EXT-DEVICE-DENY on itself).
func (s *Service) Revoke(ctx context.Context, userID, deviceID, ip string) error {
	d, err := s.deviceOf(ctx, deviceID)
	if err != nil {
		return err
	}
	if d.userID != userID {
		return errNotYours
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.stamp(0)
	if err := s.cutOff(ctx, tx, deviceID, now); err != nil {
		return err
	}
	if err := s.audit(ctx, tx, userID, "device.revoke", ip, now); err != nil {
		return err
	}
	return tx.Commit()
}

// requireApprover: only an approved browser that isn't the web vault approves
// or denies another; the app uses API-VAULT-DEVICES and the keys instead.
func requireApprover(c *Caller) (string, error) {
	switch {
	case c.DeviceID == "":
		return "", refuse(403, "only a paired browser approves browsers here")
	case c.Web:
		return "", refuse(403, "the web vault can't approve or deny browsers")
	case c.Pending:
		return "", refuse(403, "a browser waiting for approval can't approve or deny others")
	}
	return c.DeviceID, nil
}

// waitingSibling checks the target of an approval or a denial: another
// browser of the caller's account, still waiting.
func (s *Service) waitingSibling(ctx context.Context, c *Caller, targetID string) (string, error) {
	approver, err := requireApprover(c)
	if err != nil {
		return "", err
	}
	if targetID == approver {
		return "", refuse(403, "a browser can't approve or deny itself")
	}
	d, err := s.deviceOf(ctx, targetID)
	if err != nil {
		return "", err
	}
	switch {
	case d.revoked:
		return "", errNotThere
	case d.userID != c.UserID:
		return "", errNotYours
	case d.approved:
		return "", refuse(409, "that browser is approved already")
	}
	return approver, nil
}

func (s *Service) hasKeyring(ctx context.Context, userID string) (bool, error) {
	n, err := s.count(ctx, `SELECT count(*) FROM vault_keyring WHERE user_id = ?`, userID)
	return n > 0, err
}

// Pending lists the account's browsers waiting for approval, oldest first
// (API-EXT-PENDING): none when the account has a keyring.
func (s *Service) Pending(ctx context.Context, c *Caller) ([]PendingDevice, error) {
	if _, err := requireApprover(c); err != nil {
		return nil, err
	}
	out := []PendingDevice{}
	if ring, err := s.hasKeyring(ctx, c.UserID); err != nil || ring {
		return out, err
	}
	rows, err := s.st.DB.QueryContext(ctx, s.q(`SELECT id, name, public_key, fingerprint, created_at FROM vault_device
WHERE user_id = ? AND revoked_at IS NULL AND approved_at IS NULL ORDER BY created_at, id`), c.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d PendingDevice
		var created any
		if err := rows.Scan(&d.ID, &d.Name, &d.PublicKey, &d.Fingerprint, &created); err != nil {
			return nil, err
		}
		d.CreatedAt = store.TimeText(created)
		out = append(out, d)
	}
	return out, rows.Err()
}

// Browsers lists every browser of the account for an approved extension
// (API-EXT-PENDING with all=1, US-P117.1.1): metadata only, never a public
// key, plus whether the account has a keyring. A browser waiting for approval
// or a web tab is refused, as the waiting list already refuses them.
func (s *Service) Browsers(ctx context.Context, c *Caller) (*BrowserList, error) {
	approver, err := requireApprover(c)
	if err != nil {
		return nil, err
	}
	ring, err := s.hasKeyring(ctx, c.UserID)
	if err != nil {
		return nil, err
	}
	rows, err := s.st.DB.QueryContext(ctx, s.q(`SELECT id, name, fingerprint, created_at, approved_at
FROM vault_device WHERE user_id = ? AND revoked_at IS NULL ORDER BY created_at, id`), c.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &BrowserList{Keyring: ring, Devices: []Browser{}}
	for rows.Next() {
		var b Browser
		var created, approved any
		if err := rows.Scan(&b.ID, &b.Name, &b.Fingerprint, &created, &approved); err != nil {
			return nil, err
		}
		b.CreatedAt = store.TimeText(created)
		if approved != nil {
			at := store.TimeText(approved)
			b.ApprovedAt = &at
		}
		b.This = b.ID == approver
		out.Devices = append(out.Devices, b)
	}
	return out, rows.Err()
}

func (s *Service) isMember(ctx context.Context, teamID, userID string) (bool, error) {
	if !uuidRE.MatchString(teamID) {
		return false, nil
	}
	n, err := s.count(ctx, `SELECT count(*) FROM team_member m JOIN team t ON t.id = m.team_id
WHERE m.team_id = ? AND m.user_id = ? AND t.deleted_at IS NULL`, teamID, userID)
	return n > 0, err
}

// putDeviceKey stores a key wrapped for a browser, replacing the same version.
func (s *Service) putDeviceKey(ctx context.Context, tx *sql.Tx, ownerKind, ownerID, deviceID string, version int, wrapped, now string) error {
	_, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_device_key (owner_kind, owner_id, device_id, key_version, wrapped_key, created_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (owner_kind, owner_id, device_id, key_version) DO UPDATE SET wrapped_key = excluded.wrapped_key`),
		ownerKind, ownerID, deviceID, version, wrapped, now)
	return err
}

// Approve stores the keys an approved browser wrapped for a waiting one and
// approves it (API-EXT-DEVICE-APPROVE). Every key is checked before anything
// is written; then, in one transaction, the device keys with a key.wrap line
// each, approved_at and a device.approve line.
func (s *Service) Approve(ctx context.Context, c *Caller, targetID string, keys []Wrap, ip string) error {
	approver, err := s.waitingSibling(ctx, c, targetID)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k.OwnerKind == "team" {
			ok, err := s.isMember(ctx, k.OwnerID, c.UserID)
			if err != nil {
				return err
			}
			if !ok {
				return errNoTeam
			}
		}
		if !WrappedKeyOK(k.WrappedKey) {
			return errBadWrapped
		}
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.stamp(0)
	for _, k := range keys {
		// A personal vault is the account's on the server (the app calls it "me").
		owner := k.OwnerID
		if k.OwnerKind == "user" {
			owner = c.UserID
		}
		if err := s.putDeviceKey(ctx, tx, k.OwnerKind, owner, targetID, k.KeyVersion, k.WrappedKey, now); err != nil {
			return err
		}
		if err := s.writeAudit(ctx, tx, auditLine{k.OwnerKind, owner, c.UserID, "key.wrap", ip, approver, targetID}, now); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, s.q(`UPDATE vault_device SET approved_at = ? WHERE id = ? AND approved_at IS NULL AND revoked_at IS NULL`), now, targetID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return refuse(409, "that browser is approved already")
	}
	if err := s.writeAudit(ctx, tx, auditLine{"user", c.UserID, c.UserID, "device.approve", ip, approver, targetID}, now); err != nil {
		return err
	}
	return tx.Commit()
}

// Deny refuses a waiting browser from an approved one (API-EXT-DEVICE-DENY):
// it is revoked, with a device.deny audit line naming both.
func (s *Service) Deny(ctx context.Context, c *Caller, targetID, ip string) error {
	approver, err := s.waitingSibling(ctx, c, targetID)
	if err != nil {
		return err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.stamp(0)
	if err := s.cutOff(ctx, tx, targetID, now); err != nil {
		return err
	}
	if err := s.writeAudit(ctx, tx, auditLine{"user", c.UserID, c.UserID, "device.deny", ip, approver, targetID}, now); err != nil {
		return err
	}
	return tx.Commit()
}
