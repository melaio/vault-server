// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/license"
)

// keyChecker stands in for the EE module: "GOOD" is a key for 20 users that
// runs out at expires; every other non-empty key is refused.
type keyChecker struct{ expires time.Time }

func (keyChecker) Edition() string { return "ee" }

func (c keyChecker) Check(key string, _ time.Time) (license.Status, error) {
	switch key {
	case "":
		return license.Free(), nil
	case "GOOD":
		return license.Status{Plan: license.PlanTeam, Seats: 20, LicenseID: "lic-1", Customer: "Example Co", ExpiresAt: c.expires}, nil
	}
	return license.Free(), errors.New("that license key isn't valid")
}

func licenseViewOf(plan license.Plan, expires time.Time, grace bool) licenseView {
	return licenseView{
		Status: license.Status{Plan: plan, Seats: 20, LicenseID: "lic-1", Customer: "Example Co", ExpiresAt: expires, Grace: grace},
		Used:   3,
		Source: license.SourceAdmin,
	}
}

// US-SH2.1.2 AC1: the page warns when a key runs out within 30 days, while it
// is in its grace period and after that.
func TestLicensePageWarning(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	cases := map[string]struct {
		view licenseView
		warn string
	}{
		"far":     {licenseViewOf(license.PlanTeam, now.Add(45*day), false), ""},
		"soon":    {licenseViewOf(license.PlanTeam, now.Add(30*day), false), "runs out on 2027-01-10"},
		"grace":   {licenseViewOf(license.PlanTeam, now.Add(-day), true), "seats stay until"},
		"expired": {licenseViewOf(license.PlanExpired, now.Add(-30*day), false), "expired on 2026-11-11"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := newLicensePage(c.view, now)
			if c.warn == "" && p.Warning != "" {
				t.Fatalf("warning = %q, want none", p.Warning)
			}
			if !strings.Contains(p.Warning, c.warn) {
				t.Fatalf("warning = %q, want %q", p.Warning, c.warn)
			}
			if want := c.view.ExpiresAt.Format("2006-01-02"); p.Expires != want {
				t.Fatalf("expires = %q, want %q", p.Expires, want)
			}
		})
	}
	if p := newLicensePage(licenseView{Status: license.Free()}, now); p.Expires != "" || p.Warning != "" {
		t.Fatalf("free page = %+v", p)
	}
}

// US-SH2.1.2 AC1: SCR-ADMIN-LICENSE shows the plan, the seats in use, the key
// owner, the expiry and the warning, and says the key comes from LICENSE_KEY.
func TestAdminLicensePage(t *testing.T) {
	expires := time.Now().Add(10 * 24 * time.Hour)
	license.Register(keyChecker{expires: expires})
	t.Cleanup(func() { license.Register(nil) })
	a := newAuthServer(t, map[string]string{"LICENSE_KEY": "GOOD"})
	admin := a.setupAdmin(t)
	res, body := a.call(t, "GET", "/admin/license", nil, bearer(admin))
	if res.StatusCode != 200 {
		t.Fatalf("GET /admin/license = %d %s", res.StatusCode, body)
	}
	for _, want := range []string{
		`id="plan">team`,
		`id="seats">1 / 20`,
		`id="customer">Example Co`,
		`id="license-id">lic-1`,
		`id="expires">` + expires.UTC().Format("2006-01-02"),
		`id="warning"`,
		"The key comes from the LICENSE_KEY setting",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page does not contain %q:\n%s", want, body)
		}
	}
}
