// SPDX-License-Identifier: AGPL-3.0-only

package web

// The feature toggles: API-ADMIN-FEATURES-GET, API-ADMIN-FEATURES-PUT,
// API-VAULT-PLAN, API-SERVER-INFO's features, and what each refuses when off.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/features"
	"github.com/melaio/vault-server/internal/store"
)

// addMember makes an account through an admin's invite and returns its session.
func (a *authServer) addMember(t *testing.T, admin, email string) string {
	t.Helper()
	res, body := a.call(t, "POST", "/api/admin/invites", map[string]string{"email": email}, bearer(admin))
	if res.StatusCode != 201 {
		t.Fatalf("invite = %d %s", res.StatusCode, body)
	}
	var inv struct{ URL string }
	must(t, json.Unmarshal([]byte(body), &inv))
	link, err := url.Parse(inv.URL)
	must(t, err)
	res, body = a.call(t, "POST", "/auth/sign-up", map[string]string{"invite": link.Query().Get("invite"), "password": "member password 3"}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("sign-up = %d %s", res.StatusCode, body)
	}
	var made struct{ Token string }
	must(t, json.Unmarshal([]byte(body), &made))
	return made.Token
}

func (a *authServer) getFeatures(t *testing.T, admin string) features.Flags {
	t.Helper()
	res, body := a.call(t, "GET", "/api/admin/features", nil, bearer(admin))
	if res.StatusCode != 200 {
		t.Fatalf("features = %d %s", res.StatusCode, body)
	}
	var f features.Flags
	must(t, json.Unmarshal([]byte(body), &f))
	return f
}

func (a *authServer) setFeatures(t *testing.T, admin string, patch map[string]bool) features.Flags {
	t.Helper()
	res, body := a.call(t, "PUT", "/api/admin/features", patch, bearer(admin))
	if res.StatusCode != 200 {
		t.Fatalf("set features %v = %d %s", patch, res.StatusCode, body)
	}
	var f features.Flags
	must(t, json.Unmarshal([]byte(body), &f))
	return f
}

func wantStatus(t *testing.T, what string, res *http.Response, body string, status int) {
	t.Helper()
	if res.StatusCode != status {
		t.Fatalf("%s = %d %s, want %d", what, res.StatusCode, body, status)
	}
}

// wantDisabled checks a refusal because feature is off.
func wantDisabled(t *testing.T, what string, res *http.Response, body, feature string) {
	t.Helper()
	var got map[string]string
	if err := json.Unmarshal([]byte(body), &got); err != nil || res.StatusCode != 403 || len(got) != 3 ||
		got["error"] == "" || got["code"] != "feature_disabled" || got["feature"] != feature {
		t.Fatalf("%s = %d %s, want 403 feature_disabled for %s", what, res.StatusCode, body, feature)
	}
}

func TestAdminFeaturesAPI(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)
	member := a.addMember(t, admin, "m@example.com")
	if f := a.getFeatures(t, admin); f != features.Defaults() {
		t.Fatalf("default features = %+v, want all on", f)
	}

	// Admins only.
	for _, method := range []string{"GET", "PUT"} {
		var in any
		if method == "PUT" {
			in = map[string]bool{"teams": false}
		}
		res, body := a.call(t, method, "/api/admin/features", in, nil)
		wantStatus(t, method+" without a session", res, body, 401)
		res, body = a.call(t, method, "/api/admin/features", in, bearer(member))
		wantStatus(t, method+" by a member", res, body, 403)
	}

	// What isn't an object of known features and booleans is refused.
	for _, bad := range []any{
		map[string]any{"nope": true},
		map[string]any{"teams": false, "nope": true},
		map[string]any{"teams": "false"},
		map[string]any{"teams": nil},
		map[string]any{"teams": 0},
		[]string{"teams"},
		json.RawMessage("null"),
	} {
		res, body := a.call(t, "PUT", "/api/admin/features", bad, bearer(admin))
		if res.StatusCode != 400 || !strings.Contains(body, `"error"`) {
			t.Fatalf("PUT %v = %d %s, want 400", bad, res.StatusCode, body)
		}
	}
	if f := a.getFeatures(t, admin); f != features.Defaults() {
		t.Fatalf("a refused change was saved: %+v", f)
	}

	// A partial change keeps the others, and it stays.
	want := features.Defaults()
	want.SSHSync = false
	if f := a.setFeatures(t, admin, map[string]bool{"sshSync": false}); f != want {
		t.Fatalf("partial PUT = %+v, want %+v", f, want)
	}
	want.ShareLinks = false
	a.setFeatures(t, admin, map[string]bool{"shareLinks": false})
	if f := a.getFeatures(t, admin); f != want {
		t.Fatalf("features = %+v, want %+v", f, want)
	}
	// A full object.
	full := map[string]bool{"sshSync": true, "dbSync": true, "teams": true, "shareLinks": true, "extensionPairing": true}
	if f := a.setFeatures(t, admin, full); f != features.Defaults() {
		t.Fatalf("full PUT = %+v", f)
	}
}

