// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// API-ADMIN-ACTIVITY: server admins read merged vault_audit and team_audit
// events on both SQLite and Postgres; non-admins get 403 and unauthenticated
// callers get 401; no secrets are returned.
func TestAdminActivity(t *testing.T) {
	if os.Getenv("CONTRACT_UPSTREAM") != "" {
		t.Skip("melaio.com has no server admin")
	}
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := appSession(t, tg)
			adminID := userID(t, tg, admin)
			memberEmail := uniqueEmail("act-member")
			member, memberID := newAccount(t, tg, admin, memberEmail)
			teamName := fmt.Sprintf("Activity Team %d", time.Now().UnixNano())

			// Unauthenticated -> 401; non-admin -> 403.
			res, body, j := call(t, "GET", tg.base+"/api/admin/activity", nil, "")
			wantError(t, "unauthenticated", res, body, j, 401, "sign in first")
			res, body, j = call(t, "GET", tg.base+"/api/admin/activity", nil, member)
			wantError(t, "non-admin", res, body, j, 403, "only an admin can do that")

			// Create a team and invite someone to generate team_audit rows.
			res, body, j = call(t, "POST", tg.base+"/api/teams", map[string]string{"name": teamName}, member)
			teamID, _ := j["id"].(string)
			if res.StatusCode != 201 || teamID == "" {
				t.Fatalf("create team = %d %s", res.StatusCode, body)
			}
			invitedEmail := uniqueEmail("act-invited")
			inviteTo(t, tg, member, teamID, invitedEmail, "member")

			// Seed deterministic UUID-backed rows on both SQLite and Postgres.
			if tg.st != nil {
				exec(t, tg, `INSERT INTO vault_audit (id, owner_kind, owner_id, actor_id, action, entry_id, ip, at) VALUES (?, 'user', ?, ?, 'entry.create', 'ent-1', '198.51.100.5', ?)`,
					"11111111-1111-4111-8111-111111111101", memberID, memberID, "2025-05-10T10:00:00.000Z")
				exec(t, tg, `INSERT INTO vault_audit (id, owner_kind, owner_id, actor_id, action, ip, at) VALUES (?, 'team', ?, ?, 'key.rotate', '198.51.100.6', ?)`,
					"11111111-1111-4111-8111-111111111102", teamID, adminID, "2025-05-10T10:00:00.000Z")
				exec(t, tg, `INSERT INTO team_audit (id, team_id, actor_id, action, target, at) VALUES (?, ?, ?, 'team.rename', ?, ?)`,
					"22222222-2222-4222-8222-222222222201", teamID, adminID, teamName, "2025-05-10T10:00:00.000Z")
			}

			type page struct {
				Events []map[string]any `json:"events"`
				Next   *string          `json:"next"`
				Total  int              `json:"total"`
			}
			fetchPage := func(query string) (page, string) {
				t.Helper()
				res, body, _ := call(t, "GET", tg.base+"/api/admin/activity"+query, nil, admin)
				if res.StatusCode != 200 {
					t.Fatalf("GET /api/admin/activity%s = %d %s", query, res.StatusCode, body)
				}
				for _, leak := range []string{`"ciphertext"`, `"wrappedKey"`, `"wrappedPrivateKey"`, `"verifier"`, `"token"`, `"password"`} {
					if strings.Contains(body, leak) {
						t.Fatalf("activity response leaked %s: %s", leak, body)
					}
				}
				var p page
				decode(t, body, &p)
				return p, body
			}

			// Filter by source, actor, action, q and date range.
			all, _ := fetchPage("")
			if len(all.Events) < 2 {
				t.Fatalf("expected activity events, got %+v", all)
			}
			if tg.st != nil {
				vaultOnly, _ := fetchPage("?source=vault&from=2025-05-10&to=2025-05-10")
				if vaultOnly.Total != 2 || len(vaultOnly.Events) != 2 {
					t.Fatalf("vault 2025-05-10 = %+v", vaultOnly)
				}
				// Walk tied-timestamp rows with limit=1: no duplicates, deterministic order.
				var ids []string
				seen := map[string]bool{}
				cur := ""
				for {
					q := "?from=2025-05-10&to=2025-05-10&limit=1"
					if cur != "" {
						q += "&cursor=" + url.QueryEscape(cur)
					}
					p, _ := fetchPage(q)
					for _, ev := range p.Events {
						k := fmt.Sprintf("%v:%v", ev["source"], ev["id"])
						if seen[k] {
							t.Fatalf("duplicate row across pages: %s", k)
						}
						seen[k] = true
						ids = append(ids, k)
					}
					if p.Next == nil {
						break
					}
					cur = *p.Next
				}
				if len(ids) != 3 {
					t.Fatalf("tied-timestamp pagination got %v, want 3 rows", ids)
				}
			}

			byQ, _ := fetchPage("?q=" + url.QueryEscape(invitedEmail))
			if byQ.Total != 1 || byQ.Events[0]["action"] != "member.invite" {
				t.Fatalf("q=invitedEmail = %+v", byQ)
			}
			byAct, _ := fetchPage("?action=team.create,member.invite&actor=" + url.QueryEscape(memberEmail))
			if byAct.Total < 2 {
				t.Fatalf("action+actor = %+v", byAct)
			}

			// Bad parameters -> 400.
			for _, q := range []string{"?source=invalid", "?limit=0", "?limit=201", "?from=bad", "?cursor=bad"} {
				if res, body, _ := call(t, "GET", tg.base+"/api/admin/activity"+q, nil, admin); res.StatusCode != 400 {
					t.Fatalf("%s = %d %s, want 400", q, res.StatusCode, body)
				}
			}
		})
	}
}
