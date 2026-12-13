// SPDX-License-Identifier: AGPL-3.0-only

package auth

// The admin's advanced account management: the filters and order of the list,
// one account's browsers, sessions and teams, ending sessions, deleting an
// account and the CSV export (API-ADMIN-USER, API-ADMIN-USER-DELETE,
// API-ADMIN-USER-SESSIONS-DELETE, API-ADMIN-USER-SESSION-DELETE,
// API-ADMIN-USERS-EXPORT).

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// MaxExport is the most accounts one export returns.
const MaxExport = 10000

// The expressions the list and the detail share.
const (
	devicesExpr = `(SELECT count(*) FROM vault_device d WHERE d.user_id = u.id AND d.revoked_at IS NULL)`
	teamsExpr   = `(SELECT count(*) FROM team_member m WHERE m.user_id = u.id)`
	lastIPExpr  = `COALESCE(
	(SELECT s.ip_address FROM session s WHERE s.user_id = u.id AND s.ip_address IS NOT NULL AND s.ip_address <> '' ORDER BY s.updated_at DESC LIMIT 1),
	(SELECT a.ip FROM vault_audit a WHERE a.actor_id = u.id AND a.ip IS NOT NULL AND a.ip <> '' ORDER BY a.at DESC LIMIT 1)
)`
)

// The errors of the advanced account management.
var (
	ErrBadDate      = errors.New("dates must be YYYY-MM-DD")
	ErrBadSort      = errors.New("sort must be email, name, created, lastSeen, devices or teams")
	ErrBadDir       = errors.New("order must be asc or desc")
	ErrDeleteSelf   = errors.New("you can't delete your own account")
	ErrNoSessionRow = errors.New("that session doesn't exist")
)

// AdminDevice is a browser of an account (API-ADMIN-USER).
type AdminDevice struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	Fingerprint string  `json:"fingerprint"`
	CreatedAt   string  `json:"createdAt"`
	LastUsedAt  *string `json:"lastUsedAt"`
	ApprovedAt  *string `json:"approvedAt"`
}

// AdminSession is a live session of an account (API-ADMIN-USER).
type AdminSession struct {
	ID        string `json:"id"`
	IP        string `json:"ip"`
	UserAgent string `json:"userAgent"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	ExpiresAt string `json:"expiresAt"`
}

// AdminTeamRef is a team an account belongs to (API-ADMIN-USER).
type AdminTeamRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// AdminUserDetail is one account with its browsers, sessions and teams
// (API-ADMIN-USER).
type AdminUserDetail struct {
	User     AdminUser      `json:"user"`
	Devices  []AdminDevice  `json:"devices"`
	Sessions []AdminSession `json:"sessions"`
	Teams    []AdminTeamRef `json:"teams"`
}

// userWhere builds the SQL of the list's filters.
func userWhere(uq UserQuery) ([]string, []any, error) {
	switch uq.Status {
	case "", StatusActive, StatusPending, StatusLocked:
	default:
		return nil, nil, ErrBadStatus
	}
	var where []string
	var args []any
	if uq.Status != "" {
		where = append(where, statusExpr+" = ?")
		args = append(args, uq.Status)
	}
	if q := strings.TrimSpace(uq.Q); q != "" {
		like := likePattern(q)
		where = append(where, `(lower(u.email) LIKE ? ESCAPE '\' OR lower(u.name) LIKE ? ESCAPE '\')`)
		args = append(args, like, like)
	}
	switch uq.Role {
	case "":
	case "admin":
		where = append(where, "u.role = ?")
		args = append(args, RoleAdmin)
	case "user":
		where = append(where, "u.role = ?")
		args = append(args, RoleUser)
	default:
		return nil, nil, ErrBadRole
	}
	if team := strings.TrimSpace(uq.Team); team != "" {
		where = append(where, `EXISTS (SELECT 1 FROM team_member tm WHERE tm.user_id = u.id AND tm.team_id = ?)`)
		args = append(args, team)
	}
	if uq.From != "" {
		at, err := dayStart(uq.From)
		if err != nil {
			return nil, nil, err
		}
		where = append(where, "u.created_at >= ?")
		args = append(args, at)
	}
	if uq.To != "" {
		at, err := dayEnd(uq.To)
		if err != nil {
			return nil, nil, err
		}
		where = append(where, "u.created_at < ?")
		args = append(args, at)
	}
	return where, args, nil
}