// FEATURE_* apply until an admin saves; then the database wins.
func TestFeaturesFromSettings(t *testing.T) {
	a := newAuthServer(t, map[string]string{"FEATURE_SSH_SYNC": "false", "FEATURE_TEAMS": "off"})
	admin := a.setupAdmin(t)
	want := features.Defaults()
	want.SSHSync, want.Teams = false, false
	if f := a.getFeatures(t, admin); f != want {
		t.Fatalf("features = %+v, want the settings %+v", f, want)
	}
	want.SSHSync = true
	if f := a.setFeatures(t, admin, map[string]bool{"sshSync": true}); f != want {
		t.Fatalf("PUT over the settings = %+v, want %+v", f, want)
	}
	// The server's settings still say sshSync=false.
	if f := a.getFeatures(t, admin); a.cfg.Features.SSHSync || f != want {
		t.Fatalf("features = %+v, want the saved %+v", f, want)
	}
	// Other settings after a restart change nothing.
	if f, err := features.Of(context.Background(), a.store, features.Flags{}); err != nil || f != want {
		t.Fatalf("with other settings = %+v, %v, want %+v", f, err, want)
	}
}

// API-SERVER-INFO shows the features to everyone.
func TestServerInfoFeatures(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)
	a.setFeatures(t, admin, map[string]bool{"dbSync": false})
	want := features.Defaults()
	want.DBSync = false
	for what, hdr := range map[string]map[string]string{"anonymous": nil, "admin": bearer(admin)} {
		res, body := a.call(t, "GET", "/api/server/info", nil, hdr)
		wantStatus(t, what, res, body, 200)
		var got struct{ Features *features.Flags }
		must(t, json.Unmarshal([]byte(body), &got))
		if got.Features == nil || *got.Features != want {
			t.Fatalf("%s: %s, want features %+v", what, body, want)
		}
	}
}

func (a *authServer) newTeam(t *testing.T, tok string) string {
	t.Helper()
	res, body := a.call(t, "POST", "/api/teams", map[string]string{"name": "Ops"}, bearer(tok))
	wantStatus(t, "create team", res, body, 201)
	var team struct{ ID string }
	must(t, json.Unmarshal([]byte(body), &team))
	return team.ID
}

func TestVaultPlan(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)
	member := a.addMember(t, admin, "m@example.com")
	res, body := a.call(t, "GET", "/api/vault/plan", nil, nil)
	wantStatus(t, "plan without a session", res, body, 401)

	type plan struct {
		Plan              string
		SyncAcrossDevices bool
		Teams             []map[string]any
		Features          features.Flags
	}
	read := func() plan {
		t.Helper()
		res, body := a.call(t, "GET", "/api/vault/plan", nil, bearer(member))
		wantStatus(t, "plan", res, body, 200)
		var p plan
		must(t, json.Unmarshal([]byte(body), &p))
		if p.Plan != "team" || !p.SyncAcrossDevices || p.Teams == nil {
			t.Fatalf("plan = %s", body)
		}
		return p
	}
	if p := read(); len(p.Teams) != 0 || p.Features != features.Defaults() {
		t.Fatalf("plan of a new account = %+v", p)
	}
	id := a.newTeam(t, member)
	a.newTeam(t, admin) // someone else's team stays out
	a.setFeatures(t, admin, map[string]bool{"shareLinks": false})
	p := read()
	if len(p.Teams) != 1 || p.Teams[0]["id"] != id || p.Teams[0]["name"] != "Ops" || p.Teams[0]["role"] != "owner" || p.Teams[0]["vault"] != true {
		t.Fatalf("plan teams = %+v", p.Teams)
	}
	if p.Features.ShareLinks || !p.Features.SSHSync {
		t.Fatalf("plan features = %+v", p.Features)
	}
}

// putKind writes an entry of kind: version 0 creates it, another updates it.
func (a *authServer) putKind(t *testing.T, tok, query, id, kind string, version int) (*http.Response, string) {
	t.Helper()
	hdr := bearer(tok)
	if version == 0 {
		hdr["If-None-Match"] = "*"
	} else {
		hdr["If-Match"] = strconv.Itoa(version)
	}
	return a.call(t, "PUT", "/api/vault/entries/"+id+query, map[string]any{
		"kind": kind, "meta": map[string]string{"name": "An entry"}, "ciphertext": "Yw==", "nonce": "bg==", "keyVersion": 1,
	}, hdr)
}

