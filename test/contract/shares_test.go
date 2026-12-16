// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// P126 (US-P126.1.2): links that share a copy of one entry for a while
// (API-VAULT-SHARE-CREATE, API-VAULT-SHARE-LIST, API-VAULT-SHARE-REVOKE,
// API-VAULT-SHARE-OPEN).

const (
	shareGone      = "this link can't be opened"
	shareBad       = "that share isn't valid"
	shareTooLarge  = "that item is too large to share"
	shareNone      = "that link doesn't exist"
	shareMany      = "you already have 50 open links: revoke some first"
	shareNotPaired = "this browser isn't paired yet — unlock the Melaio app to approve it"
)

var shareIDRE = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

// sealedShare is what a client sends to make a link: a copy sealed with a key
// the server never sees, and the access code derived from that key.
type sealedShare struct{ ciphertext, nonce, access string }

func newSealed(n int) sealedShare { return sealedShare{b64(n, 0), b64(12, 0), b64(32, 0)} }

func (s sealedShare) body(expiresIn, maxViews int) map[string]any {
	return map[string]any{"ciphertext": s.ciphertext, "nonce": s.nonce, "access": s.access, "expiresIn": expiresIn, "maxViews": maxViews}
}

// accessHash is what the server keeps of the access code.
func (s sealedShare) accessHash() string {
	raw, _ := base64.StdEncoding.DecodeString(s.access)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func randomShareID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// createShare makes a link and returns its id.
func createShare(t *testing.T, tg target, token string, s sealedShare, expiresIn, maxViews int) string {
	t.Helper()
	res, body, j := call(t, "POST", tg.base+"/api/vault/shares", s.body(expiresIn, maxViews), token)
	id, _ := j["id"].(string)
	if res.StatusCode != 201 || !shareIDRE.MatchString(id) {
		t.Fatalf("create = %d %s", res.StatusCode, body)
	}
	return id
}

func openShare(t *testing.T, tg target, id, access string) (*http.Response, string, map[string]any) {
	t.Helper()
	return call(t, "POST", tg.base+"/api/vault/shares/"+id+"/open", map[string]string{"access": access}, "")
}

type shareRow struct {
	ID        string `json:"id"`
	CreatedAt string `json:"createdAt"`
	ExpiresAt string `json:"expiresAt"`
	Views     int    `json:"views"`
	MaxViews  int    `json:"maxViews"`
}

func listShares(t *testing.T, tg target, token string) []shareRow {
	t.Helper()
	res, body, _ := call(t, "GET", tg.base+"/api/vault/shares", nil, token)
	if res.StatusCode != 200 {
		t.Fatalf("list = %d %s", res.StatusCode, body)
	}
	var out struct {
		Shares []shareRow `json:"shares"`
	}
	decode(t, body, &out)
	if out.Shares == nil {
		t.Fatalf("list %s has no shares array", body)
	}
	return out.Shares
}

// AC1: create, list, revoke and open answer the data and the errors of the
// design, on SQLite and on Postgres.
func TestShareAPI(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			if l := listShares(t, tg, admin); len(l) != 0 {
				t.Fatalf("a new account lists %+v", l)
			}
			s := newSealed(200)
			before := time.Now()
			res, body, j := call(t, "POST", tg.base+"/api/vault/shares", s.body(86400, 3), admin)
			id, _ := j["id"].(string)
			at, _ := j["expiresAt"].(string)
			link, _ := j["url"].(string)
			if res.StatusCode != 201 || len(j) != 3 || !shareIDRE.MatchString(id) || !strings.HasSuffix(link, "/s/"+id) || strings.Contains(link, "#") {
				t.Fatalf("create = %d %s", res.StatusCode, body)
			}
			exp, err := time.Parse(store.TimeLayout, at)
			if err != nil || exp.Before(before.Add(24*time.Hour-time.Second)) || exp.After(time.Now().Add(24*time.Hour+time.Second)) {
				t.Fatalf("expiresAt = %q, want a day from now", at)
			}
			l := listShares(t, tg, admin)
			if len(l) != 1 || l[0].ID != id || l[0].ExpiresAt != at || l[0].Views != 0 || l[0].MaxViews != 3 || !stamp.MatchString(l[0].CreatedAt) {
				t.Fatalf("list = %+v", l)
			}
			if tg.st != nil {
				// The copy as sent, and only the hash of the access code.
				if n := count(t, tg, `SELECT count(*) FROM vault_shares WHERE id = ? AND ciphertext = ? AND nonce = ? AND access_hash = ?`,
					id, s.ciphertext, s.nonce, s.accessHash()); n != 1 {
					t.Fatalf("%d stored rows", n)
				}
			}
			res, body, j = openShare(t, tg, id, s.access)
			if res.StatusCode != 200 || len(j) != 4 || j["ciphertext"] != s.ciphertext || j["nonce"] != s.nonce || j["expiresAt"] != at || j["viewsLeft"] != float64(2) {
				t.Fatalf("open = %d %s", res.StatusCode, body)
			}
			if l := listShares(t, tg, admin); len(l) != 1 || l[0].Views != 1 {
				t.Fatalf("list after a view = %+v", l)
			}
			// The other lifetimes and numbers of views.
			for _, c := range [][2]int{{3600, 10}, {604800, 1}} {
				createShare(t, tg, admin, newSealed(32), c[0], c[1])
			}
			res, body, _ = call(t, "DELETE", tg.base+"/api/vault/shares/"+id, nil, admin)
			if res.StatusCode != 204 || body != "" {
				t.Fatalf("revoke = %d %s", res.StatusCode, body)
			}
			for _, sh := range listShares(t, tg, admin) {
				if sh.ID == id {
					t.Fatal("a revoked link is still listed")
				}
			}
			res, body, j = openShare(t, tg, id, s.access)
			wantError(t, "open a revoked link", res, body, j, 404, shareGone)
			res, body, j = call(t, "DELETE", tg.base+"/api/vault/shares/"+id, nil, admin)
			wantError(t, "revoke twice", res, body, j, 404, shareNone)

			bad := func(edit func(m map[string]any)) map[string]any {
				m := newSealed(32).body(3600, 1)
				edit(m)
				return m
			}
			for _, c := range []struct {
				what string
				body any
			}{
				{"expiresIn 60", bad(func(m map[string]any) { m["expiresIn"] = 60 })},
				{"no expiresIn", bad(func(m map[string]any) { delete(m, "expiresIn") })},
				{"expiresIn as text", bad(func(m map[string]any) { m["expiresIn"] = "3600" })},
				{"maxViews 2", bad(func(m map[string]any) { m["maxViews"] = 2 })},
				{"no maxViews", bad(func(m map[string]any) { delete(m, "maxViews") })},
				{"no ciphertext", bad(func(m map[string]any) { delete(m, "ciphertext") })},
				{"ciphertext not base64", bad(func(m map[string]any) { m["ciphertext"] = "____" })},
				{"ciphertext under a GCM tag", bad(func(m map[string]any) { m["ciphertext"] = b64(15, 0) })},
				{"nonce of 8 bytes", bad(func(m map[string]any) { m["nonce"] = b64(8, 0) })},
				{"access of 16 bytes", bad(func(m map[string]any) { m["access"] = b64(16, 0) })},
				{"access in base64url", bad(func(m map[string]any) { m["access"] = base64.RawURLEncoding.EncodeToString(make([]byte, 32)) })},
				{"an array", []any{}},
			} {
				res, body, j := call(t, "POST", tg.base+"/api/vault/shares", c.body, admin)
				wantError(t, c.what, res, body, j, 400, shareBad)
			}
			res, body, j = callWith(t, "POST", tg.base+"/api/vault/shares", []byte("expiresIn=3600"), admin, nil)
			wantError(t, "not JSON", res, body, j, 400, "that request isn't JSON")
			res, body, j = call(t, "POST", tg.base+"/api/vault/shares", newSealed(64*1024+1).body(3600, 1), admin)
			wantError(t, "a copy of 64 KB and a byte", res, body, j, 413, shareTooLarge)
			res, body, j = callWith(t, "POST", tg.base+"/api/vault/shares", bytes.Repeat([]byte(" "), 100_001), admin, nil)
			wantError(t, "a body of 100,001 bytes", res, body, j, 413, shareTooLarge)
			createShare(t, tg, admin, newSealed(64*1024), 3600, 1)

			tok, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			for _, rt := range []struct {
				method, path string
				body         any
			}{
				{"GET", "/api/vault/shares", nil},
				{"POST", "/api/vault/shares", newSealed(32).body(3600, 1)},
				{"DELETE", "/api/vault/shares/" + randomShareID(), nil},
			} {
				res, body, j := call(t, rt.method, tg.base+rt.path, rt.body, tok)
				wantError(t, "a waiting browser: "+rt.method, res, body, j, 403, shareNotPaired)
				res, body, j = call(t, rt.method, tg.base+rt.path, rt.body, "")
				wantError(t, "no auth: "+rt.method, res, body, j, 401, "sign in first")
			}
		})
	}
}

