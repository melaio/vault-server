// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

type adminPage struct {
	Users []struct {
		ID, Email, Role, Status string
		LastSeenAt              *string
	}
	Next   string
	Counts map[string]int
}

func (a *authServer) adminList(t *testing.T, tok, query string) adminPage {
	t.Helper()
	res, body := a.call(t, "GET", "/api/admin/users"+query, nil, bearer(tok))
	if res.StatusCode != 200 {
		t.Fatalf("list %s = %d %s", query, res.StatusCode, body)
	}
	var p adminPage
	must(t, json.Unmarshal([]byte(body), &p))
	return p
}

func (p adminPage) id(t *testing.T, email string) string {
	t.Helper()
	for _, u := range p.Users {
		if u.Email == email {
			return u.ID
		}
	}
	t.Fatalf("%s not in %+v", email, p.Users)
	return ""
}

// US-SH3.2.1 AC1, AC4, AC5; US-SH3.3.2 AC1, AC2, AC5.
func TestAdminUsersAPI(t *testing.T) {
	a := newAuthServer(t, map[string]string{"SIGNUP_MODE": "approve"})
	admin := a.setupAdmin(t)
	for _, email := range []string{"p@example.com", "r@example.com"} {
		if res, body := a.call(t, "POST", "/auth/sign-up", map[string]string{"email": email, "password": "pending password 1"}, nil); res.StatusCode != 202 {
			t.Fatalf("sign-up %s = %d %s", email, res.StatusCode, body)
		}
	}
	if res, _ := a.call(t, "GET", "/api/admin/users", nil, nil); res.StatusCode != 401 {
		t.Fatalf("no session = %d", res.StatusCode)
	}
	if res, _ := a.call(t, "GET", "/api/admin/users?status=gone", nil, bearer(admin)); res.StatusCode != 400 {
		t.Fatalf("bad status = %d", res.StatusCode)
	}
	p := a.adminList(t, admin, "?status=pending")
	if len(p.Users) != 2 || p.Counts["pending"] != 2 || p.Counts["active"] != 1 || p.Users[0].Status != "pending" {
		t.Fatalf("pending page = %+v", p)
	}
	if q := a.adminList(t, admin, "?q="+url.QueryEscape("R@EX")); len(q.Users) != 1 || q.Users[0].Email != "r@example.com" {
		t.Fatalf("search = %+v", q)
	}
	pID, rID := p.id(t, "p@example.com"), p.id(t, "r@example.com")

	// A write from another site is refused.
	if res, _ := a.call(t, "POST", "/api/admin/users/"+pID+"/approve", nil, map[string]string{"Authorization": "Bearer " + admin, "Origin": "https://evil.example"}); res.StatusCode != 403 {
		t.Fatalf("cross-site approve = %d", res.StatusCode)
	}
	if res, body := a.call(t, "POST", "/api/admin/users/"+pID+"/approve", nil, bearer(admin)); res.StatusCode != 200 {
		t.Fatalf("approve = %d %s", res.StatusCode, body)
	}
	if res, _ := a.call(t, "POST", "/api/admin/users/"+pID+"/approve", nil, bearer(admin)); res.StatusCode != 409 {
		t.Fatalf("approve twice = %d", res.StatusCode)
	}
	if res, body := a.call(t, "POST", "/api/admin/users/"+rID+"/reject", nil, bearer(admin)); res.StatusCode != 200 {
		t.Fatalf("reject = %d %s", res.StatusCode, body)
	}
	if res, body := a.call(t, "POST", "/api/admin/users/"+pID+"/reject", nil, bearer(admin)); res.StatusCode != 409 || !strings.Contains(body, "only a pending sign-up can be rejected") {
		t.Fatalf("reject an active account = %d %s", res.StatusCode, body)
	}

	// AC5: the approved account signs in and counts as active.
	res, body := a.call(t, "POST", "/auth/sign-in", map[string]string{"email": "p@example.com", "password": "pending password 1"}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("sign-in after approve = %d %s", res.StatusCode, body)
	}
	var got struct{ Token string }
	must(t, json.Unmarshal([]byte(body), &got))
	member := got.Token
	if res, _ := a.call(t, "GET", "/api/admin/users", nil, bearer(member)); res.StatusCode != 403 {
		t.Fatalf("member = %d", res.StatusCode)
	}
	active := a.adminList(t, admin, "?status=active")
	if len(active.Users) != 2 || active.Counts["pending"] != 0 {
		t.Fatalf("active page = %+v", active)
	}
	for _, u := range active.Users {
		if u.LastSeenAt == nil {
			t.Errorf("%s has no lastSeenAt after a session", u.Email)
		}
	}
	adminID := active.id(t, testAdminEmail)

	// AC4: roles, and never no admin.
	role := func(tok, id, r string) (int, string) {
		res, body := a.call(t, "PATCH", "/api/admin/users/"+id, map[string]string{"role": r}, bearer(tok))
		return res.StatusCode, body
	}
	if code, body := role(admin, adminID, "user"); code != 409 || !strings.Contains(body, "the server needs at least one admin") {
		t.Fatalf("demote the last admin = %d %s", code, body)
	}
	if res, _ := a.call(t, "POST", "/api/admin/users/"+adminID+"/lock", nil, bearer(admin)); res.StatusCode != 409 {
		t.Fatalf("lock yourself = %d", res.StatusCode)
	}
	if code, _ := role(admin, pID, "boss"); code != 400 {
		t.Fatalf("bad role = %d", code)
	}
	if code, body := role(admin, pID, "admin"); code != 200 {
		t.Fatalf("promote = %d %s", code, body)
	}
	if code, body := role(member, adminID, "user"); code != 200 {
		t.Fatalf("demote the other admin = %d %s", code, body)
	}
	if code, _ := role(member, pID, "user"); code != 409 {
		t.Fatalf("demote the last admin = %d", code)
	}
	if res, _ := a.call(t, "GET", "/api/admin/users", nil, bearer(admin)); res.StatusCode != 403 {
		t.Fatalf("demoted admin = %d", res.StatusCode)
	}
	if res, body := a.call(t, "POST", "/api/admin/users/"+adminID+"/lock", nil, bearer(member)); res.StatusCode != 200 {
		t.Fatalf("lock = %d %s", res.StatusCode, body)
	}
	if res, _ := a.call(t, "GET", "/api/teams", nil, bearer(admin)); res.StatusCode != 401 {
		t.Fatalf("locked account's session = %d", res.StatusCode)
	}
}

