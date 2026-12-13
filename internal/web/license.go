// SPDX-License-Identifier: AGPL-3.0-only

// The license key (US-SH2.1.2): API-ADMIN-LICENSE-*, which the console's
// SCR-ADMIN-LICENSE calls (US-SH3.1.1 AC5).
// The key itself is never logged, only its licenseId (SH2, NFR).

package web

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/melaio/vault-server/internal/license"
)

// licenseView is the body of API-ADMIN-LICENSE-GET, -PUT and -DELETE.
type licenseView struct {
	license.Status
	Used   int    `json:"used"`
	Source string `json:"source"`
}

func (s *Server) licenseNow(ctx context.Context) (licenseView, error) {
	st, err := s.license.State(ctx)
	if err != nil {
		return licenseView{}, err
	}
	used, err := s.auth.Used(ctx)
	if err != nil {
		return licenseView{}, err
	}
	return licenseView{Status: st.Status, Used: used, Source: st.Source}, nil
}

// announceLicense logs what LICENSE_KEY gives, or why it was refused.
func (s *Server) announceLicense() {
	if s.cfg.LicenseKey == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := s.license.State(ctx)
	switch {
	case err != nil:
		s.log.Warn("couldn't read the license", "err", err)
	case st.Refused != nil:
		s.log.Warn("LICENSE_KEY was refused: the server runs on the free plan", "reason", st.Refused.Error())
	default:
		s.log.Info("license", "license_id", st.LicenseID, "plan", st.Plan, "seats", st.Seats, "grace", st.Grace)
	}
}

// adminLicense answers GET /api/admin/license (API-ADMIN-LICENSE-GET, AC2).
func (s *Server) adminLicense(w http.ResponseWriter, r *http.Request) {
	// US-SH3.1.1 AC5: the console reads it with the browser's device token.
	if _, err := s.adminActor(w, r); err != nil {
		s.fail(w, r, input{json: true}, err, "", pageData{})
		return
	}
	v, err := s.licenseNow(r.Context())
	if err != nil {
		s.fail(w, r, input{json: true}, err, "", pageData{})
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// adminLicensePut saves a key: PUT /api/admin/license {key}
// (API-ADMIN-LICENSE-PUT, AC3).
func (s *Server) adminLicensePut(w http.ResponseWriter, r *http.Request) {
	s.changeLicense(w, r, "license key saved", func(ctx context.Context, in input) (license.State, error) {
		return s.license.Set(ctx, in.get("key"))
	})
}

// adminLicenseDelete removes the saved key: DELETE /api/admin/license
// (API-ADMIN-LICENSE-DELETE, AC4).
func (s *Server) adminLicenseDelete(w http.ResponseWriter, r *http.Request) {
	s.changeLicense(w, r, "license key removed", func(ctx context.Context, _ input) (license.State, error) {
		return s.license.Clear(ctx)
	})
}

// changeLicense runs a change of the key for an admin (session or device
// token) and answers the license as it is now, in JSON.
func (s *Server) changeLicense(w http.ResponseWriter, r *http.Request, done string, change func(context.Context, input) (license.State, error)) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	in.json = true
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "", pageData{})
		return
	}
	actor, err := s.adminActor(w, r)
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	st, err := change(r.Context(), in)
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	s.log.Info(done, "license_id", st.LicenseID, "plan", st.Plan, "seats", st.Seats, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	v, err := s.licenseNow(r.Context())
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// licensePage is the license with its expiry day and the warning to show.
type licensePage struct {
	licenseView
	Expires, Warning string
	FromEnv          bool
}

// warnBefore: the page warns this long before a key runs out (AC1).
const warnBefore = 30 * 24 * time.Hour

func newLicensePage(v licenseView, now time.Time) *licensePage {
	p := &licensePage{licenseView: v, FromEnv: v.Source == license.SourceEnv}
	if v.ExpiresAt.IsZero() {
		return p
	}
	day := func(t time.Time) string { return t.UTC().Format("2006-01-02") }
	p.Expires = day(v.ExpiresAt)
	switch {
	case v.Plan == license.PlanExpired:
		p.Warning = fmt.Sprintf("This license expired on %s: new users are limited to the free %d again. Everyone keeps their vault.", p.Expires, license.FreeSeats)
	case v.Grace:
		p.Warning = fmt.Sprintf("This license expired on %s. Its seats stay until %s: renew it before then.", p.Expires, day(v.ExpiresAt.Add(license.GracePeriod)))
	case v.ExpiresAt.Sub(now) <= warnBefore:
		p.Warning = fmt.Sprintf("This license runs out on %s: renew it to keep its seats.", p.Expires)
	}
	return p
}
