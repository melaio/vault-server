// SPDX-License-Identifier: AGPL-3.0-only

package teams

// The host-level permission to create teams (API-ADMIN-TEAM-POLICY-GET): an
// admin sets it in the console and it defaults to every account. It lives in
// server_meta, as the license key does, so an upgrade needs no migration.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/store"
)

// The policy's modes (API-ADMIN-TEAM-POLICY-GET) and the most accounts a list
// holds.
const (
	PolicyAll  = "all"
	PolicyList = "list"
	PolicyMax  = 500

	policyMeta = "team_create_policy"
)

// Policy is who may create a team: everyone (PolicyAll), or the accounts in
// Users (PolicyList). A server admin may always create one.
type Policy struct {
	Mode  string       `json:"mode"`
	Users []PolicyUser `json:"users"`
}

// PolicyUser is a live account in a PolicyList policy.
type PolicyUser struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

// storedPolicy is what server_meta keeps: ids only, so an account shows its
// current name and email.
type storedPolicy struct {
	Mode    string   `json:"mode"`
	UserIDs []string `json:"userIds"`
}

// PolicyOf reads the policy; no setting yet means everyone (the default).
func PolicyOf(ctx context.Context, st *store.Store) (*Policy, error) {
	var raw string
	err := st.DB.QueryRowContext(ctx, st.Rebind(`SELECT value FROM server_meta WHERE key = ?`), policyMeta).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return &Policy{Mode: PolicyAll, Users: []PolicyUser{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var saved storedPolicy
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return nil, err
	}
	if saved.Mode != PolicyList {
		return &Policy{Mode: PolicyAll, Users: []PolicyUser{}}, nil
	}
	users, err := policyUsers(ctx, st, saved.UserIDs)
	if err != nil {
		return nil, err
	}
	return &Policy{Mode: PolicyList, Users: users}, nil
}

// policyUsers is the live accounts among ids, in the order given. An id with
// no live account is left out: it can't create a team either way.
func policyUsers(ctx context.Context, st *store.Store, ids []string) ([]PolicyUser, error) {
	out := []PolicyUser{}
	for _, id := range ids {
		var u PolicyUser
		err := st.DB.QueryRowContext(ctx, st.Rebind(`SELECT id, email, name FROM "user" WHERE id = ? AND disabled_at IS NULL AND pending_at IS NULL`), id).
			Scan(&u.ID, &u.Email, &u.Name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

// SetPolicy writes the policy for mode and userIDs, checking each account:
// 400 for a mode that isn't all or list, or an id with no live account.
func SetPolicy(ctx context.Context, st *store.Store, mode string, userIDs []string) (*Policy, error) {
	if mode != PolicyAll && mode != PolicyList {
		return nil, refuse(400, "mode must be all or list")
	}
	if len(userIDs) > PolicyMax {
		return nil, refuse(400, "a policy lists at most 500 accounts")
	}
	ids := make([]string, 0, len(userIDs))
	seen := map[string]bool{}
	for _, id := range userIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		var n int
		err := st.DB.QueryRowContext(ctx, st.Rebind(`SELECT count(*) FROM "user" WHERE id = ? AND disabled_at IS NULL AND pending_at IS NULL`), id).Scan(&n)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, refuse(400, "that account doesn't exist")
		}
		ids = append(ids, id)
	}
	raw, err := json.Marshal(storedPolicy{Mode: mode, UserIDs: ids})
	if err != nil {
		return nil, err
	}
	if _, err := st.DB.ExecContext(ctx, st.Rebind(`INSERT INTO server_meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`), policyMeta, string(raw)); err != nil {
		return nil, err
	}
	return PolicyOf(ctx, st)
}

// CanCreate reports whether userID may make a team: always for a server admin,
// and by the policy for everyone else. A locked or pending account gets false.
func CanCreate(ctx context.Context, st *store.Store, userID string) (bool, error) {
	var role string
	err := st.DB.QueryRowContext(ctx, st.Rebind(`SELECT role FROM "user" WHERE id = ? AND disabled_at IS NULL AND pending_at IS NULL`), userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if role == auth.RoleAdmin {
		return true, nil
	}
	p, err := PolicyOf(ctx, st)
	if err != nil {
		return false, err
	}
	if p.Mode == PolicyAll {
		return true, nil
	}
	for _, u := range p.Users {
		if u.ID == userID {
			return true, nil
		}
	}
	return false, nil
}