// orderBy is the ORDER BY of the list. Accounts with no last_seen_at come
// last in both directions, and the email breaks ties so pages stay stable.
func orderBy(sortKey, dir string) (string, error) {
	if sortKey == "" {
		sortKey = "email"
	}
	expr, ok := map[string]string{
		"email":    "u.email",
		"name":     "u.name",
		"created":  "u.created_at",
		"lastSeen": "u.last_seen_at",
		"devices":  devicesExpr,
		"teams":    teamsExpr,
	}[sortKey]
	if !ok {
		return "", ErrBadSort
	}
	switch dir {
	case "", "asc":
		dir = "ASC"
	case "desc":
		dir = "DESC"
	default:
		return "", ErrBadDir
	}
	if sortKey == "lastSeen" {
		return " ORDER BY (u.last_seen_at IS NULL) ASC, u.last_seen_at " + dir + ", u.email ASC", nil
	}
	return " ORDER BY " + expr + " " + dir + ", u.email ASC", nil
}

// dayStart is midnight UTC of a YYYY-MM-DD date.
func dayStart(day string) (string, error) {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return "", ErrBadDate
	}
	return store.Stamp(t), nil
}

// dayEnd is midnight UTC of the day after a YYYY-MM-DD date, so To includes
// that whole day.
func dayEnd(day string) (string, error) {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return "", ErrBadDate
	}
	return store.Stamp(t.AddDate(0, 0, 1)), nil
}

func encodeCursor(kind, value string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(kind + ":" + value))
}

// decodeCursor reads a Next from the page before: "e" carries the last email
// of an order by email, "o" the offset of any other order. A cursor from
// before the sort keys is an email.
func decodeCursor(c string) (kind, value string, err error) {
	if c == "" {
		return "", "", nil
	}
	b, decErr := base64.RawURLEncoding.DecodeString(c)
	if decErr != nil || len(b) == 0 {
		return "", "", ErrBadCursor
	}
	s := string(b)
	switch {
	case strings.HasPrefix(s, "e:"):
		if len(s) == 2 {
			return "", "", ErrBadCursor
		}
		return "e", s[2:], nil
	case strings.HasPrefix(s, "o:"):
		value := s[2:]
		if n, err := strconv.Atoi(value); err != nil || n < 0 {
			return "", "", ErrBadCursor
		}
		return "o", value, nil
	default:
		return "e", s, nil
	}
}

func (s *Service) userCount(ctx context.Context, where []string, args []any) (int, error) {
	query := `SELECT count(*) FROM "user" u`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	var n int
	err := s.st.DB.QueryRowContext(ctx, s.q(query), args...).Scan(&n)
	return n, err
}

