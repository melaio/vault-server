// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/melaio/vault-server/internal/mailer/mailertest"
)

// US-SH3.2.1, US-SH3.3.1, US-SH3.3.2: the admin's JSON API under /api/admin.

const (
	waitingForAdmin = "your account is waiting for an admin"
	approvedSubject = "Your Melaio Vault account is ready / Tài khoản Melaio Vault đã sẵn sàng"
	noticeSubject   = "Sign-ups wait for approval / Có đăng ký chờ duyệt"
	inviteSubject   = "You're invited to Melaio Vault / Lời mời dùng Melaio Vault"
)

// rawCall is call for goroutines: it never touches t.
func rawCall(method, u string, body any, token string) (int, string) {
	var rd io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		rd = bytes.NewReader(j)
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		return 0, err.Error()
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// adminUserPage reads one page of API-ADMIN-USERS.
func adminUserPage(t *testing.T, tg target, admin, query string) ([]map[string]any, map[string]any) {
	t.Helper()
	res, body, _ := call(t, "GET", tg.base+"/api/admin/users"+query, nil, admin)
	if res.StatusCode != 200 {
		t.Fatalf("GET /api/admin/users%s = %d %s", query, res.StatusCode, body)
	}
	var page struct {
		Users  []map[string]any `json:"users"`
		Counts map[string]any   `json:"counts"`
	}
	decode(t, body, &page)
	return page.Users, page.Counts
}

// mails is every email smtpSrv took for to with subject, parsed.
func mails(t *testing.T, smtpSrv *mailertest.Server, to, subject string) []*mailertest.Mail {
	t.Helper()
	var out []*mailertest.Mail
	for _, r := range smtpSrv.Messages() {
		if len(r.To) != 1 || r.To[0] != to {
			continue
		}
		m, err := mailertest.Parse(r.Data)
		if err != nil {
			t.Fatalf("%v in\n%s", err, r.Data)
		}
		if m.Subject == subject {
			out = append(out, m)
		}
	}
	return out
}

// signUpCodeSubject is the subject of a sign-up's code mail
// (API-AUTH-SIGNUP-VERIFY).
const signUpCodeSubject = "Your Melaio Vault code / Mã xác nhận Melaio Vault"

var otpRE = regexp.MustCompile(`\b\d{6}\b`)

// signUpCode reads the 6 digits mailed to a sign-up's address.
func signUpCode(t *testing.T, smtpSrv *mailertest.Server, to string) string {
	t.Helper()
	got := mails(t, smtpSrv, to, signUpCodeSubject)
	if len(got) != 1 {
		t.Fatalf("%d sign-up code emails to %s, want 1", len(got), to)
	}
	code := otpRE.FindString(got[0].Text)
	if code == "" {
		t.Fatalf("no 6-digit code in the email to %s:\n%s", to, got[0].Text)
	}
	return code
}

// newAccountMailed is newAccount on a server with SMTP: the sign-up waits for
// the code mailed to the invited address.
func newAccountMailed(t *testing.T, tg target, admin, email string, smtpSrv *mailertest.Server) (string, string) {
	t.Helper()
	res, body, j := call(t, "POST", tg.base+"/api/admin/invites", map[string]string{"email": email}, admin)
	link, _ := j["link"].(string)
	u, err := url.Parse(link)
	if res.StatusCode != 201 || err != nil {
		t.Fatalf("admin invite %s = %d %s", email, res.StatusCode, body)
	}
	res, body, j = call(t, "POST", tg.base+"/auth/sign-up", map[string]string{"invite": u.Query().Get("invite"), "password": memberPassword}, "")
	id, _ := j["id"].(string)
	if res.StatusCode != 202 || j["otp"] != true || id == "" {
		t.Fatalf("sign-up %s = %d %s", email, res.StatusCode, body)
	}
	res, body, j = call(t, "POST", tg.base+"/auth/sign-up/verify", map[string]string{"id": id, "code": signUpCode(t, smtpSrv, email)}, "")
	tok, _ := j["token"].(string)
	user, _ := j["user"].(map[string]any)
	uid, _ := user["id"].(string)
	if res.StatusCode != 201 || tok == "" || uid == "" {
		t.Fatalf("verify %s = %d %s", email, res.StatusCode, body)
	}
	return tok, uid
}

func signInWith(t *testing.T, tg target, email, password string) (*http.Response, string, map[string]any) {
	t.Helper()
	return call(t, "POST", tg.base+"/auth/sign-in", map[string]string{"email": email, "password": password}, "")
}

// US-SH3.3.1 AC2, US-SH3.3.2 AC1-AC3: in approve mode a sign-up waits
// without a session or a seat; the admins get one notice; approving takes a
// seat in the same transaction, so two approvals can't both take the last
// one; rejecting deletes the account.
func TestSignupApproval(t *testing.T) {
	selfHostOnly(t, "sign-up approval is the self-host server's own")
	withChecker(t)
	smtpSrv := mailertest.Start(t, mailertest.Options{})
	env := map[string]string{"SIGNUP_MODE": "approve", "SMTP_URL": "smtp://" + smtpSrv.Addr, "SMTP_FROM": "Melaio Vault <vault@example.com>"}
	for _, tg := range targetsWith(t, env) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			// Three seats: the admin and two more.
			if res, body, _ := call(t, "PUT", tg.base+"/api/admin/license", map[string]string{"key": "TEST.3.30"}, admin); res.StatusCode != 200 {
				t.Fatalf("license = %d %s", res.StatusCode, body)
			}
			noticesBefore := len(mails(t, smtpSrv, adminEmail, noticeSubject))

			emails := []string{uniqueEmail("wait-a"), uniqueEmail("wait-b"), uniqueEmail("wait-c")}
			ids := map[string]string{}
			for _, email := range emails {
				res, body, j := openSignUp(t, tg, email)
				pendingID, _ := j["id"].(string)
				if res.StatusCode != 202 || j["otp"] != true || pendingID == "" {
					t.Fatalf("approve-mode sign-up %s = %d %s", email, res.StatusCode, body)
				}
				res, body, j = call(t, "POST", tg.base+"/auth/sign-up/verify", map[string]string{"id": pendingID, "code": signUpCode(t, smtpSrv, email)}, "")
				user, _ := j["user"].(map[string]any)
				id, _ := user["id"].(string)
				if res.StatusCode != 202 || j["pending"] != true || j["token"] != nil || id == "" {
					t.Fatalf("approve-mode verify %s = %d %s", email, res.StatusCode, body)
				}
				ids[email] = id
			}
			// US-SH3.3.2 AC3: one notice for the three, not one each.
			if n := len(mails(t, smtpSrv, adminEmail, noticeSubject)) - noticesBefore; n != 1 {
				t.Fatalf("%d sign-up notices to the admin, want 1", n)
			}
			res, body, j := signInWith(t, tg, emails[0], memberPassword)
			wantError(t, "a pending sign-in", res, body, j, 403, waitingForAdmin)
			if res, body, _ := signInWith(t, tg, emails[0], "a wrong password 9"); res.StatusCode != 401 {
				t.Fatalf("a pending account with a wrong password = %d %s, want 401", res.StatusCode, body)
			}
			users, counts := adminUserPage(t, tg, admin, "?status=pending")
			if len(users) != 3 || counts["pending"] != float64(3) || counts["active"] != float64(1) {
				t.Fatalf("pending list = %v, counts %v", users, counts)
			}

			// AC1: approving lets them in and emails them.
			res, body, j = call(t, "POST", tg.base+"/api/admin/users/"+ids[emails[0]]+"/approve", nil, admin)
			if res.StatusCode != 200 || j["mailed"] != true {
				t.Fatalf("approve = %d %s", res.StatusCode, body)
			}
			if got := mails(t, smtpSrv, emails[0], approvedSubject); len(got) != 1 || !strings.Contains(got[0].Text, "/auth/sign-in") {
				t.Fatalf("approval emails to %s: %v", emails[0], got)
			}
			if res, body, _ := signInWith(t, tg, emails[0], memberPassword); res.StatusCode/100 != 2 {
				t.Fatalf("sign-in after approval = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "POST", tg.base+"/api/admin/users/"+ids[emails[0]]+"/approve", nil, admin)
			wantError(t, "approving again", res, body, j, 409, "this account isn't waiting for approval")
			res, body, j = call(t, "POST", tg.base+"/api/admin/users/"+ids[emails[0]]+"/reject", nil, admin)
			wantError(t, "rejecting an active account", res, body, j, 409, "only a pending sign-up can be rejected")

			// Two approvals at once for the last seat: one wins, one gets 402
			// and stays pending.
			var wg sync.WaitGroup
			codes, bodies := make([]int, 2), make([]string, 2)
			for i, email := range emails[1:] {
				wg.Add(1)
				go func(i int, id string) {
					defer wg.Done()
					codes[i], bodies[i] = rawCall("POST", tg.base+"/api/admin/users/"+id+"/approve", nil, admin)
				}(i, ids[email])
			}
			wg.Wait()
			won, lost := -1, -1
			for i, c := range codes {
				switch c {
				case 200:
					won = i
				case 402:
					lost = i
				}
			}
			if won < 0 || lost < 0 || !strings.Contains(bodies[lost], seatsFull) {
				t.Fatalf("two approvals for the last seat = %v %v, want one 200 and one 402", codes, bodies)
			}
			loser := ids[emails[1+lost]]
			if users, _ := adminUserPage(t, tg, admin, "?status=pending"); len(users) != 1 || users[0]["id"] != loser {
				t.Fatalf("pending after the race = %v, want only %s", users, loser)
			}

			// AC2: rejecting deletes the sign-up; no email goes out.
			if res, body, _ = call(t, "POST", tg.base+"/api/admin/users/"+loser+"/reject", nil, admin); res.StatusCode != 200 {
				t.Fatalf("reject = %d %s", res.StatusCode, body)
			}
			if users, counts := adminUserPage(t, tg, admin, "?status=pending"); len(users) != 0 || counts["pending"] != float64(0) {
				t.Fatalf("pending after the reject = %v %v", users, counts)
			}
			if res, body, _ := signInWith(t, tg, emails[1+lost], memberPassword); res.StatusCode != 401 {
				t.Fatalf("sign-in of a rejected sign-up = %d %s, want 401", res.StatusCode, body)
			}
			if got := mails(t, smtpSrv, emails[1+lost], approvedSubject); len(got) != 0 {
				t.Fatalf("the rejected sign-up got an approval email: %v", got)
			}
			res, body, j = call(t, "POST", tg.base+"/api/admin/users/"+loser+"/reject", nil, admin)
			wantError(t, "rejecting again", res, body, j, 404, "that account doesn't exist")
		})
	}
}