// sshSync and dbSync off: their kinds can't be written, in a personal or a
// team vault; reading and deleting them still works, and so do other kinds.
func TestSyncFeaturesOff(t *testing.T) {
	kinds := map[string]string{"ssh": "sshSync", "key": "sshSync", "snippet": "sshSync", "db": "dbSync", "broker": "dbSync"}
	for _, scope := range []string{"personal", "team"} {
		t.Run(scope, func(t *testing.T) {
			a := newAuthServer(t, nil)
			admin := a.setupAdmin(t)
			query := "?scope=personal"
			if scope == "team" {
				query = "?scope=team&teamId=" + a.newTeam(t, admin)
			}
			for kind := range kinds {
				res, body := a.putKind(t, admin, query, "entry-"+kind, kind, 0)
				wantStatus(t, "create "+kind+" while on", res, body, 200)
			}
			res, body := a.putKind(t, admin, query, "entry-login", "login", 0)
			wantStatus(t, "create login", res, body, 200)

			a.setFeatures(t, admin, map[string]bool{"sshSync": false, "dbSync": false})
			for kind, feature := range kinds {
				res, body := a.putKind(t, admin, query, "other-"+kind, kind, 0)
				wantDisabled(t, "create "+kind, res, body, feature)
				res, body = a.putKind(t, admin, query, "entry-"+kind, kind, 1)
				wantDisabled(t, "update "+kind, res, body, feature)
			}
			// Changing the kind is no way around it, in either direction.
			res, body = a.putKind(t, admin, query, "entry-ssh", "login", 1)
			wantDisabled(t, "ssh to login", res, body, "sshSync")
			res, body = a.putKind(t, admin, query, "entry-login", "db", 1)
			wantDisabled(t, "login to db", res, body, "dbSync")
			res, body = a.putKind(t, admin, query, "entry-login", "login", 1)
			wantStatus(t, "update login", res, body, 200)

			res, body = a.call(t, "GET", "/api/vault"+query, nil, bearer(admin))
			wantStatus(t, "read", res, body, 200)
			var page struct {
				Entries []struct {
					Kind    string
					Version int
				}
			}
			must(t, json.Unmarshal([]byte(body), &page))
			if len(page.Entries) != len(kinds)+1 {
				t.Fatalf("read = %s, want every entry", body)
			}
			for _, e := range page.Entries {
				if e.Kind != "login" && e.Version != 1 {
					t.Errorf("a refused write changed %+v", e)
				}
			}
			for kind := range kinds {
				res, body := a.call(t, "DELETE", "/api/vault/entries/entry-"+kind+query, nil, bearer(admin))
				wantStatus(t, "delete "+kind, res, body, 200)
			}

			// One feature back on leaves the other off.
			a.setFeatures(t, admin, map[string]bool{"sshSync": true})
			res, body = a.putKind(t, admin, query, "again-ssh", "ssh", 0)
			wantStatus(t, "create ssh back on", res, body, 200)
			res, body = a.putKind(t, admin, query, "again-db", "db", 0)
			wantDisabled(t, "create db still off", res, body, "dbSync")
		})
	}
}

func TestTeamsFeatureOff(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)
	query := "?scope=team&teamId=" + a.newTeam(t, admin)
	res, body := a.putKind(t, admin, query, "team-login", "login", 0)
	wantStatus(t, "team write while on", res, body, 200)

	a.setFeatures(t, admin, map[string]bool{"teams": false})
	res, body = a.call(t, "POST", "/api/teams", map[string]string{"name": "More"}, bearer(admin))
	wantDisabled(t, "create a team", res, body, "teams")
	res, body = a.putKind(t, admin, query, "team-login", "login", 1)
	wantDisabled(t, "update in a team", res, body, "teams")
	res, body = a.putKind(t, admin, query, "team-other", "login", 0)
	wantDisabled(t, "create in a team", res, body, "teams")
	res, body = a.call(t, "DELETE", "/api/vault/entries/team-login"+query, nil, bearer(admin))
	wantDisabled(t, "delete in a team", res, body, "teams")
	res, body = a.call(t, "POST", "/api/vault/entries/team-login/restore"+query, nil, bearer(admin))
	wantDisabled(t, "restore in a team", res, body, "teams")

	res, body = a.call(t, "GET", "/api/vault"+query, nil, bearer(admin))
	if res.StatusCode != 200 || !strings.Contains(body, "team-login") {
		t.Fatalf("read a team vault = %d %s", res.StatusCode, body)
	}
	res, body = a.call(t, "GET", "/api/teams", nil, bearer(admin))
	if res.StatusCode != 200 || !strings.Contains(body, "Ops") {
		t.Fatalf("list teams = %d %s", res.StatusCode, body)
	}
	res, body = a.putKind(t, admin, "", "my-login", "login", 0)
	wantStatus(t, "personal write", res, body, 200)
}

