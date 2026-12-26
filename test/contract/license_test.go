// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/license"
)

const seatsFull = "this server has reached its user limit: ask your admin to add seats"

// testChecker stands in for the EE module: "TEST.<seats>.<days>" is a key for
// <seats> users that runs out <days> days from now (negative: in the past).
type testChecker struct{}

func (testChecker) Edition() string { return "ee" }

func (testChecker) Check(key string, now time.Time) (license.Status, error) {
	if key == "" {
		return license.Free(), nil
	}
	var seats, days int
	if _, err := fmt.Sscanf(key, "TEST.%d.%d", &seats, &days); err != nil {
		return license.Free(), errors.New("that license key isn't valid")
	}
	return license.Status{Plan: license.PlanTeam, Seats: seats, LicenseID: "lic-test", Customer: "Example Co", ExpiresAt: now.AddDate(0, 0, days)}, nil
}

// withChecker registers testChecker in the in-process servers.
func withChecker(t *testing.T) {
	t.Helper()
	if os.Getenv("BASE_URL") != "" {
		t.Skip("registers a license checker in the in-process server")
	}
	// Put back the Checker in use (the EE one in the ee edition), not core.
	prev := license.Current()
	license.Register(testChecker{})
	t.Cleanup(func() { license.Register(prev) })
}

func seatInvite(t *testing.T, tg target, admin, email string) (*http.Response, string, map[string]any) {
	t.Helper()
	return call(t, "POST", tg.base+"/api/admin/invites", map[string]string{"email": email}, admin)
}

func mustInvite(t *testing.T, tg target, admin, email string) map[string]any {
	t.Helper()
	res, body, j := seatInvite(t, tg, admin, email)
	if res.StatusCode != 201 {
		t.Fatalf("invite %s = %d %s", email, res.StatusCode, body)
	}
	return j
}

// joinBy signs up with the link of an API-ADMIN-INVITE answer and returns the
// new session token.
func joinBy(t *testing.T, tg target, inv map[string]any) string {
	t.Helper()
	link, _ := inv["link"].(string)
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	res, body, j := call(t, "POST", tg.base+"/auth/sign-up", map[string]string{"invite": u.Query().Get("invite"), "password": "member password 3"}, "")
	tok, _ := j["token"].(string)
	if res.StatusCode != 201 || tok == "" {
		t.Fatalf("sign-up = %d %s", res.StatusCode, body)
	}
	return tok
}

func openSignUp(t *testing.T, tg target, email string) (*http.Response, string, map[string]any) {
	t.Helper()
	return call(t, "POST", tg.base+"/auth/sign-up", map[string]string{"email": email, "password": "member password 3"}, "")
}

// US-SH2.2.1: a server without a key takes 5 users; the 6th gets 402.
func TestSeatLimit(t *testing.T) {
	selfHostOnly(t, "the user limit is the self-host server's own")
	for _, tg := range targetsWith(t, map[string]string{"OPEN_SIGNUP": "true"}) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			var members []string
			for i := 1; i <= 3; i++ {
				res, body, j := openSignUp(t, tg, fmt.Sprintf("m%d@example.com", i))
				tok, _ := j["token"].(string)
				if res.StatusCode != 201 || tok == "" {
					t.Fatalf("sign-up %d = %d %s", i, res.StatusCode, body)
				}
				members = append(members, tok)
			}
			inv := mustInvite(t, tg, admin, "i1@example.com") // the 5th seat
			res, body, j := seatInvite(t, tg, admin, "i2@example.com")
			wantError(t, "6th invite", res, body, j, 402, seatsFull)
			res, body, j = openSignUp(t, tg, "m4@example.com")
			wantError(t, "6th sign-up", res, body, j, 402, seatsFull)
			joinBy(t, tg, inv) // the invite holds its seat

			// AC1: locking an account gives its seat back at once.
			id := userID(t, tg, members[0])
			if res, body, _ := call(t, "POST", tg.base+"/api/admin/users/"+id+"/lock", map[string]string{}, admin); res.StatusCode != 200 {
				t.Fatalf("lock = %d %s", res.StatusCode, body)
			}
			mustInvite(t, tg, admin, "i2@example.com")
			// AC3: unlocking needs a seat.
			res, body, j = call(t, "POST", tg.base+"/api/admin/users/"+id+"/unlock", map[string]string{}, admin)
			wantError(t, "unlock when full", res, body, j, 402, seatsFull)

			// AC4: the users who are in keep working.
			for _, tok := range append(members[1:], admin) {
				for _, p := range []string{"/api/auth/get-session", "/api/teams", "/api/vault"} {
					if res, body, _ := call(t, "GET", tg.base+p, nil, tok); res.StatusCode != 200 {
						t.Fatalf("GET %s when full = %d %s", p, res.StatusCode, body)
					}
				}
			}
		})
	}
}

