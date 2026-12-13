// SPDX-License-Identifier: AGPL-3.0-only

package web

// The server admin's view of the teams (US-SH3.4.2): list, detail, removing
// a member, revoking an invitation. Nothing here adds anyone or confirms
// (AC5); refusals answer {error} as the team routes do.

import (
	"net/http"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/teams"
)

// adminTeams answers GET /api/admin/teams (API-ADMIN-TEAMS, AC1).
func (s *Server) adminTeams(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	list, err := teams.AdminTeams(r.Context(), s.store, r.URL.Query().Get("q"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"teams": list})
}

// adminTeam answers GET /api/admin/teams/{id} (API-ADMIN-TEAM, AC2).
func (s *Server) adminTeam(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	out, err := teams.AdminTeamByID(r.Context(), s.store, r.PathValue("id"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// adminTeamRemove answers DELETE /api/admin/teams/{id}/members/{userId}
// (API-ADMIN-TEAM-MEMBER-REMOVE, AC2, AC3).
func (s *Server) adminTeamRemove(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	teamID, userID := r.PathValue("id"), r.PathValue("userId")
	if err := teams.AdminRemove(r.Context(), s.store, actor.ID, teamID, userID); err != nil {
		s.vaultFail(w, r, err)
		return
	}
	s.log.Info("team member removed by the server admin", "team_id", teamID, "user_id", userID, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	ok(w)
}

// adminTeamInviteRevoke answers DELETE /api/admin/teams/{id}/invites/{inviteId}
// (API-ADMIN-TEAM-INVITE-REVOKE, AC2).
func (s *Server) adminTeamInviteRevoke(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	teamID, inviteID := r.PathValue("id"), r.PathValue("inviteId")
	if err := teams.AdminRevokeInvite(r.Context(), s.store, actor.ID, teamID, inviteID); err != nil {
		s.vaultFail(w, r, err)
		return
	}
	s.log.Info("team invitation revoked by the server admin", "team_id", teamID, "invite_id", inviteID, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	ok(w)
}
