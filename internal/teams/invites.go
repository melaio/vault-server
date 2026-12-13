// SPDX-License-Identifier: AGPL-3.0-only

package teams

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// US-SH1.5.1 AC5: invitations to a team, as melaio.com's.

// InviteTTL is how long an invitation stays open.
const InviteTTL = 7 * 24 * time.Hour

var emailRE = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

func cleanEmail(value string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(value))
	if !emailRE.MatchString(email) || len(email) > 320 {
		return "", refuse(400, "that email address doesn't look right")
	}
	return email, nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NewInvite is an invitation just made, with the token its link carries;
// only the token's hash is kept.
type NewInvite struct {
	ID        string
	Email     string
	Role      string
	ExpiresAt string
	Token     string
	// TeamName is for the invitation's email.
	TeamName string
}

// CreateInvite invites an address as a member or an admin, for admins and
// owners. A new invitation replaces the open ones of the same address.
func CreateInvite(ctx context.Context, st *store.Store, actorID, teamID, email, role string) (*NewInvite, error) {
	if _, err := requireMember(ctx, st, st.DB, teamID, actorID, "admin"); err != nil {
		return nil, err
	}
	if role != "member" && role != "admin" {
		return nil, refuse(400, "a new member can be a member or an admin")
	}
	email, err := cleanEmail(email)
	if err != nil {
		return nil, err
	}
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	in, err := count(ctx, st, tx, `SELECT count(*) FROM team_member m JOIN "user" u ON u.id = m.user_id WHERE m.team_id = ? AND lower(u.email) = ?`, teamID, email)
	if err != nil {
		return nil, err
	}
	if in > 0 {
		return nil, refuse(409, "that person is already in the team")
	}
	if _, err := tx.ExecContext(ctx, st.Rebind(`DELETE FROM team_invite WHERE team_id = ? AND email = ? AND accepted_at IS NULL`), teamID, email); err != nil {
		return nil, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	inv := &NewInvite{ID: newID(), Email: email, Role: role, ExpiresAt: store.Stamp(at.Add(InviteTTL)), Token: base64.RawURLEncoding.EncodeToString(raw)}
	if err := tx.QueryRowContext(ctx, st.Rebind(`SELECT name FROM team WHERE id = ?`), teamID).Scan(&inv.TeamName); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, st.Rebind(`INSERT INTO team_invite (id, team_id, email, role, token_hash, invited_by, expires_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`), inv.ID, teamID, email, role, tokenHash(inv.Token), actorID, inv.ExpiresAt, store.Stamp(at)); err != nil {
		return nil, err
	}
	if err := audit(ctx, st, tx, teamID, actorID, "member.invite", email); err != nil {
		return nil, err
	}
	return inv, tx.Commit()
}

// Invite is an open invitation of a team (API-TEAM-INVITES).
type Invite struct {
	ID        string  `json:"id"`
	Email     string  `json:"email"`
	Role      string  `json:"role"`
	ExpiresAt string  `json:"expiresAt"`
	InvitedBy *string `json:"invitedBy"`
	CreatedAt string  `json:"createdAt"`
}

// Invites lists a team's open invitations, for admins and owners.
func Invites(ctx context.Context, st *store.Store, actorID, teamID string) ([]Invite, error) {
	if _, err := requireMember(ctx, st, st.DB, teamID, actorID, "admin"); err != nil {
		return nil, err
	}
	return openInvites(ctx, st, teamID)
}