func TestShareLinksFeatureOff(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)
	b64 := func(n int) string { return base64.StdEncoding.EncodeToString(make([]byte, n)) }
	share := map[string]any{"ciphertext": b64(32), "nonce": b64(12), "access": b64(32), "expiresIn": 3600, "maxViews": 1}
	res, body := a.call(t, "POST", "/api/vault/shares", share, bearer(admin))
	wantStatus(t, "share while on", res, body, 201)
	var made struct{ ID string }
	must(t, json.Unmarshal([]byte(body), &made))
	open := "/api/vault/shares/" + made.ID + "/open"
	access := map[string]string{"access": b64(32)}

	a.setFeatures(t, admin, map[string]bool{"shareLinks": false})
	res, body = a.call(t, "POST", "/api/vault/shares", share, bearer(admin))
	wantDisabled(t, "create a share", res, body, "shareLinks")
	res, body = a.call(t, "POST", open, access, nil)
	wantDisabled(t, "open a share", res, body, "shareLinks")
	res, body = a.call(t, "GET", "/api/vault/shares", nil, bearer(admin))
	if res.StatusCode != 200 || !strings.Contains(body, made.ID) {
		t.Fatalf("list shares = %d %s", res.StatusCode, body)
	}

	// The refused open used up no view.
	a.setFeatures(t, admin, map[string]bool{"shareLinks": true})
	res, body = a.call(t, "POST", open, access, nil)
	wantStatus(t, "open once back on", res, body, 200)
}

func TestExtensionPairingFeatureOff(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)
	var uid string
	must(t, a.store.DB.QueryRow(`SELECT id FROM "user"`).Scan(&uid))
	const device = "mld_pairedbefore"
	_, err := a.store.DB.Exec(`INSERT INTO vault_device (id, user_id, name, public_key, fingerprint, kind, token_hash, token_expires_at, created_at)
VALUES ('d-paired', ?, 'Paired browser', 'pk', 'fp', 'extension', ?, ?, ?)`,
		uid, auth.HashToken(device), store.Stamp(time.Now().Add(time.Hour)), store.Now())
	must(t, err)

	const ext, web = "https://abcdefghijklmnop.chromiumapp.org/cb", "http://localhost:8080/"
	connect := func(redirect string) string {
		return "/extension/connect?" + url.Values{"redirect": {redirect}, "challenge": {"c"}, "name": {"Chrome"}}.Encode()
	}
	res, body := a.call(t, "GET", connect(ext), nil, bearer(admin))
	if res.StatusCode != 200 || strings.Contains(body, "turned off") {
		t.Fatalf("connect page while on = %d %s", res.StatusCode, body)
	}

	a.setFeatures(t, admin, map[string]bool{"extensionPairing": false})
	for what, c := range map[string]struct {
		hdr  map[string]string
		want string
	}{
		"signed in":  {bearer(admin), "is turned off on this server"},
		"signed out": {nil, "is turned off on this server"},
		"Vietnamese": {map[string]string{"Accept-Language": "vi"}, "đã tắt việc kết nối"},
	} {
		res, body := a.call(t, "GET", connect(ext), nil, c.hdr)
		if res.StatusCode != 200 || !strings.Contains(body, c.want) || !strings.Contains(body, ext+"?error=denied") || strings.Contains(body, "<form") {
			t.Fatalf("connect page, %s = %d %s", what, res.StatusCode, body)
		}
	}
	res, body = a.call(t, "POST", "/extension/connect/approve", url.Values{"redirect": {ext}, "step": {"allow"}}, bearer(admin))
	wantDisabled(t, "approve", res, body, "extensionPairing")
	res, body = a.call(t, "POST", "/api/extension/token", map[string]string{"code": "c", "verifier": "v"}, nil)
	wantDisabled(t, "token", res, body, "extensionPairing")
	res, body = a.call(t, "POST", "/api/extension/sign-in", map[string]string{"email": testAdminEmail, "password": testAdminPassword}, nil)
	wantDisabled(t, "sign in inside the extension", res, body, "extensionPairing")
	res, body = a.call(t, "POST", "/api/extension/sign-in/code", map[string]string{"step": "s", "code": "1"}, nil)
	wantDisabled(t, "its code step", res, body, "extensionPairing")

	// A browser paired before keeps working.
	res, body = a.call(t, "GET", "/api/extension/me", nil, bearer(device))
	wantStatus(t, "a paired browser", res, body, 200)

	// The web vault still pairs, or no admin could turn the feature back on.
	res, body = a.call(t, "GET", connect(web), nil, bearer(admin))
	if res.StatusCode != 200 || strings.Contains(body, "turned off") {
		t.Fatalf("connect page for the web vault = %d %s", res.StatusCode, body)
	}
	res, body = a.call(t, "POST", "/api/extension/token", map[string]string{"code": "c", "verifier": "v", "redirect": web}, nil)
	wantStatus(t, "token for the web vault with a wrong code", res, body, 400)
}
