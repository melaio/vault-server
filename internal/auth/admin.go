// SPDX-License-Identifier: AGPL-3.0-only

package auth

// The admin's account management (US-SH3.2.1, US-SH3.3.2): the account list,
// roles, sign-ups waiting for approval and invite links.

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// The statuses of an account in the admin's list (US-SH3.2.1 AC1).
const (
	StatusActive  = "active"
	StatusPending = "pending"
	StatusLocked  = "locked"

	// UsersPage is how many accounts one page of AdminUsers holds at most.
	UsersPage = 50
	// lastSeenEvery: an account's last_seen_at is written at most this often.
	lastSeenEvery = 5 * time.Minute
)

// The errors of the admin's account management.
var (
	ErrLastAdmin    = errors.New("the server needs at least one admin")
	ErrNotPending   = errors.New("only a pending sign-up can be rejected")
	ErrNotWaiting   = errors.New("this account isn't waiting for approval")
	ErrApproveFirst = errors.New("approve this account first")
	ErrBadRole      = errors.New("role must be admin or user")
	ErrBadStatus    = errors.New("status must be active, pending or locked")
	ErrBadCursor    = errors.New("that cursor isn't valid")
	ErrNoInvite     = errors.New("that invite link doesn't exist or was already used")
)

const statusExpr = `CASE WHEN u.pending_at IS NOT NULL THEN 'pending' WHEN u.disabled_at IS NOT NULL THEN 'locked' ELSE 'active' END`

// AdminUser is an account in the admin's list (API-ADMIN-USERS).
type AdminUser struct {
	ID         string  `json:"id"`
	Email      string  `json:"email"`
	Name       string  `json:"name"`
	Role       string  `json:"role"` // "admin" or "user"
	Status     string  `json:"status"`
	CreatedAt  string  `json:"createdAt"`
	LastSeenAt *string `json:"lastSeenAt"`
	LastIP     string  `json:"lastIp,omitempty"`
	Devices    int     `json:"devices"`
	Teams      int     `json:"teams"`
}

// UserQuery filters the admin's list: Status is "" or a Status*, Q a part of
// the email or name, Cursor the Next of the page before. Role is "", "admin"
// or "user"; Team an account that belongs to it; From and To bound created_at
// (YYYY-MM-DD); Sort is email, name, created, lastSeen, devices or teams, Dir
// asc or desc; Limit 0 is UsersPage.
type UserQuery struct {
	Status, Q, Cursor string
	Role, Team        string
	From, To          string
	Sort, Dir         string
	Limit             int
}

// UserPage is one page of the admin's list and how many accounts match it.
type UserPage struct {
	Users  []AdminUser    `json:"users"`
	Next   string         `json:"next,omitempty"`
	Total  int            `json:"total"`
	Counts map[string]int `json:"counts"`
}

// InviteRow is a live invite link in the admin's list (API-ADMIN-INVITES).
type InviteRow struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	ExpiresAt string `json:"expiresAt"`
	CreatedAt string `json:"createdAt"`
}

func apiRole(role string) string {
	if role == RoleAdmin {
		return "admin"
	}
	return "user"
}

// likePattern is q as a LIKE pattern that matches it anywhere, with \ as the
// escape character.
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(strings.ToLower(q)) + "%"
}