// openInvites lists a team's open invitations, oldest first.
func openInvites(ctx context.Context, st *store.Store, teamID string) ([]Invite, error) {
	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT id, email, role, expires_at, invited_by, created_at FROM team_invite
WHERE team_id = ? AND accepted_at IS NULL AND expires_at > ? ORDER BY created_at, id`), teamID, now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invite{}
	for rows.Next() {
		var i Invite
		var expires, created any
		var by sql.NullString
		if err := rows.Scan(&i.ID, &i.Email, &i.Role, &expires, &by, &created); err != nil {
			return nil, err
		}
		i.ExpiresAt, i.InvitedBy, i.CreatedAt = store.TimeText(expires), opt(by), store.TimeText(created)
		out = append(out, i)
	}
	return out, rows.Err()
}

// MyInvite is an open invitation to the caller's address (API-TEAM-INVITES-MINE).
type MyInvite struct {
	ID        string `json:"id"`
	TeamID    string `json:"teamId"`
	TeamName  string `json:"teamName"`
	Role      string `json:"role"`
	ExpiresAt string `json:"expiresAt"`
}

// Mine lists the open invitations to email into live teams, soonest to expire first.
func Mine(ctx context.Context, st *store.Store, email string) ([]MyInvite, error) {
	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT i.id, i.team_id, t.name, i.role, i.expires_at
FROM team_invite i JOIN team t ON t.id = i.team_id
WHERE lower(i.email) = ? AND i.accepted_at IS NULL AND i.expires_at > ? AND t.deleted_at IS NULL
ORDER BY i.expires_at, i.id`), strings.ToLower(email), now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MyInvite{}
	for rows.Next() {
		var i MyInvite
		var expires any
		if err := rows.Scan(&i.ID, &i.TeamID, &i.TeamName, &i.Role, &expires); err != nil {
			return nil, err
		}
		i.ExpiresAt = store.TimeText(expires)
		out = append(out, i)
	}
	return out, rows.Err()
}

// InvitePreview is an invitation a link carries, as API-TEAM-INVITE-PREVIEW
// returns it before the caller accepts it.
type InvitePreview struct {
	TeamID    string  `json:"teamId"`
	TeamName  string  `json:"teamName"`
	Role      string  `json:"role"`
	ExpiresAt string  `json:"expiresAt"`
	InvitedBy *string `json:"invitedBy"`
	Members   int     `json:"members"`
	ForYou    bool    `json:"forYou"`
}

// Preview reads what a link's token stands for, changing nothing: the team,
// the role offered, the expiry, who invited and how many members the team
// has (API-TEAM-INVITE-PREVIEW). A used, expired or unknown invitation is
// refused as Accept refuses it, so SCR-TEAMS-LIST can say why before it
// offers Accept. ForYou says whether the caller's email is the one invited.
func Preview(ctx context.Context, st *store.Store, email, token string) (*InvitePreview, error) {
	if token == "" {
		return nil, refuse(400, "that invitation link is incomplete")
	}
	p := &InvitePreview{}
	var teamID, to string
	var invitedBy sql.NullString
	var expires any
	var used, expired int
	err := st.DB.QueryRowContext(ctx, st.Rebind(`SELECT team_id, role, email, invited_by, expires_at,
CASE WHEN accepted_at IS NULL THEN 0 ELSE 1 END, CASE WHEN expires_at > ? THEN 0 ELSE 1 END
FROM team_invite WHERE token_hash = ?`), now(), tokenHash(token)).
		Scan(&teamID, &p.Role, &to, &invitedBy, &expires, &used, &expired)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, refuse(404, "this invitation doesn't exist")
	case err != nil:
		return nil, err
	case used != 0:
		return nil, refuse(409, "this invitation was already used")
	case expired != 0:
		return nil, refuse(410, "this invitation has expired")
	}
	var invitedName sql.NullString
	err = st.DB.QueryRowContext(ctx, st.Rebind(`SELECT t.name, (SELECT count(*) FROM team_member m WHERE m.team_id = t.id), u.name
FROM team t LEFT JOIN "user" u ON u.id = ? WHERE t.id = ? AND t.deleted_at IS NULL`), invitedBy.String, teamID).
		Scan(&p.TeamName, &p.Members, &invitedName)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, refuse(404, "that team no longer exists")
	}
	if err != nil {
		return nil, err
	}
	p.TeamID, p.ExpiresAt = teamID, store.TimeText(expires)
	p.InvitedBy, p.ForYou = opt(invitedName), strings.EqualFold(to, email)
	return p, nil
}