// US-SH2.2.1 AC4: a key that gives fewer seats than the accounts there are
// blocks no one who is in — sign-in, sync, edit, export, pairing, recovery and
// a team invite all work — and only a new user is refused.
func TestSeatLimitOverLimit(t *testing.T) {
	selfHostOnly(t, "the user limit is the self-host server's own")
	withChecker(t)
	for _, tg := range targetsWith(t, map[string]string{"OPEN_SIGNUP": "true"}) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			var members []string
			for i := 1; i <= 3; i++ {
				res, body, j := openSignUp(t, tg, fmt.Sprintf("m%d@example.com", i))
				tok, _ := j["token"].(string)
				if res.StatusCode != 201 || tok == "" {
					t.Fatalf("sign-up %d = %d %s", i, res.StatusCode, body)
				}
				members = append(members, tok)
			}
			if res, body, j := call(t, "PUT", tg.base+"/api/admin/license", map[string]string{"key": "TEST.2.30"}, admin); res.StatusCode != 200 || j["seats"] != 2.0 || j["used"] != 4.0 {
				t.Fatalf("the smaller key = %d %s", res.StatusCode, body)
			}
			res, body, j := seatInvite(t, tg, admin, "i9@example.com")
			wantError(t, "invite over the limit", res, body, j, 402, seatsFull)

			// AC4: everyone who is in signs in and uses the vault.
			for i := range members {
				res, body, _ := call(t, "POST", tg.base+"/auth/sign-in",
					map[string]string{"email": fmt.Sprintf("m%d@example.com", i+1), "password": "member password 3"}, "")
				if res.StatusCode != 200 {
					t.Fatalf("sign-in over the limit = %d %s", res.StatusCode, body)
				}
			}
			res, body, j = putEntry(t, tg, members[0], "entry-0001", "", entry("Login", "Y2lwaGVy"), create)
			wantPut(t, "edit over the limit", res, body, j, "entry-0001", 1)
			res, body, j = call(t, "GET", tg.base+"/api/vault", nil, members[0])
			if entries, _ := j["entries"].([]any); res.StatusCode != 200 || len(entries) != 1 {
				t.Fatalf("sync over the limit = %d %s", res.StatusCode, body)
			}
			pairDevice(t, tg, admin, newBrowser(extRedirect))
			putRecovery(t, tg, admin, 1)
			res, body, j = call(t, "POST", tg.base+"/api/teams", map[string]string{"name": "Ops"}, admin)
			teamID, _ := j["id"].(string)
			if res.StatusCode != 201 || teamID == "" {
				t.Fatalf("team over the limit = %d %s", res.StatusCode, body)
			}
			res, body, _ = call(t, "POST", tg.base+"/api/teams/"+teamID+"/invites", map[string]string{"email": "m1@example.com", "role": "member"}, admin)
			if res.StatusCode != 201 {
				t.Fatalf("team invite over the limit = %d %s", res.StatusCode, body)
			}
		})
	}
}

// US-SH2.1.2: API-ADMIN-LICENSE-GET, -PUT and -DELETE.
func TestLicenseAdmin(t *testing.T) {
	selfHostOnly(t, "the license is the self-host server's own")
	withChecker(t)
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			u := tg.base + "/api/admin/license"
			res, body, j := call(t, "GET", u, nil, admin)
			if res.StatusCode != 200 || j["plan"] != "free" || j["seats"] != 5.0 || j["used"] != 1.0 || j["source"] != "none" || j["grace"] != false {
				t.Fatalf("GET without a key = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "PUT", u, map[string]string{"key": "nope"}, admin)
			wantError(t, "bad key", res, body, j, 400, "that license key isn't valid")
			res, body, j = call(t, "PUT", u, map[string]string{"key": "TEST.20.365"}, admin)
			if res.StatusCode != 200 || j["plan"] != "team" || j["seats"] != 20.0 || j["source"] != "admin" || j["licenseId"] != "lic-test" || j["customer"] != "Example Co" || j["expiresAt"] == nil {
				t.Fatalf("PUT a good key = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "PUT", u, map[string]string{"key": "nope"}, admin)
			wantError(t, "bad key after a good one", res, body, j, 400, "that license key isn't valid")
			if _, body, j := call(t, "GET", u, nil, admin); j["seats"] != 20.0 {
				t.Fatalf("a refused key replaced the good one: %s", body)
			}

			// 20 seats: the 6th user gets in.
			var first map[string]any
			for i := 1; i <= 5; i++ {
				inv := mustInvite(t, tg, admin, fmt.Sprintf("i%d@example.com", i))
				if first == nil {
					first = inv
				}
			}
			member := joinBy(t, tg, first)
			for _, m := range []string{"GET", "PUT", "DELETE"} {
				var in any
				if m == "PUT" {
					in = map[string]string{"key": "TEST.50.365"}
				}
				res, body, j := call(t, m, u, in, member)
				wantError(t, m+" by a member", res, body, j, 403, "only an admin can do that")
			}
			res, body, j = call(t, "GET", u, nil, "")
			wantError(t, "GET without a session", res, body, j, 401, "sign in first")

			res, body, j = call(t, "DELETE", u, nil, admin)
			if res.StatusCode != 200 || j["plan"] != "free" || j["seats"] != 5.0 || j["source"] != "none" {
				t.Fatalf("DELETE = %d %s", res.StatusCode, body)
			}
		})
	}
}

// US-SH2.1.2 AC4: LICENSE_KEY wins and can't be changed through the API.
func TestLicenseFromEnv(t *testing.T) {
	selfHostOnly(t, "the license is the self-host server's own")
	withChecker(t)
	for _, tg := range targetsWith(t, map[string]string{"LICENSE_KEY": "TEST.20.365"}) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			u := tg.base + "/api/admin/license"
			if res, body, j := call(t, "GET", u, nil, admin); res.StatusCode != 200 || j["source"] != "env" || j["seats"] != 20.0 {
				t.Fatalf("GET = %d %s", res.StatusCode, body)
			}
			res, body, j := call(t, "PUT", u, map[string]string{"key": "TEST.50.365"}, admin)
			wantError(t, "PUT", res, body, j, 409, "the license is set by LICENSE_KEY")
			res, body, j = call(t, "DELETE", u, nil, admin)
			wantError(t, "DELETE", res, body, j, 409, "the license is set by LICENSE_KEY")
		})
	}
}