// AC1: at most 50 links that still open per account.
func TestShareLiveLimit(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			first := createShare(t, tg, admin, newSealed(32), 3600, 1)
			for i := 2; i <= 50; i++ {
				createShare(t, tg, admin, newSealed(32), 3600, 1)
			}
			res, body, j := call(t, "POST", tg.base+"/api/vault/shares", newSealed(32).body(3600, 1), admin)
			wantError(t, "link 51", res, body, j, 409, shareMany)
			if res, body, _ := call(t, "DELETE", tg.base+"/api/vault/shares/"+first, nil, admin); res.StatusCode != 204 {
				t.Fatalf("revoke = %d %s", res.StatusCode, body)
			}
			createShare(t, tg, admin, newSealed(32), 3600, 1)
		})
	}
}

// AC2: a link of one view opened by 20 requests at once hands its ciphertext
// to exactly one of them.
func TestShareOpenOnce(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			s := newSealed(500)
			id := createShare(t, tg, admin, s, 3600, 1)
			type answer struct {
				status int
				body   string
			}
			answers := make([]answer, 20)
			start := make(chan struct{})
			var wg sync.WaitGroup
			for i := range answers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					res, err := http.Post(tg.base+"/api/vault/shares/"+id+"/open", "application/json", strings.NewReader(`{"access":"`+s.access+`"}`))
					if err != nil {
						answers[i] = answer{-1, err.Error()}
						return
					}
					defer res.Body.Close()
					b, _ := io.ReadAll(res.Body)
					answers[i] = answer{res.StatusCode, string(b)}
				}()
			}
			close(start)
			wg.Wait()
			opened := 0
			for i, a := range answers {
				switch {
				case a.status == 200 && strings.Contains(a.body, s.ciphertext):
					opened++
				case a.status == 404 && strings.Contains(a.body, shareGone):
				default:
					t.Errorf("request %d = %d %s", i+1, a.status, a.body)
				}
			}
			if opened != 1 {
				t.Fatalf("%d of 20 requests got the ciphertext, want 1", opened)
			}
			if tg.st != nil {
				if n := count(t, tg, `SELECT count(*) FROM vault_shares WHERE id = ?`, id); n != 0 {
					t.Fatalf("a used-up link stays: %d rows", n)
				}
			}
		})
	}
}

