// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// US-SH3.4.2 AC1-AC3, AC5: the server admin sees every team, removes a
// member (the team moves to a new key version, the audit names the admin),
// revokes an invitation; nobody else may.
func TestAdminTeams(t *testing.T) {
	if os.Getenv("CONTRACT_UPSTREAM") != "" {
		t.Skip("melaio.com has no server admin")
	}
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := appSession(t, tg)
			adminID := userID(t, tg, admin)
			ownerEmail, memberEmail, invitedEmail := uniqueEmail("tadm-owner"), uniqueEmail("tadm-member"), uniqueEmail("tadm-invited")
			owner, ownerID := newAccount(t, tg, admin, ownerEmail)
			member, memberID := newAccount(t, tg, admin, memberEmail)
			name := fmt.Sprintf("Admin view %d", time.Now().UnixNano())

			res, body, j := call(t, "POST", tg.base+"/api/teams", map[string]string{"name": name}, owner)
			id, _ := j["id"].(string)
			if res.StatusCode != 201 || id == "" {
				t.Fatalf("create = %d %s", res.StatusCode, body)
			}
			tok := inviteTo(t, tg, owner, id, memberEmail, "member")
			if res, body, _ = call(t, "POST", tg.base+"/api/teams/invites/"+tok, nil, member); res.StatusCode != 200 {
				t.Fatalf("accept = %d %s", res.StatusCode, body)
			}
			inviteTo(t, tg, owner, id, invitedEmail, "member")
			adminBase := tg.base + "/api/admin/teams"

			// AC1: every team, filtered by q on the name or a member's email;
			// no item, key or wrap.
			listOf := func(q string) []map[string]any {
				t.Helper()
				res, body, _ := call(t, "GET", adminBase+"?q="+url.QueryEscape(q), nil, admin)
				var l struct {
					Teams []map[string]any `json:"teams"`
				}
				if res.StatusCode != 200 {
					t.Fatalf("GET admin teams = %d %s", res.StatusCode, body)
				}
				for _, leak := range []string{"wrappedKey", "publicKey", "ciphertext", "signingKey"} {
					if strings.Contains(body, leak) {
						t.Fatalf("GET admin teams shows %s: %s", leak, body)
					}
				}
				decode(t, body, &l)
				return l.Teams
			}
			byName := listOf(name)
			row := find(byName, "id", id)
			if len(byName) != 1 || row == nil || row["name"] != name || row["owner"] != ownerEmail ||
				row["members"] != float64(2) || row["invites"] != float64(1) || row["createdAt"] == nil {
				t.Fatalf("admin teams for %q = %v", name, byName)
			}
			if _, ok := row["pending"].(float64); !ok {
				t.Fatalf("no pending count: %v", row)
			}
			if find(listOf(memberEmail), "id", id) == nil {
				t.Fatal("q by a member's email doesn't find the team")
			}

			// AC2: members with their status, open invitations.
			detail := func() map[string]any {
				t.Helper()
				res, body, j := call(t, "GET", adminBase+"/"+id, nil, admin)
				if res.StatusCode != 200 {
					t.Fatalf("GET admin team = %d %s", res.StatusCode, body)
				}
				return j
			}
			d := detail()
			m := inList(d, "members", memberID)
			if m == nil || m["email"] != memberEmail || m["role"] != "member" || m["status"] == nil || inList(d, "members", ownerID) == nil {
				t.Fatalf("admin team detail = %v", d)
			}
			invites, _ := d["invites"].([]any)
			inviteID := ""
			for _, v := range invites {
				if i, _ := v.(map[string]any); i["email"] == invitedEmail {
					inviteID, _ = i["id"].(string)
				}
			}
			if inviteID == "" {
				t.Fatalf("the open invitation isn't in the detail: %v", d)
			}
			res, body, j = call(t, "GET", adminBase+"/00000000-0000-4000-8000-000000000000", nil, admin)
			wantError(t, "an unknown team", res, body, j, 404, "that team doesn't exist")

			// AC5: anyone else gets 403.
			for _, c := range []struct{ method, path string }{
				{"GET", adminBase},
				{"GET", adminBase + "/" + id},
				{"DELETE", adminBase + "/" + id + "/members/" + memberID},
				{"DELETE", adminBase + "/" + id + "/invites/" + inviteID},
			} {
				if res, body, _ := call(t, c.method, c.path, nil, owner); res.StatusCode != 403 {
					t.Fatalf("%s %s by a team owner who isn't a server admin = %d %s", c.method, c.path, res.StatusCode, body)
				}
			}

			// AC2: the owner stays until ownership moves.
			res, body, j = call(t, "DELETE", adminBase+"/"+id+"/members/"+ownerID, nil, admin)
			wantError(t, "removing the owner", res, body, j, 409, "transfer ownership before removing the owner")

			// AC3: removing moves the team to a new key version and is audited
			// with the server admin as the actor.
			version := func() float64 {
				t.Helper()
				v, _ := find(rows(t, tg, owner, "/api/teams"), "id", id)["keyVersion"].(float64)
				return v
			}
			before := version()
			if res, body, _ = call(t, "DELETE", adminBase+"/"+id+"/members/"+memberID, nil, admin); res.StatusCode != 200 {
				t.Fatalf("remove the member = %d %s", res.StatusCode, body)
			}
			if after := version(); after != before+1 {
				t.Fatalf("keyVersion %v after the removal, want %v", after, before+1)
			}
			if find(rows(t, tg, member, "/api/teams"), "id", id) != nil {
				t.Fatal("the removed member still sees the team")
			}
			res, body, j = call(t, "DELETE", adminBase+"/"+id+"/members/"+memberID, nil, admin)
			wantError(t, "removing again", res, body, j, 404, "that person isn't in the team")
			if tg.st != nil {
				var n int
				err := tg.st.DB.QueryRowContext(context.Background(), tg.st.Rebind(`SELECT count(*) FROM team_audit
WHERE team_id = ? AND actor_id = ? AND action = 'member.remove' AND target = ?`), id, adminID, memberID).Scan(&n)
				if err != nil || n != 1 {
					t.Fatalf("team_audit member.remove by the server admin = %d, %v", n, err)
				}
			}

			// AC2: revoking an invitation.
			if res, body, _ = call(t, "DELETE", adminBase+"/"+id+"/invites/"+inviteID, nil, admin); res.StatusCode != 200 {
				t.Fatalf("revoke = %d %s", res.StatusCode, body)
			}
			if left, _ := detail()["invites"].([]any); len(left) != 0 {
				t.Fatalf("invitations left after the revoke: %v", left)
			}
			res, body, j = call(t, "DELETE", adminBase+"/"+id+"/invites/"+inviteID, nil, admin)
			wantError(t, "revoking again", res, body, j, 404, "that invitation doesn't exist")
		})
	}
}
