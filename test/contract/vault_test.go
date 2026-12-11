// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// US-SH1.4.1: syncing vault entries, the trash and its purge.

// callWith sends raw (nil for none) as JSON with an optional bearer token and
// extra headers.
func callWith(t *testing.T, method, u string, raw []byte, token string, h map[string]string) (*http.Response, string, map[string]any) {
	t.Helper()
	var rd io.Reader
	if raw != nil {
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		t.Fatal(err)
	}
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range h {
		req.Header.Set(k, v)
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	var j map[string]any
	_ = json.Unmarshal(out, &j)
	return res, string(out), j
}

// entry is a well-formed PUT body.
func entry(name, ciphertext string) map[string]any {
	return map[string]any{"kind": "login", "meta": map[string]any{"name": name}, "ciphertext": ciphertext, "nonce": "bm9uY2U=", "keyVersion": 1}
}

func asJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

var (
	create = map[string]string{"If-None-Match": "*"}
	stamp  = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`)
)

func ifMatch(v int) map[string]string { return map[string]string{"If-Match": fmt.Sprint(v)} }

// putEntry PUTs body to the entry id of the vault named by query ("" for
// personal).
func putEntry(t *testing.T, tg target, token, id, query string, body any, h map[string]string) (*http.Response, string, map[string]any) {
	t.Helper()
	return callWith(t, "PUT", tg.base+"/api/vault/entries/"+id+query, asJSON(body), token, h)
}

func wantPut(t *testing.T, what string, res *http.Response, body string, j map[string]any, id string, version int) {
	t.Helper()
	at, _ := j["updatedAt"].(string)
	if res.StatusCode != 200 || j["id"] != id || j["version"] != float64(version) || !stamp.MatchString(at) {
		t.Fatalf("%s = %d %s, want 200 version %d", what, res.StatusCode, body, version)
	}
}

func wantConflict(t *testing.T, what string, res *http.Response, body string, j map[string]any, msg string) map[string]any {
	t.Helper()
	if res.StatusCode != 409 || j["error"] != msg {
		t.Fatalf("%s = %d %s, want 409 %q", what, res.StatusCode, body, msg)
	}
	cur, has := j["current"]
	if !has {
		t.Fatalf("%s: no current in %s", what, body)
	}
	m, _ := cur.(map[string]any)
	return m
}

// changes is a decoded API-VAULT-CHANGES page.
type changes struct {
	Entries []struct {
		ID         string  `json:"id"`
		Kind       string  `json:"kind"`
		Version    int     `json:"version"`
		KeyVersion int     `json:"keyVersion"`
		UpdatedAt  string  `json:"updatedAt"`
		Ciphertext *string `json:"ciphertext"`
		Deleted    bool    `json:"deleted"`
	} `json:"entries"`
	NextCursor *string `json:"nextCursor"`
}

func getChanges(t *testing.T, tg target, token, query string) changes {
	t.Helper()
	res, body, _ := call(t, "GET", tg.base+"/api/vault"+query, nil, token)
	var c changes
	if res.StatusCode != 200 || json.Unmarshal([]byte(body), &c) != nil || c.Entries == nil {
		t.Fatalf("changes%s = %d %s", query, res.StatusCode, body)
	}
	return c
}

// newTeam makes a team with the caller in role (no team endpoint yet:
// US-SH1.5.1).
func newTeam(t *testing.T, tg target, uid, role string) string {
	t.Helper()
	id := newUUID()
	exec(t, tg, `INSERT INTO team (id, name, slug, key_version) VALUES (?, 'Ops', ?, 3)`, id, "ops-"+id[:8])
	exec(t, tg, `INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, ?)`, id, uid, role)
	return id
}

// signIn opens another session of the admin: a second client.
func signIn(t *testing.T, tg target) string {
	t.Helper()
	res, body, j := call(t, "POST", tg.base+"/auth/sign-in", map[string]string{"email": adminEmail, "password": adminPassword}, "")
	tok, _ := j["token"].(string)
	if res.StatusCode != 200 || tok == "" {
		t.Fatalf("sign-in = %d %s", res.StatusCode, body)
	}
	return tok
}

// API-VAULT-ENTRY-PUT (AC2): create, update, and each refusal of the
// original protocol.
func TestVaultEntryPut(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			res, body, j := putEntry(t, tg, admin, "entry-0001", "", entry("Mail", "c1"), create)
			wantPut(t, "create", res, body, j, "entry-0001", 1)
			res, body, j = putEntry(t, tg, admin, "entry-0001", "", entry("Mail", "c2"), ifMatch(1))
			wantPut(t, "update", res, body, j, "entry-0001", 2)
			// The same write sent again, after its answer got lost.
			res, body, j = putEntry(t, tg, admin, "entry-0001", "", entry("Mail", "c2"), ifMatch(1))
			wantPut(t, "identical retry", res, body, j, "entry-0001", 2)

			for _, id := range []string{"short", strings.Repeat("a", 65), "has.dot.inside"} {
				res, body, j = putEntry(t, tg, admin, id, "", entry("Mail", "c"), create)
				wantError(t, "id "+id, res, body, j, 400, "that entry id isn't valid")
			}
			folder := entry("", "c")
			folder["kind"], folder["meta"] = "folder", map[string]any{"name": "Work"}
			res, body, j = putEntry(t, tg, admin, "folder-0001", "", folder, create)
			wantError(t, "folder with a name", res, body, j, 400, "a folder's meta must be empty")
			folder["meta"] = map[string]any{}
			res, body, j = putEntry(t, tg, admin, "folder-0001", "", folder, create)
			wantPut(t, "folder", res, body, j, "folder-0001", 1)
			for what, meta := range map[string]any{"no name": map[string]any{"url": "https://a.example"}, "blank name": map[string]any{"name": "   "},
				"121 characters": map[string]any{"name": strings.Repeat("n", 121)}} {
				e := entry("", "c")
				e["meta"] = meta
				res, body, j = putEntry(t, tg, admin, "entry-0002", "", e, create)
				wantError(t, what, res, body, j, 400, "an entry needs a name of at most 120 characters")
			}
			passkey := entry("Passkey for example.com", "c")
			passkey["kind"] = "passkey"
			res, body, j = putEntry(t, tg, admin, "passkey-01", "", passkey, create)
			wantPut(t, "passkey", res, body, j, "passkey-01", 1)
			for _, u := range []string{"javascript://alert(1)", "ftp://files.example"} {
				e := entry("Link", "c")
				e["meta"] = map[string]any{"name": "Link", "url": u}
				res, body, j = putEntry(t, tg, admin, "entry-0003", "", e, create)
				wantError(t, "url "+u, res, body, j, 400, "that entry isn't valid")
			}
			e := entry("Link", "c")
			e["meta"] = map[string]any{"name": "Link", "url": "example.com/login"}
			res, body, j = putEntry(t, tg, admin, "entry-0003", "", e, create)
			wantPut(t, "bare host", res, body, j, "entry-0003", 1)
			res, body, j = putEntry(t, tg, admin, "entry-0004", "", entry("Big", strings.Repeat("A", 1_000_000)), create)
			wantError(t, "1 MB entry", res, body, j, 413, "that entry is too large")

			res, body, j = putEntry(t, tg, admin, "entry-0005", "", entry("New", "c"), ifMatch(1))
			if cur := wantConflict(t, "If-Match on a new id", res, body, j, "this entry doesn't exist yet"); cur != nil {
				t.Fatalf("current = %v, want null", cur)
			}
			res, body, j = putEntry(t, tg, admin, "entry-0001", "", entry("Mail", "c3"), ifMatch(1))
			cur := wantConflict(t, "stale If-Match", res, body, j, "someone else changed this entry")
			if cur["version"] != float64(2) || cur["ciphertext"] != "c2" || cur["deleted"] != false {
				t.Fatalf("current = %v", cur)
			}
			if res, body, _ := call(t, "DELETE", tg.base+"/api/vault/entries/entry-0003", nil, admin); res.StatusCode != 200 {
				t.Fatalf("delete = %d %s", res.StatusCode, body)
			}
			res, body, j = putEntry(t, tg, admin, "entry-0003", "", e, ifMatch(2))
			cur = wantConflict(t, "deleted", res, body, j, "that entry was deleted")
			if _, has := cur["ciphertext"]; cur["deleted"] != true || has || cur["version"] != float64(2) {
				t.Fatalf("current of a tombstone = %v", cur)
			}

			// Sealed meta (P108): only v, enc and a folderId of the vault.
			sealedMeta := map[string]any{"v": 2, "enc": map[string]any{"c": "Y2lwaGVy", "n": "bm9uY2U="}, "folderId": "folder-0001"}
			e = entry("", "c")
			e["meta"] = sealedMeta
			res, body, j = putEntry(t, tg, admin, "sealed-01", "", e, create)
			wantPut(t, "sealed meta", res, body, j, "sealed-01", 1)
			sealedMeta["folderId"] = "entry-0001"
			res, body, j = putEntry(t, tg, admin, "sealed-02", "", e, create)
			wantError(t, "folderId of a login", res, body, j, 400, "that folder isn't in this vault")
			e["meta"] = map[string]any{"v": 2, "enc": map[string]any{"c": "Y2lwaGVy"}, "name": "clear"}
			res, body, j = putEntry(t, tg, admin, "sealed-02", "", e, create)
			wantError(t, "sealed meta with a name", res, body, j, 400, "that sealed meta isn't valid")

			e = entry("Mail", "c")
			delete(e, "ciphertext")
			res, body, j = putEntry(t, tg, admin, "entry-0006", "", e, create)
			wantError(t, "no ciphertext", res, body, j, 400, "that entry isn't valid")
			e = entry("Mail", "c")
			e["keyVersion"] = 1.5
			res, body, j = putEntry(t, tg, admin, "entry-0006", "", e, create)
			wantError(t, "keyVersion 1.5", res, body, j, 400, "that entry isn't valid")

			if tg.st != nil {
				uid := userID(t, tg, admin)
				team := newTeam(t, tg, uid, "admin")
				res, body, j = putEntry(t, tg, admin, "team-entry-1", "?scope=team&teamId="+team, entry("Shared", "c"), create)
				wantPut(t, "team create", res, body, j, "team-entry-1", 1)
				res, body, j = putEntry(t, tg, admin, "team-entry-1", "", entry("Shared", "c"), ifMatch(1))
				wantError(t, "another vault's entry", res, body, j, 403, "that entry belongs to another vault")
				if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_kind = 'user' AND owner_id = ? AND action = 'entry.create' AND entry_id = 'entry-0001' AND actor_id = ?`, uid, uid); n != 1 {
					t.Fatalf("%d entry.create lines", n)
				}
				if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_kind = 'user' AND owner_id = ? AND action = 'entry.update'`, uid); n != 1 {
					t.Fatalf("%d entry.update lines (the retry writes none)", n)
				}
				if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_kind = 'team' AND owner_id = ? AND action = 'entry.create'`, team); n != 1 {
					t.Fatalf("%d team entry.create lines", n)
				}
			}
		})
	}
}