// AC3: an expired, used-up, revoked or unknown link and a wrong access code
// get the same status and the same body.
func TestShareGoneAlike(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			s := newSealed(64)
			usedUp := createShare(t, tg, admin, s, 3600, 1)
			if res, body, _ := openShare(t, tg, usedUp, s.access); res.StatusCode != 200 {
				t.Fatalf("first open = %d %s", res.StatusCode, body)
			}
			revoked := createShare(t, tg, admin, s, 3600, 3)
			if res, body, _ := call(t, "DELETE", tg.base+"/api/vault/shares/"+revoked, nil, admin); res.StatusCode != 204 {
				t.Fatalf("revoke = %d %s", res.StatusCode, body)
			}
			live := createShare(t, tg, admin, s, 3600, 3)
			cases := map[string][2]string{
				"used up":           {usedUp, s.access},
				"revoked":           {revoked, s.access},
				"no such link":      {randomShareID(), s.access},
				"wrong access code": {live, b64(32, 0)},
				"no access code":    {live, ""},
				"not a link id":     {"nope", s.access},
			}
			if tg.st != nil {
				expired := createShare(t, tg, admin, s, 3600, 3)
				exec(t, tg, `UPDATE vault_shares SET expires_at = ? WHERE id = ?`, store.Stamp(time.Now().Add(-time.Second)), expired)
				cases["expired"] = [2]string{expired, s.access}
			}
			var first *http.Response
			var firstBody string
			for what, c := range cases {
				res, body, j := openShare(t, tg, c[0], c[1])
				wantError(t, what, res, body, j, 404, shareGone)
				if first == nil {
					first, firstBody = res, body
					continue
				}
				for _, h := range []string{"Content-Type", "Cache-Control"} {
					if res.Header.Get(h) != first.Header.Get(h) {
						t.Errorf("%s: %s %q, unlike %q", what, h, res.Header.Get(h), first.Header.Get(h))
					}
				}
				if body != firstBody {
					t.Errorf("%s = %q, unlike %q", what, body, firstBody)
				}
			}
			// None of them used a view of the live link.
			if res, body, j := openShare(t, tg, live, s.access); res.StatusCode != 200 || j["viewsLeft"] != float64(2) {
				t.Fatalf("open the live link = %d %s", res.StatusCode, body)
			}
		})
	}
}