// US-SH3.2.1 AC4: two admins who demote each other at once leave one admin;
// the last admin can't be demoted.
func TestAdminRoleRace(t *testing.T) {
	selfHostOnly(t, "server roles are the self-host server's own")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			a := setup(t, tg)
			aID := userID(t, tg, a)
			b, bID := newAccount(t, tg, a, uniqueEmail("admin-b"))
			res, body, j := call(t, "PATCH", tg.base+"/api/admin/users/"+bID, map[string]string{"role": "boss"}, a)
			wantError(t, "an unknown role", res, body, j, 400, "role must be admin or user")
			if res, body, _ = call(t, "PATCH", tg.base+"/api/admin/users/"+bID, map[string]string{"role": "admin"}, a); res.StatusCode != 200 {
				t.Fatalf("promote = %d %s", res.StatusCode, body)
			}

			var wg sync.WaitGroup
			codes, bodies := make([]int, 2), make([]string, 2)
			for i, c := range []struct{ token, target string }{{a, bID}, {b, aID}} {
				wg.Add(1)
				go func(i int, token, target string) {
					defer wg.Done()
					codes[i], bodies[i] = rawCall("PATCH", tg.base+"/api/admin/users/"+target, map[string]string{"role": "user"}, token)
				}(i, c.token, c.target)
			}
			wg.Wait()
			done, left := 0, ""
			for i, c := range codes {
				if c == 200 {
					done++
					left = []string{a, b}[i]
				}
			}
			if done != 1 {
				t.Fatalf("two admins demoting each other = %v %v, want exactly one 200", codes, bodies)
			}
			users, _ := adminUserPage(t, tg, left, "?status=active")
			admins, leftID := 0, ""
			for _, u := range users {
				if u["role"] == "admin" {
					admins++
					leftID, _ = u["id"].(string)
				}
			}
			if admins != 1 {
				t.Fatalf("%d admins after the race, want 1: %v", admins, users)
			}
			res, body, j = call(t, "PATCH", tg.base+"/api/admin/users/"+leftID, map[string]string{"role": "user"}, left)
			wantError(t, "demoting the last admin", res, body, j, 409, "the server needs at least one admin")
			res, body, j = call(t, "POST", tg.base+"/api/admin/users/"+leftID+"/lock", nil, left)
			if res.StatusCode != 409 {
				t.Fatalf("locking the last admin = %d %s, want 409", res.StatusCode, body)
			}
		})
	}
}