// Required test: two clients edit the same entry; the second one gets the
// first one's version as current, then writes on top of it.
func TestVaultConflictTwoClients(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			a := setup(t, tg)
			b := signIn(t, tg)
			res, body, j := putEntry(t, tg, a, "shared-0001", "", entry("Bank", "a1"), create)
			wantPut(t, "A creates", res, body, j, "shared-0001", 1)
			seen := getChanges(t, tg, b, "")
			if len(seen.Entries) != 1 || seen.Entries[0].Version != 1 {
				t.Fatalf("B sees %+v", seen)
			}
			res, body, j = putEntry(t, tg, a, "shared-0001", "", entry("Bank", "a2"), ifMatch(1))
			wantPut(t, "A updates", res, body, j, "shared-0001", 2)
			res, body, j = putEntry(t, tg, b, "shared-0001", "", entry("Bank", "b2"), ifMatch(1))
			cur := wantConflict(t, "B on version 1", res, body, j, "someone else changed this entry")
			if cur["version"] != float64(2) || cur["ciphertext"] != "a2" {
				t.Fatalf("B's current = %v", cur)
			}
			res, body, j = putEntry(t, tg, b, "shared-0001", "", entry("Bank", "b3"), ifMatch(2))
			wantPut(t, "B merges", res, body, j, "shared-0001", 3)
			res, body, j = putEntry(t, tg, b, "shared-0001", "", entry("Bank", "b2"), create)
			wantConflict(t, "B creates it again", res, body, j, "someone else changed this entry")
			last := getChanges(t, tg, a, "")
			if e := last.Entries[0]; e.Version != 3 || e.Ciphertext == nil || *e.Ciphertext != "b3" {
				t.Fatalf("A sees %+v", e)
			}
		})
	}
}

