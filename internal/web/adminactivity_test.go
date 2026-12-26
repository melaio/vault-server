// SPDX-License-Identifier: AGPL-3.0-only

package web

// API-ADMIN-ACTIVITY: auth, merged vault_audit + team_audit ordering, filters,
// deterministic cursor pagination, parameter validation and secret exclusion.

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/melaio/vault-server/internal/auth"
)

func (a *authServer) getActivity(t *testing.T, tok, query string) (auth.ActivityPage, string) {
	t.Helper()
	res, body := a.call(t, "GET", "/api/admin/activity"+query, nil, bearer(tok))
	if res.StatusCode != 200 {
		t.Fatalf("activity %s = %d %s", query, res.StatusCode, body)
	}
	var p auth.ActivityPage
	must(t, json.Unmarshal([]byte(body), &p))
	return p, body
}

func TestAdminActivityAPI(t *testing.T) {
	a := newAuthServer(t, nil)
	admin := a.setupAdmin(t)
	adminID := a.adminList(t, admin, "?role=admin").id(t, testAdminEmail)

	// Create a non-admin member with a display name.
	res, body := a.call(t, "POST", "/api/admin/invites", map[string]string{}, bearer(admin))
	if res.StatusCode != 201 {
		t.Fatalf("invite = %d %s", res.StatusCode, body)
	}
	var inv struct{ URL string }
	must(t, json.Unmarshal([]byte(body), &inv))
	link, _ := url.Parse(inv.URL)
	res, body = a.call(t, "POST", "/auth/sign-up", map[string]string{
		"invite":   link.Query().Get("invite"),
		"email":    "ana@example.com",
		"name":     "Ana Tester",
		"password": "member password 3",
	}, nil)
	if res.StatusCode != 201 {
		t.Fatalf("sign-up = %d %s", res.StatusCode, body)
	}
	var made struct {
		Token string
		User  struct{ ID string }
	}
	must(t, json.Unmarshal([]byte(body), &made))
	member, memberID := made.Token, made.User.ID

	// Unauthenticated -> 401; signed-in non-admin -> 403.
	if res, _ := a.call(t, "GET", "/api/admin/activity", nil, nil); res.StatusCode != 401 {
		t.Fatalf("unauthenticated = %d, want 401", res.StatusCode)
	}
	if res, _ := a.call(t, "GET", "/api/admin/activity", nil, bearer(member)); res.StatusCode != 403 {
		t.Fatalf("non-admin = %d, want 403", res.StatusCode)
	}

	// Empty activity log returns empty events array and next: null.
	emptyPage, emptyRaw := a.getActivity(t, admin, "")
	if len(emptyPage.Events) != 0 || emptyPage.Next != nil || emptyPage.Total != 0 || !strings.Contains(emptyRaw, `"next":null`) {
		t.Fatalf("empty activity = %s", emptyRaw)
	}

	// Create a team (writes a real team_audit team.create row at current time).
	res, body = a.call(t, "POST", "/api/teams", map[string]string{"name": "Ops Team"}, bearer(member))
	if res.StatusCode != 201 {
		t.Fatalf("create team = %d %s", res.StatusCode, body)
	}
	var createdTeam struct{ ID string }
	must(t, json.Unmarshal([]byte(body), &createdTeam))
	teamID := createdTeam.ID

	// Insert secret-bearing rows to prove the activity endpoint never leaks them.
	if _, err := a.store.DB.Exec(
		`INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"entry-secret-1", "user", memberID, "login", `{"secretMeta":"DO-NOT-LEAK-META"}`, "TOP-SECRET-CIPHERTEXT", "TOP-SECRET-NONCE",
	); err != nil {
		t.Fatalf("insert vault_entry: %v", err)
	}
	if _, err := a.store.DB.Exec(
		`INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key) VALUES (?, ?, ?, ?, ?)`,
		"team", teamID, memberID, 1, "TOP-SECRET-WRAPPED-KEY",
	); err != nil {
		t.Fatalf("insert vault_member_key: %v", err)
	}

	// Seed vault_audit and team_audit rows including tied timestamps and a null actor.
	for _, v := range []struct {
		id, ownerKind, ownerID string
		actorID                any
		action                 string
		entryID, ip            any
		actorDev, targetDev    any
		at                     string
	}{
		{"v-1", "user", memberID, memberID, "entry.create", "entry-secret-1", "203.0.113.10", "dev-a1", nil, "2025-06-05T12:00:00.000Z"},
		{"v-2", "team", teamID, adminID, "key.rotate", nil, "203.0.113.11", nil, "dev-t1", "2025-06-03T09:00:00.000Z"},
		{"v-3", "user", memberID, nil, "entry.purge", "entry-old", nil, nil, nil, "2025-06-01T08:00:00.000Z"},
	} {
		if _, err := a.store.DB.Exec(
			`INSERT INTO vault_audit (id, owner_kind, owner_id, actor_id, action, entry_id, ip, actor_device_id, target_device_id, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			v.id, v.ownerKind, v.ownerID, v.actorID, v.action, v.entryID, v.ip, v.actorDev, v.targetDev, v.at,
		); err != nil {
			t.Fatalf("insert vault_audit %s: %v", v.id, err)
		}
	}
	for _, tm := range []struct {
		id, teamID string
		actorID    any
		action     string
		target     any
		at         string
	}{
		// Exact timestamp tie with v-1 (2025-06-05T12:00:00.000Z): source 'team' sorts before 'vault'.
		{"t-1", teamID, memberID, "member.invite", "bob@example.com", "2025-06-05T12:00:00.000Z"},
		{"t-2", teamID, adminID, "member.remove", "old-user-id", "2025-06-02T15:30:00.000Z"},
	} {
		if _, err := a.store.DB.Exec(
			`INSERT INTO team_audit (id, team_id, actor_id, action, target, at) VALUES (?, ?, ?, ?, ?, ?)`,
			tm.id, tm.teamID, tm.actorID, tm.action, tm.target, tm.at,
		); err != nil {
			t.Fatalf("insert team_audit %s: %v", tm.id, err)
		}
	}

	// Full merged list: 1 real team.create + 3 vault_audit + 2 team_audit = 6 events, newest first.
	all, rawAll := a.getActivity(t, admin, "")
	if all.Total != 6 || len(all.Events) != 6 || all.Next != nil {
		t.Fatalf("all activity = total %d len %d next %v", all.Total, len(all.Events), all.Next)
	}
	if all.Events[0].Action != "team.create" || all.Events[0].Source != "team" || all.Events[0].TeamName != "Ops Team" {
		t.Fatalf("newest event = %+v", all.Events[0])
	}
	// Deterministic tie-break: at 2025-06-05T12:00:00.000Z, team t-1 comes before vault v-1.
	wantOrder := []string{"team:" + all.Events[0].ID, "team:t-1", "vault:v-1", "vault:v-2", "team:t-2", "vault:v-3"}
	for i, want := range wantOrder {
		got := all.Events[i].Source + ":" + all.Events[i].ID
		if got != want {
			t.Fatalf("event[%d] = %s, want %s (all=%+v)", i, got, want, all.Events)
		}
	}
	// Check metadata resolution and empty-field omission.
	v1 := all.Events[2]
	if v1.ActorEmail != "ana@example.com" || v1.ActorName != "Ana Tester" || v1.EntryID != "entry-secret-1" || v1.IP != "203.0.113.10" || v1.ActorDeviceID != "dev-a1" {
		t.Fatalf("v-1 metadata = %+v", v1)
	}
	v2 := all.Events[3]
	if v2.TeamID != teamID || v2.TeamName != "Ops Team" || v2.TargetDeviceID != "dev-t1" {
		t.Fatalf("v-2 metadata = %+v", v2)
	}
	v3 := all.Events[5]
	if v3.ActorID != "" || v3.ActorEmail != "" || v3.Action != "entry.purge" {
		t.Fatalf("v-3 null actor = %+v", v3)
	}

	// Secret check: no secret field names or values anywhere in the JSON body.
	for _, forbidden := range []string{
		"TOP-SECRET-CIPHERTEXT", "TOP-SECRET-NONCE", "DO-NOT-LEAK-META", "TOP-SECRET-WRAPPED-KEY",
		`"ciphertext"`, `"wrappedKey"`, `"wrappedPrivateKey"`, `"verifier"`, `"token"`, `"password"`, `"signingKey"`, `"publicKey"`, `"nonce"`,
	} {
		if strings.Contains(rawAll, forbidden) {
			t.Fatalf("response leaked %s: %s", forbidden, rawAll)
		}
	}

	// Source filters.
	vaultOnly, _ := a.getActivity(t, admin, "?source=vault")
	if vaultOnly.Total != 3 || len(vaultOnly.Events) != 3 {
		t.Fatalf("source=vault = %+v", vaultOnly)
	}
	for _, ev := range vaultOnly.Events {
		if ev.Source != "vault" {
			t.Fatalf("source=vault included %+v", ev)
		}
	}
	teamOnly, _ := a.getActivity(t, admin, "?source=team")
	if teamOnly.Total != 3 || len(teamOnly.Events) != 3 {
		t.Fatalf("source=team = %+v", teamOnly)
	}
	for _, ev := range teamOnly.Events {
		if ev.Source != "team" {
			t.Fatalf("source=team included %+v", ev)
		}
	}
	allExplicit, _ := a.getActivity(t, admin, "?source=all")
	if allExplicit.Total != 6 {
		t.Fatalf("source=all total = %d, want 6", allExplicit.Total)
	}

	// Actor filters: by actorId, email substring (case-insensitive), name substring.
	byID, _ := a.getActivity(t, admin, "?actor="+url.QueryEscape(adminID))
	if byID.Total != 2 {
		t.Fatalf("actor by id = %+v", byID)
	}
	byEmail, _ := a.getActivity(t, admin, "?actor=ANA@EX")
	if byEmail.Total != 3 {
		t.Fatalf("actor by email = %+v", byEmail)
	}
	byName, _ := a.getActivity(t, admin, "?actor=tester")
	if byName.Total != 3 {
		t.Fatalf("actor by name = %+v", byName)
	}

	// Action filters: single and comma-separated list.
	singleAct, _ := a.getActivity(t, admin, "?action=key.rotate")
	if singleAct.Total != 1 || singleAct.Events[0].ID != "v-2" {
		t.Fatalf("action=key.rotate = %+v", singleAct)
	}
	multiAct, _ := a.getActivity(t, admin, "?action="+url.QueryEscape("entry.create, member.invite"))
	if multiAct.Total != 2 || multiAct.Events[0].ID != "t-1" || multiAct.Events[1].ID != "v-1" {
		t.Fatalf("multi action = %+v", multiAct)
	}

	// Free-text search q across target, team name, action, actor name/email.
	byTarget, _ := a.getActivity(t, admin, "?q=BOB@EXAMPLE")
	if byTarget.Total != 1 || byTarget.Events[0].ID != "t-1" {
		t.Fatalf("q by target = %+v", byTarget)
	}
	byTeam, _ := a.getActivity(t, admin, "?q=ops+team")
	if byTeam.Total != 4 {
		t.Fatalf("q by team name = %+v", byTeam)
	}
	byActionQ, _ := a.getActivity(t, admin, "?q=PURGE")
	if byActionQ.Total != 1 || byActionQ.Events[0].ID != "v-3" {
		t.Fatalf("q by action = %+v", byActionQ)
	}

	// Date range filters: ISO date (to includes whole day) and RFC 3339 timestamps.
	byDates, _ := a.getActivity(t, admin, "?from=2025-06-02&to=2025-06-05")
	if byDates.Total != 4 {
		t.Fatalf("from/to ISO dates = %+v", byDates)
	}
	byRFC3339, _ := a.getActivity(t, admin, "?from="+url.QueryEscape("2025-06-03T09:00:00Z")+"&to="+url.QueryEscape("2025-06-05T19:00:00+07:00"))
	if byRFC3339.Total != 3 {
		t.Fatalf("from/to RFC 3339 = %+v", byRFC3339)
	}

	// Pagination: limit=2 across every page; zero duplicates and exact order match.
	var paged []string
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		q := "?limit=2"
		if cursor != "" {
			q += "&cursor=" + url.QueryEscape(cursor)
		}
		p, _ := a.getActivity(t, admin, q)
		pages++
		if p.Total != 6 {
			t.Fatalf("page %d total = %d, want 6", pages, p.Total)
		}
		for _, ev := range p.Events {
			k := ev.Source + ":" + ev.ID
			if seen[k] {
				t.Fatalf("duplicate event across pages: %s", k)
			}
			seen[k] = true
			paged = append(paged, k)
		}
		if p.Next == nil {
			break
		}
		cursor = *p.Next
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
	}
	if pages != 3 || len(paged) != len(wantOrder) {
		t.Fatalf("paged %d pages (%v), want 3 pages (%v)", pages, paged, wantOrder)
	}
	for i := range wantOrder {
		if paged[i] != wantOrder[i] {
			t.Fatalf("paged[%d] = %s, want %s", i, paged[i], wantOrder[i])
		}
	}

	// Invalid parameters -> 400 with {"error": ...}.
	badTimeCursor := base64.RawURLEncoding.EncodeToString([]byte(`{"at":"not-a-time","source":"vault","id":"v-1"}`))
	for _, bad := range []string{
		"?source=bogus",
		"?limit=0",
		"?limit=-1",
		"?limit=201",
		"?limit=abc",
		"?from=not-a-date",
		"?to=2025-13-01",
		"?from=2025-06-01T10:00:00",
		"?cursor=not-valid-cursor",
		"?cursor=" + url.QueryEscape(badTimeCursor),
		"?action=,,,",
	} {
		res, body := a.call(t, "GET", "/api/admin/activity"+bad, nil, bearer(admin))
		if res.StatusCode != 400 {
			t.Fatalf("%s = %d %s, want 400", bad, res.StatusCode, body)
		}
		var e map[string]string
		if err := json.Unmarshal([]byte(body), &e); err != nil || e["error"] == "" {
			t.Fatalf("%s body = %s, want {error}", bad, body)
		}
	}
}
