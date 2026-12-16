// SPDX-License-Identifier: AGPL-3.0-only

package teams

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/melaio/vault-server/internal/store"
)

// US-SH1.5.1 AC1-AC4: making, renaming and deleting teams, their members and
// roles, as melaio.com's src/lib/teams.ts does.

// rank orders the roles as melaio.com does: member 1, admin 2, owner 3.
var rank = map[string]int{"member": 1, "admin": 2, "owner": 3}

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Error is a refusal clients read as {error}, as the vault's are. teams has
// its own: internal/pair imports teams, and vault imports pair.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

func refuse(status int, msg string) error { return &Error{Status: status, Msg: msg} }

var (
	errNoAccess  = refuse(403, "you don't have access to that team")
	errNotMember = refuse(404, "that person isn't in the team")
	errOneOwner  = refuse(409, "a team keeps at least one owner")
)

// db is the database or a transaction.
type db interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// now is the time at the millisecond the database keeps.
func now() string { return store.Stamp(time.Now().UTC().Truncate(time.Millisecond)) }

// newID is a random UUID (v4): team ids are uuid columns on Postgres.
func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// place is a member's role in a live team, with the team's key version.
type place struct {
	Role        string
	KeyVersion  int
	AutoConfirm bool
}

// requireMember answers errNoAccess unless userID is in the live team with
// min or a higher role.
func requireMember(ctx context.Context, st *store.Store, q db, teamID, userID, min string) (place, error) {
	var p place
	if !uuidRE.MatchString(teamID) {
		return p, errNoAccess
	}
	var auto int
	err := q.QueryRowContext(ctx, st.Rebind(`SELECT m.role, t.key_version, CASE WHEN t.auto_confirm THEN 1 ELSE 0 END
FROM team_member m JOIN team t ON t.id = m.team_id
WHERE m.team_id = ? AND m.user_id = ? AND t.deleted_at IS NULL`), teamID, userID).Scan(&p.Role, &p.KeyVersion, &auto)
	if errors.Is(err, sql.ErrNoRows) {
		return p, errNoAccess
	}
	if err != nil {
		return p, err
	}
	p.AutoConfirm = auto != 0
	if rank[p.Role] < rank[min] {
		return p, errNoAccess
	}
	return p, nil
}

// audit writes a line of the team's audit log.
func audit(ctx context.Context, st *store.Store, q db, teamID, actorID, action, target string) error {
	var t any
	if target != "" {
		t = target
	}
	_, err := q.ExecContext(ctx, st.Rebind(`INSERT INTO team_audit (id, team_id, actor_id, action, target, at) VALUES (?, ?, ?, ?, ?, ?)`),
		newID(), teamID, actorID, action, t, now())
	return err
}

func count(ctx context.Context, st *store.Store, q db, query string, args ...any) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, st.Rebind(query), args...).Scan(&n)
	return n, err
}

