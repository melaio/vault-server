// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/melaio/vault-server/internal/store"
)

// Entry is an entry as the protocol sends it. A tombstone (deleted) has no
// ciphertext and no nonce.
type Entry struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"`
	Meta       json.RawMessage `json:"meta"`
	KeyVersion int             `json:"keyVersion"`
	Version    int             `json:"version"`
	UpdatedBy  *string         `json:"updatedBy"`
	UpdatedAt  string          `json:"updatedAt"`
	Ciphertext *string         `json:"ciphertext,omitempty"`
	Nonce      *string         `json:"nonce,omitempty"`
	Deleted    bool            `json:"deleted"`
}

// row is a vault_entry row.
type row struct {
	Entry
	ownerKind, ownerID string
	ciphertext, nonce  string
	deletedAt          string // "" while not deleted
}

const entryColumns = `id, owner_kind, owner_id, kind, meta, ciphertext, nonce, key_version, version, updated_by, updated_at, deleted_at`

type scanner interface{ Scan(dest ...any) error }

func scanRow(sc scanner) (*row, error) {
	var r row
	var meta []byte
	var updatedBy sql.NullString
	var updatedAt, deletedAt any
	if err := sc.Scan(&r.ID, &r.ownerKind, &r.ownerID, &r.Kind, &meta, &r.ciphertext, &r.nonce, &r.KeyVersion, &r.Version,
		&updatedBy, &updatedAt, &deletedAt); err != nil {
		return nil, err
	}
	r.Meta = json.RawMessage(bytes.Clone(meta))
	if updatedBy.Valid {
		r.UpdatedBy = &updatedBy.String
	}
	r.UpdatedAt, r.deletedAt = store.TimeText(updatedAt), store.TimeText(deletedAt)
	return &r, nil
}

