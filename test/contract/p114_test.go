// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// P114 (US-P114.4.1; US-SH1.4.2 AC9, AC10; US-SH1.3.1 AC11): the server
// stores and returns a wrap's mac and signature and the keyring's signingKey,
// checking only their format, and pairing takes the 26-character code.
//
// The wrap and keyring checks need no database, so they run against
// melaio-web's dev server too: BASE_URL, CONTRACT_UPSTREAM=1 and
// SESSION_TOKEN, the bearer session of a dev account kept for this suite (its
// signing key is replaced).

// appSession is an app session: the suite's admin, or SESSION_TOKEN on a
// server the suite can't set up.
func appSession(t *testing.T, tg target) string {
	t.Helper()
	if tok := os.Getenv("SESSION_TOKEN"); tg.st == nil && tok != "" {
		return tok
	}
	return setup(t, tg)
}

// freshVersion is a key version no other check uses, so a run on an account
// used before still starts clean.
func freshVersion() int { return 500_000 + int(time.Now().UnixNano()%400_000) }

// group writes a code in groups of four, as the connect page shows it.
func group(code string) string {
	var b strings.Builder
	for i := 0; i < len(code); i++ {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteByte(code[i])
	}
	return b.String()
}

// keyAt returns the listed wrap of ownerKind at version, for wrappedFor.
func keyAt(t *testing.T, tg target, token, query, ownerKind string, version int, wrappedFor string) map[string]any {
	t.Helper()
	res, body, _ := call(t, "GET", tg.base+"/api/vault/keys"+query, nil, token)
	if res.StatusCode != 200 {
		t.Fatalf("GET keys%s = %d %s", query, res.StatusCode, body)
	}
	var l struct {
		Keys []map[string]any `json:"keys"`
	}
	decode(t, body, &l)
	for _, k := range l.Keys {
		if k["ownerKind"] == ownerKind && k["keyVersion"] == float64(version) && k["wrappedFor"] == wrappedFor {
			return k
		}
	}
	t.Fatalf("no %s key at version %d for the %s in %s", ownerKind, version, wrappedFor, body)
	return nil
}

// wantAuth checks a listed wrap's mac and signature; "" wants null.
func wantAuth(t *testing.T, what string, k map[string]any, mac, sig string) {
	t.Helper()
	for field, want := range map[string]string{"mac": mac, "signature": sig} {
		got, present := k[field]
		if !present || (want == "" && got != nil) || (want != "" && got != want) {
			t.Fatalf("%s: %s = %v (present %v), want %q (\"\" is null) in %v", what, field, got, present, want, k)
		}
	}
}

