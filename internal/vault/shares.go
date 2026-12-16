// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// P126 (US-P126.1.2): links that share a copy of one entry for a while
// (API-VAULT-SHARE-*). The client seals the copy with a key the server never
// gets: it stays after the # of the link. The server keeps the ciphertext and
// nonce, the SHA-256 of the access code derived from that key, the expiry and
// the views; nothing names the entry the copy came from.

const (
	// ShareMaxCiphertext bounds a sealed copy, decoded: 64 KB.
	ShareMaxCiphertext = 64 * 1024
	// ShareMaxBody bounds the body of API-VAULT-SHARE-CREATE.
	ShareMaxBody = 100_000
	// ShareOpenMaxBody bounds the body of API-VAULT-SHARE-OPEN ({access}).
	ShareOpenMaxBody = 1024
	// ShareLiveMax is how many links an account may have open at once.
	ShareLiveMax = 50
	// ShareOpensPerMinute limits API-VAULT-SHARE-OPEN per client IP.
	ShareOpensPerMinute = 30

	shareAccessBytes = 32
	shareNonceBytes  = 12
	gcmTagBytes      = 16
)

var (
	// ShareExpiries are the lifetimes a link may have, in seconds.
	ShareExpiries = []int{3600, 86400, 604800}
	// ShareViews are the numbers of views a link may allow.
	ShareViews = []int{1, 3, 10}

	// ErrShareGone answers every open that fails: no such link, expired, used
	// up, revoked or a wrong access code all get the very same answer.
	ErrShareGone = refuse(404, "this link can't be opened")
	// ErrShareTooLarge answers a copy over ShareMaxCiphertext or a body over
	// ShareMaxBody.
	ErrShareTooLarge = refuse(413, "that item is too large to share")

	errShareBad  = refuse(400, "that share isn't valid")
	errShareMany = refuse(409, "you already have 50 open links: revoke some first")
	errShareNone = refuse(404, "that link doesn't exist")

	shareIDRE = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	b64Strict = base64.StdEncoding.Strict()
)

// ShareInput is a checked API-VAULT-SHARE-CREATE body. Access is emptied once
// read: only its hash goes on.
type ShareInput struct {
	Ciphertext string `json:"ciphertext"`
	Nonce      string `json:"nonce"`
	Access     string `json:"access"`
	ExpiresIn  int    `json:"expiresIn"`
	MaxViews   int    `json:"maxViews"`
	accessHash string
}

// Share is a link as its creator lists it.
type Share struct {
	ID        string `json:"id"`
	CreatedAt string `json:"createdAt"`
	ExpiresAt string `json:"expiresAt"`
	Views     int    `json:"views"`
	MaxViews  int    `json:"maxViews"`
}

// Opened is what an open hands back.
type Opened struct {
	Ciphertext string `json:"ciphertext"`
	Nonce      string `json:"nonce"`
	ExpiresAt  string `json:"expiresAt"`
	ViewsLeft  int    `json:"viewsLeft"`
}

func decodeB64(s string) ([]byte, bool) {
	b, err := b64Strict.DecodeString(s)
	return b, err == nil
}

// accessHash is the hex SHA-256 of an access code given as standard base64
// of 32 bytes; ok is false for anything else.
func accessHash(access string) (string, bool) {
	raw, ok := decodeB64(access)
	if !ok || len(raw) != shareAccessBytes {
		return "", false
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), true
}

// newShareID is 16 random bytes in base64url: 22 characters.
func newShareID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ParseShare checks an API-VAULT-SHARE-CREATE body.
func ParseShare(raw []byte) (*ShareInput, error) {
	if len(raw) > ShareMaxBody {
		return nil, ErrShareTooLarge
	}
	if !json.Valid(raw) {
		return nil, ErrNotJSON
	}
	var in ShareInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, errShareBad
	}
	ct, ok := decodeB64(in.Ciphertext)
	if !ok || len(ct) < gcmTagBytes {
		return nil, errShareBad
	}
	if len(ct) > ShareMaxCiphertext {
		return nil, ErrShareTooLarge
	}
	nonce, ok := decodeB64(in.Nonce)
	if !ok || len(nonce) != shareNonceBytes {
		return nil, errShareBad
	}
	hash, ok := accessHash(in.Access)
	if !ok || !slices.Contains(ShareExpiries, in.ExpiresIn) || !slices.Contains(ShareViews, in.MaxViews) {
		return nil, errShareBad
	}
	in.Ciphertext = base64.StdEncoding.EncodeToString(ct)
	in.Nonce = base64.StdEncoding.EncodeToString(nonce)
	in.Access, in.accessHash = "", hash
	return &in, nil
}

