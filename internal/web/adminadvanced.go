// SPDX-License-Identifier: AGPL-3.0-only

package web

// The admin's advanced account management: one account's detail, ending its
// sessions, revoking its browsers, deleting it, bulk actions and the CSV
// export (API-ADMIN-USER, API-ADMIN-USER-DELETE,
// API-ADMIN-USER-SESSIONS-DELETE, API-ADMIN-USER-SESSION-DELETE,
// API-ADMIN-USER-DEVICE-DELETE, API-ADMIN-USERS-BULK, API-ADMIN-USERS-EXPORT).

import (
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/melaio/vault-server/internal/auth"
)

// maxBulkUsers bounds one bulk request.
const maxBulkUsers = 200

// errBadBulk is a bulk request that names no known action or no accounts.
var errBadBulk = errors.New("send 1 to 200 accounts and an action of lock, unlock, approve, reject or role")

// userQueryOf reads the admin's list filters from the query string.
func userQueryOf(r *http.Request) auth.UserQuery {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	return auth.UserQuery{
		Status: q.Get("status"), Q: q.Get("q"), Cursor: q.Get("cursor"),
		Role: q.Get("role"), Team: q.Get("team"),
		From: q.Get("from"), To: q.Get("to"),
		Sort: q.Get("sort"), Dir: q.Get("dir"), Limit: limit,
	}
}

// mailApproval tells an approved account that it can sign in.
func (s *Server) mailApproval(ctx context.Context, u *auth.User) bool {
	return s.mail(ctx, "approval", bilingualMail(u.Email,
		"Your Melaio Vault account is ready / Tài khoản Melaio Vault đã sẵn sàng",
		"An admin approved your account: you can sign in now.",
		"Admin đã duyệt tài khoản của bạn: bạn đăng nhập được rồi.",
		"Sign in / Đăng nhập", s.cfg.URL("/auth/sign-in")))
}

// adminUser answers GET /api/admin/users/{id} (API-ADMIN-USER): the account,
// its browsers, its live sessions and its teams.
func (s *Server) adminUser(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	d, err := s.auth.AdminUserByID(r.Context(), r.PathValue("id"))
	if err != nil {
		s.apiFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// adminUserDelete answers DELETE /api/admin/users/{id}
// (API-ADMIN-USER-DELETE): the account and everything it owns. The caller's
// own account and the last admin stay.
func (s *Server) adminUserDelete(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	id := r.PathValue("id")
	if err := s.auth.DeleteUser(r.Context(), actor.ID, id); err != nil {
		s.apiFail(w, r, err)
		return
	}
	s.log.Info("account deleted", "user_id", id, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	ok(w)
}

// adminUserSessionsDelete answers DELETE /api/admin/users/{id}/sessions
// (API-ADMIN-USER-SESSIONS-DELETE): every session of the account ends.
func (s *Server) adminUserSessionsDelete(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	id := r.PathValue("id")
	n, err := s.auth.DeleteUserSessions(r.Context(), id)
	if err != nil {
		s.apiFail(w, r, err)
		return
	}
	s.log.Info("account sessions ended", "user_id", id, "ended", n, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ended": n})
}

// adminUserSessionDelete answers DELETE /api/admin/users/{id}/sessions/{sid}
// (API-ADMIN-USER-SESSION-DELETE): one session of the account ends.
func (s *Server) adminUserSessionDelete(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	id, sid := r.PathValue("id"), r.PathValue("sid")
	if err := s.auth.DeleteUserSession(r.Context(), id, sid); err != nil {
		s.apiFail(w, r, err)
		return
	}
	s.log.Info("account session ended", "user_id", id, "session_id", sid, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	ok(w)
}

// adminUserDeviceDelete answers DELETE /api/admin/users/{id}/devices/{did}
// (API-ADMIN-USER-DEVICE-DELETE): one browser of the account is revoked.
func (s *Server) adminUserDeviceDelete(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	id, did := r.PathValue("id"), r.PathValue("did")
	if err := s.pair.Revoke(r.Context(), id, did, s.cfg.ClientIP(r)); err != nil {
		s.apiFail(w, r, err)
		return
	}
	s.log.Info("account browser revoked", "user_id", id, "device_id", did, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	ok(w)
}

// bulkAccountBody is API-ADMIN-USERS-BULK's request.
type bulkAccountBody struct {
	Action string   `json:"action"`
	IDs    []string `json:"ids"`
	Role   string   `json:"role"`
}

// adminUsersBulk answers POST /api/admin/users/bulk (API-ADMIN-USERS-BULK):
// the same action on many accounts. It reports each one, so a refusal on one
// doesn't hide the rest.
func (s *Server) adminUsersBulk(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	var body bulkAccountBody
	if err := readJSONBody(w, r, maxBody, &body); err != nil {
		s.apiFail(w, r, errBadBulk)
		return
	}
	switch body.Action {
	case "lock", "unlock", "approve", "reject":
	case "role":
		if body.Role != "admin" && body.Role != "user" {
			s.apiFail(w, r, auth.ErrBadRole)
			return
		}
	default:
		s.apiFail(w, r, errBadBulk)
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > maxBulkUsers {
		s.apiFail(w, r, errBadBulk)
		return
	}
	type failure struct {
		ID    string `json:"id"`
		Error string `json:"error"`
	}
	failed := []failure{}
	done := 0
	for _, id := range body.IDs {
		var err error
		switch body.Action {
		case "lock":
			err = s.auth.SetLocked(r.Context(), actor.ID, id, true)
		case "unlock":
			err = s.auth.SetLocked(r.Context(), actor.ID, id, false)
		case "approve":
			var u *auth.User
			if u, err = s.auth.Approve(r.Context(), id); err == nil {
				s.mailApproval(r.Context(), u)
			}
		case "reject":
			_, err = s.auth.Reject(r.Context(), id)
		case "role":
			err = s.auth.SetRole(r.Context(), id, body.Role)
		}
		if err != nil {
			failed = append(failed, failure{ID: id, Error: err.Error()})
			continue
		}
		done++
		s.log.Info("bulk account action", "action", body.Action, "user_id", id, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": len(failed) == 0, "done": done, "failed": failed})
}

// adminUsersExport answers GET /api/admin/users/export
// (API-ADMIN-USERS-EXPORT): every account the same filters match, as CSV.
func (s *Server) adminUsersExport(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	q := userQueryOf(r)
	q.Limit = auth.MaxExport
	users, err := s.auth.ExportUsers(r.Context(), q)
	if err != nil {
		s.apiFail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="users-`+time.Now().UTC().Format("2006-01-02")+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write([]byte("\ufeff")); err != nil {
		return
	}
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"email", "name", "role", "status", "createdAt", "lastSeenAt", "lastIp", "devices", "teams"})
	for _, u := range users {
		seen := ""
		if u.LastSeenAt != nil {
			seen = *u.LastSeenAt
		}
		if err := cw.Write([]string{u.Email, u.Name, u.Role, u.Status, u.CreatedAt, seen, u.LastIP,
			strconv.Itoa(u.Devices), strconv.Itoa(u.Teams)}); err != nil {
			break
		}
	}
	cw.Flush()
}
