// SPDX-License-Identifier: AGPL-3.0-only

package web

// API-ADMIN-USER-OFFBOARDING: who may read it, and what it never carries.

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/melaio/vault-server/internal/teams"
)

func TestAdminUserOffboarding(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)

	res, body := a.call(t, "POST", "/api/admin/invites", map[string]string{}, bearer(admin))
	if res.StatusCode != 201 {
		t.Fatalf("invite = %d %s", res.StatusCode, body)
	}
	var inv struct{ URL string }
	must(t, json.Unmarshal([]byte(body), &inv))
	link, err := url.Parse(inv.URL)
	must(t, err)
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

	res, body = a.call(t, "POST", "/api/teams", map[string]string{"name": "Ops"}, bearer(made.Token))
	if res.StatusCode != 201 {
		t.Fatalf("create team = %d %s", res.StatusCode, body)
	}
	var team struct{ ID string }
	must(t, json.Unmarshal([]byte(body), &team))
	_, err = a.store.DB.Exec(`INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce) VALUES ('e1', 'team', ?, 'login', '{"name":"LEAK-META"}', 'LEAK-CIPHERTEXT', 'LEAK-NONCE')`, team.ID)
	must(t, err)
	_, err = a.store.DB.Exec(`INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key) VALUES ('team', ?, ?, 1, 'LEAK-WRAP')`, team.ID, made.User.ID)
	must(t, err)

	path := "/api/admin/users/" + made.User.ID + "/offboarding"
	if res, _ := a.call(t, "GET", path, nil, nil); res.StatusCode != 401 {
		t.Fatalf("signed out = %d, want 401", res.StatusCode)
	}
	if res, _ := a.call(t, "GET", path, nil, bearer(made.Token)); res.StatusCode != 403 {
		t.Fatalf("not an admin = %d, want 403", res.StatusCode)
	}
	if res, _ := a.call(t, "GET", "/api/admin/users/nope/offboarding", nil, bearer(admin)); res.StatusCode != 404 {
		t.Fatalf("unknown account = %d, want 404", res.StatusCode)
	}

	res, body = a.call(t, "GET", path, nil, bearer(admin))
	if res.StatusCode != 200 {
		t.Fatalf("offboarding = %d %s", res.StatusCode, body)
	}
	if strings.Contains(body, "LEAK") {
		t.Fatalf("the answer carries sealed data: %s", body)
	}
	var got teams.Offboarding
	must(t, json.Unmarshal([]byte(body), &got))
	if got.Email != "ana@example.com" || len(got.Teams) != 1 || got.Teams[0].Role != "owner" ||
		got.Teams[0].KeyState != teams.KeyCurrent || len(got.Teams[0].Items) != 1 || got.Teams[0].Items[0].ID != "e1" {
		t.Fatalf("offboarding = %s", body)
	}
}
