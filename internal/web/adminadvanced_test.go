// SPDX-License-Identifier: AGPL-3.0-only

package web

// API-ADMIN-USER, API-ADMIN-USER-DELETE, API-ADMIN-USER-SESSIONS-DELETE,
// API-ADMIN-USER-SESSION-DELETE, API-ADMIN-USER-DEVICE-DELETE,
// API-ADMIN-USERS-BULK and API-ADMIN-USERS-EXPORT on a real SQLite server.

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

// addTestDevice makes one approved browser of userID.
func (a *authServer) addTestDevice(t *testing.T, userID string) string {
	t.Helper()
	const id = "11111111-1111-4111-8111-111111111111"
	if _, err := a.store.DB.Exec(`INSERT INTO vault_device (id, user_id, name, public_key, fingerprint) VALUES (?, ?, 'test browser', 'pk', 'fp')`, id, userID); err != nil {
		t.Fatalf("add device: %v", err)
	}
	return id
}

func TestAdminAdvancedUsersAPI(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)
	adminID := a.adminList(t, admin, "?role=admin").id(t, testAdminEmail)

	// A second account, active, with a live session.
	res, body := a.call(t, "POST", "/api/admin/invites", map[string]string{}, bearer(admin))
	if res.StatusCode != 201 {
		t.Fatalf("invite = %d %s", res.StatusCode, body)
	}
	var inv struct{ URL string }
	must(t, json.Unmarshal([]byte(body), &inv))
	link, _ := url.Parse(inv.URL)
	res, body = a.call(t, "POST", "/auth/sign-up", map[string]string{
		"invite": link.Query().Get("invite"), "email": "ana@example.com", "password": "member password 3",
	}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("sign-up = %d %s", res.StatusCode, body)
	}
	var made struct {
		Token string
		User  struct{ ID string }
	}
	must(t, json.Unmarshal([]byte(body), &made))
	member, id := made.Token, made.User.ID
	if id == "" {
		t.Fatalf("sign-up has no user: %s", body)
	}

	// The filters, the order and the errors.
	if p := a.adminList(t, admin, "?role=user"); len(p.Users) != 1 || p.Users[0].ID != id {
		t.Fatalf("role=user = %+v", p)
	}
	if p := a.adminList(t, admin, "?role=admin"); len(p.Users) != 1 || p.Users[0].Email != testAdminEmail {
		t.Fatalf("role=admin = %+v", p)
	}
	if p := a.adminList(t, admin, "?sort=name&dir=desc&limit=1"); len(p.Users) != 1 || p.Next == "" {
		t.Fatalf("sort and limit = %+v", p)
	}
	for _, q := range []string{"?from=not-a-date", "?sort=bogus", "?dir=sideways", "?role=boss"} {
		if res, _ := a.call(t, "GET", "/api/admin/users"+q, nil, bearer(admin)); res.StatusCode != 400 {
			t.Fatalf("%s = %d", q, res.StatusCode)
		}
	}

	// API-ADMIN-USER: the account with its one session.
	res, body = a.call(t, "GET", "/api/admin/users/"+id, nil, bearer(admin))
	if res.StatusCode != 200 {
		t.Fatalf("detail = %d %s", res.StatusCode, body)
	}
	var detail struct {
		User     struct{ ID, Email string }
		Sessions []struct{ ID, IP string }
		Devices  []struct{ ID string }
		Teams    []struct{ ID string }
	}
	must(t, json.Unmarshal([]byte(body), &detail))
	if detail.User.ID != id || detail.User.Email != "ana@example.com" || len(detail.Sessions) != 1 || detail.Sessions[0].ID == "" {
		t.Fatalf("detail = %s", body)
	}
	if res, _ := a.call(t, "GET", "/api/admin/users/nope", nil, bearer(admin)); res.StatusCode != 404 {
		t.Fatalf("detail of nothing = %d", res.StatusCode)
	}

	// API-ADMIN-USERS-EXPORT: only the filtered account, with a header.
	res, body = a.call(t, "GET", "/api/admin/users/export?role=user", nil, bearer(admin))
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/csv") {
		t.Fatalf("export = %d %s", res.StatusCode, body)
	}
	if !strings.Contains(body, "ana@example.com") || strings.Contains(body, testAdminEmail) || !strings.Contains(body, "lastIp") {
		t.Fatalf("export body = %s", body)
	}

	// API-ADMIN-USERS-BULK: lock ends the session; unlock gives it back.
	res, body = a.call(t, "POST", "/api/admin/users/bulk", map[string]any{"action": "lock", "ids": []string{id}}, bearer(admin))
	if res.StatusCode != 200 || !strings.Contains(body, `"done":1`) {
		t.Fatalf("bulk lock = %d %s", res.StatusCode, body)
	}
	if res, _ := a.call(t, "GET", "/api/teams", nil, bearer(member)); res.StatusCode != 401 {
		t.Fatalf("locked member session = %d", res.StatusCode)
	}
	if res, body := a.call(t, "POST", "/api/admin/users/bulk", map[string]any{"action": "unlock", "ids": []string{id}}, bearer(admin)); res.StatusCode != 200 || !strings.Contains(body, `"done":1`) {
		t.Fatalf("bulk unlock = %d %s", res.StatusCode, body)
	}
	if res, _ := a.call(t, "POST", "/api/admin/users/bulk", map[string]any{"action": "nope", "ids": []string{id}}, bearer(admin)); res.StatusCode != 400 {
		t.Fatalf("bad bulk action = %d", res.StatusCode)
	}

	// One session, then every session.
	res, body = a.call(t, "POST", "/auth/sign-in", map[string]string{"email": "ana@example.com", "password": "member password 3"}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("sign-in = %d %s", res.StatusCode, body)
	}
	var signed struct{ Token string }
	must(t, json.Unmarshal([]byte(body), &signed))
	_, body = a.call(t, "GET", "/api/admin/users/"+id, nil, bearer(admin))
	must(t, json.Unmarshal([]byte(body), &detail))
	sid := detail.Sessions[0].ID
	if res, body := a.call(t, "DELETE", "/api/admin/users/"+id+"/sessions/"+sid, nil, bearer(admin)); res.StatusCode != 200 {
		t.Fatalf("end session = %d %s", res.StatusCode, body)
	}
	if res, _ := a.call(t, "DELETE", "/api/admin/users/"+id+"/sessions/"+sid, nil, bearer(admin)); res.StatusCode != 404 {
		t.Fatalf("end session twice = %d", res.StatusCode)
	}
	if res, _ := a.call(t, "GET", "/api/teams", nil, bearer(signed.Token)); res.StatusCode != 401 {
		t.Fatalf("ended session = %d", res.StatusCode)
	}
	if res, _ := a.call(t, "POST", "/auth/sign-in", map[string]string{"email": "ana@example.com", "password": "member password 3"}, nil); res.StatusCode != 200 {
		t.Fatalf("second sign-in = %d", res.StatusCode)
	}
	if res, body := a.call(t, "DELETE", "/api/admin/users/"+id+"/sessions", nil, bearer(admin)); res.StatusCode != 200 || !strings.Contains(body, `"ended":1`) {
		t.Fatalf("end sessions = %d %s", res.StatusCode, body)
	}

	// API-ADMIN-USER-DEVICE-DELETE.
	deviceID := a.addTestDevice(t, id)
	if res, body := a.call(t, "DELETE", "/api/admin/users/"+id+"/devices/"+deviceID, nil, bearer(admin)); res.StatusCode != 200 {
		t.Fatalf("revoke device = %d %s", res.StatusCode, body)
	}

	// API-ADMIN-USER-DELETE: never yourself; a member goes with all it has.
	if res, _ := a.call(t, "DELETE", "/api/admin/users/"+adminID, nil, bearer(admin)); res.StatusCode != 409 {
		t.Fatalf("delete self = %d", res.StatusCode)
	}
	if res, body := a.call(t, "DELETE", "/api/admin/users/"+id, nil, bearer(admin)); res.StatusCode != 200 {
		t.Fatalf("delete = %d %s", res.StatusCode, body)
	}
	if res, _ := a.call(t, "GET", "/api/admin/users/"+id, nil, bearer(admin)); res.StatusCode != 404 {
		t.Fatalf("detail after delete = %d", res.StatusCode)
	}
}