// CreateShare keeps a new link of userID's (API-VAULT-SHARE-CREATE).
func (s *Service) CreateShare(ctx context.Context, userID string, in *ShareInput) (Share, error) {
	if in == nil || in.accessHash == "" {
		return Share{}, errShareBad
	}
	now := s.clock()
	sh := Share{ID: newShareID(), CreatedAt: store.Stamp(now), MaxViews: in.MaxViews,
		ExpiresAt: store.Stamp(now.Add(time.Duration(in.ExpiresIn) * time.Second))}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return Share{}, err
	}
	defer tx.Rollback()
	if s.st.Dialect == store.Postgres {
		// Two creates of one account count one after the other (SQLite takes
		// the write lock at BEGIN).
		if _, err := tx.ExecContext(ctx, s.q(`SELECT 1 FROM "user" WHERE id = ? FOR UPDATE`), userID); err != nil {
			return Share{}, err
		}
	}
	var n int
	if err := tx.QueryRowContext(ctx, s.q(`SELECT count(*) FROM vault_shares WHERE user_id = ? AND expires_at > ? AND views < max_views`),
		userID, sh.CreatedAt).Scan(&n); err != nil {
		return Share{}, err
	}
	if n >= ShareLiveMax {
		return Share{}, errShareMany
	}
	if _, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_shares (id, user_id, ciphertext, nonce, access_hash, expires_at, max_views, views, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?)`), sh.ID, userID, in.Ciphertext, in.Nonce, in.accessHash, sh.ExpiresAt, sh.MaxViews, sh.CreatedAt); err != nil {
		return Share{}, err
	}
	if err := tx.Commit(); err != nil {
		return Share{}, err
	}
	return sh, nil
}

// Shares lists userID's links that still open, newest first
// (API-VAULT-SHARE-LIST).
func (s *Service) Shares(ctx context.Context, userID string) ([]Share, error) {
	rows, err := s.st.DB.QueryContext(ctx, s.q(`SELECT id, created_at, expires_at, views, max_views FROM vault_shares
WHERE user_id = ? AND expires_at > ? AND views < max_views ORDER BY created_at DESC, id`), userID, store.Stamp(s.clock()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Share{}
	for rows.Next() {
		var sh Share
		var created, expires any
		if err := rows.Scan(&sh.ID, &created, &expires, &sh.Views, &sh.MaxViews); err != nil {
			return nil, err
		}
		sh.CreatedAt, sh.ExpiresAt = store.TimeText(created), store.TimeText(expires)
		out = append(out, sh)
	}
	return out, rows.Err()
}

// RevokeShare deletes a link of userID's (API-VAULT-SHARE-REVOKE). Another
// account's link answers as one that doesn't exist.
func (s *Service) RevokeShare(ctx context.Context, userID, id string) error {
	if !shareIDRE.MatchString(id) {
		return errShareNone
	}
	res, err := s.st.DB.ExecContext(ctx, s.q(`DELETE FROM vault_shares WHERE id = ? AND user_id = ?`), id, userID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errShareNone
	}
	return nil
}

// OpenShare hands the copy to whoever has the link (API-VAULT-SHARE-OPEN).
// One statement checks the access code, the expiry and the views and counts
// the view, so a link of one view opens once however many ask at the same
// time, and a wrong access code counts nothing. The last view deletes the row.
func (s *Service) OpenShare(ctx context.Context, id, access string) (Opened, error) {
	hash, ok := accessHash(access)
	if !ok || !shareIDRE.MatchString(id) {
		return Opened{}, ErrShareGone
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return Opened{}, err
	}
	defer tx.Rollback()
	var o Opened
	var expires any
	err = tx.QueryRowContext(ctx, s.q(`UPDATE vault_shares SET views = views + 1
WHERE id = ? AND access_hash = ? AND expires_at > ? AND views < max_views
RETURNING ciphertext, nonce, expires_at, max_views - views`), id, hash, store.Stamp(s.clock())).Scan(&o.Ciphertext, &o.Nonce, &expires, &o.ViewsLeft)
	if errors.Is(err, sql.ErrNoRows) {
		return Opened{}, ErrShareGone
	}
	if err != nil {
		return Opened{}, err
	}
	o.ExpiresAt = store.TimeText(expires)
	if o.ViewsLeft <= 0 {
		if _, err := tx.ExecContext(ctx, s.q(`DELETE FROM vault_shares WHERE id = ?`), id); err != nil {
			return Opened{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Opened{}, err
	}
	return o, nil
}
