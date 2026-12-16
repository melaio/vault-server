// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// US-SH1.5.1: teams, members, invitations and Confirm, with P114's fields
// (US-P114.4.1 AC2, AC3, AC5). TestTeamLifecycle needs no database, so it
// runs on melaio-web's dev server too (BASE_URL, CONTRACT_UPSTREAM=1,
// SESSION_TOKEN), where the other accounts sign up with better-auth.

const memberPassword = "member password 3"

func uniqueEmail(who string) string {
	return fmt.Sprintf("%s-%d@example.com", who, time.Now().UnixNano())
}

// newAccount signs up another account and returns its session and id: with
// the admin's invite link here, with better-auth's sign-up on melaio.com.
func newAccount(t *testing.T, tg target, admin, email string) (string, string) {
	t.Helper()
	var res *http.Response
	var body string
	var j map[string]any
	if os.Getenv("CONTRACT_UPSTREAM") != "" {
		res, body, j = call(t, "POST", tg.base+"/api/auth/sign-up/email", map[string]string{"email": email, "password": memberPassword, "name": "Member"}, "")
	} else {
		res, body, j = call(t, "POST", tg.base+"/api/admin/invites", map[string]string{"email": email}, admin)
		link, _ := j["link"].(string)
		u, err := url.Parse(link)
		if res.StatusCode != 201 || err != nil {
			t.Fatalf("admin invite %s = %d %s", email, res.StatusCode, body)
		}
		res, body, j = call(t, "POST", tg.base+"/auth/sign-up", map[string]string{"invite": u.Query().Get("invite"), "password": memberPassword}, "")
	}
	tok, _ := j["token"].(string)
	user, _ := j["user"].(map[string]any)
	id, _ := user["id"].(string)
	if res.StatusCode/100 == 2 && tok == "" && id != "" && os.Getenv("CONTRACT_UPSTREAM") != "" {
		tok = verifiedSignIn(t, tg, id, email)
	}
	if res.StatusCode/100 != 2 || tok == "" || id == "" {
		t.Fatalf("sign-up %s = %d %s", email, res.StatusCode, body)
	}
	return tok, id
}