// US-SH3.2.1 AC2.
func TestAdminInvitesAPI(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)
	res, body := a.call(t, "POST", "/api/admin/invites", map[string]string{}, bearer(admin))
	if res.StatusCode != 201 {
		t.Fatalf("invite = %d %s", res.StatusCode, body)
	}
	var inv struct {
		ID, URL, Email string
		Mailed         bool
	}
	must(t, json.Unmarshal([]byte(body), &inv))
	if inv.URL == "" || inv.Email != "" || inv.Mailed {
		t.Fatalf("invite = %s", body)
	}
	if res, body := a.call(t, "GET", "/api/admin/invites", nil, bearer(admin)); res.StatusCode != 200 || !strings.Contains(body, inv.ID) {
		t.Fatalf("invites = %d %s", res.StatusCode, body)
	}
	link, _ := url.Parse(inv.URL)
	tok := link.Query().Get("invite")
	// A link without an email asks for one.
	if _, body := a.call(t, "GET", "/auth/sign-up?invite="+url.QueryEscape(tok), nil, nil); !strings.Contains(body, `id="email" type="email"`) {
		t.Fatalf("sign-up page of a link without an email:\n%s", body)
	}
	if res, _ := a.call(t, "DELETE", "/api/admin/invites/"+inv.ID, nil, bearer(admin)); res.StatusCode != 200 {
		t.Fatalf("revoke = %d", res.StatusCode)
	}
	if res, _ := a.call(t, "DELETE", "/api/admin/invites/"+inv.ID, nil, bearer(admin)); res.StatusCode != 404 {
		t.Fatalf("revoke twice = %d", res.StatusCode)
	}
	if res, _ := a.call(t, "POST", "/auth/sign-up", map[string]string{"invite": tok, "email": "x@example.com", "password": "member password 3"}, nil); res.StatusCode != 410 {
		t.Fatalf("revoked link = %d", res.StatusCode)
	}
	_, body = a.call(t, "POST", "/api/admin/invites", map[string]string{}, bearer(admin))
	must(t, json.Unmarshal([]byte(body), &inv))
	link, _ = url.Parse(inv.URL)
	res, body = a.call(t, "POST", "/auth/sign-up", map[string]string{"invite": link.Query().Get("invite"), "email": "x@example.com", "password": "member password 3"}, nil)
	if res.StatusCode != 201 || !strings.Contains(body, `"email":"x@example.com"`) {
		t.Fatalf("sign-up with a link without an email = %d %s", res.StatusCode, body)
	}
}
