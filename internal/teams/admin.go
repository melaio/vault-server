// SPDX-License-Identifier: AGPL-3.0-only

package teams

// US-SH3.4.2: the server admin's view of every team. It reads names, people
// and invitations only, never an item, a key or a wrap; it can take someone
// out or revoke an invitation, and never adds anyone or confirms.

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/melaio/vault-server/internal/store"
)

// AdminTeamsMax caps GET /api/admin/teams; q narrows it.
const AdminTeamsMax = 500

// Member statuses in the admin's team detail.
const (
	StatusConfirmed = "confirmed" // holds the key at the team's version
	StatusPending   = "pending"   // has a keyring, waits for Confirm
	StatusNoKeyring = "noKeyring" // hasn't set up a vault yet
)

var (
	errNoTeam       = refuse(404, "that team doesn't exist")
	errNoTeamInvite = refuse(404, "that invitation doesn't exist")
	errRemoveOwner  = refuse(409, "transfer ownership before removing the owner")
)

// heldKey is true when member m holds team t's key at its current version.
const heldKey = `EXISTS (SELECT 1 FROM vault_member_key v WHERE v.owner_kind = 'team' AND v.owner_id = CAST(t.id AS text)
	AND v.user_id = m.user_id AND v.key_version = t.key_version)`

// AdminTeam is a team as API-ADMIN-TEAMS lists it (AC1). owner is the email
// of its oldest owner; pending counts the members holding no key at the
// team's version.
type AdminTeam struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Owner      *string `json:"owner"`
	Members    int     `json:"members"`
	Pending    int     `json:"pending"`
	Invites    int     `json:"invites"`
	KeyVersion int     `json:"keyVersion"`
	CreatedAt  string  `json:"createdAt"`
}

// AdminMember is a member in API-ADMIN-TEAM (AC2).
type AdminMember struct {
	Person
	Status string `json:"status"`
}

// AdminTeamDetail is API-ADMIN-TEAM's answer.
type AdminTeamDetail struct {
	Team    AdminTeam     `json:"team"`
	Members []AdminMember `json:"members"`
	Invites []Invite      `json:"invites"`
}

// likePattern is q as a LIKE pattern that matches it anywhere, with \ as the
// escape character.
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(strings.ToLower(q)) + "%"
}