// verifiedSignIn: melaio.com opens no session before the address is
// verified, so the suite marks it verified in the dev server's database
// (UPSTREAM_DATABASE_URL) and signs in.
func verifiedSignIn(t *testing.T, tg target, id, email string) string {
	t.Helper()
	dsn := os.Getenv("UPSTREAM_DATABASE_URL")
	if dsn == "" {
		t.Skip("melaio.com signs in verified addresses only: set UPSTREAM_DATABASE_URL to the dev server's database")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.DB.ExecContext(ctx, `UPDATE "user" SET email_verified = true WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	res, body, j := call(t, "POST", tg.base+"/api/auth/sign-in/email", map[string]string{"email": email, "password": memberPassword}, "")
	tok, _ := j["token"].(string)
	if res.StatusCode != 200 || tok == "" {
		t.Fatalf("sign-in %s = %d %s", email, res.StatusCode, body)
	}
	return tok
}

// rows GETs a bare JSON array.
func rows(t *testing.T, tg target, token, path string) []map[string]any {
	t.Helper()
	res, body, _ := call(t, "GET", tg.base+path, nil, token)
	if res.StatusCode != 200 {
		t.Fatalf("GET %s = %d %s", path, res.StatusCode, body)
	}
	var out []map[string]any
	decode(t, body, &out)
	if out == nil {
		t.Fatalf("GET %s isn't an array: %s", path, body)
	}
	return out
}

func find(list []map[string]any, key, value string) map[string]any {
	for _, r := range list {
		if r[key] == value {
			return r
		}
	}
	return nil
}

// inviteTo invites email into the team and returns the token of its link.
func inviteTo(t *testing.T, tg target, owner, teamID, email, role string) string {
	t.Helper()
	res, body, j := call(t, "POST", tg.base+"/api/teams/"+teamID+"/invites", map[string]string{"email": email, "role": role}, owner)
	link, _ := j["link"].(string)
	u, err := url.Parse(link)
	_, mailed := j["mailed"].(bool)
	if res.StatusCode != 201 || err != nil || j["email"] != email || j["role"] != role || j["expiresAt"] == nil || !mailed || u.Query().Get("token") == "" {
		t.Fatalf("invite %s = %d %s", email, res.StatusCode, body)
	}
	return u.Query().Get("token")
}

// events reads every event after since, following the pages, and returns
// them with the last cursor.
func events(t *testing.T, tg target, token string, since int64) ([]map[string]any, int64) {
	t.Helper()
	var all []map[string]any
	for {
		res, body, _ := call(t, "GET", fmt.Sprintf("%s/api/vault/events?since=%d", tg.base, since), nil, token)
		var page struct {
			Events []map[string]any `json:"events"`
			Cursor int64            `json:"cursor"`
			More   bool             `json:"more"`
		}
		if res.StatusCode != 200 {
			t.Fatalf("GET events since %d = %d %s", since, res.StatusCode, body)
		}
		decode(t, body, &page)
		if page.Events == nil {
			t.Fatalf("events isn't an array: %s", body)
		}
		all, since = append(all, page.Events...), page.Cursor
		if !page.More {
			return all, since
		}
	}
}

func hasEvent(list []map[string]any, teamID, kind, userID string) bool {
	for _, e := range list {
		if e["teamId"] == teamID && e["kind"] == kind && e["userId"] == userID {
			return true
		}
	}
	return false
}

func pendingOf(t *testing.T, tg target, token, teamID string) map[string]any {
	t.Helper()
	res, body, j := call(t, "GET", tg.base+"/api/vault/teams/"+teamID+"/pending", nil, token)
	if res.StatusCode != 200 {
		t.Fatalf("pending = %d %s", res.StatusCode, body)
	}
	return j
}

// inList finds a person by userId in a list of the pending answer.
func inList(j map[string]any, list, userID string) map[string]any {
	l, _ := j[list].([]any)
	for _, v := range l {
		if m, _ := v.(map[string]any); m["userId"] == userID {
			return m
		}
	}
	return nil
}

// teamWrap is the caller's listed wrap of the team at version.
func teamWrap(t *testing.T, tg target, token, teamID string, version int) map[string]any {
	t.Helper()
	res, body, _ := call(t, "GET", tg.base+"/api/vault/keys?ownerKind=team&ownerId="+teamID, nil, token)
	var l struct {
		Keys []map[string]any `json:"keys"`
	}
	if res.StatusCode != 200 {
		t.Fatalf("GET team keys = %d %s", res.StatusCode, body)
	}
	decode(t, body, &l)
	for _, k := range l.Keys {
		if k["ownerKind"] == "team" && k["ownerId"] == teamID && k["keyVersion"] == float64(version) {
			return k
		}
	}
	t.Fatalf("no team key at version %d in %s", version, body)
	return nil
}

// The whole life of a team (Required tests): make, invite, accept
// (member.join), the member's keyring (member.keyring, pending), Confirm
// with a signature (out of pending), a second key refused, autoConfirm,
// roles with an endorsement, removing (key version + 1), deleting.
func TestTeamLifecycle(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			owner := appSession(t, tg)
			ownerID := userID(t, tg, owner)
			base := tg.base + "/api/teams"

			// AC1: a team is 2 to 80 characters; its maker is its owner.
			res, body, j := call(t, "POST", base, map[string]string{"name": " x "}, owner)
			wantError(t, "a 1-character name", res, body, j, 400, "a team needs a name of at least 2 characters")
			res, body, j = call(t, "POST", base, map[string]string{"name": "  Ops   team "}, owner)
			id, _ := j["id"].(string)
			if res.StatusCode != 201 || id == "" || j["name"] != "Ops team" || j["role"] != "owner" || j["members"] != float64(1) {
				t.Fatalf("create = %d %s", res.StatusCode, body)
			}
			listed := find(rows(t, tg, owner, "/api/teams"), "id", id)
			kv, _ := listed["keyVersion"].(float64)
			if listed == nil || listed["role"] != "owner" || listed["autoConfirm"] != true || kv < 1 {
				t.Fatalf("the new team in GET /api/teams: %v", listed)
			}
			version := int(kv)

			// AC2: rename.
			res, body, j = call(t, "PATCH", base+"/"+id, map[string]string{"name": "Ops"}, owner)
			if res.StatusCode != 200 || j["id"] != id || j["name"] != "Ops" {
				t.Fatalf("rename = %d %s", res.StatusCode, body)
			}

			memberEmail, admin2Email := uniqueEmail("member"), uniqueEmail("admin")
			member, memberID := newAccount(t, tg, owner, memberEmail)
			admin2, _ := newAccount(t, tg, owner, admin2Email)
			stranger, _ := newAccount(t, tg, owner, uniqueEmail("stranger"))

			// AC5: invite, list, accept.
			res, body, j = call(t, "POST", base+"/"+id+"/invites", map[string]string{"email": memberEmail, "role": "owner"}, owner)
			wantError(t, "an owner's invite", res, body, j, 400, "a new member can be a member or an admin")
			token := inviteTo(t, tg, owner, id, memberEmail, "member")
			// API-TEAM-INVITE-PREVIEW: the link says which team before Accept,
			// and whether the signed-in address is the one invited.
			res, body, j = call(t, "GET", base+"/invites/preview/"+token, nil, member)
			if res.StatusCode != 200 || j["teamId"] != id || j["teamName"] != "Ops" || j["role"] != "member" || j["members"] != float64(1) || j["forYou"] != true {
				t.Fatalf("preview = %d %s", res.StatusCode, body)
			}
			if res, body, j = call(t, "GET", base+"/invites/preview/"+token, nil, stranger); res.StatusCode != 200 || j["forYou"] != false {
				t.Fatalf("preview by another address = %d %s", res.StatusCode, body)
			}
			if find(rows(t, tg, member, "/api/teams/invites"), "teamId", id) == nil {
				t.Fatal("the invitation isn't in the member's GET /api/teams/invites")
			}
			if find(rows(t, tg, owner, "/api/teams/"+id+"/invites"), "email", memberEmail) == nil {
				t.Fatal("the invitation isn't in the team's open invitations")
			}
			_, cursor := events(t, tg, owner, 0)
			res, body, j = call(t, "POST", base+"/invites/"+token, nil, stranger)
			wantError(t, "another address", res, body, j, 403, "this invitation is for another email address")
			res, body, j = call(t, "POST", base+"/invites/"+token, nil, member)
			if res.StatusCode != 200 || j["id"] != id || j["role"] != "member" {
				t.Fatalf("accept = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "POST", base+"/invites/"+token, nil, member)
			wantError(t, "a used invitation", res, body, j, 409, "this invitation was already used")
			joined, cursor := events(t, tg, owner, cursor)
			if !hasEvent(joined, id, "member.join", memberID) {
				t.Fatalf("no member.join event: %v", joined)
			}
			res, body, j = call(t, "GET", tg.base+"/api/vault/events?since=abc", nil, owner)
			wantError(t, "since=abc", res, body, j, 400, "since is an event id")

			// AC7: admins only; a member without a keyring is in noKeyring.
			res, body, j = call(t, "GET", tg.base+"/api/vault/teams/"+id+"/pending", nil, member)
			wantError(t, "pending for a member", res, body, j, 403, "you don't have access to that team")
			p := pendingOf(t, tg, owner, id)
			if p["teamId"] != id || p["keyVersion"] != kv || p["keyed"] != false || p["fresh"] != true || inList(p, "noKeyring", memberID) == nil || inList(p, "pending", memberID) != nil {
				t.Fatalf("pending before the keyring = %v", p)
			}
			if hs, ok := p["holders"].([]any); !ok || len(hs) != 0 {
				t.Fatalf("holders before any key = %v", p["holders"])
			}

			// The member's keyring, with a signing key: member.keyring, then
			// pending with the 26-character fingerprint (P114 M2).
			pk, sk := b64(32, 7), b64(32, 8)
			ring := keyringBody(pk, b64(60, 0), 1)
			ring["signingKey"] = sk
			res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", ring, member)
			if res.StatusCode != 200 || j["ok"] != true {
				t.Fatalf("member keyring = %d %s", res.StatusCode, body)
			}
			keyed, _ := events(t, tg, owner, cursor)
			if !hasEvent(keyed, id, "member.keyring", memberID) {
				t.Fatalf("no member.keyring event: %v", keyed)
			}
			raw, _ := base64.StdEncoding.DecodeString(pk)
			sum := sha256.Sum256(raw)
			fp := base32.StdEncoding.EncodeToString(sum[:])[:26]
			p = pendingOf(t, tg, owner, id)
			w := inList(p, "pending", memberID)
			if w == nil || w["publicKey"] != pk || w["fingerprint"] != fp || w["signingKey"] != sk || w["email"] != memberEmail || w["role"] != "member" {
				t.Fatalf("pending after the keyring = %v, want fingerprint %s and signingKey %s", p, fp, sk)
			}

			// AC8: the owner publishes the team's first key, then confirms
			// the member with a signature and a mac (US-P114.4.1 AC2).
			res, body, j = putKey(t, tg, owner, map[string]any{"ownerKind": "team", "ownerId": id, "keyVersion": version, "wrappedKey": wrappedKey()})
			wantOK(t, "the team's first key", res, body, j)
			sig, mac := b64(64, 0), b64(32, 0)
			res, body, j = putKey(t, tg, owner, map[string]any{"ownerKind": "team", "ownerId": id, "userId": memberID, "keyVersion": version,
				"wrappedKey": wrappedKey(), "signature": sig, "mac": mac})
			wantOK(t, "Confirm", res, body, j)
			wantAuth(t, "the confirmed wrap", teamWrap(t, tg, member, id, version), mac, sig)
			if p = pendingOf(t, tg, owner, id); p["keyed"] != true || p["fresh"] != false || inList(p, "pending", memberID) != nil || inList(p, "holders", memberID) == nil || inList(p, "holders", ownerID) == nil {
				t.Fatalf("pending after Confirm = %v", p)
			}

			// AC8: a second admin holding no wrap can't publish another key.
			tok2 := inviteTo(t, tg, owner, id, admin2Email, "admin")
			if res, body, j = call(t, "POST", base+"/invites/"+tok2, nil, admin2); res.StatusCode != 200 || j["role"] != "admin" {
				t.Fatalf("admin accept = %d %s", res.StatusCode, body)
			}
			res, body, j = putKey(t, tg, admin2, map[string]any{"ownerKind": "team", "ownerId": id, "keyVersion": version, "wrappedKey": wrappedKey()})
			wantError(t, "a second key", res, body, j, 409, "this team's vault already has a key: ask an admin who holds it to share it with you")

			// AC9: autoConfirm, owners only. On for a new team (US-P127.1.1
			// AC5, AC6); off stays off until the owner turns it on.
			auto := tg.base + "/api/vault/teams/" + id
			res, body, j = call(t, "PATCH", auto, map[string]any{"autoConfirm": false}, owner)
			if res.StatusCode != 200 || j["autoConfirm"] != false {
				t.Fatalf("autoConfirm off by the owner = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "PATCH", auto, map[string]any{"autoConfirm": true}, admin2)
			wantError(t, "autoConfirm by an admin", res, body, j, 403, "you don't have access to that team")
			res, body, j = call(t, "PATCH", auto, map[string]any{"autoConfirm": "yes"}, owner)
			wantError(t, "autoConfirm yes", res, body, j, 400, "autoConfirm is true or false")
			if pendingOf(t, tg, owner, id)["autoConfirm"] != false {
				t.Fatal("autoConfirm didn't stay off")
			}
			res, body, j = call(t, "PATCH", auto, map[string]any{"autoConfirm": true}, owner)
			if res.StatusCode != 200 || j["id"] != id || j["autoConfirm"] != true {
				t.Fatalf("autoConfirm by the owner = %d %s", res.StatusCode, body)
			}
			if pendingOf(t, tg, owner, id)["autoConfirm"] != true {
				t.Fatal("pending doesn't show autoConfirm")
			}

			// AC3: members with signingKey and endorsement (US-P114.4.1 AC3).
			members := base + "/" + id + "/members"
			memberRow := func() map[string]any {
				t.Helper()
				m := find(rows(t, tg, owner, "/api/teams/"+id+"/members"), "userId", memberID)
				if m == nil {
					t.Fatal("the member isn't in API-TEAM-MEMBERS")
				}
				if _, present := m["endorsement"]; !present {
					t.Fatalf("no endorsement field: %v", m)
				}
				return m
			}
			if m := memberRow(); m["signingKey"] != sk || m["endorsement"] != nil || m["email"] != memberEmail || m["role"] != "member" {
				t.Fatalf("member row = %v", m)
			}
			// US-P114.3.2: API-VAULT-TEAM-SIGNERS, for any member: the owner and
			// the admins with their signing key and endorsement; not a stranger.
			signersURL := tg.base + "/api/vault/teams/" + id + "/signers"
			signerList := func(who string) []map[string]any {
				t.Helper()
				res, body, j := call(t, "GET", signersURL, nil, who)
				list, ok := j["signers"].([]any)
				if res.StatusCode != 200 || j["teamId"] != id || !ok {
					t.Fatalf("signers = %d %s", res.StatusCode, body)
				}
				out := []map[string]any{}
				for _, s := range list {
					m, _ := s.(map[string]any)
					if _, present := m["endorsement"]; !present {
						t.Fatalf("no endorsement field: %v", m)
					}
					out = append(out, m)
				}
				return out
			}
			res, body, j = call(t, "GET", signersURL, nil, stranger)
			wantError(t, "signers for a stranger", res, body, j, 403, "you don't have access to that team")
			if got := signerList(member); len(got) != 2 || got[0]["userId"] != ownerID || got[0]["role"] != "owner" {
				t.Fatalf("signers read by a plain member = %v, want the owner and one admin", got)
			}
			res, body, j = call(t, "PATCH", members+"/"+memberID, map[string]any{"role": "admin", "endorsement": "AAAA"}, owner)
			wantError(t, "a short endorsement", res, body, j, 400, "that endorsement isn't valid")
			res, body, j = call(t, "PATCH", members+"/"+memberID, map[string]any{"role": "admin"}, admin2)
			wantError(t, "a role set by an admin", res, body, j, 403, "you don't have access to that team")
			endorsement := b64(64, 0)
			res, body, j = call(t, "PATCH", members+"/"+memberID, map[string]any{"role": "admin", "endorsement": endorsement}, owner)
			if res.StatusCode != 200 || j["userId"] != memberID || j["role"] != "admin" {
				t.Fatalf("promote = %d %s", res.StatusCode, body)
			}
			if m := memberRow(); m["role"] != "admin" || m["endorsement"] != endorsement {
				t.Fatalf("after promote = %v", m)
			}
			var promoted map[string]any
			got := signerList(admin2)
			for _, s := range got {
				if s["userId"] == memberID {
					promoted = s
				}
			}
			if len(got) != 3 || promoted == nil || promoted["role"] != "admin" || promoted["signingKey"] != sk || promoted["endorsement"] != endorsement {
				t.Fatalf("signers after promote = %v, want the new admin with signingKey %s and the endorsement", got, sk)
			}

			// AC4: an admin can't remove an admin.
			res, body, j = call(t, "DELETE", members+"/"+memberID, nil, admin2)
			wantError(t, "an admin removing an admin", res, body, j, 403, "you can't remove someone at your level")

			if res, body, _ = call(t, "PATCH", members+"/"+memberID, map[string]any{"role": "member"}, owner); res.StatusCode != 200 {
				t.Fatalf("demote = %d %s", res.StatusCode, body)
			}
			if m := memberRow(); m["role"] != "member" || m["endorsement"] != nil {
				t.Fatalf("after demote = %v", m)
			}
			res, body, j = call(t, "PATCH", members+"/"+ownerID, map[string]any{"role": "member"}, owner)
			wantError(t, "the last owner stepping down", res, body, j, 409, "a team keeps at least one owner")

			// AC4: removing the member drops their wraps and moves the key version.
			res, body, j = call(t, "DELETE", members+"/"+memberID, nil, owner)
			wantOK(t, "remove the member", res, body, j)
			if after := find(rows(t, tg, owner, "/api/teams"), "id", id); after == nil || after["keyVersion"] != kv+1 || after["members"] != float64(2) {
				t.Fatalf("after removing = %v, want keyVersion %v and 2 members", after, kv+1)
			}
			if find(rows(t, tg, owner, "/api/teams/"+id+"/members"), "userId", memberID) != nil {
				t.Fatal("the removed member is still listed")
			}
			if tg.st != nil && count(t, tg, `SELECT count(*) FROM vault_member_key WHERE owner_kind = 'team' AND owner_id = ? AND user_id = ?`, id, memberID) != 0 {
				t.Fatal("the removed member's wrap is still there")
			}
			res, body, j = call(t, "DELETE", members+"/"+ownerID, nil, owner)
			wantError(t, "the last owner leaving", res, body, j, 409, "make someone else owner before you leave")

			// AC2: only an owner deletes, softly.
			res, body, j = call(t, "DELETE", base+"/"+id, nil, admin2)
			wantError(t, "delete by an admin", res, body, j, 403, "you don't have access to that team")
			res, body, j = call(t, "DELETE", base+"/"+id, nil, owner)
			wantOK(t, "delete", res, body, j)
			if find(rows(t, tg, owner, "/api/teams"), "id", id) != nil {
				t.Fatal("a deleted team is still listed")
			}
		})
	}
}

// US-P127.1.1 AC3, AC4, AC5: fresh needs version 1, no wrap for a member or a
// browser and no entry; the only holder resetting their keyring doesn't make a
// team with entries fresh. A team already in the database keeps autoConfirm off.
func TestTeamPendingFresh(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			owner := setup(t, tg)
			ownerID := userID(t, tg, owner)
			needStore(t, tg)
			if old := pendingOf(t, tg, owner, newTeam(t, tg, ownerID, "owner")); old["autoConfirm"] != false || old["fresh"] != false {
				t.Fatalf("a team from before, at version 3 = %v", old)
			}
			res, body, j := call(t, "POST", tg.base+"/api/teams", map[string]string{"name": "Ops"}, owner)
			id, _ := j["id"].(string)
			if res.StatusCode != 201 || id == "" {
				t.Fatalf("create = %d %s", res.StatusCode, body)
			}
			want := func(what string, keyed, fresh bool) {
				t.Helper()
				if p := pendingOf(t, tg, owner, id); p["keyed"] != keyed || p["fresh"] != fresh {
					t.Fatalf("%s: keyed %v fresh %v, want %v %v", what, p["keyed"], p["fresh"], keyed, fresh)
				}
			}
			want("a new team", false, true)

			exec(t, tg, `UPDATE team SET key_version = 2 WHERE id = ?`, id)
			want("version 2", false, false)
			exec(t, tg, `UPDATE team SET key_version = 1 WHERE id = ?`, id)

			res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(b64(32, 0), b64(60, 0), 1), owner)
			wantOK(t, "keyring", res, body, j)
			browser, browserID := pairDevice(t, tg, owner, newBrowser(extRedirect))
			exec(t, tg, `INSERT INTO vault_device_key (owner_kind, owner_id, device_id, key_version, wrapped_key) VALUES ('team', ?, ?, 1, ?)`, id, browserID, wrappedKey())
			want("a browser holds the key", false, false)
			exec(t, tg, `DELETE FROM vault_device_key WHERE owner_kind = 'team' AND owner_id = ?`, id)
			want("nobody holds a key again", false, true)

			res, body, j = putKey(t, tg, owner, personalKey(1))
			wantOK(t, "personal key", res, body, j)
			res, body, j = putKey(t, tg, browser, map[string]any{"ownerKind": "team", "ownerId": id, "keyVersion": 1, "wrappedKey": wrappedKey(), "first": true})
			wantOK(t, "the team's first key", res, body, j)
			want("the owner holds the key", true, false)
			exec(t, tg, `INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce) VALUES (?, 'team', ?, 'login', '{}', 'x', 'x')`, newUUID(), id)

			verifier, _ := putRecovery(t, tg, owner, 1)
			reset := keyringBody(b64(32, 0), b64(60, 0), 2)
			reset["recoveryVerifier"] = verifier
			reset["personalKey"] = map[string]any{"keyVersion": 1, "wrappedKey": wrappedKey(), "mac": b64(32, 0)}
			res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", reset, browser)
			wantOK(t, "reset the keyring", res, body, j)
			want("the only holder reset their keyring", false, false)
			exec(t, tg, `UPDATE vault_entry SET deleted_at = ? WHERE owner_id = ?`, store.Now(), id)
			want("an entry in the trash", false, false)
		})
	}
}

// AC5: an expired invitation is a 410; accepting one into a team you're
// already in is a 409 here (melaio.com lets it pass).
func TestTeamInviteRefusals(t *testing.T) {
	selfHostOnly(t, "accepting an invitation into a team you're in is a 409 here")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			owner := setup(t, tg)
			needStore(t, tg)
			res, body, j := call(t, "POST", tg.base+"/api/teams", map[string]string{"name": "Ops"}, owner)
			id, _ := j["id"].(string)
			if res.StatusCode != 201 || id == "" {
				t.Fatalf("create = %d %s", res.StatusCode, body)
			}
			email := uniqueEmail("late")
			late, lateID := newAccount(t, tg, owner, email)

			token := inviteTo(t, tg, owner, id, email, "member")
			exec(t, tg, `UPDATE team_invite SET expires_at = ? WHERE team_id = ?`, store.Stamp(time.Now().Add(-time.Hour)), id)
			res, body, j = call(t, "POST", tg.base+"/api/teams/invites/"+token, nil, late)
			wantError(t, "an expired invitation", res, body, j, 410, "this invitation has expired")

			token = inviteTo(t, tg, owner, id, email, "member")
			exec(t, tg, `INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, 'member')`, id, lateID)
			res, body, j = call(t, "POST", tg.base+"/api/teams/invites/"+token, nil, late)
			wantError(t, "already in the team", res, body, j, 409, "you're already in that team")
		})
	}
}

// AC4: removing a member drops the team's wraps of their browsers, not
// another's. AC10: events come 200 a page, with more and the cursor. Both
// write to the server's database (browsers, 201 events), so self-host only.
func TestTeamRemoveDevicesAndEventPages(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			needStore(t, tg)
			owner := setup(t, tg)
			ownerID := userID(t, tg, owner)
			res, body, j := call(t, "POST", tg.base+"/api/teams", map[string]string{"name": "Ops"}, owner)
			id, _ := j["id"].(string)
			if res.StatusCode != 201 || id == "" {
				t.Fatalf("create = %d %s", res.StatusCode, body)
			}
			email := uniqueEmail("member")
			member, memberID := newAccount(t, tg, owner, email)
			if res, body, _ = call(t, "POST", tg.base+"/api/teams/invites/"+inviteTo(t, tg, owner, id, email, "member"), nil, member); res.StatusCode != 200 {
				t.Fatalf("accept = %d %s", res.StatusCode, body)
			}

			// A browser of each, both holding a wrap of the team's key.
			browser := func(uid string) string {
				t.Helper()
				d := newUUID()
				exec(t, tg, `INSERT INTO vault_device (id, user_id, name, public_key, fingerprint, created_at) VALUES (?, ?, 'Browser', ?, 'AAAAAAAA', ?)`,
					d, uid, newBrowser(extRedirect).publicKey, store.Now())
				exec(t, tg, `INSERT INTO vault_device_key (owner_kind, owner_id, device_id, key_version, wrapped_key) VALUES ('team', ?, ?, 1, ?)`, id, d, wrappedKey())
				return d
			}
			mine, theirs := browser(ownerID), browser(memberID)
			res, body, j = call(t, "DELETE", tg.base+"/api/teams/"+id+"/members/"+memberID, nil, owner)
			wantOK(t, "remove the member", res, body, j)
			if n := count(t, tg, `SELECT count(*) FROM vault_device_key WHERE owner_kind = 'team' AND owner_id = ? AND device_id = ?`, id, theirs); n != 0 {
				t.Fatalf("the removed member's browser still holds %d wraps of the team", n)
			}
			if n := count(t, tg, `SELECT count(*) FROM vault_device_key WHERE owner_kind = 'team' AND owner_id = ? AND device_id = ?`, id, mine); n != 1 {
				t.Fatalf("the owner's browser holds %d wraps of the team, want 1", n)
			}

			// 201 events after the cursor: a full page of 200 with more, then 1.
			_, cursor := events(t, tg, owner, 0)
			for i := 0; i < 201; i++ {
				exec(t, tg, `INSERT INTO vault_team_event (team_id, kind, user_id) VALUES (?, 'member.join', ?)`, id, ownerID)
			}
			page := func(since int64) (int, int64, bool) {
				t.Helper()
				res, body, _ := call(t, "GET", fmt.Sprintf("%s/api/vault/events?since=%d", tg.base, since), nil, owner)
				var p struct {
					Events []map[string]any `json:"events"`
					Cursor int64            `json:"cursor"`
					More   bool             `json:"more"`
				}
				if res.StatusCode != 200 {
					t.Fatalf("GET events since %d = %d %s", since, res.StatusCode, body)
				}
				decode(t, body, &p)
				return len(p.Events), p.Cursor, p.More
			}
			n, next, more := page(cursor)
			if n != 200 || !more || next <= cursor {
				t.Fatalf("first page: %d events, more %v, cursor %d after %d; want 200, true, a later cursor", n, more, next, cursor)
			}
			if n, last, more := page(next); n != 1 || more || last <= next {
				t.Fatalf("second page: %d events, more %v, cursor %d after %d; want 1, false, a later cursor", n, more, last, next)
			}
		})
	}
}
