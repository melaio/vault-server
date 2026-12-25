// SPDX-License-Identifier: AGPL-3.0-only

package auth

// The admin's read-only activity log (API-ADMIN-ACTIVITY): metadata-only audit
// rows merged newest-first from vault_audit and team_audit. Never selects or
// returns secrets, ciphertext, wrapped keys, verifiers, tokens, entry contents
// or key material.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

const (
	ActivityDefaultLimit = 50
	ActivityMaxLimit     = 200
	maxActivityActions   = 50
)

var (
	ErrBadSource       = errors.New("source must be all, vault or team")
	ErrBadLimit        = errors.New("limit must be between 1 and 200")
	ErrBadAction       = errors.New("action filter isn't valid")
	ErrBadActivityTime = errors.New("from and to must be YYYY-MM-DD or RFC 3339 timestamps")
)

// ActivityEvent is one metadata-only audit row in API-ADMIN-ACTIVITY.
type ActivityEvent struct {
	ID             string `json:"id"`
	Source         string `json:"source"`
	At             string `json:"at"`
	Action         string `json:"action"`
	ActorID        string `json:"actorId,omitempty"`
	ActorEmail     string `json:"actorEmail,omitempty"`
	ActorName      string `json:"actorName,omitempty"`
	OwnerKind      string `json:"ownerKind,omitempty"`
	OwnerID        string `json:"ownerId,omitempty"`
	TeamID         string `json:"teamId,omitempty"`
	TeamName       string `json:"teamName,omitempty"`
	EntryID        string `json:"entryId,omitempty"`
	Target         string `json:"target,omitempty"`
	IP             string `json:"ip,omitempty"`
	ActorDeviceID  string `json:"actorDeviceId,omitempty"`
	TargetDeviceID string `json:"targetDeviceId,omitempty"`
}

// ActivityQuery filters API-ADMIN-ACTIVITY.
type ActivityQuery struct {
	Source string
	Actor  string
	Action string
	Q      string
	From   string
	To     string
	Limit  int
	Cursor string
}

// ActivityPage is one page of API-ADMIN-ACTIVITY.
type ActivityPage struct {
	Events []ActivityEvent `json:"events"`
	Next   *string         `json:"next"`
	Total  int             `json:"total"`
}

type activityCursor struct {
	At     string `json:"at"`
	Source string `json:"source"`
	ID     string `json:"id"`
}

const vaultAuditSelect = `SELECT
	CAST(va.id AS TEXT) AS id,
	CAST('vault' AS TEXT) AS source,
	va.at AS at,
	va.action AS action,
	COALESCE(va.actor_id, '') AS actor_id,
	COALESCE(u.email, '') AS actor_email,
	COALESCE(u.name, '') AS actor_name,
	va.owner_kind AS owner_kind,
	va.owner_id AS owner_id,
	CASE WHEN va.owner_kind = 'team' THEN va.owner_id ELSE CAST('' AS TEXT) END AS team_id,
	COALESCE(t.name, '') AS team_name,
	COALESCE(va.entry_id, '') AS entry_id,
	CAST('' AS TEXT) AS target,
	COALESCE(va.ip, '') AS ip,
	COALESCE(CAST(va.actor_device_id AS TEXT), '') AS actor_device_id,
	COALESCE(CAST(va.target_device_id AS TEXT), '') AS target_device_id
FROM vault_audit va
LEFT JOIN "user" u ON u.id = va.actor_id
LEFT JOIN team t ON va.owner_kind = 'team' AND CAST(t.id AS TEXT) = va.owner_id`