// API-VAULT-CHANGES (AC1): oldest first, tombstones included, 200 a page by
// (updated_at, id), two entries of one millisecond across a page.
func TestVaultChanges(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			if c := getChanges(t, tg, admin, ""); len(c.Entries) != 0 || c.NextCursor != nil {
				t.Fatalf("empty vault = %+v", c)
			}
			putEntry(t, tg, admin, "change-0001", "", entry("One", "c"), create)
			time.Sleep(2 * time.Millisecond)
			putEntry(t, tg, admin, "change-0002", "", entry("Two", "c"), create)
			time.Sleep(2 * time.Millisecond)
			call(t, "DELETE", tg.base+"/api/vault/entries/change-0001", nil, admin)
			c := getChanges(t, tg, admin, "?scope=personal")
			if len(c.Entries) != 2 || c.NextCursor != nil || c.Entries[0].ID != "change-0002" || c.Entries[1].ID != "change-0001" ||
				!c.Entries[1].Deleted || c.Entries[1].Ciphertext != nil || c.Entries[1].Version != 2 || c.Entries[0].Ciphertext == nil {
				t.Fatalf("changes = %+v", c)
			}
			at, _ := time.Parse(store.TimeLayout, c.Entries[0].UpdatedAt)
			after := getChanges(t, tg, admin, fmt.Sprintf("?since=%d|%s", at.UnixMilli(), "change-0002"))
			if len(after.Entries) != 1 || after.Entries[0].ID != "change-0001" {
				t.Fatalf("since change-0002 = %+v", after)
			}
			for _, bad := range []string{"abc", "123", "|change-0001", "x|change-0001", "123|"} {
				res, body, j := call(t, "GET", tg.base+"/api/vault?since="+bad, nil, admin)
				wantError(t, "since="+bad, res, body, j, 400, "that cursor isn't valid")
			}

			if tg.st == nil {
				return
			}
			// 202 entries of one millisecond: the page ends between two of them.
			uid := userID(t, tg, admin)
			same := time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond)
			for i := range 202 {
				exec(t, tg, `INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce, created_at, updated_at) VALUES (?, 'user', ?, 'login', '{"name":"x"}', 'c', 'n', ?, ?)`,
					fmt.Sprintf("page-%04d", i), uid, store.Stamp(same), store.Stamp(same))
			}
			first := getChanges(t, tg, admin, fmt.Sprintf("?since=%d|change-0001", at.UnixMilli()+1000))
			want := fmt.Sprintf("%d|page-0199", same.UnixMilli())
			if len(first.Entries) != 200 || first.Entries[0].ID != "page-0000" || first.Entries[199].ID != "page-0199" ||
				first.NextCursor == nil || *first.NextCursor != want {
				t.Fatalf("first page: %d entries, nextCursor %v, want %s", len(first.Entries), first.NextCursor, want)
			}
			second := getChanges(t, tg, admin, "?since="+*first.NextCursor)
			if len(second.Entries) != 2 || second.Entries[0].ID != "page-0200" || second.Entries[1].ID != "page-0201" || second.NextCursor != nil {
				t.Fatalf("second page = %+v", second)
			}
		})
	}
}

