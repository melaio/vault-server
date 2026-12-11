// SPDX-License-Identifier: AGPL-3.0-only

// Package vault syncs vault entries (US-SH1.4.1) as melaio.com does. An entry
// travels as a client sealed it: meta for lists (plain, or sealed with the
// vault key), ciphertext and nonce for its secrets. The server never has a
// key. A personal vault belongs to one account; a team vault is readable by
// the team's members and writable by its admins and owners.
package vault

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

const (
	// MaxEntryBytes bounds an entry as JSON (kind, meta, ciphertext, nonce,
	// keyVersion).
	MaxEntryBytes = 1_000_000
	// MaxBodyBytes bounds the body of a request.
	MaxBodyBytes = 1_200_000
	// TrashTTL is how long a deleted entry stays in the trash.
	TrashTTL = 30 * 24 * time.Hour
	// Page is the number of entries a page of changes or trash holds.
	Page = 200
)

// Error is a refusal; Msg is the message clients get, Code the optional
// `code` of the body.
type Error struct {
	Status    int
	Msg, Code string
}

func (e *Error) Error() string { return e.Msg }

func refuse(status int, msg string) error { return &Error{Status: status, Msg: msg} }

var (
	ErrTooLarge  = refuse(413, "that request is too large")
	ErrNotJSON   = refuse(400, "that request isn't JSON")
	ErrBadEntry  = refuse(400, "that entry isn't valid")
	ErrBadCursor = refuse(400, "that cursor isn't valid")
	// ErrForbidden answers a team member who writes, as melaio.com's authz.
	ErrForbidden error = &Error{Status: 403, Msg: "you don't have access to that", Code: "forbidden"}

	errNoTeam      = refuse(403, "you don't have access to that team")
	errNotTrashed  = refuse(409, "that entry isn't in the trash")
	errNoEntry     = refuse(404, "that entry doesn't exist")
	errOtherVault  = refuse(403, "that entry belongs to another vault")
	errEntryID     = refuse(400, "that entry id isn't valid")
	errPurged      = refuse(404, "that entry was purged")
	errChanged     = refuse(409, "someone else changed this entry")
	reasonDeleted  = "that entry was deleted"
	reasonChanged  = "someone else changed this entry"
	reasonNotThere = "this entry doesn't exist yet"
)

var (
	entryIDRE = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	uuidRE    = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// Service reads and writes vault entries.
type Service struct {
	st  *store.Store
	now func() time.Time
}

// New returns the Service over st.
func New(st *store.Store) *Service { return &Service{st: st, now: time.Now} }

func (s *Service) q(query string) string { return s.st.Rebind(query) }

// clock is now at the millisecond the database keeps.
func (s *Service) clock() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// newID is a random UUID (v4): ids are uuid columns on Postgres.
func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Owner is whose vault: kind "user" (personal) or "team".
type Owner struct{ Kind, ID string }

// Query is what OwnerFrom reads from a request's query.
type Query interface {
	Has(key string) bool
	Get(key string) string
}

// OwnerFrom reads `?scope=personal` (the default) or `?scope=team&teamId=…`
// (AC6). Organizations aren't supported on this server.
func OwnerFrom(userID string, q Query) (Owner, error) {
	scope := "personal"
	if q.Has("scope") {
		scope = q.Get("scope")
	}
	switch scope {
	case "personal":
		return Owner{"user", userID}, nil
	case "team":
		id := strings.TrimSpace(q.Get("teamId"))
		if id == "" {
			return Owner{}, refuse(400, "teamId is required for a team vault")
		}
		return Owner{"team", id}, nil
	case "org":
		return Owner{}, refuse(400, "organizations aren't supported on this server")
	}
	return Owner{}, refuse(400, "scope is personal, team or org")
}

// Access checks that userID may read the vault of o, or write it when write
// is set, and makes the vault's row the first time the scope is used. A team
// vault is read by its members and written by its admins and owners.
func (s *Service) Access(ctx context.Context, userID string, o Owner, write bool) error {
	keyVersion, role := 1, "owner"
	if o.Kind == "team" {
		if !uuidRE.MatchString(o.ID) {
			return errNoTeam
		}
		err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT m.role, t.key_version FROM team_member m JOIN team t ON t.id = m.team_id
WHERE m.team_id = ? AND m.user_id = ? AND t.deleted_at IS NULL`), o.ID, userID).Scan(&role, &keyVersion)
		if errors.Is(err, sql.ErrNoRows) {
			return errNoTeam
		}
		if err != nil {
			return err
		}
	} else if o.ID != userID {
		return refuse(403, "that vault isn't yours")
	}
	now := store.Stamp(s.clock())
	if _, err := s.st.DB.ExecContext(ctx, s.q(`INSERT INTO vault (id, owner_kind, owner_id, key_version, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (owner_kind, owner_id) DO NOTHING`), newID(), o.Kind, o.ID, keyVersion, userID, now, now); err != nil {
		return err
	}
	if write && role != "admin" && role != "owner" {
		return ErrForbidden
	}
	return nil
}

// Cursor is a position in a list: a time and an entry id.
type Cursor struct {
	At time.Time
	ID string
}

// DecodeCursor reads `<ms>|<id>`; "" is no cursor.
func DecodeCursor(v string) (*Cursor, error) {
	if v == "" {
		return nil, nil
	}
	cut := strings.IndexByte(v, '|')
	if cut <= 0 || cut == len(v)-1 {
		return nil, ErrBadCursor
	}
	ms, err := strconv.ParseInt(strings.TrimSpace(v[:cut]), 10, 64)
	if err != nil {
		return nil, ErrBadCursor
	}
	// A JavaScript Date holds ±8.64e15 ms; keep inside the years the
	// database's text times sort in.
	const maxMS = 253402300799999 // 9999-12-31T23:59:59.999Z
	const minMS = -62135596800000 // 0001-01-01T00:00:00.000Z
	if ms > 8_640_000_000_000_000 || ms < -8_640_000_000_000_000 {
		return nil, ErrBadCursor
	}
	ms = min(max(ms, minMS), maxMS)
	return &Cursor{At: time.UnixMilli(ms).UTC(), ID: v[cut+1:]}, nil
}

// Encode is the cursor as `<ms>|<id>`.
func (c Cursor) Encode() string { return strconv.FormatInt(c.At.UnixMilli(), 10) + "|" + c.ID }

func cursorAt(at, id string) *string {
	t, err := time.Parse(store.TimeLayout, at)
	if err != nil {
		return nil
	}
	v := Cursor{At: t, ID: id}.Encode()
	return &v
}

// audit writes one entry.* line of the vault's audit.
func (s *Service) audit(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, o Owner, actorID, action, entryID, ip, at string) error {
	var ipv any
	if ip != "" {
		if len(ip) > 64 {
			ip = ip[:64]
		}
		ipv = ip
	}
	_, err := db.ExecContext(ctx, s.q(`INSERT INTO vault_audit (id, owner_kind, owner_id, actor_id, action, entry_id, ip, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`),
		newID(), o.Kind, o.ID, actorID, action, entryID, ipv, at)
	return err
}