// US-SH3.2.1 AC2: invite links through /api/admin/invites, emailed when they
// have an address and SMTP is set; a link without an address lets the person
// type theirs; a revoked link stops working.
func TestAdminInviteAPI(t *testing.T) {
	selfHostOnly(t, "invite links are the self-host server's own")
	smtpSrv := mailertest.Start(t, mailertest.Options{})
	for _, tg := range targetsWith(t, map[string]string{"SMTP_URL": "smtp://" + smtpSrv.Addr, "SMTP_FROM": "Melaio Vault <vault@example.com>"}) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			u := tg.base + "/api/admin/invites"
			invitee := uniqueEmail("invitee")
			res, body, j := call(t, "POST", u, map[string]string{"email": invitee}, admin)
			link, _ := j["url"].(string)
			mailedID, _ := j["id"].(string)
			if res.StatusCode != 201 || j["mailed"] != true || link == "" || j["link"] != link || mailedID == "" {
				t.Fatalf("invite with an email = %d %s", res.StatusCode, body)
			}
			if got := mails(t, smtpSrv, invitee, inviteSubject); len(got) != 1 || !strings.Contains(got[0].Text, link) {
				t.Fatalf("invite emails to %s: %v", invitee, got)
			}

			res, body, j = call(t, "POST", u, map[string]string{}, admin)
			open, _ := j["url"].(string)
			if res.StatusCode != 201 || j["mailed"] != false || j["email"] != "" || open == "" {
				t.Fatalf("invite without an email = %d %s", res.StatusCode, body)
			}
			res, body, _ = call(t, "GET", u, nil, admin)
			var l struct {
				Invites []map[string]any `json:"invites"`
			}
			decode(t, body, &l)
			if res.StatusCode != 200 || find(l.Invites, "id", mailedID) == nil || len(l.Invites) != 2 {
				t.Fatalf("GET invites = %d %s", res.StatusCode, body)
			}

			// The open link: the person types their address, then the code
			// mailed to it.
			p, err := url.Parse(open)
			if err != nil {
				t.Fatal(err)
			}
			typed := uniqueEmail("typed")
			res, body, j = call(t, "POST", tg.base+"/auth/sign-up", map[string]string{"invite": p.Query().Get("invite"), "email": typed, "password": memberPassword}, "")
			pendingID, _ := j["id"].(string)
			if res.StatusCode != 202 || j["otp"] != true || pendingID == "" {
				t.Fatalf("sign-up with an open link = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "POST", tg.base+"/auth/sign-up/verify", map[string]string{"id": pendingID, "code": signUpCode(t, smtpSrv, typed)}, "")
			user, _ := j["user"].(map[string]any)
			if res.StatusCode != 201 || j["token"] == nil || user["email"] != typed {
				t.Fatalf("verify with an open link = %d %s", res.StatusCode, body)
			}

			// Revoking.
			if res, body, _ = call(t, "DELETE", u+"/"+mailedID, nil, admin); res.StatusCode != 200 {
				t.Fatalf("revoke = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "DELETE", u+"/"+mailedID, nil, admin)
			wantError(t, "revoking again", res, body, j, 404, "that invite link doesn't exist or was already used")
			p, _ = url.Parse(link)
			if res, body, _ = call(t, "POST", tg.base+"/auth/sign-up", map[string]string{"invite": p.Query().Get("invite"), "password": memberPassword}, ""); res.StatusCode/100 == 2 {
				t.Fatalf("sign-up with a revoked link = %d %s", res.StatusCode, body)
			}
			// Not an admin.
			member, _ := newAccountMailed(t, tg, admin, uniqueEmail("plain"), smtpSrv)
			if res, body, _ = call(t, "GET", u, nil, member); res.StatusCode != 403 {
				t.Fatalf("GET invites by a user = %d %s", res.StatusCode, body)
			}
			if res, body, _ = call(t, "GET", tg.base+"/api/admin/users", nil, member); res.StatusCode != 403 {
				t.Fatalf("GET users by a user = %d %s", res.StatusCode, body)
			}
		})
	}
}