// API-VAULT-ENTRY-DELETE, API-VAULT-ENTRY-RESTORE, API-VAULT-TRASH (AC3–AC5).
func TestVaultTrash(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			del := func(id, query string) (*http.Response, string, map[string]any) {
				return call(t, "DELETE", tg.base+"/api/vault/entries/"+id+query, nil, admin)
			}
			restore := func(id string) (*http.Response, string, map[string]any) {
				return call(t, "POST", tg.base+"/api/vault/entries/"+id+"/restore", nil, admin)
			}
			for _, id := range []string{"trash-0001", "trash-0002", "trash-0003"} {
				putEntry(t, tg, admin, id, "", entry("T "+id, "c-"+id), create)
			}
			for i := range 2 {
				if res, body, j := del("trash-0001", ""); res.StatusCode != 200 || j["ok"] != true {
					t.Fatalf("delete #%d = %d %s", i+1, res.StatusCode, body)
				}
			}
			time.Sleep(2 * time.Millisecond)
			del("trash-0003", "")
			res, body, j := del("missing-0001", "")
			wantError(t, "delete a missing entry", res, body, j, 404, "that entry doesn't exist")
			res, body, j = del("trash-0002", "?purge=1")
			wantError(t, "purge a live entry", res, body, j, 409, "that entry isn't in the trash")
			res, body, j = restore("trash-0002")
			wantError(t, "restore a live entry", res, body, j, 409, "that entry isn't in the trash")
			res, body, j = restore("missing-0001")
			wantError(t, "restore a missing entry", res, body, j, 404, "that entry doesn't exist")

			res, body, _ = call(t, "GET", tg.base+"/api/vault/trash", nil, admin)
			var trash struct {
				Entries []map[string]any `json:"entries"`
			}
			decode(t, body, &trash)
			if res.StatusCode != 200 || strings.Contains(body, "ciphertext") || !strings.Contains(body, `"nextCursor":null`) || len(trash.Entries) != 2 {
				t.Fatalf("trash = %d %s", res.StatusCode, body)
			}
			first := trash.Entries[0]
			at, _ := first["deletedAt"].(string)
			if first["id"] != "trash-0003" || trash.Entries[1]["id"] != "trash-0001" || first["kind"] != "login" ||
				first["version"] != float64(2) || first["keyVersion"] != float64(1) || !stamp.MatchString(at) {
				t.Fatalf("trash entries = %v", trash.Entries)
			}
			if meta, _ := first["meta"].(map[string]any); meta["name"] != "T trash-0003" {
				t.Fatalf("trash meta = %v", first["meta"])
			}
			d, _ := time.Parse(store.TimeLayout, at)
			res, body, _ = call(t, "GET", fmt.Sprintf("%s/api/vault/trash?before=%d|trash-0003", tg.base, d.UnixMilli()), nil, admin)
			if res.StatusCode != 200 || !strings.Contains(body, `"trash-0001"`) || strings.Contains(body, `"trash-0003"`) {
				t.Fatalf("trash before trash-0003 = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "GET", tg.base+"/api/vault/trash?before=nope", nil, admin)
			wantError(t, "before=nope", res, body, j, 400, "that cursor isn't valid")

			res, body, j = restore("trash-0001")
			if res.StatusCode != 200 || j["id"] != "trash-0001" || j["version"] != float64(3) || j["ciphertext"] != "c-trash-0001" || j["deleted"] != false {
				t.Fatalf("restore = %d %s", res.StatusCode, body)
			}
			res, body, j = del("trash-0003", "?purge=1")
			if res.StatusCode != 200 || j["ok"] != true {
				t.Fatalf("purge = %d %s", res.StatusCode, body)
			}
			res, body, j = del("trash-0003", "?purge=1")
			wantError(t, "purge again", res, body, j, 404, "that entry doesn't exist")
			for _, e := range getChanges(t, tg, admin, "").Entries {
				if e.ID == "trash-0003" {
					t.Fatal("a purged entry is still in the changes")
				}
			}

			if tg.st == nil {
				return
			}
			uid := userID(t, tg, admin)
			del("trash-0002", "")
			exec(t, tg, `UPDATE vault_entry SET deleted_at = ? WHERE id = 'trash-0002'`, store.Stamp(time.Now().Add(-30*24*time.Hour-time.Minute)))
			res, body, j = restore("trash-0002")
			wantError(t, "restore after 30 days", res, body, j, 404, "that entry was purged")
			res, body, _ = call(t, "GET", tg.base+"/api/vault/trash", nil, admin)
			if strings.Contains(body, "trash-0002") {
				t.Fatalf("trash lists an entry of 30 days: %s", body)
			}
			for action, id := range map[string]string{"entry.restore": "trash-0001", "entry.purge": "trash-0003"} {
				if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_kind = 'user' AND owner_id = ? AND actor_id = ? AND action = ? AND entry_id = ?`, uid, uid, action, id); n != 1 {
					t.Fatalf("%d %s lines", n, action)
				}
			}
			if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE action = 'entry.delete' AND entry_id = 'trash-0001'`); n != 1 {
				t.Fatalf("%d entry.delete lines for two deletes", n)
			}
		})
	}
}