// view is the row as the protocol sends it.
func (r *row) view() *Entry {
	e := r.Entry
	e.Deleted = r.deletedAt != ""
	if !e.Deleted {
		c, n := r.ciphertext, r.nonce
		e.Ciphertext, e.Nonce = &c, &n
	}
	return &e
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// load returns the entry id, or nil when there is none.
func (s *Service) load(ctx context.Context, db querier, id string) (*row, error) {
	r, err := scanRow(db.QueryRowContext(ctx, s.q(`SELECT `+entryColumns+` FROM vault_entry WHERE id = ?`), id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// ChangesPage is a page of changes.
type ChangesPage struct {
	Entries    []*Entry `json:"entries"`
	NextCursor *string  `json:"nextCursor"`
}

// Changes lists the entries of o, tombstones included, after since by
// (updated_at, id), oldest first, Page at a time (API-VAULT-CHANGES, AC1).
func (s *Service) Changes(ctx context.Context, o Owner, since *Cursor) (*ChangesPage, error) {
	query := `SELECT ` + entryColumns + ` FROM vault_entry WHERE owner_kind = ? AND owner_id = ?`
	args := []any{o.Kind, o.ID}
	if since != nil {
		at := store.Stamp(since.At)
		query += ` AND (updated_at > ? OR (updated_at = ? AND id > ?))`
		args = append(args, at, at, since.ID)
	}
	rows, err := s.st.DB.QueryContext(ctx, s.q(query+` ORDER BY updated_at, id LIMIT ?`), append(args, Page+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &ChangesPage{Entries: []*Entry{}}
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out.Entries = append(out.Entries, r.view())
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out.Entries) > Page {
		out.Entries = out.Entries[:Page]
		last := out.Entries[Page-1]
		out.NextCursor = cursorAt(last.UpdatedAt, last.ID)
	}
	return out, nil
}

// Body is the body of a PUT, checked as melaio.com's entrySchema does.
type Body struct {
	Kind       string
	Meta       map[string]any
	Ciphertext string
	Nonce      string
	KeyVersion int
}

// jsLen is the length of v as JavaScript counts it (UTF-16 code units).
func jsLen(v string) int { return len(utf16.Encode([]rune(v))) }

var httpURL = regexp.MustCompile(`^https?://`)

// ParseBody reads a PUT body: ErrTooLarge past MaxBodyBytes, ErrNotJSON when
// it isn't JSON, ErrBadEntry when its fields aren't valid.
func ParseBody(raw []byte) (*Body, error) {
	if len(raw) > MaxBodyBytes {
		return nil, ErrTooLarge
	}
	if !json.Valid(raw) {
		return nil, ErrNotJSON
	}
	var in struct {
		Kind, Meta, Ciphertext, Nonce, KeyVersion json.RawMessage
	}
	if json.Unmarshal(raw, &in) != nil {
		return nil, ErrBadEntry
	}
	var b Body
	var kv float64
	meta := bytes.TrimSpace(in.Meta)
	if json.Unmarshal(in.Kind, &b.Kind) != nil || json.Unmarshal(in.Ciphertext, &b.Ciphertext) != nil ||
		json.Unmarshal(in.Nonce, &b.Nonce) != nil || json.Unmarshal(in.KeyVersion, &kv) != nil ||
		len(meta) == 0 || meta[0] != '{' || json.Unmarshal(meta, &b.Meta) != nil {
		return nil, ErrBadEntry
	}
	if n := jsLen(b.Kind); n < 1 || n > 16 || b.Ciphertext == "" {
		return nil, ErrBadEntry
	}
	if n := jsLen(b.Nonce); n < 1 || n > 64 {
		return nil, ErrBadEntry
	}
	if kv != math.Trunc(kv) || kv < 1 || kv > 1_000_000 {
		return nil, ErrBadEntry
	}
	b.KeyVersion = int(kv)
	// A link opens from the extension's popup: a scheme other than http(s)
	// is refused; a bare host is fine.
	if u, ok := b.Meta["url"].(string); ok && strings.Contains(u, "://") && !httpURL.MatchString(u) {
		return nil, ErrBadEntry
	}
	return &b, nil
}

// metaJSON is meta as JSON, without HTML escapes, as JavaScript writes it.
func metaJSON(m map[string]any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(m)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// size is the bytes of the entry as JSON, checked against MaxEntryBytes.
func (b *Body) size(meta []byte) int {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(struct {
		Kind       string          `json:"kind"`
		Meta       json.RawMessage `json:"meta"`
		Ciphertext string          `json:"ciphertext"`
		Nonce      string          `json:"nonce"`
		KeyVersion int             `json:"keyVersion"`
	}{b.Kind, meta, b.Ciphertext, b.Nonce, b.KeyVersion})
	return buf.Len() - 1
}

// metaVersion marks meta sealed with the vault key (P108).
const metaVersion = 2

func sealed(m map[string]any) bool { v, ok := m["v"].(float64); return ok && v == metaVersion }

// checkSealed: only v, enc {c, n} and a plain folderId.
func checkSealed(m map[string]any) bool {
	for k := range m {
		if k != "v" && k != "enc" && k != "folderId" {
			return false
		}
	}
	enc, ok := m["enc"].(map[string]any)
	if !ok || len(enc) != 2 {
		return false
	}
	c, ok1 := enc["c"].(string)
	n, ok2 := enc["n"].(string)
	if !ok1 || !ok2 || c == "" || n == "" || jsLen(n) > 64 {
		return false
	}
	if f, has := m["folderId"]; has {
		id, ok := f.(string)
		if !ok || id == "" || jsLen(id) > 64 {
			return false
		}
	}
	return true
}

// checkMeta: sealed meta keeps its shape; a folder's plain meta is empty;
// any other kind needs a name. A passkey has no other check here.
func checkMeta(kind string, m map[string]any) error {
	if sealed(m) {
		if !checkSealed(m) {
			return refuse(400, "that sealed meta isn't valid")
		}
		return nil
	}
	if kind == "folder" {
		if len(m) > 0 {
			return refuse(400, "a folder's meta must be empty")
		}
		return nil
	}
	name, _ := m["name"].(string)
	if name = strings.TrimSpace(name); name == "" || jsLen(name) > 120 {
		return refuse(400, "an entry needs a name of at most 120 characters")
	}
	return nil
}

// PutOpts is one PUT /api/vault/entries/{id}.
type PutOpts struct {
	ActorID, ID, IfMatch, IfNoneMatch, IP string
	Owner                                 Owner
	Body                                  *Body

	// CheckKind refuses a kind this server doesn't sync now; nil lets any in.
	CheckKind func(kind string) error
}

// PutResult is a written entry, or a conflict: Reason and Current.
type PutResult struct {
	OK        bool
	ID        string
	Version   int
	UpdatedAt string
	Reason    string
	Current   *Entry
}

func conflict(reason string, cur *row) *PutResult {
	out := &PutResult{Reason: reason}
	if cur != nil {
		out.Current = cur.view()
	}
	return out
}

// Put creates an entry with `If-None-Match: *` or updates it with
// `If-Match: <version>` (API-VAULT-ENTRY-PUT, AC2). The caller has Access.
func (s *Service) Put(ctx context.Context, o PutOpts) (*PutResult, error) {
	if !entryIDRE.MatchString(o.ID) {
		return nil, errEntryID
	}
	if o.CheckKind != nil {
		if err := o.CheckKind(o.Body.Kind); err != nil {
			return nil, err
		}
	}
	if err := checkMeta(o.Body.Kind, o.Body.Meta); err != nil {
		return nil, err
	}
	meta := metaJSON(o.Body.Meta)
	if o.Body.size(meta) > MaxEntryBytes {
		return nil, refuse(413, "that entry is too large")
	}
	if folder, ok := o.Body.Meta["folderId"].(string); ok && sealed(o.Body.Meta) {
		var n int
		if err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT count(*) FROM vault_entry
WHERE id = ? AND owner_kind = ? AND owner_id = ? AND kind = 'folder' AND deleted_at IS NULL`), folder, o.Owner.Kind, o.Owner.ID).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, refuse(400, "that folder isn't in this vault")
		}
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	cur, err := s.load(ctx, tx, o.ID)
	if err != nil {
		return nil, err
	}
	now := store.Stamp(s.clock())
	b := o.Body
	if cur == nil {
		if o.IfNoneMatch != "*" {
			return conflict(reasonNotThere, nil), nil
		}
		res, err := tx.ExecContext(ctx, s.q(`INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce, key_version, version, updated_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?) ON CONFLICT (id) DO NOTHING`),
			o.ID, o.Owner.Kind, o.Owner.ID, b.Kind, string(meta), b.Ciphertext, b.Nonce, b.KeyVersion, o.ActorID, now, now)
		if err != nil {
			return nil, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			// Another client made it first. Only a row of this vault goes back.
			cur, _ = s.load(ctx, s.st.DB, o.ID)
			if cur != nil && (cur.ownerKind != o.Owner.Kind || cur.ownerID != o.Owner.ID) {
				return nil, errOtherVault
			}
			return conflict(reasonChanged, cur), nil
		}
		if err := s.audit(ctx, tx, o.Owner, o.ActorID, "entry.create", o.ID, o.IP, now); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return &PutResult{OK: true, ID: o.ID, Version: 1, UpdatedAt: now}, nil
	}
	if cur.ownerKind != o.Owner.Kind || cur.ownerID != o.Owner.ID {
		return nil, errOtherVault
	}
	if cur.deletedAt != "" {
		return conflict(reasonDeleted, cur), nil
	}
	// The stored kind too: changing the kind is no way to write a refused one.
	if o.CheckKind != nil {
		if err := o.CheckKind(cur.Kind); err != nil {
			return nil, err
		}
	}
	if o.IfMatch != strconv.Itoa(cur.Version) {
		// A retried write (sent, answer lost, sent again) is the same write,
		// not a conflict: the sealed payload matches.
		if cur.Kind == b.Kind && cur.ciphertext == b.Ciphertext && cur.nonce == b.Nonce && cur.KeyVersion == b.KeyVersion {
			return &PutResult{OK: true, ID: o.ID, Version: cur.Version, UpdatedAt: cur.UpdatedAt}, nil
		}
		return conflict(reasonChanged, cur), nil
	}
	res, err := tx.ExecContext(ctx, s.q(`UPDATE vault_entry SET kind = ?, meta = ?, ciphertext = ?, nonce = ?, key_version = ?, version = ?, updated_by = ?, updated_at = ?
WHERE id = ? AND version = ? AND deleted_at IS NULL`),
		b.Kind, string(meta), b.Ciphertext, b.Nonce, b.KeyVersion, cur.Version+1, o.ActorID, now, o.ID, cur.Version)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		cur, _ = s.load(ctx, s.st.DB, o.ID)
		return conflict(reasonChanged, cur), nil
	}
	if err := s.audit(ctx, tx, o.Owner, o.ActorID, "entry.update", o.ID, o.IP, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &PutResult{OK: true, ID: o.ID, Version: cur.Version + 1, UpdatedAt: now}, nil
}

// Delete moves an entry to the trash: a tombstone one version on. Deleting
// it again is fine (API-VAULT-ENTRY-DELETE, AC3).
func (s *Service) Delete(ctx context.Context, actorID string, o Owner, id, ip string) error {
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cur, err := s.load(ctx, tx, id)
	if err != nil {
		return err
	}
	if cur == nil {
		return errNoEntry
	}
	if cur.ownerKind != o.Kind || cur.ownerID != o.ID {
		return errOtherVault
	}
	if cur.deletedAt != "" {
		return nil
	}
	now := store.Stamp(s.clock())
	if _, err := tx.ExecContext(ctx, s.q(`UPDATE vault_entry SET deleted_at = ?, updated_at = ?, version = version + 1, updated_by = ? WHERE id = ? AND deleted_at IS NULL`),
		now, now, actorID, id); err != nil {
		return err
	}
	if err := s.audit(ctx, tx, o, actorID, "entry.delete", id, ip, now); err != nil {
		return err
	}
	return tx.Commit()
}

// trashed is the row of id in o's trash.
func (s *Service) trashed(ctx context.Context, db querier, o Owner, id string) (*row, error) {
	cur, err := s.load(ctx, db, id)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, errNoEntry
	}
	if cur.ownerKind != o.Kind || cur.ownerID != o.ID {
		return nil, errOtherVault
	}
	if cur.deletedAt == "" {
		return nil, errNotTrashed
	}
	return cur, nil
}

// Purge deletes an entry of the trash for good (`?purge=1`, AC3).
func (s *Service) Purge(ctx context.Context, actorID string, o Owner, id, ip string) error {
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := s.trashed(ctx, tx, o, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, s.q(`DELETE FROM vault_entry WHERE id = ? AND deleted_at IS NOT NULL`), id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errNotTrashed
	}
	if err := s.audit(ctx, tx, o, actorID, "entry.purge", id, ip, store.Stamp(s.clock())); err != nil {
		return err
	}
	return tx.Commit()
}

// Restore brings an entry back from the trash, one version on, and returns
// it with its ciphertext (API-VAULT-ENTRY-RESTORE, AC4).
func (s *Service) Restore(ctx context.Context, actorID string, o Owner, id, ip string) (*Entry, error) {
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	cur, err := s.trashed(ctx, tx, o, id)
	if err != nil {
		return nil, err
	}
	if cur.deletedAt <= store.Stamp(s.clock().Add(-TrashTTL)) {
		return nil, errPurged
	}
	now := store.Stamp(s.clock())
	res, err := tx.ExecContext(ctx, s.q(`UPDATE vault_entry SET deleted_at = NULL, updated_at = ?, version = ?, updated_by = ? WHERE id = ? AND version = ? AND deleted_at IS NOT NULL`),
		now, cur.Version+1, actorID, id, cur.Version)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return nil, errChanged
	}
	if err := s.audit(ctx, tx, o, actorID, "entry.restore", id, ip, now); err != nil {
		return nil, err
	}
	back, err := s.load(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return back.view(), nil
}

// Trashed is one entry of the trash: never a ciphertext. Its meta was sealed
// at Version - 1 (P108): the delete moved the version on.
type Trashed struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"`
	Meta       json.RawMessage `json:"meta"`
	Version    int             `json:"version"`
	KeyVersion int             `json:"keyVersion"`
	DeletedAt  string          `json:"deletedAt"`
}

// TrashPage is a page of the trash.
type TrashPage struct {
	Entries    []Trashed `json:"entries"`
	NextCursor *string   `json:"nextCursor"`
}

// Trash lists o's trash of the last TrashTTL, newest first, Page at a time,
// before the cursor (API-VAULT-TRASH, AC5).
func (s *Service) Trash(ctx context.Context, o Owner, before *Cursor) (*TrashPage, error) {
	query := `SELECT ` + entryColumns + ` FROM vault_entry WHERE owner_kind = ? AND owner_id = ? AND deleted_at IS NOT NULL AND deleted_at > ?`
	args := []any{o.Kind, o.ID, store.Stamp(s.clock().Add(-TrashTTL))}
	if before != nil {
		at := store.Stamp(before.At)
		query += ` AND (deleted_at < ? OR (deleted_at = ? AND id < ?))`
		args = append(args, at, at, before.ID)
	}
	rows, err := s.st.DB.QueryContext(ctx, s.q(query+` ORDER BY deleted_at DESC, id DESC LIMIT ?`), append(args, Page+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &TrashPage{Entries: []Trashed{}}
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out.Entries = append(out.Entries, Trashed{ID: r.ID, Kind: r.Kind, Meta: r.Meta, Version: r.Version, KeyVersion: r.KeyVersion, DeletedAt: r.deletedAt})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out.Entries) > Page {
		out.Entries = out.Entries[:Page]
		last := out.Entries[Page-1]
		out.NextCursor = cursorAt(last.DeletedAt, last.ID)
	}
	return out, nil
}