func opt(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

// cleanName trims a team's name and folds its spaces: 2 to 80 characters.
func cleanName(value string) (string, error) {
	name := strings.Join(strings.Fields(value), " ")
	switch n := utf8.RuneCountInString(name); {
	case n < 2:
		return "", refuse(400, "a team needs a name of at least 2 characters")
	case n > 80:
		return "", refuse(400, "a team name is at most 80 characters")
	}
	return name, nil
}

// slugFor is the name in lowercase ASCII and dashes, at most 48 characters,
// with a random end so it stays unique.
func slugFor(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if r == 'đ' {
			r = 'd'
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	base := b.String()
	if len(base) > 48 {
		base = base[:48]
	}
	if base = strings.Trim(base, "-"); base == "" {
		base = "team"
	}
	return base + "-" + newID()[:6]
}

// Created is a team just made (API-TEAM-CREATE).
type Created struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	Role      string `json:"role"`
	CreatedAt string `json:"createdAt"`
	Members   int    `json:"members"`
}

// Create makes a team whose owner is userID (AC1).
func Create(ctx context.Context, st *store.Store, userID, value string) (*Created, error) {
	allowed, err := CanCreate(ctx, st, userID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, refuse(403, "an admin hasn't allowed this account to create teams")
	}
	name, err := cleanName(value)
	if err != nil {
		return nil, err
	}
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t := &Created{ID: newID(), Name: name, Slug: slugFor(name), Role: "owner", CreatedAt: now(), Members: 1}
	// A new team auto-confirms the people it invited (P127); the column's default
	// stays false, so teams made before keep their flag.
	if _, err := tx.ExecContext(ctx, st.Rebind(`INSERT INTO team (id, name, slug, auto_confirm, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`),
		t.ID, t.Name, t.Slug, true, userID, t.CreatedAt, t.CreatedAt); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, st.Rebind(`INSERT INTO team_member (team_id, user_id, role, created_at) VALUES (?, ?, 'owner', ?)`),
		t.ID, userID, t.CreatedAt); err != nil {
		return nil, err
	}
	if err := audit(ctx, st, tx, t.ID, userID, "team.create", ""); err != nil {
		return nil, err
	}
	return t, tx.Commit()
}

// Rename renames a team, for admins and owners (AC2).
func Rename(ctx context.Context, st *store.Store, actorID, teamID, value string) (map[string]string, error) {
	if _, err := requireMember(ctx, st, st.DB, teamID, actorID, "admin"); err != nil {
		return nil, err
	}
	name, err := cleanName(value)
	if err != nil {
		return nil, err
	}
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, st.Rebind(`UPDATE team SET name = ?, updated_at = ? WHERE id = ?`), name, now(), teamID); err != nil {
		return nil, err
	}
	var slug string
	if err := tx.QueryRowContext(ctx, st.Rebind(`SELECT slug FROM team WHERE id = ?`), teamID).Scan(&slug); err != nil {
		return nil, err
	}
	if err := audit(ctx, st, tx, teamID, actorID, "team.rename", name); err != nil {
		return nil, err
	}
	return map[string]string{"id": teamID, "name": name, "slug": slug}, tx.Commit()
}

// Delete deletes a team softly, for its owners (AC2).
func Delete(ctx context.Context, st *store.Store, actorID, teamID string) error {
	if _, err := requireMember(ctx, st, st.DB, teamID, actorID, "owner"); err != nil {
		return err
	}
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	at := now()
	if _, err := tx.ExecContext(ctx, st.Rebind(`UPDATE team SET deleted_at = ?, updated_at = ? WHERE id = ?`), at, at, teamID); err != nil {
		return err
	}
	if err := audit(ctx, st, tx, teamID, actorID, "team.delete", ""); err != nil {
		return err
	}
	return tx.Commit()
}

// Member is a member as API-TEAM-MEMBERS lists them (AC3): signingKey comes
// from the member's keyring, endorsement from their role; both are null when
// there is none.
type Member struct {
	UserID      string  `json:"userId"`
	Role        string  `json:"role"`
	JoinedAt    string  `json:"joinedAt"`
	Name        string  `json:"name"`
	Email       string  `json:"email"`
	SigningKey  *string `json:"signingKey"`
	Endorsement *string `json:"endorsement"`
}

