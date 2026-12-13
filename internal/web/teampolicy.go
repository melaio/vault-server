// SPDX-License-Identifier: AGPL-3.0-only

package web

// The host-level permission to create teams: an admin sets who may make one,
// default everyone (API-ADMIN-TEAM-POLICY-GET, API-ADMIN-TEAM-POLICY-PUT,
// API-TEAM-PERMISSIONS).

import (
	"net/http"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/teams"
)

// teamPermissions answers GET /api/teams/permissions (API-TEAM-PERMISSIONS):
// whether this account may create a team.
func (s *Server) teamPermissions(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	allowed, err := teams.CanCreate(r.Context(), s.store, sess.User.ID)
	if err != nil {
		s.failJSON(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"canCreate": allowed})
}

// adminTeamPolicy answers GET /api/admin/team-policy
// (API-ADMIN-TEAM-POLICY-GET).
func (s *Server) adminTeamPolicy(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	p, err := teams.PolicyOf(r.Context(), s.store)
	if err != nil {
		s.apiFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// adminTeamPolicyPut answers PUT /api/admin/team-policy
// (API-ADMIN-TEAM-POLICY-PUT): {"mode":"all"} or
// {"mode":"list","userIds":["…"]}.
func (s *Server) adminTeamPolicyPut(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	var in struct {
		Mode    string   `json:"mode"`
		UserIDs []string `json:"userIds"`
	}
	if err := readJSONBody(w, r, teamBodyMax, &in); err != nil {
		writeError(w, http.StatusBadRequest, "send mode and userIds as JSON")
		return
	}
	p, err := teams.SetPolicy(r.Context(), s.store, in.Mode, in.UserIDs)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	s.log.Info("team creation policy changed", "mode", p.Mode, "accounts", len(p.Users), "by", actor.ID, "ip", s.cfg.ClientIP(r))
	writeJSON(w, http.StatusOK, p)
}