// AC6: the scope and the team role.
func TestVaultScope(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			for q, msg := range map[string]string{
				"?scope=team": "teamId is required for a team vault", "?scope=team&teamId=%20": "teamId is required for a team vault",
				"?scope=vault": "scope is personal, team or org", "?scope=": "scope is personal, team or org",
			} {
				res, body, j := call(t, "GET", tg.base+"/api/vault"+q, nil, admin)
				wantError(t, q, res, body, j, 400, msg)
			}
			for _, id := range []string{newUUID(), "not-a-team"} {
				res, body, j := call(t, "GET", tg.base+"/api/vault/trash?scope=team&teamId="+id, nil, admin)
				wantError(t, "team "+id, res, body, j, 403, "you don't have access to that team")
			}
			t.Run("org", func(t *testing.T) {
				selfHostOnly(t, "this server has no organizations")
				res, body, j := call(t, "GET", tg.base+"/api/vault?scope=org&orgId="+newUUID(), nil, admin)
				wantError(t, "scope=org", res, body, j, 400, "organizations aren't supported on this server")
			})
			if tg.st == nil {
				return
			}
			uid := userID(t, tg, admin)
			team := newTeam(t, tg, uid, "member")
			q := "?scope=team&teamId=" + team
			if c := getChanges(t, tg, admin, q); len(c.Entries) != 0 {
				t.Fatalf("member reads %+v", c)
			}
			if n := count(t, tg, `SELECT count(*) FROM vault WHERE owner_kind = 'team' AND owner_id = ? AND key_version = 3`, team); n != 1 {
				t.Fatalf("%d team vault rows", n)
			}
			forbidden := func(what string, res *http.Response, body string, j map[string]any) {
				t.Helper()
				if res.StatusCode != 403 || j["error"] != "you don't have access to that" || j["code"] != "forbidden" {
					t.Fatalf("%s by a member = %d %s", what, res.StatusCode, body)
				}
			}
			res, body, j := putEntry(t, tg, admin, "team-0001", q, entry("Shared", "c"), create)
			forbidden("PUT", res, body, j)
			res, body, j = call(t, "DELETE", tg.base+"/api/vault/entries/team-0001"+q, nil, admin)
			forbidden("DELETE", res, body, j)
			res, body, j = call(t, "POST", tg.base+"/api/vault/entries/team-0001/restore"+q, nil, admin)
			forbidden("restore", res, body, j)
			exec(t, tg, `UPDATE team_member SET role = 'owner' WHERE team_id = ?`, team)
			res, body, j = putEntry(t, tg, admin, "team-0001", q, entry("Shared", "c"), create)
			wantPut(t, "owner writes", res, body, j, "team-0001", 1)
			if c := getChanges(t, tg, admin, ""); len(c.Entries) != 0 {
				t.Fatalf("a team entry in the personal vault: %+v", c)
			}
			exec(t, tg, `UPDATE team SET deleted_at = ? WHERE id = ?`, store.Now(), team)
			res, body, j = call(t, "GET", tg.base+"/api/vault"+q, nil, admin)
			wantError(t, "a deleted team", res, body, j, 403, "you don't have access to that team")
		})
	}
}

