// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

var testAccess = []byte(strings.Repeat("a", 32))

// shareJSON is a well-formed API-VAULT-SHARE-CREATE body, changed by edit.
func shareJSON(t *testing.T, edit func(m map[string]any)) []byte {
	t.Helper()
	m := map[string]any{
		"ciphertext": base64.StdEncoding.EncodeToString(make([]byte, 40)),
		"nonce":      base64.StdEncoding.EncodeToString(make([]byte, 12)),
		"access":     base64.StdEncoding.EncodeToString(testAccess),
		"expiresIn":  86400,
		"maxViews":   1,
	}
	if edit != nil {
		edit(m)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// US-P126.1.2 AC1: the rules of an API-VAULT-SHARE-CREATE body.
func TestParseShare(t *testing.T) {
	in, err := ParseShare(shareJSON(t, nil))
	sum := sha256.Sum256(testAccess)
	if err != nil || in.ExpiresIn != 86400 || in.MaxViews != 1 || in.Access != "" || in.accessHash != hex.EncodeToString(sum[:]) {
		t.Fatalf("ParseShare = %+v, %v", in, err)
	}
	for _, e := range ShareExpiries {
		for _, v := range ShareViews {
			if _, err := ParseShare(shareJSON(t, func(m map[string]any) { m["expiresIn"], m["maxViews"] = e, v })); err != nil {
				t.Errorf("expiresIn %d, maxViews %d: %v", e, v, err)
			}
		}
	}
	if _, err := ParseShare(shareJSON(t, func(m map[string]any) {
		m["ciphertext"] = base64.StdEncoding.EncodeToString(make([]byte, ShareMaxCiphertext))
	})); err != nil {
		t.Errorf("a copy of 64 KB: %v", err)
	}
	b64 := base64.StdEncoding.EncodeToString
	for _, tc := range []struct {
		what string
		body []byte
		want error
	}{
		{"not JSON", []byte("expiresIn=3600"), ErrNotJSON},
		{"an array", []byte("[]"), errShareBad},
		{"null", []byte("null"), errShareBad},
		{"expiresIn 60", shareJSON(t, func(m map[string]any) { m["expiresIn"] = 60 }), errShareBad},
		{"no expiresIn", shareJSON(t, func(m map[string]any) { delete(m, "expiresIn") }), errShareBad},
		{"expiresIn as text", shareJSON(t, func(m map[string]any) { m["expiresIn"] = "3600" }), errShareBad},
		{"maxViews 2", shareJSON(t, func(m map[string]any) { m["maxViews"] = 2 }), errShareBad},
		{"no maxViews", shareJSON(t, func(m map[string]any) { delete(m, "maxViews") }), errShareBad},
		{"no ciphertext", shareJSON(t, func(m map[string]any) { delete(m, "ciphertext") }), errShareBad},
		{"ciphertext not base64", shareJSON(t, func(m map[string]any) { m["ciphertext"] = "____" }), errShareBad},
		{"ciphertext under a GCM tag", shareJSON(t, func(m map[string]any) { m["ciphertext"] = b64(make([]byte, 15)) }), errShareBad},
		{"nonce of 8 bytes", shareJSON(t, func(m map[string]any) { m["nonce"] = b64(make([]byte, 8)) }), errShareBad},
		{"access of 16 bytes", shareJSON(t, func(m map[string]any) { m["access"] = b64(make([]byte, 16)) }), errShareBad},
		{"access in base64url", shareJSON(t, func(m map[string]any) { m["access"] = base64.RawURLEncoding.EncodeToString(testAccess) }), errShareBad},
		{"a copy of 64 KB and a byte", shareJSON(t, func(m map[string]any) { m["ciphertext"] = b64(make([]byte, ShareMaxCiphertext+1)) }), ErrShareTooLarge},
		{"a body over 100,000 bytes", []byte(strings.Repeat(" ", ShareMaxBody+1)), ErrShareTooLarge},
	} {
		if _, err := ParseShare(tc.body); err != tc.want {
			t.Errorf("%s: %v, want %v", tc.what, err, tc.want)
		}
	}
}

// US-P126.1.2 AC7: the purge deletes the links that expired or were used up;
// it runs every hour, so an expired link is gone within one. A link goes with
// its account too.
func TestPurgeShares(t *testing.T) {
	if PurgeEvery > time.Hour {
		t.Fatalf("PurgeEvery = %v, want an hour at most", PurgeEvery)
	}
	for name, st := range openStores(t) {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			mustExec(t, st, `INSERT INTO "user" (id, name, email) VALUES ('u', 'U', 'u@example.com')`)
			for _, sh := range []struct {
				id         string
				expires    time.Duration
				views, max int
			}{
				{"expired", -time.Second, 0, 3},
				{"used-up", time.Hour, 3, 3},
				{"live", time.Minute, 2, 3},
			} {
				mustExec(t, st, `INSERT INTO vault_shares (id, user_id, ciphertext, nonce, access_hash, expires_at, max_views, views, created_at)
VALUES (?, 'u', 'c', 'n', 'h', ?, ?, ?, ?)`, sh.id, store.Stamp(now.Add(sh.expires)), sh.max, sh.views, store.Stamp(now.Add(-time.Hour)))
			}
			p, err := PurgeExpired(context.Background(), st, now)
			if err != nil || p.Shares != 2 {
				t.Fatalf("PurgeExpired = %+v, %v", p, err)
			}
			if n := countRows(t, st, `SELECT count(*) FROM vault_shares WHERE id = 'live'`); n != 1 || countRows(t, st, `SELECT count(*) FROM vault_shares`) != 1 {
				t.Fatalf("after the purge the live link is there %d times, or others stay", n)
			}
			mustExec(t, st, `DELETE FROM "user" WHERE id = 'u'`)
			if n := countRows(t, st, `SELECT count(*) FROM vault_shares`); n != 0 {
				t.Fatalf("%d links outlive their account", n)
			}
		})
	}
}

// US-P126.1.2 AC6: the open limit counts per key, the client IP.
func TestLimiterMax(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiterMax(func() time.Time { return now }, ShareOpensPerMinute)
	for i := range ShareOpensPerMinute {
		if ok, _ := l.Allow("203.0.113.7"); !ok {
			t.Fatalf("open %d refused", i+1)
		}
	}
	if ok, wait := l.Allow("203.0.113.7"); ok || wait != RateWindow {
		t.Fatalf("open %d = %v, wait %v", ShareOpensPerMinute+1, ok, wait)
	}
	if ok, _ := l.Allow("203.0.113.8"); !ok {
		t.Fatal("another IP refused")
	}
}