func (s *Service) userExists(ctx context.Context, id string) error {
	var n int
	if err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT count(*) FROM "user" WHERE id = ?`), id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNoUser
	}
	return nil
}

// AdminUserByID is one account with its browsers, live sessions and teams
// (API-ADMIN-USER).
func (s *Service) AdminUserByID(ctx context.Context, id string) (*AdminUserDetail, error) {
	var u AdminUser
	var role string
	var created, seen, lastIP any
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT u.id, u.email, u.name, u.role, `+statusExpr+`, u.created_at, u.last_seen_at, `+
		devicesExpr+`, `+teamsExpr+`, `+lastIPExpr+` FROM "user" u WHERE u.id = ?`), id).
		Scan(&u.ID, &u.Email, &u.Name, &role, &u.Status, &created, &seen, &u.Devices, &u.Teams, &lastIP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoUser
	}
	if err != nil {
		return nil, err
	}
	u.Role, u.CreatedAt, u.LastIP = apiRole(role), store.TimeText(created), store.TimeText(lastIP)
	if seen != nil {
		t := store.TimeText(seen)
		u.LastSeenAt = &t
	}
	out := &AdminUserDetail{User: u, Devices: []AdminDevice{}, Sessions: []AdminSession{}, Teams: []AdminTeamRef{}}

	rows, err := s.st.DB.QueryContext(ctx, s.q(`SELECT id, name, kind, fingerprint, created_at, last_used_at, approved_at
FROM vault_device WHERE user_id = ? AND revoked_at IS NULL ORDER BY created_at, id`), id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d AdminDevice
		var createdAt, lastUsed, approved any
		if err := rows.Scan(&d.ID, &d.Name, &d.Kind, &d.Fingerprint, &createdAt, &lastUsed, &approved); err != nil {
			rows.Close()
			return nil, err
		}
		d.CreatedAt = store.TimeText(createdAt)
		if lastUsed != nil {
			t := store.TimeText(lastUsed)
			d.LastUsedAt = &t
		}
		if approved != nil {
			t := store.TimeText(approved)
			d.ApprovedAt = &t
		}
		out.Devices = append(out.Devices, d)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close() // before the next query: SQLite may have one connection

	rows, err = s.st.DB.QueryContext(ctx, s.q(`SELECT id, COALESCE(ip_address, ''), COALESCE(user_agent, ''), created_at, updated_at, expires_at
FROM session WHERE user_id = ? AND expires_at > ? ORDER BY updated_at DESC`), id, s.stamp(0))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var se AdminSession
		var created, updated, expires any
		if err := rows.Scan(&se.ID, &se.IP, &se.UserAgent, &created, &updated, &expires); err != nil {
			rows.Close()
			return nil, err
		}
		se.CreatedAt, se.UpdatedAt, se.ExpiresAt = store.TimeText(created), store.TimeText(updated), store.TimeText(expires)
		out.Sessions = append(out.Sessions, se)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	rows, err = s.st.DB.QueryContext(ctx, s.q(`SELECT t.id, t.name, m.role FROM team_member m JOIN team t ON t.id = m.team_id
WHERE m.user_id = ? AND t.deleted_at IS NULL ORDER BY lower(t.name), t.id`), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t AdminTeamRef
		if err := rows.Scan(&t.ID, &t.Name, &t.Role); err != nil {
			return nil, err
		}
		out.Teams = append(out.Teams, t)
	}
	return out, rows.Err()
}

// DeleteUser deletes an account and everything it owns (API-ADMIN-USER-DELETE).
// It refuses the caller's own account and the last admin. Personal vault rows
// have no foreign key to "user", so they are deleted first.
func (s *Service) DeleteUser(ctx context.Context, actorID, userID string) error {
	if actorID == userID {
		return ErrDeleteSelf
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.keepAnAdmin(ctx, tx, userID); err != nil {
		return err
	}
	for _, cleanup := range []string{
		`DELETE FROM vault_entry WHERE owner_kind = 'user' AND owner_id = ?`,
		`DELETE FROM vault WHERE owner_kind = 'user' AND owner_id = ?`,
		`DELETE FROM vault_audit WHERE owner_kind = 'user' AND owner_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, s.q(cleanup), userID); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, s.q(`DELETE FROM "user" WHERE id = ?`), userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNoUser
	}
	return tx.Commit()
}

// DeleteUserSessions ends every session of userID (API-ADMIN-USER-SESSIONS-DELETE).
func (s *Service) DeleteUserSessions(ctx context.Context, userID string) (int, error) {
	if err := s.userExists(ctx, userID); err != nil {
		return 0, err
	}
	res, err := s.st.DB.ExecContext(ctx, s.q(`DELETE FROM session WHERE user_id = ?`), userID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// DeleteUserSession ends one session of userID (API-ADMIN-USER-SESSION-DELETE).
func (s *Service) DeleteUserSession(ctx context.Context, userID, sessionID string) error {
	res, err := s.st.DB.ExecContext(ctx, s.q(`DELETE FROM session WHERE id = ? AND user_id = ?`), sessionID, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNoSessionRow
	}
	return nil
}

// ExportUsers returns every account the filters match, up to MaxExport, for
// the admin's CSV (API-ADMIN-USERS-EXPORT).
func (s *Service) ExportUsers(ctx context.Context, uq UserQuery) ([]AdminUser, error) {
	uq.Cursor = ""
	if uq.Limit <= 0 || uq.Limit > MaxExport {
		uq.Limit = MaxExport
	}
	page, err := s.AdminUsers(ctx, uq)
	if err != nil {
		return nil, err
	}
	return page.Users, nil
}
