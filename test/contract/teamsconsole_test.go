// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"testing"
)

// US-SH3.4.1: what the console's Teams screens need. The team routes take an
// approved browser's device token; an invitation listed for the caller is
// accepted by its id; a team's admins revoke an open invitation.
func TestTeamsFromTheConsole(t *testing.T) {
	selfHostOnly(t, "melaio.com's team routes take a session only")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			needStore(t, tg)
			owner := setup(t, tg)
			device, deviceID := pairDevice(t, tg, owner, newBrowser(extRedirect))

			// A browser still waiting for approval manages no team.
			res, body, j := call(t, "GET", tg.base+"/api/teams", nil, device)
			if res.StatusCode != 403 {
				t.Fatalf("a waiting browser's token = %d %s, want 403", res.StatusCode, body)
			}
			approveByApp(t, tg, userID(t, tg, owner), deviceID)

			// The approved browser's token creates, lists and renames.
			res, body, j = call(t, "POST", tg.base+"/api/teams", map[string]string{"name": "From the console"}, device)
			id, _ := j["id"].(string)
			if res.StatusCode != 201 || id == "" || j["role"] != "owner" {
				t.Fatalf("create with a device token = %d %s", res.StatusCode, body)
			}
			if find(rows(t, tg, device, "/api/teams"), "id", id) == nil {
				t.Fatal("the team isn't in GET /api/teams by the device token")
			}
			if res, body, _ := call(t, "PATCH", tg.base+"/api/teams/"+id, map[string]string{"name": "Console"}, device); res.StatusCode != 200 {
				t.Fatalf("rename with a device token = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "GET", tg.base+"/api/teams", nil, "mld_wrong")
			if res.StatusCode != 401 {
				t.Fatalf("a wrong device token = %d %s", res.StatusCode, body)
			}

			// Accept by the id GET /api/teams/invites lists; only the invitee.
			email := uniqueEmail("console")
			member, memberID := newAccount(t, tg, owner, email)
			stranger, _ := newAccount(t, tg, owner, uniqueEmail("stranger"))
			inviteTo(t, tg, device, id, email, "member")
			mine := find(rows(t, tg, member, "/api/teams/invites"), "teamId", id)
			inviteID, _ := mine["id"].(string)
			if inviteID == "" {
				t.Fatalf("the invitation isn't in the member's list: %v", mine)
			}
			res, body, j = call(t, "POST", tg.base+"/api/teams/invites/"+inviteID, nil, stranger)
			wantError(t, "accept by id for another address", res, body, j, 403, "this invitation is for another email address")
			res, body, j = call(t, "POST", tg.base+"/api/teams/invites/"+inviteID, nil, member)
			if res.StatusCode != 200 || j["id"] != id || j["role"] != "member" {
				t.Fatalf("accept by id = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "POST", tg.base+"/api/teams/invites/"+inviteID, nil, member)
			wantError(t, "accept by id again", res, body, j, 409, "this invitation was already used")
			if find(rows(t, tg, device, "/api/teams/"+id+"/members"), "userId", memberID) == nil {
				t.Fatal("the member isn't in the team after accepting by id")
			}

			// API-TEAM-INVITE-REVOKE: the team's admins only.
			later := uniqueEmail("later")
			inviteTo(t, tg, owner, id, later, "member")
			open := find(rows(t, tg, owner, "/api/teams/"+id+"/invites"), "email", later)
			openID, _ := open["id"].(string)
			if openID == "" {
				t.Fatalf("the open invitation isn't listed: %v", open)
			}
			revoke := tg.base + "/api/teams/" + id + "/invites/" + openID
			res, body, j = call(t, "DELETE", revoke, nil, member)
			wantError(t, "revoke by a member", res, body, j, 403, "you don't have access to that team")
			if res, body, _ = call(t, "DELETE", revoke, nil, device); res.StatusCode != 200 {
				t.Fatalf("revoke by the owner's browser = %d %s", res.StatusCode, body)
			}
			if find(rows(t, tg, owner, "/api/teams/"+id+"/invites"), "email", later) != nil {
				t.Fatal("the revoked invitation is still listed")
			}
			res, body, j = call(t, "DELETE", revoke, nil, owner)
			wantError(t, "revoke again", res, body, j, 404, "that invitation doesn't exist")
		})
	}
}
