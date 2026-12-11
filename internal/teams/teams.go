// SPDX-License-Identifier: AGPL-3.0-only

// Package teams holds teams and their members (US-SH1.5.1). The team list
// comes first, with US-SH1.2.1, which checks bearer sessions on /api/teams.
package teams

import (
	"context"

	"github.com/melaio/vault-server/internal/store"
)

// Team is a team as GET /api/teams (API-TEAM-LIST) returns it.
type Team struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	KeyVersion  int    `json:"keyVersion"`
	AutoConfirm bool   `json:"autoConfirm"`
	Role        string `json:"role"`
	CreatedAt   string `json:"createdAt"`
	Members     int    `json:"members"`
}

// List returns the live teams userID belongs to, by name, with the user's role
// and the number of members. Never nil, so it encodes as [].
func List(ctx context.Context, st *store.Store, userID string) ([]Team, error) {
	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT t.id, t.name, t.slug, t.key_version,
	CASE WHEN t.auto_confirm THEN 1 ELSE 0 END, m.role, t.created_at,
	(SELECT count(*) FROM team_member c WHERE c.team_id = t.id)
FROM team_member m JOIN team t ON t.id = m.team_id
WHERE m.user_id = ? AND t.deleted_at IS NULL
ORDER BY t.name, t.id`), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Team{}
	for rows.Next() {
		var t Team
		var auto int
		var created any
		if err := rows.Scan(&t.ID, &t.Name, &t.Slug, &t.KeyVersion, &auto, &t.Role, &created, &t.Members); err != nil {
			return nil, err
		}
		t.AutoConfirm, t.CreatedAt = auto != 0, store.TimeText(created)
		out = append(out, t)
	}
	return out, rows.Err()
}