// US-P114.4.1 AC1, US-SH1.4.2 AC9: API-VAULT-KEYS-WRAP takes mac and
// signature, API-VAULT-KEYS-LIST returns them (null when absent), a rewrite
// replaces them with the wrap, and a bad format is a 400.
func TestP114WrapAuth(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			s := appSession(t, tg)
			v := freshVersion()
			mac, sig := b64(32, 0), b64(64, 0)
			k := personalKey(v)
			k["mac"], k["signature"] = mac, sig
			res, body, j := putKey(t, tg, s, k)
			wantOK(t, "a wrap with mac and signature", res, body, j)
			got := keyAt(t, tg, s, "", "user", v, "account")
			if got["wrappedKey"] != k["wrappedKey"] {
				t.Fatalf("wrappedKey = %v, want %v", got["wrappedKey"], k["wrappedKey"])
			}
			wantAuth(t, "read back", got, mac, sig)

			// A rewrite replaces both with the wrap: a mac alone leaves no signature.
			mac2 := b64(32, 0)
			k = personalKey(v)
			k["mac"] = mac2
			res, body, j = putKey(t, tg, s, k)
			wantOK(t, "a rewrite with a mac only", res, body, j)
			wantAuth(t, "after a rewrite with a mac only", keyAt(t, tg, s, "", "user", v, "account"), mac2, "")

			// Null, or nothing, is a wrap without them.
			k = personalKey(v)
			k["mac"], k["signature"] = nil, nil
			res, body, j = putKey(t, tg, s, k)
			wantOK(t, "a wrap with null mac and signature", res, body, j)
			wantAuth(t, "after null", keyAt(t, tg, s, "", "user", v, "account"), "", "")
			k = personalKey(v)
			res, body, j = putKey(t, tg, s, k)
			wantOK(t, "a wrap without them", res, body, j)
			wantAuth(t, "without them", keyAt(t, tg, s, "", "user", v, "account"), "", "")

			for what, extra := range map[string]map[string]any{
				"a mac of 31 bytes":           {"mac": b64(31, 0)},
				"a mac of 33 bytes":           {"mac": b64(33, 0)},
				"a mac not in base64":         {"mac": "not base64!"},
				"a mac without padding":       {"mac": strings.TrimRight(b64(32, 0), "=")},
				"an empty mac":                {"mac": ""},
				"a signature of 63 bytes":     {"signature": b64(63, 0)},
				"a signature of 65 bytes":     {"signature": b64(65, 0)},
				"a signature without padding": {"signature": strings.TrimRight(b64(64, 0), "=")},
			} {
				bad := personalKey(v)
				for f, val := range extra {
					bad[f] = val
				}
				res, body, j = putKey(t, tg, s, bad)
				wantError(t, what, res, body, j, 400, "that wrapped key isn't valid")
			}
			after := keyAt(t, tg, s, "", "user", v, "account")
			if after["wrappedKey"] != k["wrappedKey"] {
				t.Fatal("a refused wrap replaced the stored one")
			}
			wantAuth(t, "after the refusals", after, "", "")

			// A browser's wrap keeps them too. Pairing needs the suite's admin.
			if tg.st == nil {
				return
			}
			a, aID := pairDevice(t, tg, s, newBrowser(extRedirect))
			dk := map[string]any{"ownerKind": "user", "ownerId": "me", "deviceId": aID, "keyVersion": v, "wrappedKey": wrappedKey(), "mac": mac, "signature": sig}
			res, body, j = putKey(t, tg, s, dk)
			wantOK(t, "a browser's wrap with mac and signature", res, body, j)
			wantAuth(t, "the browser's wrap", keyAt(t, tg, a, "", "user", v, "device"), mac, sig)
		})
	}
}

// US-P114.4.1 AC1, US-SH1.4.2 AC9: each wrap of API-VAULT-ROTATE takes mac
// and signature, with the same format check.
func TestP114RotateAuth(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			// The team is made through API-TEAM-CREATE, so this runs on
			// melaio-web's dev server too (BASE_URL, SESSION_TOKEN).
			admin := appSession(t, tg)
			uid := userID(t, tg, admin)
			res, body, j := call(t, "POST", tg.base+"/api/teams", map[string]string{"name": "Rotate"}, admin)
			team, _ := j["id"].(string)
			if res.StatusCode != 201 || team == "" {
				t.Fatalf("create = %d %s", res.StatusCode, body)
			}
			defer call(t, "DELETE", tg.base+"/api/teams/"+team, nil, admin)
			listed := find(rows(t, tg, admin, "/api/teams"), "id", team)
			if listed == nil {
				t.Fatal("the new team isn't in GET /api/teams")
			}
			kv, _ := listed["keyVersion"].(float64)
			next := int(kv) + 1
			mac, sig := b64(32, 0), b64(64, 0)
			rotate := func(version int, w map[string]any) (*http.Response, string, map[string]any) {
				return call(t, "POST", tg.base+"/api/vault/rotate", map[string]any{"ownerKind": "team", "ownerId": team, "keyVersion": version,
					"wraps": []map[string]any{w}}, admin)
			}
			res, body, j = rotate(next, map[string]any{"userId": uid, "wrappedKey": wrappedKey(), "mac": mac, "signature": sig})
			if res.StatusCode != 200 || j["keyVersion"] != float64(next) {
				t.Fatalf("rotate = %d %s", res.StatusCode, body)
			}
			wantAuth(t, "the rotated wrap", keyAt(t, tg, admin, "?ownerKind=team&ownerId="+team, "team", next, "account"), mac, sig)
			for what, w := range map[string]map[string]any{
				"a signature of 63 bytes": {"userId": uid, "wrappedKey": wrappedKey(), "signature": b64(63, 0)},
				"a mac of 31 bytes":       {"userId": uid, "wrappedKey": wrappedKey(), "mac": b64(31, 0)},
			} {
				res, body, j = rotate(next+1, w)
				wantError(t, what, res, body, j, 400, "that wrapped key isn't valid")
			}
			// A refused rotation writes nothing: no wrap at next+1 in KEYS-LIST.
			res, body, _ = call(t, "GET", tg.base+"/api/vault/keys?ownerKind=team&ownerId="+team, nil, admin)
			var l struct {
				Keys []map[string]any `json:"keys"`
			}
			if res.StatusCode != 200 {
				t.Fatalf("GET team keys = %d %s", res.StatusCode, body)
			}
			decode(t, body, &l)
			for _, k := range l.Keys {
				if k["ownerKind"] == "team" && k["keyVersion"] == float64(next+1) {
					t.Fatalf("a refused rotation wrote a wrap: %s", body)
				}
			}
		})
	}
}

