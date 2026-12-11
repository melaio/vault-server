// SPDX-License-Identifier: AGPL-3.0-only

// The license key (US-SH2.1.2): SCR-ADMIN-LICENSE and API-ADMIN-LICENSE-*.
// The key itself is never logged, only its licenseId (SH2, NFR).

package web

import (
	"context"
	"fmt"
	"net/http"
	"strings"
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
	if _, err := s.admin(w, r); err != nil {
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

// adminLicenseForm is the form of SCR-ADMIN-LICENSE: POST /admin/license with
// key, or with action=remove (API-ADMIN-LICENSE-FORM).
func (s *Server) adminLicenseForm(w http.ResponseWriter, r *http.Request) {
	s.changeLicense(w, r, "license key changed", func(ctx context.Context, in input) (license.State, error) {
		if in.get("action") == "remove" {
			return s.license.Clear(ctx)
		}
		return s.license.Set(ctx, in.get("key"))
	})
}

func (s *Server) changeLicense(w http.ResponseWriter, r *http.Request, done string, change func(context.Context, input) (license.State, error)) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		in.json = true
	}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "", pageData{})
		return
	}
	sess, err := s.admin(w, r)
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	d := pageData{User: &sess.User}
	st, err := change(r.Context(), in)
	if err != nil {
		if in.json || errStatus(err) == http.StatusInternalServerError {
			s.fail(w, r, in, err, "", d)
			return
		}
		d.Error = err.Error()
		s.renderLicense(w, r, errStatus(err), d)
		return
	}
	s.log.Info(done, "license_id", st.LicenseID, "plan", st.Plan, "seats", st.Seats, "by", sess.User.ID, "ip", s.cfg.ClientIP(r))
	if !in.json {
		http.Redirect(w, r, s.cfg.URL("/admin/license"), http.StatusSeeOther)
		return
	}
	v, err := s.licenseNow(r.Context())
	if err != nil {
		s.fail(w, r, in, err, "", d)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// adminLicensePage shows SCR-ADMIN-LICENSE (AC1).
func (s *Server) adminLicensePage(w http.ResponseWriter, r *http.Request) {
	sess, err := s.session(w, r)
	if err != nil {
		s.toSignIn(w, r, "/admin/license", err)
		return
	}
	d := pageData{User: &sess.User}
	if !sess.User.Admin() {
		d.Denied = true
		s.fail(w, r, input{}, errNotAdmin, "license", d)
		return
	}
	s.renderLicense(w, r, http.StatusOK, d)
}

func (s *Server) renderLicense(w http.ResponseWriter, r *http.Request, status int, d pageData) {
	v, err := s.licenseNow(r.Context())
	if err != nil {
		s.fail(w, r, input{}, err, "", pageData{})
		return
	}
	d.License = newLicensePage(v, time.Now())
	s.render(w, status, "license", d)
}

// licensePage is what SCR-ADMIN-LICENSE shows.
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