// LinkEmail returns the address an open team invitation a link carries is for,
// so a sign-up can make the account for it (API-AUTH-SIGNUP). An unknown, used
// or expired invitation, or one whose team is gone, is refused as Preview
// refuses it.
func LinkEmail(ctx context.Context, st *store.Store, token string) (string, error) {
	if token == "" {
		return "", refuse(400, "that invitation link is incomplete")
	}
	var email string
	var used, expired int
	err := st.DB.QueryRowContext(ctx, st.Rebind(`SELECT i.email,
CASE WHEN i.accepted_at IS NULL THEN 0 ELSE 1 END, CASE WHEN i.expires_at > ? THEN 0 ELSE 1 END
FROM team_invite i JOIN team t ON t.id = i.team_id AND t.deleted_at IS NULL
WHERE i.token_hash = ?`), now(), tokenHash(token)).Scan(&email, &used, &expired)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", refuse(404, "this invitation doesn't exist")
	case err != nil:
		return "", err
	case used != 0:
		return "", refuse(409, "this invitation was already used")
	case expired != 0:
		return "", refuse(410, "this invitation has expired")
	}
	return email, nil
}

// Accept joins userID to the team of an invitation to email, and puts them
// on the team's waiting list with a member.join event when they hold no key
// at its version.
func Accept(ctx context.Context, st *store.Store, userID, email, token string) (map[string]string, error) {
	if token == "" {
		return nil, refuse(400, "that invitation link is incomplete")
	}
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// US-SH3.4.1: the console accepts an invitation it listed for the caller
	// (API-TEAM-INVITES-MINE) by its id; the email check below still holds.
	lookup, key := `token_hash = ?`, tokenHash(token)
	if uuidRE.MatchString(token) {
		lookup, key = `id = ?`, token
	}
	var id, teamID, to, role string
	var used, expired int
	err = tx.QueryRowContext(ctx, st.Rebind(`SELECT id, team_id, email, role, CASE WHEN accepted_at IS NULL THEN 0 ELSE 1 END,
	CASE WHEN expires_at > ? THEN 0 ELSE 1 END FROM team_invite WHERE `+lookup), now(), key).Scan(&id, &teamID, &to, &role, &used, &expired)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, refuse(404, "this invitation doesn't exist")
	case err != nil:
		return nil, err
	case used != 0:
		return nil, refuse(409, "this invitation was already used")
	case expired != 0:
		return nil, refuse(410, "this invitation has expired")
	case !strings.EqualFold(to, email):
		return nil, refuse(403, "this invitation is for another email address")
	}
	var name, slug string
	err = tx.QueryRowContext(ctx, st.Rebind(`SELECT name, slug FROM team WHERE id = ? AND deleted_at IS NULL`), teamID).Scan(&name, &slug)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, refuse(404, "that team no longer exists")
	}
	if err != nil {
		return nil, err
	}
	// AC5: already a member is a 409 here; melaio.com lets it pass.
	in, err := count(ctx, st, tx, `SELECT count(*) FROM team_member WHERE team_id = ? AND user_id = ?`, teamID, userID)
	if err != nil {
		return nil, err
	}
	if in > 0 {
		return nil, refuse(409, "you're already in that team")
	}
	at := now()
	if _, err := tx.ExecContext(ctx, st.Rebind(`INSERT INTO team_member (team_id, user_id, role, created_at) VALUES (?, ?, ?, ?)`), teamID, userID, role, at); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, st.Rebind(`UPDATE team_invite SET accepted_at = ? WHERE id = ?`), at, id); err != nil {
		return nil, err
	}
	if err := audit(ctx, st, tx, teamID, userID, "member.join", strings.ToLower(email)); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, st.Rebind(`INSERT INTO vault_team_event (team_id, kind, user_id)
SELECT m.team_id, 'member.join', m.user_id FROM team_member m JOIN team t ON t.id = m.team_id
WHERE m.team_id = ? AND m.user_id = ? AND NOT EXISTS (SELECT 1 FROM vault_member_key k
	WHERE k.owner_kind = 'team' AND k.owner_id = CAST(m.team_id AS text) AND k.user_id = m.user_id AND k.key_version = t.key_version)`), teamID, userID); err != nil {
		return nil, err
	}
	return map[string]string{"id": teamID, "name": name, "slug": slug, "role": role}, tx.Commit()
}