// US-P114.4.1 AC2, US-SH1.4.2 AC10: API-VAULT-KEYRING-PUT takes signingKey and
// API-VAULT-KEYRING-GET returns it (null before); a write without it keeps it;
// another replaces it with a keyring.signing line; a bad format is a 400.
func TestP114SigningKey(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			s := appSession(t, tg)
			read := func() (map[string]any, string) {
				t.Helper()
				res, body, j := call(t, "GET", tg.base+"/api/vault/keyring", nil, s)
				if res.StatusCode != 200 {
					t.Fatalf("GET keyring = %d %s", res.StatusCode, body)
				}
				return j, body
			}
			ring := map[string]any{}
			res, body, _ := call(t, "GET", tg.base+"/api/vault/keyring", nil, s)
			switch res.StatusCode {
			case 404:
				ring = keyringBody(b64(32, 0), b64(60, 0), 1)
				res, body, j := call(t, "PUT", tg.base+"/api/vault/keyring", ring, s)
				if res.StatusCode != 200 || j["ok"] != true {
					t.Fatalf("first keyring = %d %s", res.StatusCode, body)
				}
				if k, raw := read(); k["signingKey"] != nil || !strings.Contains(raw, `"signingKey":null`) {
					t.Fatalf("a keyring without a signing key = %s", raw)
				}
			case 200:
				var k map[string]any
				decode(t, body, &k)
				for _, f := range []string{"publicKey", "wrappedPrivateKey", "salt", "iterations", "version"} {
					ring[f] = k[f]
				}
			default:
				t.Fatalf("GET keyring = %d %s", res.StatusCode, body)
			}
			with := func(extra map[string]any) map[string]any {
				b := map[string]any{}
				for f, v := range ring {
					b[f] = v
				}
				for f, v := range extra {
					b[f] = v
				}
				return b
			}
			put := func(what string, extra map[string]any) {
				t.Helper()
				res, body, j := call(t, "PUT", tg.base+"/api/vault/keyring", with(extra), s)
				if res.StatusCode != 200 || j["ok"] != true {
					t.Fatalf("%s = %d %s", what, res.StatusCode, body)
				}
			}
			wantSigning := func(what, want string) {
				t.Helper()
				if k, raw := read(); k["signingKey"] != want {
					t.Fatalf("%s: keyring = %s, want signingKey %q", what, raw, want)
				}
			}
			sk1, sk2 := b64(32, 0), b64(32, 0)
			put("a signing key", map[string]any{"signingKey": sk1})
			wantSigning("set", sk1)
			put("a write without it", nil)
			wantSigning("a write without it keeps it", sk1)
			put("another signing key", map[string]any{"signingKey": sk2})
			wantSigning("replaced", sk2)
			put("the same signing key again", map[string]any{"signingKey": sk2})
			if tg.st != nil {
				if n := audits(t, tg, "keyring.signing"); n != 2 {
					t.Fatalf("%d keyring.signing lines, want 2 (set, replaced)", n)
				}
			}
			for what, v := range map[string]any{"31 bytes": b64(31, 0), "33 bytes": b64(33, 0), "not base64": "not base64!", "empty": "",
				"without padding": strings.TrimRight(b64(32, 0), "=")} {
				res, body, j := call(t, "PUT", tg.base+"/api/vault/keyring", with(map[string]any{"signingKey": v}), s)
				wantError(t, "a signing key of "+what, res, body, j, 400, "that keyring isn't valid")
			}
			wantSigning("after the refusals", sk2)
		})
	}
}