// AC7: 60 requests a minute per account; a body over 1,200,000 bytes or not
// JSON.
func TestVaultLimits(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			res, body, j := callWith(t, "PUT", tg.base+"/api/vault/entries/limit-0001", bytes.Repeat([]byte(" "), 1_200_001), admin, create)
			wantError(t, "1,200,001 bytes", res, body, j, 413, "that request is too large")
			res, body, j = callWith(t, "PUT", tg.base+"/api/vault/entries/limit-0001", []byte("kind=login"), admin, create)
			wantError(t, "not JSON", res, body, j, 400, "that request isn't JSON")
			for i := 3; i <= 60; i++ {
				if res, body, _ := call(t, "GET", tg.base+"/api/vault", nil, admin); res.StatusCode != 200 {
					t.Fatalf("request %d = %d %s", i, res.StatusCode, body)
				}
			}
			res, body, j = call(t, "GET", tg.base+"/api/vault/trash", nil, admin)
			wantError(t, "request 61", res, body, j, 429, "too many requests")
			selfHostOnly(t, "Retry-After is the self-host server's own")
			if ra := res.Header.Get("Retry-After"); ra == "" || ra == "0" {
				t.Fatalf("Retry-After = %q", ra)
			}
		})
	}
}

// AC9: a browser still waiting for approval gets 403 on every entry route.
func TestVaultPendingBrowser(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			tok, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			for _, rt := range []struct {
				method, path string
				body         []byte
			}{
				{"GET", "/api/vault", nil},
				{"PUT", "/api/vault/entries/pending-01", asJSON(entry("Mail", "c"))},
				{"DELETE", "/api/vault/entries/pending-01", nil},
				{"POST", "/api/vault/entries/pending-01/restore", nil},
				{"GET", "/api/vault/trash", nil},
			} {
				res, body, j := callWith(t, rt.method, tg.base+rt.path, rt.body, tok, create)
				wantError(t, rt.method+" "+rt.path, res, body, j, 403, "this browser isn't paired yet — unlock the Melaio app to approve it")
			}
			res, body, j := call(t, "GET", tg.base+"/api/vault", nil, "")
			wantError(t, "no auth", res, body, j, 401, "sign in first")
		})
	}
}