const teamAuditSelect = `SELECT
	CAST(ta.id AS TEXT) AS id,
	CAST('team' AS TEXT) AS source,
	ta.at AS at,
	ta.action AS action,
	COALESCE(ta.actor_id, '') AS actor_id,
	COALESCE(u.email, '') AS actor_email,
	COALESCE(u.name, '') AS actor_name,
	CAST('' AS TEXT) AS owner_kind,
	CAST('' AS TEXT) AS owner_id,
	CAST(ta.team_id AS TEXT) AS team_id,
	COALESCE(t.name, '') AS team_name,
	CAST('' AS TEXT) AS entry_id,
	COALESCE(ta.target, '') AS target,
	CAST('' AS TEXT) AS ip,
	CAST('' AS TEXT) AS actor_device_id,
	CAST('' AS TEXT) AS target_device_id
FROM team_audit ta
LEFT JOIN "user" u ON u.id = ta.actor_id
LEFT JOIN team t ON t.id = ta.team_id`

// AdminActivity lists merged vault_audit and team_audit metadata events newest
// first (at DESC, source ASC, id ASC), filtered and paged by aq.
func (s *Service) AdminActivity(ctx context.Context, aq ActivityQuery) (*ActivityPage, error) {
	fromSQL, where, args, err := activityFilter(aq)
	if err != nil {
		return nil, err
	}
	limit := aq.Limit
	if limit == 0 {
		limit = ActivityDefaultLimit
	}
	if limit < 1 || limit > ActivityMaxLimit {
		return nil, ErrBadLimit
	}
	cur, err := decodeActivityCursor(strings.TrimSpace(aq.Cursor))
	if err != nil {
		return nil, err
	}

	pageWhere := append([]string{}, where...)
	pageArgs := append([]any{}, args...)
	if cur != nil {
		pageWhere = append(pageWhere, `(ev.at < ? OR (ev.at = ? AND (ev.source > ? OR (ev.source = ? AND ev.id > ?))))`)
		pageArgs = append(pageArgs, cur.At, cur.At, cur.Source, cur.Source, cur.ID)
	}

	query := `SELECT ev.id, ev.source, ev.at, ev.action, ev.actor_id, ev.actor_email, ev.actor_name, ev.owner_kind, ev.owner_id, ev.team_id, ev.team_name, ev.entry_id, ev.target, ev.ip, ev.actor_device_id, ev.target_device_id FROM ` + fromSQL
	if len(pageWhere) > 0 {
		query += " WHERE " + strings.Join(pageWhere, " AND ")
	}
	query += " ORDER BY ev.at DESC, ev.source ASC, ev.id ASC LIMIT ?"
	pageArgs = append(pageArgs, limit+1)

	rows, err := s.st.DB.QueryContext(ctx, s.q(query), pageArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	page := &ActivityPage{Events: []ActivityEvent{}}
	for rows.Next() {
		var ev ActivityEvent
		var at any
		if err := rows.Scan(
			&ev.ID, &ev.Source, &at, &ev.Action,
			&ev.ActorID, &ev.ActorEmail, &ev.ActorName,
			&ev.OwnerKind, &ev.OwnerID, &ev.TeamID, &ev.TeamName,
			&ev.EntryID, &ev.Target, &ev.IP,
			&ev.ActorDeviceID, &ev.TargetDeviceID,
		); err != nil {
			return nil, err
		}
		ev.At = store.TimeText(at)
		page.Events = append(page.Events, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close() // before the next query: SQLite may have one connection

	if len(page.Events) > limit {
		page.Events = page.Events[:limit]
		c := encodeActivityCursor(page.Events[len(page.Events)-1])
		page.Next = &c
	}

	countQuery := `SELECT count(*) FROM ` + fromSQL
	if len(where) > 0 {
		countQuery += " WHERE " + strings.Join(where, " AND ")
	}
	if err := s.st.DB.QueryRowContext(ctx, s.q(countQuery), args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	return page, nil
}

func activityFilter(aq ActivityQuery) (string, []string, []any, error) {
	var fromSQL string
	switch strings.TrimSpace(aq.Source) {
	case "", "all":
		fromSQL = "(" + vaultAuditSelect + " UNION ALL " + teamAuditSelect + ") AS ev"
	case "vault":
		fromSQL = "(" + vaultAuditSelect + ") AS ev"
	case "team":
		fromSQL = "(" + teamAuditSelect + ") AS ev"
	default:
		return "", nil, nil, ErrBadSource
	}

	var where []string
	var args []any

	if actor := strings.TrimSpace(aq.Actor); actor != "" {
		like := likePattern(actor)
		where = append(where, `(lower(ev.actor_id) = ? OR lower(ev.actor_email) LIKE ? ESCAPE '\' OR lower(ev.actor_name) LIKE ? ESCAPE '\')`)
		args = append(args, strings.ToLower(actor), like, like)
	}

	actions, err := parseActivityActions(aq.Action)
	if err != nil {
		return "", nil, nil, err
	}
	if len(actions) == 1 {
		where = append(where, "ev.action = ?")
		args = append(args, actions[0])
	} else if len(actions) > 1 {
		holders := strings.TrimSuffix(strings.Repeat("?,", len(actions)), ",")
		where = append(where, "ev.action IN ("+holders+")")
		for _, a := range actions {
			args = append(args, a)
		}
	}

	if q := strings.TrimSpace(aq.Q); q != "" {
		like := likePattern(q)
		where = append(where, `(lower(ev.action) LIKE ? ESCAPE '\' OR lower(ev.actor_email) LIKE ? ESCAPE '\' OR lower(ev.actor_name) LIKE ? ESCAPE '\' OR lower(ev.target) LIKE ? ESCAPE '\' OR lower(ev.team_name) LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like, like, like)
	}

	if from := strings.TrimSpace(aq.From); from != "" {
		stamp, _, err := parseActivityBound(from, false)
		if err != nil {
			return "", nil, nil, err
		}
		where = append(where, "ev.at >= ?")
		args = append(args, stamp)
	}

	if to := strings.TrimSpace(aq.To); to != "" {
		stamp, exclusive, err := parseActivityBound(to, true)
		if err != nil {
			return "", nil, nil, err
		}
		if exclusive {
			where = append(where, "ev.at < ?")
		} else {
			where = append(where, "ev.at <= ?")
		}
		args = append(args, stamp)
	}

	return fromSQL, where, args, nil
}

func parseActivityActions(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		a := strings.TrimSpace(p)
		if a == "" {
			continue
		}
		if _, ok := seen[a]; ok {
			continue
		}
		seen[a] = struct{}{}
		out = append(out, a)
	}
	if len(out) == 0 || len(out) > maxActivityActions {
		return nil, ErrBadAction
	}
	return out, nil
}

// parseActivityBound parses a YYYY-MM-DD UTC date or an RFC 3339 timestamp.
// For a date-only upper bound, endOfDay returns exclusive midnight of the next
// UTC day so that the entire named day is included.
func parseActivityBound(raw string, endOfDay bool) (string, bool, error) {
	if len(raw) == len("2006-01-02") {
		t, err := time.Parse("2006-01-02", raw)
		if err != nil {
			return "", false, ErrBadActivityTime
		}
		if endOfDay {
			return store.Stamp(t.AddDate(0, 0, 1)), true, nil
		}
		return store.Stamp(t), false, nil
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return "", false, ErrBadActivityTime
	}
	return store.Stamp(t), false, nil
}

func encodeActivityCursor(ev ActivityEvent) string {
	b, _ := json.Marshal(activityCursor{At: ev.At, Source: ev.Source, ID: ev.ID})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeActivityCursor(raw string) (*activityCursor, error) {
	if raw == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(b) == 0 {
		return nil, ErrBadCursor
	}
	var c activityCursor
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, ErrBadCursor
	}
	if c.At == "" || c.ID == "" || (c.Source != "vault" && c.Source != "team") {
		return nil, ErrBadCursor
	}
	if _, err := time.Parse(time.RFC3339Nano, c.At); err != nil {
		return nil, ErrBadCursor
	}
	return &c, nil
}