// US-P114.4.1 AC4, US-SH1.3.1 AC11: API-PAIR-APPROVE takes the 26-character
// code or the 8 of an older client, each checked at its length; the device
// keeps all 26 characters; the connect page shows the code sent in groups of
// four.
func TestP114PairFingerprint(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := appSession(t, tg)
			b := newBrowser(extRedirect)
			if len(b.fingerprint) != 26 {
				t.Fatalf("test browser code %q isn't 26 characters", b.fingerprint)
			}
			for _, fp := range []string{b.fingerprint, b.fingerprint[:8], strings.ToLower(b.fingerprint)} {
				f := b.form()
				f.Set("fingerprint", fp)
				res, body := approve(t, tg, admin, f)
				if q := sentBack(t, res, body, extRedirect); q.Get("code") == "" || q.Get("error") != "" {
					t.Fatalf("fingerprint %q: %v", fp, q)
				}
			}
			alt := "A"
			if b.fingerprint[25] == 'A' {
				alt = "B"
			}
			for what, fp := range map[string]string{
				"25 characters":          b.fingerprint[:25],
				"9 characters":           b.fingerprint[:9],
				"27 characters":          b.fingerprint + "A",
				"a wrong last character": b.fingerprint[:25] + alt,
				"another key's code":     newBrowser(extRedirect).fingerprint,
			} {
				f := b.form()
				f.Set("fingerprint", fp)
				res, body := approve(t, tg, admin, f)
				if q := sentBack(t, res, body, extRedirect); q.Get("error") != "the fingerprint doesn't match the key" || q.Get("code") != "" {
					t.Fatalf("%s: %v, want the fingerprint error", what, q)
				}
			}

			// The device keeps all 26 characters (varchar(32) on Postgres).
			c := newBrowser(extRedirect)
			_, id := pairDevice(t, tg, admin, c)
			res, body, _ := call(t, "GET", tg.base+"/api/vault/devices", nil, admin)
			var l []map[string]any
			if res.StatusCode != 200 {
				t.Fatalf("devices = %d %s", res.StatusCode, body)
			}
			decode(t, body, &l)
			found := false
			for _, d := range l {
				if d["id"] == id {
					found = true
					if d["fingerprint"] != c.fingerprint {
						t.Fatalf("device fingerprint = %v, want %s", d["fingerprint"], c.fingerprint)
					}
				}
			}
			if !found {
				t.Fatalf("device %s not listed: %s", id, body)
			}

			// The connect page: its session cookie is the self-host server's own.
			if os.Getenv("CONTRACT_UPSTREAM") != "" {
				return
			}
			for _, fp := range []string{c.fingerprint, c.fingerprint[:8]} {
				f := c.form()
				f.Set("fingerprint", fp)
				req, _ := http.NewRequest("GET", tg.base+"/extension/connect?"+f.Encode(), nil)
				res, body := withSession(t, req, admin)
				if res.StatusCode != 200 || !strings.Contains(body, `id="fingerprint">`+group(fp)+"<") ||
					!strings.Contains(body, `name="fingerprint" value="`+fp+`"`) {
					t.Fatalf("connect page with a %d-character code = %d %s", len(fp), res.StatusCode, body)
				}
			}
		})
	}
}
