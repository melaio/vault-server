// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"net/http"
	"strings"

	"github.com/melaio/vault-server/internal/license"
	"github.com/melaio/vault-server/internal/pair"
	"github.com/melaio/vault-server/internal/version"
)

// serverInfo answers GET /api/server/info (API-SERVER-INFO,
// docs/api/API-SERVER-INFO.md): tells a client it talks to a self-hosted
// Melaio Vault server. No sign-in needed (US-SH2.4.1 AC1). An admin, by session
// or device token, also gets the license fields (AC2); anyone else, or a
// wrong token, gets the same four fields and never a 401 (AC3). Nothing here
// turns a personal feature off (AC4).
func (s *Server) serverInfo(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{
		"selfHosted": true,
		"edition":    license.Current().Edition(),
		"version":    version.Version,
		// US-SH3.3.1 AC6: whether a client shows Create an account.
		"signupMode": s.cfg.SignupMode,
		// ORG_NAME, shown under the app's title by a client (P112.2.1).
		"orgName": s.cfg.OrgName,
	}
	// The feature toggles, for everyone: a client hides what is off.
	if f, err := s.flags(r.Context()); err != nil {
		s.log.Error("server info: read the features", "err", err)
	} else {
		body["features"] = f
	}
	if s.adminCaller(w, r) {
		if v, err := s.licenseNow(r.Context()); err != nil {
			s.log.Error("server info: read the license", "err", err)
		} else {
			var expires any
			if !v.ExpiresAt.IsZero() {
				expires = v.ExpiresAt
			}
			body["plan"], body["seats"], body["used"] = v.Plan, v.Seats, v.Used
			body["inviteBlocked"], body["grace"], body["expiresAt"] = v.Used >= v.Seats, v.Grace, expires
		}
	}
	writeJSON(w, http.StatusOK, body)
}

// adminCaller reports whether the caller is an admin, by a device token
// (mld_…, US-SH1.3.1) or a session. Any failure is a no.
func (s *Server) adminCaller(w http.ResponseWriter, r *http.Request) bool {
	ctx := r.Context()
	if tok := bearerToken(r); strings.HasPrefix(tok, pair.TokenPrefix) {
		_, userID, err := s.auth.DeviceByToken(ctx, tok)
		if err != nil {
			return false
		}
		ok, err := s.auth.IsAdmin(ctx, userID)
		return err == nil && ok
	}
	sess, err := s.session(w, r)
	return err == nil && sess.User.Admin()
}
