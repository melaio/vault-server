// SPDX-License-Identifier: AGPL-3.0-only

package web

// The server admin's read-only activity log (API-ADMIN-ACTIVITY).

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/melaio/vault-server/internal/auth"
)

// adminActivity answers GET /api/admin/activity (API-ADMIN-ACTIVITY).
func (s *Server) adminActivity(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	q := r.URL.Query()
	limit := 0
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > auth.ActivityMaxLimit {
			s.apiFail(w, r, auth.ErrBadLimit)
			return
		}
		limit = n
	}
	page, err := s.auth.AdminActivity(r.Context(), auth.ActivityQuery{
		Source: q.Get("source"),
		Actor:  q.Get("actor"),
		Action: q.Get("action"),
		Q:      q.Get("q"),
		From:   q.Get("from"),
		To:     q.Get("to"),
		Limit:  limit,
		Cursor: q.Get("cursor"),
	})
	if err != nil {
		s.apiFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}