// US-SH2.2.2 AC1–AC3: grace, then the free limit, then a new key at once.
func TestLicenseExpiry(t *testing.T) {
	selfHostOnly(t, "the license is the self-host server's own")
	withChecker(t)
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			u := tg.base + "/api/admin/license"
			if res, body, j := call(t, "PUT", u, map[string]string{"key": "TEST.20.-3"}, admin); res.StatusCode != 200 || j["plan"] != "team" || j["grace"] != true || j["seats"] != 20.0 {
				t.Fatalf("in grace = %d %s", res.StatusCode, body)
			}
			if res, body, j := call(t, "PUT", u, map[string]string{"key": "TEST.20.-20"}, admin); res.StatusCode != 200 || j["plan"] != "expired" || j["grace"] != false || j["seats"] != 5.0 {
				t.Fatalf("after the grace = %d %s", res.StatusCode, body)
			}
			for i := 1; i <= 4; i++ {
				mustInvite(t, tg, admin, fmt.Sprintf("i%d@example.com", i))
			}
			res, body, j := seatInvite(t, tg, admin, "i5@example.com")
			wantError(t, "6th seat on an expired key", res, body, j, 402, seatsFull)
			if res, body, _ := call(t, "PUT", u, map[string]string{"key": "TEST.20.365"}, admin); res.StatusCode != 200 {
				t.Fatalf("new key = %d %s", res.StatusCode, body)
			}
			mustInvite(t, tg, admin, "i5@example.com")
		})
	}
}

// US-SH2.4.1 AC2, AC3, AC5: the license fields go to admins only.
func TestServerInfoLicense(t *testing.T) {
	selfHostOnly(t, "/api/server/info exists only on the self-host server")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			info := func(what, token string) map[string]any {
				t.Helper()
				res, body, j := call(t, "GET", tg.base+"/api/server/info", nil, token)
				if res.StatusCode != 200 || j["selfHosted"] != true {
					t.Fatalf("%s: %d %s", what, res.StatusCode, body)
				}
				if _, ok := j["customer"]; ok || j["licenseId"] != nil {
					t.Fatalf("%s: the key's owner leaked: %s", what, body)
				}
				return j
			}
			j := info("admin session", admin)
			if j["plan"] != "free" || j["seats"] != 5.0 || j["used"] != 1.0 || j["inviteBlocked"] != false || j["grace"] != false {
				t.Fatalf("admin session: %v", j)
			}
			device, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			if j := info("admin device token", device); j["plan"] != "free" {
				t.Fatalf("admin device token: %v", j)
			}
			member := joinBy(t, tg, mustInvite(t, tg, admin, "m@example.com"))
			for what, tok := range map[string]string{"member": member, "wrong token": "mld_wrong", "none": ""} {
				j := info(what, tok)
				mode, _ := j["signupMode"].(string)
				if len(j) != 6 || j["features"] == nil || mode == "" || j["orgName"] != "" {
					t.Fatalf("%s: %v, want only selfHosted, edition, version, signupMode, orgName, features", what, j)
				}
			}
			for i := 1; i <= 3; i++ {
				mustInvite(t, tg, admin, fmt.Sprintf("i%d@example.com", i))
			}
			if j := info("admin when full", admin); j["inviteBlocked"] != true || j["used"] != 5.0 {
				t.Fatalf("admin when full: %v", j)
			}
		})
	}
}