// AC4: a wrong access code doesn't count a view.
func TestShareWrongAccess(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			s := newSealed(64)
			id := createShare(t, tg, admin, s, 3600, 1)
			for i, access := range []string{b64(32, 0), b64(32, 0), b64(32, 0), newSealed(1).access, "", "not base64"} {
				res, body, j := openShare(t, tg, id, access)
				wantError(t, "wrong access code "+string(rune('1'+i)), res, body, j, 404, shareGone)
			}
			if l := listShares(t, tg, admin); len(l) != 1 || l[0].Views != 0 {
				t.Fatalf("list after wrong codes = %+v", l)
			}
			if tg.st != nil {
				if n := count(t, tg, `SELECT count(*) FROM vault_shares WHERE id = ? AND views = 0`, id); n != 1 {
					t.Fatal("a wrong access code counted a view")
				}
			}
			res, body, j := openShare(t, tg, id, s.access)
			if res.StatusCode != 200 || j["ciphertext"] != s.ciphertext || j["viewsLeft"] != float64(0) {
				t.Fatalf("open with the right code = %d %s", res.StatusCode, body)
			}
			res, body, j = openShare(t, tg, id, s.access)
			wantError(t, "open again", res, body, j, 404, shareGone)
		})
	}
}

// AC5: an account neither lists nor revokes another account's links.
func TestShareOthers(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			mine := createShare(t, tg, admin, newSealed(32), 3600, 1)
			member, _ := newAccount(t, tg, admin, uniqueEmail("share"))
			if l := listShares(t, tg, member); len(l) != 0 {
				t.Fatalf("another account lists %+v", l)
			}
			theirs := createShare(t, tg, member, newSealed(32), 3600, 1)
			res, body, j := call(t, "DELETE", tg.base+"/api/vault/shares/"+mine, nil, member)
			wantError(t, "a member revokes the admin's link", res, body, j, 404, shareNone)
			res, body, j = call(t, "DELETE", tg.base+"/api/vault/shares/"+theirs, nil, admin)
			wantError(t, "the admin revokes the member's link", res, body, j, 404, shareNone)
			if l := listShares(t, tg, admin); len(l) != 1 || l[0].ID != mine {
				t.Fatalf("the admin lists %+v", l)
			}
			if l := listShares(t, tg, member); len(l) != 1 || l[0].ID != theirs {
				t.Fatalf("the member lists %+v", l)
			}
		})
	}
}

// AC6: opening is limited per client IP: the 31st open of a minute gets 429,
// even with the right code, and another IP still opens.
func TestShareOpenLimit(t *testing.T) {
	for _, tg := range targetsWith(t, map[string]string{"TRUST_PROXY": "127.0.0.1"}) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			s := newSealed(64)
			id := createShare(t, tg, admin, s, 3600, 3)
			from := func(ip, access string) (*http.Response, string, map[string]any) {
				return callWith(t, "POST", tg.base+"/api/vault/shares/"+id+"/open", asJSON(map[string]string{"access": access}), "", map[string]string{"X-Forwarded-For": ip})
			}
			for i := 1; i <= 30; i++ {
				if res, body, _ := from("203.0.113.7", b64(32, 0)); res.StatusCode != 404 {
					t.Fatalf("open %d = %d %s", i, res.StatusCode, body)
				}
			}
			res, body, j := from("203.0.113.7", s.access)
			wantError(t, "open 31", res, body, j, 429, "too many requests")
			if ra := res.Header.Get("Retry-After"); ra == "" || ra == "0" {
				t.Fatalf("Retry-After = %q", ra)
			}
			res, body, j = from("203.0.113.8", s.access)
			if res.StatusCode != 200 || j["viewsLeft"] != float64(2) {
				t.Fatalf("open from another IP = %d %s", res.StatusCode, body)
			}
		})
	}
}

// AC8: the server's log holds neither the access code nor the ciphertext.
func TestShareLogs(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			if tg.logs == nil {
				t.Skip("needs the server's log; BASE_URL is set")
			}
			admin := setup(t, tg)
			s := newSealed(300)
			id := createShare(t, tg, admin, s, 3600, 3)
			listShares(t, tg, admin)
			openShare(t, tg, id, b64(32, 0))
			openShare(t, tg, id, s.access)
			call(t, "POST", tg.base+"/api/vault/shares", s.body(60, 1), admin)
			call(t, "DELETE", tg.base+"/api/vault/shares/"+id, nil, admin)
			openShare(t, tg, id, s.access)
			log := tg.logs()
			if !strings.Contains(log, "share link created") || !strings.Contains(log, "share link revoked") {
				t.Fatalf("the log has no share line:\n%s", log)
			}
			for what, secret := range map[string]string{
				"access code":             s.access,
				"hash of the access code": s.accessHash(),
				"ciphertext":              s.ciphertext,
				"start of the ciphertext": s.ciphertext[:24],
			} {
				if strings.Contains(log, secret) {
					t.Errorf("the log holds the %s", what)
				}
			}
		})
	}
}
