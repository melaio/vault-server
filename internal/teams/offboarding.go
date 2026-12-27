// SPDX-License-Identifier: AGPL-3.0-only

package teams

// US-P133.1.1: what an account could open in the teams' vaults, for the server
// admin who removes or locks it (API-ADMIN-USER-OFFBOARDING). It reads
// memberships, the audit log and the items' ids, kinds and times; never a
// name, a meta, a ciphertext or a wrapped key.

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/melaio/vault-server/internal/store"
)

// OffboardItemsMax caps the items listed per team; ItemCount has them all.
const OffboardItemsMax = 1000

// How an account stands with a team in API-ADMIN-USER-OFFBOARDING.
const (
	AccessMember  = "member"
	AccessRemoved = "removed"
	AccessLeft    = "left"
)

// The state of a team's key in API-ADMIN-USER-OFFBOARDING.
const (
	KeyCurrent = "current" // someone holds the key at the team's version
	KeyRotate  = "rotate"  // the version moved on and nobody published a key
	KeyNone    = "none"    // no key and no item yet: nothing to rotate
)

var errNoAccount = refuse(404, "that account doesn't exist")

// OffboardItem is an item the account could open.
type OffboardItem struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	UpdatedAt string `json:"updatedAt"`
}

// OffboardTeam is a team the account is in, or was in. Role is empty and
// EndedAt set once it is out.
type OffboardTeam struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Owner      *string        `json:"owner"`
	Access     string         `json:"access"`
	Role       string         `json:"role"`
	EndedAt    *string        `json:"endedAt"`
	KeyVersion int            `json:"keyVersion"`
	KeyState   string         `json:"keyState"`
	ItemCount  int            `json:"itemCount"`
	Items      []OffboardItem `json:"items"`
}

// Offboarding is API-ADMIN-USER-OFFBOARDING's answer.
type Offboarding struct {
	UserID string         `json:"userId"`
	Email  string         `json:"email"`
	Name   string         `json:"name"`
	Locked bool           `json:"locked"`
	Teams  []OffboardTeam `json:"teams"`
}

// Offboard lists the live teams userID is in or was in, by name, with the
// state of each key and the items the account could open there.
func Offboard(ctx context.Context, st *store.Store, userID string) (*Offboarding, error) {
	out := &Offboarding{UserID: userID}
	var locked int
	err := st.DB.QueryRowContext(ctx, st.Rebind(`SELECT email, name, CASE WHEN disabled_at IS NULL THEN 0 ELSE 1 END FROM "user" WHERE id = ?`), userID).
		Scan(&out.Email, &out.Name, &locked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNoAccount
	}
	if err != nil {
		return nil, err
	}
	out.Locked = locked != 0
	if out.Teams, err = offboardTeams(ctx, st, userID); err != nil {
		return nil, err
	}
	for i := range out.Teams {
		if err := out.Teams[i].fill(ctx, st); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(out.Teams, func(a, b OffboardTeam) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// offboardTeams is the account's memberships and, for the teams it is no
// longer in, the last time it was removed or left.
func offboardTeams(ctx context.Context, st *store.Store, userID string) ([]OffboardTeam, error) {
	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT CAST(t.id AS text) AS team, CAST('member' AS text) AS what, CAST(m.role AS text) AS role, m.created_at AS stamp
FROM team_member m JOIN team t ON t.id = m.team_id
WHERE m.user_id = ? AND t.deleted_at IS NULL
UNION ALL
SELECT CAST(t.id AS text), CAST(a.action AS text), CAST('' AS text), a.at
FROM team_audit a JOIN team t ON t.id = a.team_id
WHERE t.deleted_at IS NULL
	AND ((a.action = 'member.remove' AND a.target = ?) OR (a.action = 'member.leave' AND a.actor_id = ?))
	AND NOT EXISTS (SELECT 1 FROM team_member n WHERE n.team_id = a.team_id AND n.user_id = ?)
ORDER BY stamp DESC, team`), userID, userID, userID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OffboardTeam{}
	seen := map[string]bool{}
	for rows.Next() {
		var t OffboardTeam
		var what string
		var stamp any
		if err := rows.Scan(&t.ID, &what, &t.Role, &stamp); err != nil {
			return nil, err
		}
		if seen[t.ID] {
			continue // an earlier removal from the same team
		}
		seen[t.ID] = true
		at := store.TimeText(stamp)
		switch what {
		case "member.remove":
			t.Access, t.EndedAt = AccessRemoved, &at
		case "member.leave":
			t.Access, t.EndedAt = AccessLeft, &at
		default:
			t.Access = AccessMember
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// keyHeld is true when an account or a browser holds team t's key; and adds
// a condition on the wrap v.
func keyHeld(and string) string {
	on := ` v WHERE v.owner_kind = 'team' AND v.owner_id = CAST(t.id AS text)` + and
	return `CASE WHEN EXISTS (SELECT 1 FROM vault_member_key` + on + `) OR EXISTS (SELECT 1 FROM vault_device_key` + on + `) THEN 1 ELSE 0 END`
}

// fill reads the team's name, oldest owner, key and items.
func (t *OffboardTeam) fill(ctx context.Context, st *store.Store) error {
	var owner sql.NullString
	var current, ever int
	if err := st.DB.QueryRowContext(ctx, st.Rebind(`SELECT t.name, t.key_version,
	(SELECT u.email FROM team_member m JOIN "user" u ON u.id = m.user_id WHERE m.team_id = t.id AND m.role = 'owner' ORDER BY m.created_at, m.user_id LIMIT 1),
	`+keyHeld(` AND v.key_version = t.key_version`)+`, `+keyHeld(``)+`
FROM team t WHERE t.id = ?`), t.ID).Scan(&t.Name, &t.KeyVersion, &owner, &current, &ever); err != nil {
		return err
	}
	t.Owner = opt(owner)

	where := ` FROM vault_entry WHERE owner_kind = 'team' AND owner_id = ? AND deleted_at IS NULL AND kind <> 'folder'`
	args := []any{t.ID}
	if t.EndedAt != nil {
		// Items made after they went were never theirs to open.
		where += ` AND created_at <= ?`
		args = append(args, *t.EndedAt)
	}
	var err error
	if t.ItemCount, err = count(ctx, st, st.DB, `SELECT count(*)`+where, args...); err != nil {
		return err
	}
	switch {
	case current != 0:
		t.KeyState = KeyCurrent
	case ever != 0 || t.ItemCount > 0:
		t.KeyState = KeyRotate
	default:
		t.KeyState = KeyNone
	}

	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT id, kind, updated_at`+where+` ORDER BY updated_at, id LIMIT ?`), append(args, OffboardItemsMax)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	t.Items = []OffboardItem{}
	for rows.Next() {
		var i OffboardItem
		var updated any
		if err := rows.Scan(&i.ID, &i.Kind, &updated); err != nil {
			return err
		}
		i.UpdatedAt = store.TimeText(updated)
		t.Items = append(t.Items, i)
	}
	return rows.Err()
}
