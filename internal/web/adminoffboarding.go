// SPDX-License-Identifier: AGPL-3.0-only

package web

// What an account could open in the teams' vaults, for the server admin who
// removes or locks it (US-P133.1.1).

import (
	"net/http"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/teams"
)

// adminUserOffboarding answers GET /api/admin/users/{id}/offboarding
// (API-ADMIN-USER-OFFBOARDING).
func (s *Server) adminUserOffboarding(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	out, err := teams.Offboard(r.Context(), s.store, r.PathValue("id"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