// AdminUsers lists the accounts for the admin (US-SH3.2.1 AC1), filtered and
// ordered as uq asks. The default order, by email, pages with the last email
// shown; every other order pages with an offset.
func (s *Service) AdminUsers(ctx context.Context, uq UserQuery) (*UserPage, error) {
	where, args, err := userWhere(uq)
	if err != nil {
		return nil, err
	}
	order, err := orderBy(uq.Sort, uq.Dir)
	if err != nil {
		return nil, err
	}
	limit := uq.Limit
	if limit <= 0 {
		limit = UsersPage
	}
	if limit > MaxExport {
		limit = MaxExport
	}
	kind, value, err := decodeCursor(uq.Cursor)
	if err != nil {
		return nil, err
	}
	pageWhere := append([]string{}, where...)
	pageArgs := append([]any{}, args...)
	offset := 0
	switch kind {
	case "e":
		pageWhere = append([]string{"u.email > ?"}, pageWhere...)
		pageArgs = append([]any{value}, pageArgs...)
	case "o":
		offset, _ = strconv.Atoi(value) // decodeCursor checked it
	}
	query := `SELECT u.id, u.email, u.name, u.role, ` + statusExpr + `, u.created_at, u.last_seen_at, ` +
		devicesExpr + `, ` + teamsExpr + `, ` + lastIPExpr + `
FROM "user" u`
	if len(pageWhere) > 0 {
		query += " WHERE " + strings.Join(pageWhere, " AND ")
	}
	query += order + " LIMIT ?"
	pageArgs = append(pageArgs, limit+1)
	if kind == "o" && offset > 0 {
		query += " OFFSET ?"
		pageArgs = append(pageArgs, offset)
	}
	rows, err := s.st.DB.QueryContext(ctx, s.q(query), pageArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := &UserPage{Users: []AdminUser{}}
	for rows.Next() {
		var u AdminUser
		var role string
		var created, seen, lastIP any
		if err := rows.Scan(&u.ID, &u.Email, &u.Name, &role, &u.Status, &created, &seen, &u.Devices, &u.Teams, &lastIP); err != nil {
			return nil, err
		}
		u.Role, u.CreatedAt, u.LastIP = apiRole(role), store.TimeText(created), store.TimeText(lastIP)
		if seen != nil {
			t := store.TimeText(seen)
			u.LastSeenAt = &t
		}
		page.Users = append(page.Users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close() // before the next query: SQLite may have one connection
	more := len(page.Users) > limit
	if more {
		page.Users = page.Users[:limit]
		if kind == "e" {
			page.Next = encodeCursor("e", page.Users[len(page.Users)-1].Email)
		} else {
			page.Next = encodeCursor("o", strconv.Itoa(offset+limit))
		}
	}
	if page.Total, err = s.userCount(ctx, where, args); err != nil {
		return nil, err
	}
	if page.Counts, err = s.statusCounts(ctx); err != nil {
		return nil, err
	}
	return page, nil
}

func (s *Service) statusCounts(ctx context.Context) (map[string]int, error) {
	out := map[string]int{StatusActive: 0, StatusPending: 0, StatusLocked: 0}
	rows, err := s.st.DB.QueryContext(ctx, `SELECT `+statusExpr+`, count(*) FROM "user" u GROUP BY `+statusExpr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

// UserByID returns an active account; ErrNoUser when it doesn't exist, is
// locked or waits for approval.
func (s *Service) UserByID(ctx context.Context, id string) (*User, error) {
	var u User
	err := s.st.DB.QueryRowContext(ctx, s.q(`SELECT id, email, name, role FROM "user" WHERE id = ? AND disabled_at IS NULL AND pending_at IS NULL`), id).
		Scan(&u.ID, &u.Email, &u.Name, &u.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoUser
	}
	return &u, err
}

// AdminEmails lists the emails of the active admins, for the sign-up notice
// (US-SH3.3.2 AC3).
func (s *Service) AdminEmails(ctx context.Context) ([]string, error) {
	rows, err := s.st.DB.QueryContext(ctx, s.q(`SELECT email FROM "user" WHERE role = ? AND disabled_at IS NULL AND pending_at IS NULL ORDER BY email`), RoleAdmin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// keepAnAdmin refuses with ErrLastAdmin when userID is the only active admin,
// before it loses that right. Postgres takes a lock first so two admins can't
// remove each other at once; SQLite transactions already run one at a time.
func (s *Service) keepAnAdmin(ctx context.Context, tx *sql.Tx, userID string) error {
	if s.st.Dialect == store.Postgres {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7302114402)`); err != nil {
			return err
		}
	}
	var role string
	err := tx.QueryRowContext(ctx, s.q(`SELECT role FROM "user" WHERE id = ?`), userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoUser
	}
	if err != nil || role != RoleAdmin {
		return err
	}
	var n int
	if err := tx.QueryRowContext(ctx, s.q(`SELECT count(*) FROM "user" WHERE role = ? AND disabled_at IS NULL AND pending_at IS NULL AND id != ?`),
		RoleAdmin, userID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrLastAdmin
	}
	return nil
}

// SetRole makes userID an admin ("admin") or not ("user") (US-SH3.2.1 AC4).
func (s *Service) SetRole(ctx context.Context, userID, role string) error {
	var dbRole string
	switch role {
	case "admin":
		dbRole = RoleAdmin
	case "user":
		dbRole = RoleUser
	default:
		return ErrBadRole
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	u, err := s.pendingUser(ctx, tx, userID)
	if err != nil {
		return err
	}
	if u.Pending {
		return ErrApproveFirst
	}
	if dbRole != RoleAdmin {
		if err := s.keepAnAdmin(ctx, tx, userID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, s.q(`UPDATE "user" SET role = ?, updated_at = ? WHERE id = ?`), dbRole, s.stamp(0), userID); err != nil {
		return err
	}
	return tx.Commit()
}

// pendingUser reads an account and whether it waits for approval.
func (s *Service) pendingUser(ctx context.Context, tx *sql.Tx, id string) (*User, error) {
	var u User
	var pending int
	err := tx.QueryRowContext(ctx, s.q(`SELECT id, email, name, role, CASE WHEN pending_at IS NULL THEN 0 ELSE 1 END FROM "user" WHERE id = ?`), id).
		Scan(&u.ID, &u.Email, &u.Name, &u.Role, &pending)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoUser
	}
	if err != nil {
		return nil, err
	}
	u.Pending = pending != 0
	return &u, nil
}

// Approve lets a pending sign-up in (US-SH3.3.2 AC1): it takes a seat now,
// in the same transaction, so ErrSeatsFull leaves it pending.
func (s *Service) Approve(ctx context.Context, userID string) (*User, error) {
	limit, err := s.seatLimit(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	u, err := s.pendingUser(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if !u.Pending {
		return nil, ErrNotWaiting
	}
	if err := s.takeSeat(ctx, tx, limit); err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, s.q(`UPDATE "user" SET pending_at = NULL, updated_at = ? WHERE id = ? AND pending_at IS NOT NULL`), s.stamp(0), userID)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, ErrNotWaiting
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	u.Pending = false
	return u, nil
}

// Reject deletes a pending sign-up and all it has (US-SH3.3.2 AC2); an
// account that was ever let in gets ErrNotPending.
func (s *Service) Reject(ctx context.Context, userID string) (*User, error) {
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	u, err := s.pendingUser(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if !u.Pending {
		return nil, ErrNotPending
	}
	if _, err := tx.ExecContext(ctx, s.q(`DELETE FROM "user" WHERE id = ? AND pending_at IS NOT NULL`), userID); err != nil {
		return nil, err
	}
	return u, tx.Commit()
}

// Invites lists the live invite links, newest first (US-SH3.2.1 AC2).
func (s *Service) Invites(ctx context.Context) ([]InviteRow, error) {
	rows, err := s.st.DB.QueryContext(ctx, s.q(`SELECT id, email, expires_at, created_at FROM signup_invite
WHERE used_at IS NULL AND expires_at > ? ORDER BY created_at DESC, id`), s.stamp(0))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InviteRow{}
	for rows.Next() {
		var inv InviteRow
		var expires, created any
		if err := rows.Scan(&inv.ID, &inv.Email, &expires, &created); err != nil {
			return nil, err
		}
		inv.ExpiresAt, inv.CreatedAt = store.TimeText(expires), store.TimeText(created)
		out = append(out, inv)
	}
	return out, rows.Err()
}

// RevokeInvite deletes an unused invite link, which gives its seat back at
// once (US-SH3.2.1 AC2).
func (s *Service) RevokeInvite(ctx context.Context, id string) error {
	res, err := s.st.DB.ExecContext(ctx, s.q(`DELETE FROM signup_invite WHERE id = ? AND used_at IS NULL`), id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNoInvite
	}
	return nil
}

// seen writes userID's last_seen_at, at most every lastSeenEvery: the time of
// the last write is kept in memory, so most requests write nothing. A failed
// write is skipped; the next one fixes it.
func (s *Service) seen(ctx context.Context, userID string) {
	now := s.now()
	s.seenMu.Lock()
	if last, ok := s.seenAt[userID]; ok && now.Sub(last) < lastSeenEvery {
		s.seenMu.Unlock()
		return
	}
	s.seenAt[userID] = now
	s.seenMu.Unlock()
	_, _ = s.st.DB.ExecContext(ctx, s.q(`UPDATE "user" SET last_seen_at = ? WHERE id = ?`), store.Stamp(now), userID)
}
