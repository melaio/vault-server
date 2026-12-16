// SPDX-License-Identifier: AGPL-3.0-only

package teams

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/base64"

	"github.com/melaio/vault-server/internal/store"
)

// eventPage is the number of events a page holds, as vault.Page.
const eventPage = 200

// fingerprint is the first 26 base32 characters of sha256(publicKey), 128
// bits (P114 M2): pair.Fingerprint's, which teams can't import (pair imports
// teams). confirm_test.go holds it to the P114 vector.
func fingerprint(publicKey string) string {
	raw, _ := base64.StdEncoding.DecodeString(publicKey)
	d := sha256.Sum256(raw)
	return base32.StdEncoding.EncodeToString(d[:])[:26]
}

// US-SH1.5.1 AC7, AC9, AC10: what an admin's app reads to Confirm members.
// The Confirm itself is PUT /api/vault/keys (AC8, internal/vault).

// Person is a member waiting for the team's key.
type Person struct {
	UserID   string `json:"userId"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Role     string `json:"role"`
	JoinedAt string `json:"joinedAt"`
}

// Waiting is a member with a keyring and no key at the team's version: the
// admin checks the fingerprint (26 base32 characters, P114 M2) and pins the
// signing key.
type Waiting struct {
	Person
	PublicKey   string  `json:"publicKey"`
	Fingerprint string  `json:"fingerprint"`
	SigningKey  *string `json:"signingKey"`
}

// PendingList is API-VAULT-TEAM-PENDING's answer.
type PendingList struct {
	TeamID      string    `json:"teamId"`
	KeyVersion  int       `json:"keyVersion"`
	AutoConfirm bool      `json:"autoConfirm"`
	Keyed       bool      `json:"keyed"`
	Fresh       bool      `json:"fresh"`
	Holders     []Person  `json:"holders"`
	Pending     []Waiting `json:"pending"`
	NoKeyring   []Person  `json:"noKeyring"`
}

// Pending lists the members holding no key at the team's version, for admins
// and owners (AC7). keyed is true when somebody holds it, and holders names
// those members (P117, US-P117.1.2). fresh is true for a team whose first key
// an admin's app may make without asking (P127): version 1, nobody and no
// browser holds a key, and no entry, the trash included. keyed alone can't tell:
// it is false too after a removal or when the last holder reset their keyring.
func Pending(ctx context.Context, st *store.Store, actorID, teamID string) (*PendingList, error) {
	p, err := requireMember(ctx, st, st.DB, teamID, actorID, "admin")
	if err != nil {
		return nil, err
	}
	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT m.user_id, m.role, m.created_at, u.name, u.email, k.public_key, k.signing_key,
	CASE WHEN EXISTS (SELECT 1 FROM vault_member_key v WHERE v.owner_kind = 'team' AND v.owner_id = ? AND v.user_id = m.user_id AND v.key_version = ?) THEN 1 ELSE 0 END
FROM team_member m JOIN "user" u ON u.id = m.user_id LEFT JOIN vault_keyring k ON k.user_id = m.user_id
WHERE m.team_id = ? ORDER BY m.created_at, m.user_id`), teamID, p.KeyVersion, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &PendingList{TeamID: teamID, KeyVersion: p.KeyVersion, AutoConfirm: p.AutoConfirm, Holders: []Person{}, Pending: []Waiting{}, NoKeyring: []Person{}}
	for rows.Next() {
		var who Person
		var joined any
		var public, signing sql.NullString
		var held int
		if err := rows.Scan(&who.UserID, &who.Role, &joined, &who.Name, &who.Email, &public, &signing, &held); err != nil {
			return nil, err
		}
		who.JoinedAt = store.TimeText(joined)
		switch {
		case held != 0:
			out.Keyed = true
			out.Holders = append(out.Holders, who)
		case public.Valid:
			out.Pending = append(out.Pending, Waiting{Person: who, PublicKey: public.String,
				Fingerprint: fingerprint(public.String), SigningKey: opt(signing)})
		default:
			out.NoKeyring = append(out.NoKeyring, who)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if p.KeyVersion == 1 && !out.Keyed {
		var used int
		if err := st.DB.QueryRowContext(ctx, st.Rebind(`SELECT
	(SELECT count(*) FROM vault_member_key WHERE owner_kind = 'team' AND owner_id = ?) +
	(SELECT count(*) FROM vault_device_key WHERE owner_kind = 'team' AND owner_id = ?) +
	(SELECT count(*) FROM vault_entry WHERE owner_kind = 'team' AND owner_id = ?)`), teamID, teamID, teamID).Scan(&used); err != nil {
			return nil, err
		}
		out.Fresh = used == 0
	}
	return out, nil
}

// SetAutoConfirm sets the team's autoConfirm flag, for owners (AC9). The
// server never confirms anyone: only the admins' apps read it.
func SetAutoConfirm(ctx context.Context, st *store.Store, actorID, teamID string, on bool) error {
	if _, err := requireMember(ctx, st, st.DB, teamID, actorID, "owner"); err != nil {
		return err
	}
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, st.Rebind(`UPDATE team SET auto_confirm = ?, updated_at = ? WHERE id = ?`), on, now(), teamID); err != nil {
		return err
	}
	action := "vault.auto_confirm.off"
	if on {
		action = "vault.auto_confirm.on"
	}
	if err := audit(ctx, st, tx, teamID, actorID, action, ""); err != nil {
		return err
	}
	return tx.Commit()
}

// Event is a member who may now wait for a Confirm.
type Event struct {
	ID     int64  `json:"id"`
	TeamID string `json:"teamId"`
	Kind   string `json:"kind"`
	UserID string `json:"userId"`
	At     string `json:"at"`
}

// EventPage is API-VAULT-EVENTS's answer.
type EventPage struct {
	Events []Event `json:"events"`
	Cursor int64   `json:"cursor"`
	More   bool    `json:"more"`
}

// Events lists the events after since in the live teams userID administers,
// oldest first, a page at a time (AC10).
func Events(ctx context.Context, st *store.Store, userID string, since int64) (*EventPage, error) {
	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT e.id, e.team_id, e.kind, e.user_id, e.at FROM vault_team_event e
JOIN team_member m ON m.team_id = e.team_id AND m.user_id = ? AND m.role IN ('owner', 'admin')
JOIN team t ON t.id = e.team_id AND t.deleted_at IS NULL
WHERE e.id > ? ORDER BY e.id LIMIT ?`), userID, since, eventPage+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := &EventPage{Events: []Event{}, Cursor: since}
	for rows.Next() {
		var e Event
		var at any
		if err := rows.Scan(&e.ID, &e.TeamID, &e.Kind, &e.UserID, &at); err != nil {
			return nil, err
		}
		e.At = store.TimeText(at)
		page.Events = append(page.Events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(page.Events) > eventPage {
		page.Events, page.More = page.Events[:eventPage], true
	}
	if n := len(page.Events); n > 0 {
		page.Cursor = page.Events[n-1].ID
	}
	return page, nil
}