func adminTeams(ctx context.Context, st *store.Store, where string, args ...any) ([]AdminTeam, error) {
	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT t.id, t.name, t.key_version, t.created_at,
	(SELECT u.email FROM team_member m JOIN "user" u ON u.id = m.user_id WHERE m.team_id = t.id AND m.role = 'owner' ORDER BY m.created_at, m.user_id LIMIT 1),
	(SELECT count(*) FROM team_member m WHERE m.team_id = t.id),
	(SELECT count(*) FROM team_member m WHERE m.team_id = t.id AND NOT `+heldKey+`),
	(SELECT count(*) FROM team_invite i WHERE i.team_id = t.id AND i.accepted_at IS NULL AND i.expires_at > ?)
FROM team t WHERE t.deleted_at IS NULL`+where+` ORDER BY lower(t.name), t.id LIMIT ?`), append(append([]any{now()}, args...), AdminTeamsMax)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminTeam{}
	for rows.Next() {
		var a AdminTeam
		var created any
		var owner sql.NullString
		if err := rows.Scan(&a.ID, &a.Name, &a.KeyVersion, &created, &owner, &a.Members, &a.Pending, &a.Invites); err != nil {
			return nil, err
		}
		a.CreatedAt, a.Owner = store.TimeText(created), opt(owner)
		out = append(out, a)
	}
	return out, rows.Err()
}

// AdminTeams lists every live team, by name, filtered by q on the team's name
// or a member's email (AC1).
func AdminTeams(ctx context.Context, st *store.Store, q string) ([]AdminTeam, error) {
	if q = strings.TrimSpace(q); q == "" {
		return adminTeams(ctx, st, "")
	}
	like := likePattern(q)
	return adminTeams(ctx, st, ` AND (lower(t.name) LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM team_member m JOIN "user" u ON u.id = m.user_id
	WHERE m.team_id = t.id AND lower(u.email) LIKE ? ESCAPE '\'))`, like, like)
}

// AdminTeam is one live team with its members and open invitations (AC2).
func AdminTeamByID(ctx context.Context, st *store.Store, teamID string) (*AdminTeamDetail, error) {
	if !uuidRE.MatchString(teamID) {
		return nil, errNoTeam
	}
	list, err := adminTeams(ctx, st, ` AND t.id = ?`, teamID)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errNoTeam
	}
	out := &AdminTeamDetail{Team: list[0], Members: []AdminMember{}}
	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT m.user_id, m.role, m.created_at, u.name, u.email,
	CASE WHEN k.public_key IS NULL THEN 0 ELSE 1 END, CASE WHEN `+heldKey+` THEN 1 ELSE 0 END
FROM team_member m JOIN team t ON t.id = m.team_id JOIN "user" u ON u.id = m.user_id LEFT JOIN vault_keyring k ON k.user_id = m.user_id
WHERE m.team_id = ? ORDER BY m.created_at, m.user_id`), teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m AdminMember
		var joined any
		var keyring, held int
		if err := rows.Scan(&m.UserID, &m.Role, &joined, &m.Name, &m.Email, &keyring, &held); err != nil {
			return nil, err
		}
		m.JoinedAt = store.TimeText(joined)
		switch {
		case held != 0:
			m.Status = StatusConfirmed
		case keyring != 0:
			m.Status = StatusPending
		default:
			m.Status = StatusNoKeyring
		}
		out.Members = append(out.Members, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out.Invites, err = openInvites(ctx, st, teamID); err != nil {
		return nil, err
	}
	return out, nil
}

// liveTeam answers errNoTeam unless teamID is a team not deleted.
func liveTeam(ctx context.Context, st *store.Store, q db, teamID string) error {
	if !uuidRE.MatchString(teamID) {
		return errNoTeam
	}
	n, err := count(ctx, st, q, `SELECT count(*) FROM team WHERE id = ? AND deleted_at IS NULL`, teamID)
	if err != nil {
		return err
	}
	if n == 0 {
		return errNoTeam
	}
	return nil
}

// AdminRemove takes userID out of a team for the server admin adminID
// (AC2, AC3): their team key wraps go, the team moves to a new key version
// as when a team admin removes someone, and the audit names the server
// admin. An owner is refused: ownership moves first.
func AdminRemove(ctx context.Context, st *store.Store, adminID, teamID, userID string) error {
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := liveTeam(ctx, st, tx, teamID); err != nil {
		return err
	}
	var role string
	err = tx.QueryRowContext(ctx, st.Rebind(`SELECT role FROM team_member WHERE team_id = ? AND user_id = ?`), teamID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return errNotMember
	}
	if err != nil {
		return err
	}
	if role == "owner" {
		return errRemoveOwner
	}
	if err := drop(ctx, st, tx, teamID, userID, true); err != nil {
		return err
	}
	if err := audit(ctx, st, tx, teamID, adminID, "member.remove", userID); err != nil {
		return err
	}
	return tx.Commit()
}

// AdminRevokeInvite deletes a team's open invitation for the server admin
// (AC2).
func AdminRevokeInvite(ctx context.Context, st *store.Store, adminID, teamID, inviteID string) error {
	return revokeInvite(ctx, st, adminID, teamID, inviteID, "")
}

// RevokeInvite deletes a team's open invitation, for its admins and owners
// (API-TEAM-INVITE-REVOKE, US-SH3.4.1 AC2).
func RevokeInvite(ctx context.Context, st *store.Store, actorID, teamID, inviteID string) error {
	return revokeInvite(ctx, st, actorID, teamID, inviteID, "admin")
}

// revokeInvite deletes the invitation and audits it; min is the role the
// actor needs in the team, "" for the server admin.
func revokeInvite(ctx context.Context, st *store.Store, actorID, teamID, inviteID, min string) error {
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if min != "" {
		if _, err := requireMember(ctx, st, tx, teamID, actorID, min); err != nil {
			return err
		}
	} else if err := liveTeam(ctx, st, tx, teamID); err != nil {
		return err
	}
	if !uuidRE.MatchString(inviteID) {
		return errNoTeamInvite
	}
	var email string
	err = tx.QueryRowContext(ctx, st.Rebind(`SELECT email FROM team_invite WHERE id = ? AND team_id = ? AND accepted_at IS NULL`), inviteID, teamID).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return errNoTeamInvite
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, st.Rebind(`DELETE FROM team_invite WHERE id = ?`), inviteID); err != nil {
		return err
	}
	if err := audit(ctx, st, tx, teamID, actorID, "invite.revoke", email); err != nil {
		return err
	}
	return tx.Commit()
}