// Members lists a team's members, oldest first, for any member (AC3).
func Members(ctx context.Context, st *store.Store, actorID, teamID string) ([]Member, error) {
	if _, err := requireMember(ctx, st, st.DB, teamID, actorID, "member"); err != nil {
		return nil, err
	}
	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT m.user_id, m.role, m.created_at, u.name, u.email, k.signing_key, m.endorsement
FROM team_member m JOIN "user" u ON u.id = m.user_id LEFT JOIN vault_keyring k ON k.user_id = m.user_id
WHERE m.team_id = ? ORDER BY m.created_at, m.user_id`), teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		var joined any
		var signing, endorsement sql.NullString
		if err := rows.Scan(&m.UserID, &m.Role, &joined, &m.Name, &m.Email, &signing, &endorsement); err != nil {
			return nil, err
		}
		m.JoinedAt, m.SigningKey, m.Endorsement = store.TimeText(joined), opt(signing), opt(endorsement)
		out = append(out, m)
	}
	return out, rows.Err()
}

// Signer is an admin or owner as API-VAULT-TEAM-SIGNERS lists them (P114,
// US-P114.3.2): the signing key of their keyring and the endorsement written
// when they were made admin, null when there is none. The server never checks
// them: a member's client does, to know who signed a team key.
type Signer struct {
	UserID      string  `json:"userId"`
	Role        string  `json:"role"`
	SigningKey  *string `json:"signingKey"`
	Endorsement *string `json:"endorsement"`
}

// SignerList is the body of API-VAULT-TEAM-SIGNERS.
type SignerList struct {
	TeamID  string   `json:"teamId"`
	Signers []Signer `json:"signers"`
}

// Signers lists a team's admins and owners, oldest first, for any member.
func Signers(ctx context.Context, st *store.Store, actorID, teamID string) (*SignerList, error) {
	if _, err := requireMember(ctx, st, st.DB, teamID, actorID, "member"); err != nil {
		return nil, err
	}
	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT m.user_id, m.role, k.signing_key, m.endorsement
FROM team_member m LEFT JOIN vault_keyring k ON k.user_id = m.user_id
WHERE m.team_id = ? AND m.role IN ('admin', 'owner') ORDER BY m.created_at, m.user_id`), teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &SignerList{TeamID: teamID, Signers: []Signer{}}
	for rows.Next() {
		var s Signer
		var signing, endorsement sql.NullString
		if err := rows.Scan(&s.UserID, &s.Role, &signing, &endorsement); err != nil {
			return nil, err
		}
		s.SigningKey, s.Endorsement = opt(signing), opt(endorsement)
		out.Signers = append(out.Signers, s)
	}
	return out, rows.Err()
}

// endorsementOK: base64 of exactly 64 bytes (an Ed25519 signature). The
// server never checks it.
func endorsementOK(v string) bool {
	if len(v) > 128 {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(v)
	return err == nil && len(b) == 64
}

// ChangeRole sets a member's role, for owners only; a team keeps at least
// one owner (AC3). An admin or an owner keeps the endorsement sent with the
// role; a member has none.
func ChangeRole(ctx context.Context, st *store.Store, actorID, teamID, targetID, role string, endorsement *string) (map[string]string, error) {
	if _, err := requireMember(ctx, st, st.DB, teamID, actorID, "owner"); err != nil {
		return nil, err
	}
	if rank[role] == 0 {
		return nil, refuse(400, "unknown role")
	}
	if endorsement != nil && !endorsementOK(*endorsement) {
		return nil, refuse(400, "that endorsement isn't valid")
	}
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var current string
	err = tx.QueryRowContext(ctx, st.Rebind(`SELECT role FROM team_member WHERE team_id = ? AND user_id = ?`), teamID, targetID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotMember
	}
	if err != nil {
		return nil, err
	}
	if current == "owner" && role != "owner" {
		owners, err := count(ctx, st, tx, `SELECT count(*) FROM team_member WHERE team_id = ? AND role = 'owner'`, teamID)
		if err != nil {
			return nil, err
		}
		if owners <= 1 {
			return nil, errOneOwner
		}
	}
	if role == "member" {
		_, err = tx.ExecContext(ctx, st.Rebind(`UPDATE team_member SET role = ?, endorsement = NULL WHERE team_id = ? AND user_id = ?`), role, teamID, targetID)
	} else {
		var e any
		if endorsement != nil {
			e = *endorsement
		}
		_, err = tx.ExecContext(ctx, st.Rebind(`UPDATE team_member SET role = ?, endorsement = COALESCE(?, endorsement) WHERE team_id = ? AND user_id = ?`), role, e, teamID, targetID)
	}
	if err != nil {
		return nil, err
	}
	if current != role {
		if err := audit(ctx, st, tx, teamID, actorID, "member.role", targetID); err != nil {
			return nil, err
		}
	}
	return map[string]string{"userId": targetID, "role": role}, tx.Commit()
}

// drop takes userID out of the team with every team key wrapped for them or
// their browsers; bump moves the team to a new key version (AC4), which
// vault.key_version follows only when someone rotates.
func drop(ctx context.Context, st *store.Store, q db, teamID, userID string, bump bool) error {
	for _, query := range []string{
		`DELETE FROM team_member WHERE team_id = ? AND user_id = ?`,
		`DELETE FROM vault_member_key WHERE owner_kind = 'team' AND owner_id = ? AND user_id = ?`,
		`DELETE FROM vault_device_key WHERE owner_kind = 'team' AND owner_id = ? AND device_id IN (SELECT id FROM vault_device WHERE user_id = ?)`,
	} {
		if _, err := q.ExecContext(ctx, st.Rebind(query), teamID, userID); err != nil {
			return err
		}
	}
	if !bump {
		return nil
	}
	_, err := q.ExecContext(ctx, st.Rebind(`UPDATE team SET key_version = key_version + 1, updated_at = ? WHERE id = ?`), now(), teamID)
	return err
}

// Leave takes userID out of a team (AC4). The last owner leaves only a team
// with nobody else in it, which goes with them.
func Leave(ctx context.Context, st *store.Store, userID, teamID string) error {
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := requireMember(ctx, st, tx, teamID, userID, "member")
	if err != nil {
		return err
	}
	if p.Role == "owner" {
		owners, err := count(ctx, st, tx, `SELECT count(*) FROM team_member WHERE team_id = ? AND role = 'owner'`, teamID)
		if err != nil {
			return err
		}
		if owners <= 1 {
			others, err := count(ctx, st, tx, `SELECT count(*) FROM team_member WHERE team_id = ? AND user_id <> ?`, teamID, userID)
			if err != nil {
				return err
			}
			if others > 0 {
				return refuse(409, "make someone else owner before you leave")
			}
			at := now()
			if _, err := tx.ExecContext(ctx, st.Rebind(`UPDATE team SET deleted_at = ?, updated_at = ? WHERE id = ?`), at, at, teamID); err != nil {
				return err
			}
			if err := drop(ctx, st, tx, teamID, userID, false); err != nil {
				return err
			}
			if err := audit(ctx, st, tx, teamID, userID, "team.delete", ""); err != nil {
				return err
			}
			return tx.Commit()
		}
	}
	if err := drop(ctx, st, tx, teamID, userID, true); err != nil {
		return err
	}
	if err := audit(ctx, st, tx, teamID, userID, "member.leave", ""); err != nil {
		return err
	}
	return tx.Commit()
}

// Remove takes someone out of a team, for admins and owners above them (AC4);
// removing yourself is leaving.
func Remove(ctx context.Context, st *store.Store, actorID, teamID, targetID string) error {
	if targetID == actorID {
		return Leave(ctx, st, actorID, teamID)
	}
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	me, err := requireMember(ctx, st, tx, teamID, actorID, "admin")
	if err != nil {
		return err
	}
	var role string
	err = tx.QueryRowContext(ctx, st.Rebind(`SELECT role FROM team_member WHERE team_id = ? AND user_id = ?`), teamID, targetID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return errNotMember
	}
	if err != nil {
		return err
	}
	if rank[me.Role] <= rank[role] {
		return refuse(403, "you can't remove someone at your level")
	}
	if err := drop(ctx, st, tx, teamID, targetID, true); err != nil {
		return err
	}
	if err := audit(ctx, st, tx, teamID, actorID, "member.remove", targetID); err != nil {
		return err
	}
	return tx.Commit()
}
