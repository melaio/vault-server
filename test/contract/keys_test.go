// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// US-SH1.4.2: wrapped keys, the identity, the account's keyring and team key
// rotation.

func personalKey(version int) map[string]any {
	return map[string]any{"ownerKind": "user", "ownerId": "me", "keyVersion": version, "wrappedKey": wrappedKey()}
}

func putKey(t *testing.T, tg target, token string, body map[string]any) (*http.Response, string, map[string]any) {
	t.Helper()
	return call(t, "PUT", tg.base+"/api/vault/keys", body, token)
}

func wantOK(t *testing.T, what string, res *http.Response, body string, j map[string]any) {
	t.Helper()
	if res.StatusCode != 200 || j["ok"] != true {
		t.Fatalf("%s = %d %s, want 200 {ok:true}", what, res.StatusCode, body)
	}
}

type keyList struct {
	Keys []struct {
		OwnerKind  string `json:"ownerKind"`
		OwnerID    string `json:"ownerId"`
		KeyVersion int    `json:"keyVersion"`
		WrappedKey string `json:"wrappedKey"`
		CreatedAt  string `json:"createdAt"`
		WrappedFor string `json:"wrappedFor"`
	} `json:"keys"`
}

func getKeys(t *testing.T, tg target, token, query string) keyList {
	t.Helper()
	res, body, _ := call(t, "GET", tg.base+"/api/vault/keys"+query, nil, token)
	if res.StatusCode != 200 {
		t.Fatalf("GET keys%s = %d %s", query, res.StatusCode, body)
	}
	var l keyList
	decode(t, body, &l)
	if l.Keys == nil {
		t.Fatalf("GET keys%s: keys isn't an array: %s", query, body)
	}
	return l
}

// otherUser makes another account, with a public key when pk isn't "".
func otherUser(t *testing.T, tg target, email, pk string) string {
	t.Helper()
	uid := newUUID()
	exec(t, tg, `INSERT INTO "user" (id, name, email) VALUES (?, 'Other', ?)`, uid, email)
	if pk != "" {
		exec(t, tg, `INSERT INTO vault_identity (user_id, public_key) VALUES (?, ?)`, uid, pk)
	}
	return uid
}

func audits(t *testing.T, tg target, action string) int {
	t.Helper()
	return count(t, tg, `SELECT count(*) FROM vault_audit WHERE action = ?`, action)
}

func keyringBody(pk, wrap string, version int) map[string]any {
	return map[string]any{"publicKey": pk, "wrappedPrivateKey": wrap, "salt": b64(16, 0), "iterations": 600000, "version": version}
}

// API-VAULT-KEYS-LIST, API-VAULT-KEYS-WRAP (AC1, AC2, AC7): wrap and read
// back, the app's wrap approving a browser, and each refusal.
func TestVaultKeys(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			needStore(t, tg)

			// A personal key, wrapped by the app and read back.
			k := personalKey(1)
			res, body, j := putKey(t, tg, admin, k)
			wantOK(t, "personal wrap", res, body, j)
			l := getKeys(t, tg, admin, "")
			if len(l.Keys) != 1 || l.Keys[0].OwnerKind != "user" || l.Keys[0].OwnerID != uid || l.Keys[0].KeyVersion != 1 ||
				l.Keys[0].WrappedKey != k["wrappedKey"] || l.Keys[0].WrappedFor != "account" || !stamp.MatchString(l.Keys[0].CreatedAt) {
				t.Fatalf("keys = %+v", l.Keys)
			}
			if n := len(getKeys(t, tg, admin, "?ownerKind=user&ownerId=me").Keys); n != 1 {
				t.Fatalf("ownerId=me: %d keys, want 1", n)
			}
			if n := len(getKeys(t, tg, admin, "?ownerKind=user&ownerId="+uid).Keys); n != 1 {
				t.Fatalf("ownerId=<uid>: %d keys, want 1", n)
			}
			if audits(t, tg, "key.wrap") != 1 {
				t.Fatal("no key.wrap line for the personal wrap")
			}

			// Refusals of the list.
			res, body, j = call(t, "GET", tg.base+"/api/vault/keys?ownerKind=user&ownerId="+newUUID(), nil, admin)
			wantError(t, "another's personal keys", res, body, j, 403, "that vault isn't yours")
			res, body, j = call(t, "GET", tg.base+"/api/vault/keys?ownerKind=team&ownerId="+newUUID(), nil, admin)
			wantError(t, "keys of a team not mine", res, body, j, 403, "you don't have access to that team")
			res, body, j = call(t, "GET", tg.base+"/api/vault/keys", nil, "")
			wantError(t, "keys without auth", res, body, j, 401, "sign in first")

			// Refusals of the wrap.
			bad := personalKey(1)
			bad["wrappedKey"] = b64(60, 0)
			res, body, j = putKey(t, tg, admin, bad)
			wantError(t, "a 60-byte wrap", res, body, j, 400, "that wrapped key isn't valid")
			bad["wrappedKey"] = "not base64!"
			res, body, j = putKey(t, tg, admin, bad)
			wantError(t, "a wrap not in base64", res, body, j, 400, "that wrapped key isn't valid")
			bad["wrappedKey"] = strings.Repeat("A", 8193)
			res, body, j = putKey(t, tg, admin, bad)
			wantError(t, "a wrap of 8193 characters", res, body, j, 400, "that request isn't valid")
			bad = personalKey(0)
			res, body, j = putKey(t, tg, admin, bad)
			wantError(t, "key version 0", res, body, j, 400, "that request isn't valid")
			other := otherUser(t, tg, "other@example.com", b64(32, 0))
			bad = personalKey(1)
			bad["userId"] = other
			res, body, j = putKey(t, tg, admin, bad)
			wantError(t, "a personal key for another account", res, body, j, 403, "a personal key is wrapped only for its account")

			// Team keys: an owner wraps for a member, not for an outsider; a
			// plain member wraps nothing.
			team := newTeam(t, tg, uid, "owner")
			member := otherUser(t, tg, "member@example.com", b64(32, 0))
			exec(t, tg, `INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, 'member')`, team, member)
			tk := map[string]any{"ownerKind": "team", "ownerId": team, "userId": uid, "keyVersion": 3, "wrappedKey": wrappedKey()}
			res, body, j = putKey(t, tg, admin, tk)
			wantOK(t, "the team's first key", res, body, j)
			tk["userId"], tk["wrappedKey"] = member, wrappedKey()
			res, body, j = putKey(t, tg, admin, tk)
			wantOK(t, "team key for a member", res, body, j)
			tk["userId"] = other
			res, body, j = putKey(t, tg, admin, tk)
			wantError(t, "team key for an outsider", res, body, j, 404, "that person isn't in the team")
			if n := len(getKeys(t, tg, admin, "?ownerKind=team&ownerId="+team).Keys); n != 1 {
				t.Fatalf("team keys of the owner: %d, want 1", n)
			}
			plain := newTeam(t, tg, uid, "member")
			res, body, j = putKey(t, tg, admin, map[string]any{"ownerKind": "team", "ownerId": plain, "keyVersion": 3, "wrappedKey": wrappedKey()})
			wantError(t, "a member wraps", res, body, j, 403, "you don't have access to that")

			// A browser waiting for approval: no keys, and it wraps nothing.
			a, aID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			b, bID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			w, _ := pairDevice(t, tg, admin, newBrowser(webRedirect(tg)))
			if l := getKeys(t, tg, a, ""); len(l.Keys) != 0 {
				t.Fatalf("a waiting browser's keys: %+v", l.Keys)
			}
			res, body, j = putKey(t, tg, a, personalKey(1))
			wantError(t, "a waiting browser wraps", res, body, j, 403, "a browser can't wrap keys")

			// The app's wrap with deviceId approves the browser (US-SH1.3.2).
			dk := personalKey(1)
			dk["deviceId"] = aID
			res, body, j = putKey(t, tg, admin, dk)
			wantOK(t, "the app wraps for a browser", res, body, j)
			if m := getMe(t, tg, a); m.Device.Pending {
				t.Fatal("a still pending after the app's wrap")
			}
			res, body, _ = call(t, "GET", tg.base+"/api/vault/devices", nil, admin)
			var devices []map[string]any
			decode(t, body, &devices)
			for _, d := range devices {
				if d["id"] == aID && d["approvedAt"] == nil {
					t.Fatalf("a's approvedAt after the app's wrap: %v", d)
				}
			}
			if audits(t, tg, "device.approve") != 1 {
				t.Fatal("want one device.approve line")
			}
			if count(t, tg, `SELECT count(*) FROM vault_audit WHERE action = 'key.wrap' AND target_device_id = ?`, aID) != 1 {
				t.Fatal("want one key.wrap line for a's key")
			}
			// A browser gets the account's keys and its own, whatever the query.
			for _, q := range []string{"", "?ownerKind=team&ownerId=" + newUUID()} {
				l = getKeys(t, tg, a, q)
				got := map[string]int{}
				for _, k := range l.Keys {
					got[k.WrappedFor]++
				}
				if got["account"] != 2 || got["device"] != 1 {
					t.Fatalf("a's keys%s = %+v", q, l.Keys)
				}
			}
			// A browser without a keyring on its account wraps nothing either.
			res, body, j = putKey(t, tg, a, personalKey(1))
			wantError(t, "an approved browser without a keyring wraps", res, body, j, 403, "a browser can't wrap keys")
			res, body, j = putKey(t, tg, w, personalKey(1))
			wantError(t, "the web vault wraps", res, body, j, 403, "a browser can't wrap keys")
			// Then a approves b (API-EXT-DEVICE-APPROVE).
			res, body, _ = call(t, "POST", tg.base+"/api/extension/devices/"+bID,
				map[string]any{"keys": []map[string]any{personalKey(1)}}, a)
			if res.StatusCode != 200 {
				t.Fatalf("a approves b = %d %s", res.StatusCode, body)
			}
			if m := getMe(t, tg, b); m.Device.Pending {
				t.Fatal("b still pending after a's approval")
			}

			// A browser's wrap of another account's browser, or of one not there.
			dk = personalKey(1)
			dk["deviceId"] = foreignDevice(t, tg)
			res, body, j = putKey(t, tg, admin, dk)
			wantError(t, "a personal key for another account's browser", res, body, j, 403, "a personal key is wrapped only for its account")
			dk["deviceId"] = newUUID()
			res, body, j = putKey(t, tg, admin, dk)
			wantError(t, "a browser not there", res, body, j, 404, "that browser isn't there")
		})
	}
}

// putOwnKey (AC2 a): an approved browser of an account with a keyring wraps
// for its account a key it holds, at the version it holds.
func TestVaultPutOwnKey(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			needStore(t, tg)
			a, aID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			b, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			approveByApp(t, tg, uid, aID) // a holds the personal key at version 1
			res, body, j := call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(b64(32, 0), b64(60, 0), 1), admin)
			wantOK(t, "keyring", res, body, j)

			res, body, j = putKey(t, tg, a, personalKey(1))
			wantOK(t, "a wraps the personal key it holds", res, body, j)
			if count(t, tg, `SELECT count(*) FROM vault_member_key WHERE owner_kind = 'user' AND user_id = ? AND key_version = 1`, uid) != 1 {
				t.Fatal("the account's personal key isn't stored")
			}
			res, body, j = putKey(t, tg, a, personalKey(2))
			wantError(t, "a wraps a version it doesn't hold", res, body, j, 403, "this browser holds no key of that vault at that version")
			own := personalKey(1)
			own["userId"] = uid
			res, body, j = putKey(t, tg, a, own)
			wantOK(t, "userId is the caller", res, body, j)

			team := newTeam(t, tg, uid, "member")
			res, body, j = putKey(t, tg, a, map[string]any{"ownerKind": "team", "ownerId": team, "keyVersion": 3, "wrappedKey": wrappedKey()})
			wantError(t, "a team key nobody gave", res, body, j, 403, "this browser holds no key of that vault at that version")
			exec(t, tg, `INSERT INTO vault_device_key (owner_kind, owner_id, device_id, key_version, wrapped_key) VALUES ('team', ?, ?, 3, ?)`, team, aID, wrappedKey())
			res, body, j = putKey(t, tg, a, map[string]any{"ownerKind": "team", "ownerId": team, "keyVersion": 3, "wrappedKey": wrappedKey()})
			wantOK(t, "a plain member wraps a team key it holds", res, body, j)
			res, body, j = putKey(t, tg, a, map[string]any{"ownerKind": "team", "ownerId": newUUID(), "keyVersion": 3, "wrappedKey": wrappedKey()})
			wantError(t, "a team not mine", res, body, j, 404, "you aren't in that team")

			// The other exception: an admin's or owner's browser publishes the
			// team's first key at the version the team is at, while no member
			// nor browser holds one there.
			fresh := newTeam(t, tg, uid, "admin")
			res, body, j = putKey(t, tg, a, map[string]any{"ownerKind": "team", "ownerId": fresh, "keyVersion": 3, "wrappedKey": wrappedKey()})
			wantOK(t, "an admin's browser makes the team's first key", res, body, j)
			if count(t, tg, `SELECT count(*) FROM vault_member_key WHERE owner_kind = 'team' AND owner_id = ? AND user_id = ? AND key_version = 3`, fresh, uid) != 1 {
				t.Fatal("the team's first key isn't stored")
			}
			keyed := newTeam(t, tg, uid, "owner")
			other := otherUser(t, tg, "other@example.com", "")
			exec(t, tg, `INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, 'member')`, keyed, other)
			exec(t, tg, `INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key) VALUES ('team', ?, ?, 3, ?)`, keyed, other, wrappedKey())
			res, body, j = putKey(t, tg, a, map[string]any{"ownerKind": "team", "ownerId": keyed, "keyVersion": 3, "wrappedKey": wrappedKey()})
			wantError(t, "a first key when the team has one", res, body, j, 409, "this team's vault already has a key: ask an admin who holds it to share it with you")
			late := newTeam(t, tg, uid, "owner")
			res, body, j = putKey(t, tg, a, map[string]any{"ownerKind": "team", "ownerId": late, "keyVersion": 4, "wrappedKey": wrappedKey()})
			wantError(t, "a first key at a version the team isn't at", res, body, j, 403, "this browser holds no key of that vault at that version")

			// The first-personal-key exception doesn't apply: the account has
			// one already (b holds nothing at version 1 but a's key exists).
			exec(t, tg, `DELETE FROM vault_member_key WHERE owner_kind = 'user'`)
			res, body, j = putKey(t, tg, b, personalKey(1))
			wantError(t, "a first personal key when one exists", res, body, j, 403, "this browser holds no key of that vault at that version")
		})
	}
}

// API-VAULT-KEYRING-GET, API-VAULT-KEYRING-PUT (AC4, AC5, AC7): make, read,
// rewrap with `previous`, and the refusals.
func TestVaultKeyring(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			needStore(t, tg)
			res, body, j := call(t, "GET", tg.base+"/api/vault/keyring", nil, admin)
			wantError(t, "no keyring yet", res, body, j, 404, "this account has no keyring yet")

			pk, wrap1 := b64(32, 0), b64(60, 0)
			for what, kb := range map[string]map[string]any{
				"public key of 31 bytes": keyringBody(b64(31, 0), wrap1, 1),
				"wrap of 59 bytes":       keyringBody(pk, b64(59, 0), 1),
				"wrap of 513 bytes":      keyringBody(pk, b64(513, 0), 1),
				"salt of 15 bytes":       {"publicKey": pk, "wrappedPrivateKey": wrap1, "salt": b64(15, 0), "iterations": 600000, "version": 1},
				"99999 iterations":       {"publicKey": pk, "wrappedPrivateKey": wrap1, "salt": b64(16, 0), "iterations": 99999, "version": 1},
				"version 0":              keyringBody(pk, wrap1, 0),
			} {
				res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", kb, admin)
				wantError(t, what, res, body, j, 400, "that keyring isn't valid")
			}

			first := keyringBody(pk, wrap1, 1)
			res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", first, admin)
			if res.StatusCode != 200 || j["ok"] != true || j["version"] != float64(1) {
				t.Fatalf("first keyring = %d %s", res.StatusCode, body)
			}
			if count(t, tg, `SELECT count(*) FROM vault_identity WHERE user_id = ? AND public_key = ?`, uid, pk) != 1 {
				t.Fatal("the identity isn't the keyring's public key")
			}
			if audits(t, tg, "keyring.set") != 1 {
				t.Fatal("want one keyring.set line")
			}
			type keyring struct {
				PublicKey, WrappedPrivateKey, Salt, CreatedAt, UpdatedAt string
				Iterations, Version                                      int
				Previous                                                 *struct {
					WrappedPrivateKey, Salt, ReplacedAt, ExpiresAt string
					Iterations                                     int
				}
			}
			read := func(token string) (keyring, string) {
				t.Helper()
				res, body, _ := call(t, "GET", tg.base+"/api/vault/keyring", nil, token)
				if res.StatusCode != 200 {
					t.Fatalf("GET keyring = %d %s", res.StatusCode, body)
				}
				var k keyring
				decode(t, body, &k)
				return k, body
			}
			k, raw := read(admin)
			if k.PublicKey != pk || k.WrappedPrivateKey != wrap1 || k.Salt != first["salt"] || k.Iterations != 600000 || k.Version != 1 ||
				!stamp.MatchString(k.CreatedAt) || !stamp.MatchString(k.UpdatedAt) || k.Previous != nil || !strings.Contains(raw, `"previous":null`) {
				t.Fatalf("keyring = %s", raw)
			}

			// Rewrap: the old wrap becomes previous for 30 days.
			second := keyringBody(pk, b64(60, 0), 1)
			res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", second, admin)
			wantOK(t, "rewrap", res, body, j)
			k, raw = read(admin)
			if k.WrappedPrivateKey != second["wrappedPrivateKey"] || k.Previous == nil || k.Previous.WrappedPrivateKey != wrap1 ||
				k.Previous.Salt != first["salt"] || k.Previous.Iterations != 600000 {
				t.Fatalf("after rewrap = %s", raw)
			}
			at, err1 := time.Parse(store.TimeLayout, k.Previous.ReplacedAt)
			exp, err2 := time.Parse(store.TimeLayout, k.Previous.ExpiresAt)
			if err1 != nil || err2 != nil || exp.Sub(at) != 30*24*time.Hour {
				t.Fatalf("previous times = %s", raw)
			}
			if audits(t, tg, "keyring.rewrap") != 1 {
				t.Fatal("want one keyring.rewrap line")
			}
			// A third wrap doesn't push the first out; the same wrap again
			// moves nothing.
			third := keyringBody(pk, b64(60, 0), 1)
			for _, kb := range []map[string]any{third, third} {
				res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", kb, admin)
				wantOK(t, "third wrap", res, body, j)
				k, raw = read(admin)
				if k.WrappedPrivateKey != third["wrappedPrivateKey"] || k.Previous == nil || k.Previous.WrappedPrivateKey != wrap1 ||
					k.Previous.ReplacedAt != store.Stamp(at) {
					t.Fatalf("after the third wrap = %s", raw)
				}
			}
			// After 30 days previous is gone, and the next rewrap moves again.
			exec(t, tg, `UPDATE vault_keyring SET previous_replaced_at = ? WHERE user_id = ?`, store.Stamp(time.Now().Add(-30*24*time.Hour-time.Minute)), uid)
			if k, raw = read(admin); k.Previous != nil {
				t.Fatalf("previous after 30 days = %s", raw)
			}
			res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(pk, b64(60, 0), 1), admin)
			wantOK(t, "rewrap after 30 days", res, body, j)
			if k, raw = read(admin); k.Previous == nil || k.Previous.WrappedPrivateKey != third["wrappedPrivateKey"] {
				t.Fatalf("previous after the next rewrap = %s", raw)
			}

			// Another public key or version: 409.
			for what, kb := range map[string]map[string]any{
				"another public key": keyringBody(b64(32, 0), b64(60, 0), 1),
				"another version":    keyringBody(pk, b64(60, 0), 2),
			} {
				res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", kb, admin)
				wantError(t, what, res, body, j, 409, "this account has another keyring: read it again and open it with your passphrase")
			}
			if k, _ = read(admin); k.PublicKey != pk || k.Version != 1 {
				t.Fatal("a 409 changed the keyring")
			}

			// Browsers: any reads it, the web vault can't set it.
			e, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			w, _ := pairDevice(t, tg, admin, newBrowser(webRedirect(tg)))
			if k, _ = read(e); k.PublicKey != pk {
				t.Fatal("a browser reads another keyring")
			}
			res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(pk, b64(60, 0), 1), w)
			wantError(t, "the web vault sets a keyring", res, body, j, 403, "the web vault can't set up a keyring")
			res, body, j = call(t, "GET", tg.base+"/api/vault/keyring", nil, "")
			wantError(t, "keyring without auth", res, body, j, 401, "sign in first")
		})
	}
}

// A browser waiting for approval of an account whose personal key is held
// elsewhere can't set up a keyring, and reads that there is none (AC4, AC5).
func TestVaultKeyringWaitingBrowser(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			res, body, j := putKey(t, tg, admin, personalKey(1))
			wantOK(t, "personal key", res, body, j)
			a, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			if m := getMe(t, tg, a); !m.Device.Pending || m.Device.NewAccount {
				t.Fatalf("a: pending %v newAccount %v, want true false", m.Device.Pending, m.Device.NewAccount)
			}
			res, body, j = call(t, "GET", tg.base+"/api/vault/keyring", nil, a)
			wantError(t, "a waiting browser reads", res, body, j, 404, "this account has no keyring yet")
			res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(b64(32, 0), b64(60, 0), 1), a)
			wantError(t, "a waiting browser sets a keyring", res, body, j, 403, "a browser waiting for approval can't set up a keyring")
		})
	}
}

// An account from before keyrings whose last browser was revoked has no wrap of
// its personal key left. It isn't new: a new key would hide its items, so no
// keyring and no first personal key are taken. The recovery key opens it.
func TestVaultOrphanedItems(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			needStore(t, tg)
			a, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			isNew := func() bool {
				t.Helper()
				return getMe(t, tg, a).Device.NewAccount
			}
			exec(t, tg, `INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce, deleted_at) VALUES ('trashed', 'user', ?, 'login', '{}', 'c', 'n', ?)`, uid, store.Now())
			if !isNew() {
				t.Fatal("an item in the trash alone makes the account look set up")
			}
			exec(t, tg, `INSERT INTO vault_entry (id, owner_kind, owner_id, kind, meta, ciphertext, nonce) VALUES ('kept', 'user', ?, 'login', '{}', 'c', 'n')`, uid)
			if isNew() {
				t.Fatal("an account with items is called new")
			}
			res, body, j := call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(b64(32, 0), b64(60, 0), 1), a)
			wantError(t, "a keyring over old items", res, body, j, 403, "a browser waiting for approval can't set up a keyring")

			verifier, _ := putRecovery(t, tg, admin, 1)
			exec(t, tg, `UPDATE vault_entry SET deleted_at = ? WHERE id = 'kept'`, store.Now())
			if isNew() {
				t.Fatal("an account with a recovery key is called new")
			}
			exec(t, tg, `UPDATE vault_entry SET deleted_at = NULL WHERE id = 'kept'`)

			// The recovery key makes the first keyring, with the old personal key.
			reset := keyringBody(b64(32, 0), b64(60, 0), 1)
			reset["recoveryVerifier"] = verifier
			reset["personalKey"] = map[string]any{"keyVersion": 1, "wrappedKey": wrappedKey(), "mac": b64(32, 0)}
			res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", reset, a)
			wantOK(t, "the recovery key", res, body, j)

			// With a keyring but no wrap left, a first personal key is refused too.
			exec(t, tg, `DELETE FROM vault_member_key WHERE user_id = ?`, uid)
			res, body, j = putKey(t, tg, a, personalKey(1))
			wantError(t, "a new personal key over old items", res, body, j, 403, "this browser holds no key of that vault at that version")
		})
	}
}

// P110 (AC2, AC5): the first browser of an account not set up makes the
// keyring and the personal key; a keyring of another public key than the old
// identity drops the team keys wrapped for it; the next browser gets 409.
func TestVaultSelfSetup(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			needStore(t, tg)
			// An old identity with a team key wrapped for it: not set up.
			team := newTeam(t, tg, uid, "member")
			exec(t, tg, `INSERT INTO vault_identity (user_id, public_key) VALUES (?, ?)`, uid, b64(32, 0))
			exec(t, tg, `INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key) VALUES ('team', ?, ?, 3, ?)`, team, uid, wrappedKey())
			a, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			b, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			if m := getMe(t, tg, a); !m.Device.Pending || !m.Device.NewAccount {
				t.Fatalf("a: pending %v newAccount %v, want true true", m.Device.Pending, m.Device.NewAccount)
			}

			pk := b64(32, 0)
			res, body, j := call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(pk, b64(60, 0), 1), a)
			if res.StatusCode != 200 || j["version"] != float64(1) {
				t.Fatalf("a's keyring = %d %s", res.StatusCode, body)
			}
			if count(t, tg, `SELECT count(*) FROM vault_member_key WHERE user_id = ? AND owner_kind = 'team'`, uid) != 0 {
				t.Fatal("the team key wrapped for the old identity is still there")
			}
			if count(t, tg, `SELECT count(*) FROM vault_identity WHERE user_id = ? AND public_key = ?`, uid, pk) != 1 {
				t.Fatal("the identity isn't the keyring's")
			}
			if count(t, tg, `SELECT count(*) FROM vault_team_event WHERE team_id = ? AND user_id = ? AND kind = 'member.keyring'`, team, uid) != 1 {
				t.Fatal("want one member.keyring event for the team")
			}
			if m := getMe(t, tg, a); m.Device.Pending {
				t.Fatal("a still waits with a keyring")
			}

			// Then the first personal key, version 1, only once.
			res, body, j = putKey(t, tg, a, personalKey(1))
			wantOK(t, "a's first personal key", res, body, j)
			if count(t, tg, `SELECT count(*) FROM vault_member_key WHERE owner_kind = 'user' AND owner_id = ? AND key_version = 1`, uid) != 1 {
				t.Fatal("the first personal key isn't stored")
			}
			if audits(t, tg, "key.wrap") != 1 || audits(t, tg, "keyring.set") != 1 {
				t.Fatal("want one key.wrap and one keyring.set line")
			}

			// The second browser, waiting when it started, now finds a keyring.
			res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(b64(32, 0), b64(60, 0), 1), b)
			wantError(t, "the second browser's keyring", res, body, j, 409, "this account has another keyring: read it again and open it with your passphrase")
		})
	}
}

// Two browsers racing for the account's first personal key: one wins, the
// other gets the 403 of AC2 or, losing the insert, its 409.
func TestVaultFirstPersonalKeyRace(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			res, body, j := call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(b64(32, 0), b64(60, 0), 1), admin)
			wantOK(t, "keyring", res, body, j)
			const n = 4 // an account keeps 5 browsers
			tokens := make([]string, n)
			for i := range tokens {
				tokens[i], _ = pairDevice(t, tg, admin, newBrowser(extRedirect))
			}
			type result struct {
				status int
				msg    any
			}
			results := make([]result, n)
			var wg sync.WaitGroup
			for i, tok := range tokens {
				wg.Add(1)
				go func() {
					defer wg.Done()
					res, _, j := putKey(t, tg, tok, personalKey(1))
					results[i] = result{res.StatusCode, j["error"]}
				}()
			}
			wg.Wait()
			won := 0
			for _, r := range results {
				switch {
				case r.status == 200:
					won++
				case r.status == 403 && r.msg == "this browser holds no key of that vault at that version",
					r.status == 409 && r.msg == "this account already has a personal vault key: sync to get it":
				default:
					t.Errorf("racing browser = %d %v", r.status, r.msg)
				}
			}
			// The ones that came after the winner had read "nothing held" before
			// it wrote, or found its key and replaced it as their own wrap.
			if won < 1 || count(t, tg, `SELECT count(*) FROM vault_member_key WHERE owner_kind = 'user'`) != 1 {
				t.Fatalf("results %+v", results)
			}
		})
	}
}

// US-P127.1.1 AC1, AC2: two machines racing for a team's first key: one wins,
// the other gets a 409, on both write paths. Two machines of one account say
// `first`, or the second would replace the first one's key.
func TestVaultFirstTeamKeyRace(t *testing.T) {
	type client struct {
		account int
		browser bool
	}
	for _, tc := range []struct {
		name    string
		clients [2]client
		first   bool
		rounds  int // an account may send 60 requests a minute
	}{
		{"two browsers", [2]client{{0, true}, {1, true}}, false, 50},
		{"two apps", [2]client{{0, false}, {1, false}}, false, 50},
		{"a browser and an app", [2]client{{0, true}, {1, false}}, false, 50},
		{"two admins saying first", [2]client{{0, true}, {1, false}}, true, 50},
		{"one account's browser and app", [2]client{{0, true}, {0, false}}, true, 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, tg := range targets(t) {
				t.Run(tg.name, func(t *testing.T) {
					owner := setup(t, tg)
					needStore(t, tg)
					admin, adminID := newAccount(t, tg, owner, uniqueEmail("admin"))
					sessions := [2]string{owner, admin}
					ids := [2]string{userID(t, tg, owner), adminID}
					var tokens [2]string
					for i, c := range tc.clients {
						tokens[i] = sessions[c.account]
						if c.browser {
							res, body, j := call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(b64(32, 0), b64(60, 0), 1), tokens[i])
							wantOK(t, "keyring", res, body, j)
							b := newBrowser(extRedirect)
							if c.account == 1 {
								b.password = memberPassword
							}
							tokens[i], _ = pairDevice(t, tg, tokens[i], b)
						}
					}
					for round := 0; round < tc.rounds; round++ {
						team := newTeam(t, tg, ids[0], "owner")
						exec(t, tg, `INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, 'admin')`, team, ids[1])
						var status [2]int
						var msg [2]any
						var wg sync.WaitGroup
						for i := range tokens {
							wg.Add(1)
							go func(i int) {
								defer wg.Done()
								body := map[string]any{"ownerKind": "team", "ownerId": team, "keyVersion": 3, "wrappedKey": wrappedKey()}
								if tc.first {
									body["first"] = true
								}
								res, _, j := putKey(t, tg, tokens[i], body)
								status[i], msg[i] = res.StatusCode, j["error"]
							}(i)
						}
						wg.Wait()
						if !(status[0] == 200 && status[1] == 409) && !(status[0] == 409 && status[1] == 200) {
							t.Fatalf("round %d: %v %v, want one 200 and one 409", round, status, msg)
						}
						if n := count(t, tg, `SELECT count(*) FROM vault_member_key WHERE owner_kind = 'team' AND owner_id = ? AND key_version = 3`, team); n != 1 {
							t.Fatalf("round %d: %d wraps of the team's key, want 1", round, n)
						}
					}
				})
			}
		})
	}
}

// `first` (P127): only for the caller's own wrap of a team key, at the version
// the team is at; a holder may still wrap its key again without it.
func TestVaultFirstTeamKeyRefusals(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			needStore(t, tg)
			team := newTeam(t, tg, uid, "owner")
			body := func(version int, extra map[string]any) map[string]any {
				b := map[string]any{"ownerKind": "team", "ownerId": team, "keyVersion": version, "wrappedKey": wrappedKey(), "first": true}
				for k, v := range extra {
					b[k] = v
				}
				return b
			}
			for what, extra := range map[string]map[string]any{
				"a personal key":      {"ownerKind": "user"},
				"another account":     {"userId": newUUID()},
				"a browser's own key": {"deviceId": newUUID()},
			} {
				res, raw, j := putKey(t, tg, admin, body(3, extra))
				wantError(t, what, res, raw, j, 400, "that request isn't valid")
			}
			res, raw, j := putKey(t, tg, admin, body(2, nil))
			wantError(t, "a version the team isn't at", res, raw, j, 409, "the team's key has already moved past that version")
			res, raw, j = putKey(t, tg, admin, body(3, nil))
			wantOK(t, "the first key", res, raw, j)
			res, raw, j = putKey(t, tg, admin, body(3, nil))
			wantError(t, "a first key again by its holder", res, raw, j, 409, "this team's vault already has a key: ask an admin who holds it to share it with you")
			res, raw, j = putKey(t, tg, admin, body(3, map[string]any{"first": false}))
			wantOK(t, "the holder wraps its key again", res, raw, j)
		})
	}
}

// API-VAULT-IDENTITY-GET, API-VAULT-IDENTITY-PUT (AC3, AC7).
func TestVaultIdentity(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			needStore(t, tg)
			a, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			res, body, j := call(t, "GET", tg.base+"/api/vault/identity", nil, a)
			wantError(t, "identity by a browser", res, body, j, 401, "sign in first")
			res, body, j = call(t, "PUT", tg.base+"/api/vault/identity", map[string]string{"publicKey": b64(32, 0)}, a)
			wantError(t, "identity put by a browser", res, body, j, 401, "sign in first")
			res, body, j = call(t, "GET", tg.base+"/api/vault/identity", nil, admin)
			wantError(t, "no identity yet", res, body, j, 404, "this account has no vault key yet")

			res, body, j = call(t, "PUT", tg.base+"/api/vault/identity", map[string]string{"publicKey": b64(31, 0)}, admin)
			wantError(t, "a 31-byte key", res, body, j, 400, "that public key isn't valid")
			res, body, j = call(t, "PUT", tg.base+"/api/vault/identity", map[string]string{"publicKey": strings.Repeat("A", 65)}, admin)
			wantError(t, "a 65-character key", res, body, j, 400, "that request isn't valid")
			pk := b64(32, 0)
			res, body, j = call(t, "PUT", tg.base+"/api/vault/identity", map[string]string{"publicKey": pk}, admin)
			wantOK(t, "identity", res, body, j)
			if audits(t, tg, "identity.update") != 1 {
				t.Fatal("want one identity.update line")
			}
			res, body, j = call(t, "GET", tg.base+"/api/vault/identity", nil, admin)
			if res.StatusCode != 200 || j["email"] != adminEmail || j["publicKey"] != pk {
				t.Fatalf("identity = %d %s", res.StatusCode, body)
			}

			// By email: me (any case), a teammate, a live invite; nobody else.
			byEmail := func(email string) (*http.Response, string, map[string]any) {
				return call(t, "GET", tg.base+"/api/vault/identity?email="+email, nil, admin)
			}
			if res, body, j = byEmail(strings.ToUpper(adminEmail)); res.StatusCode != 200 || j["publicKey"] != pk {
				t.Fatalf("me by email = %d %s", res.StatusCode, body)
			}
			otherUser(t, tg, "outsider@example.com", b64(32, 0))
			res, body, j = byEmail("outsider@example.com")
			wantError(t, "an outsider", res, body, j, 404, "no vault key for that address")
			res, body, j = byEmail("nobody@example.com")
			wantError(t, "an unknown address", res, body, j, 404, "no vault key for that address")
			team := newTeam(t, tg, uid, "owner")
			invite := func(email string, expires time.Time) {
				exec(t, tg, `INSERT INTO team_invite (id, team_id, email, token_hash, expires_at) VALUES (?, ?, ?, ?, ?)`,
					newUUID(), team, email, hashHex(newUUID()), store.Stamp(expires))
			}
			invite("Outsider@Example.com", time.Now().Add(-time.Minute))
			res, body, j = byEmail("outsider@example.com")
			wantError(t, "an expired invite", res, body, j, 404, "no vault key for that address")
			invite("Outsider@Example.com", time.Now().Add(time.Hour))
			if res, body, j = byEmail("OUTSIDER@example.com"); res.StatusCode != 200 || j["email"] != "outsider@example.com" {
				t.Fatalf("an invited address = %d %s", res.StatusCode, body)
			}
			mate := otherUser(t, tg, "mate@example.com", b64(32, 0))
			exec(t, tg, `INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, 'member')`, team, mate)
			if res, body, _ = byEmail("mate@example.com"); res.StatusCode != 200 {
				t.Fatalf("a teammate = %d %s", res.StatusCode, body)
			}

			// With a keyring, its public key is the identity.
			ring := b64(32, 0)
			res, body, j = call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(ring, b64(60, 0), 1), admin)
			wantOK(t, "keyring", res, body, j)
			res, body, j = call(t, "PUT", tg.base+"/api/vault/identity", map[string]string{"publicKey": pk}, admin)
			wantError(t, "another identity than the keyring's", res, body, j, 409, "this account's identity is its keyring's: open the keyring with your passphrase")
			res, body, j = call(t, "PUT", tg.base+"/api/vault/identity", map[string]string{"publicKey": ring}, admin)
			wantOK(t, "the keyring's identity", res, body, j)
			if res, body, j = call(t, "GET", tg.base+"/api/vault/identity", nil, admin); j["publicKey"] != ring {
				t.Fatalf("identity with a keyring = %d %s", res.StatusCode, body)
			}
		})
	}
}

// API-VAULT-ROTATE (AC6, AC7).
func TestVaultRotate(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			needStore(t, tg)
			team := newTeam(t, tg, uid, "owner")
			member := otherUser(t, tg, "member@example.com", b64(32, 0))
			exec(t, tg, `INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, 'member')`, team, member)
			outsider := otherUser(t, tg, "outsider@example.com", b64(32, 0))
			rotate := func(token string, version int, users ...string) (*http.Response, string, map[string]any) {
				wraps := []map[string]any{}
				for _, u := range users {
					wraps = append(wraps, map[string]any{"userId": u, "wrappedKey": wrappedKey()})
				}
				return call(t, "POST", tg.base+"/api/vault/rotate", map[string]any{"ownerKind": "team", "ownerId": team, "keyVersion": version, "wraps": wraps}, token)
			}
			a, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			res, body, j := rotate(a, 4, uid)
			wantError(t, "rotate by a browser", res, body, j, 401, "sign in first")

			res, body, j = rotate(admin, 4, uid, member)
			if res.StatusCode != 200 || j["keyVersion"] != float64(4) {
				t.Fatalf("rotate = %d %s", res.StatusCode, body)
			}
			if count(t, tg, `SELECT count(*) FROM team WHERE id = ? AND key_version = 4`, team) != 1 ||
				count(t, tg, `SELECT count(*) FROM vault WHERE owner_kind = 'team' AND owner_id = ? AND key_version = 4`, team) != 1 ||
				count(t, tg, `SELECT count(*) FROM vault_member_key WHERE owner_id = ? AND key_version = 4`, team) != 2 {
				t.Fatal("rotation didn't store the version and its wraps")
			}
			if audits(t, tg, "key.rotate") != 1 {
				t.Fatal("want one key.rotate line")
			}
			res, body, j = rotate(admin, 4, uid)
			wantError(t, "the same version", res, body, j, 409, "the team's key is already at that version")
			res, body, j = rotate(admin, 3, uid)
			wantError(t, "an older version", res, body, j, 409, "the team's key has already moved past that version")
			res, body, j = rotate(admin, 5, uid, outsider)
			wantError(t, "a wrap for an outsider", res, body, j, 404, "a wrapped key is for someone outside the team")
			if count(t, tg, `SELECT count(*) FROM vault_member_key WHERE owner_id = ? AND key_version = 5`, team) != 0 ||
				count(t, tg, `SELECT count(*) FROM team WHERE id = ? AND key_version = 4`, team) != 1 {
				t.Fatal("a refused rotation wrote something")
			}
			res, body, j = call(t, "POST", tg.base+"/api/vault/rotate", map[string]any{"ownerKind": "team", "ownerId": team, "keyVersion": 5,
				"wraps": []map[string]any{{"userId": uid, "wrappedKey": b64(60, 0)}}}, admin)
			wantError(t, "a bad wrap", res, body, j, 400, "a wrapped key isn't valid")

			many := make([]string, 1001)
			for i := range many {
				many[i] = uid
			}
			for what, v := range map[string]struct {
				version int
				users   []string
			}{"version 1": {1, []string{uid}}, "no wraps": {5, nil}, "1001 wraps": {5, many}} {
				res, body, j = rotate(admin, v.version, v.users...)
				wantError(t, what, res, body, j, 400, "that request isn't valid")
			}
			res, body, j = call(t, "POST", tg.base+"/api/vault/rotate", map[string]any{"ownerKind": "user", "ownerId": uid, "keyVersion": 5,
				"wraps": []map[string]any{{"userId": uid, "wrappedKey": wrappedKey()}}}, admin)
			wantError(t, "a personal vault", res, body, j, 400, "that request isn't valid")

			plain := newTeam(t, tg, uid, "admin")
			exec(t, tg, `UPDATE team_member SET role = 'member' WHERE team_id = ?`, plain)
			res, body, j = call(t, "POST", tg.base+"/api/vault/rotate", map[string]any{"ownerKind": "team", "ownerId": plain, "keyVersion": 4,
				"wraps": []map[string]any{{"userId": uid, "wrappedKey": wrappedKey()}}}, admin)
			wantError(t, "a plain member rotates", res, body, j, 403, "you don't have access to that")
			res, body, j = call(t, "POST", tg.base+"/api/vault/rotate", map[string]any{"ownerKind": "team", "ownerId": newUUID(), "keyVersion": 4,
				"wraps": []map[string]any{{"userId": uid, "wrappedKey": wrappedKey()}}}, admin)
			wantError(t, "a team not mine", res, body, j, 403, "you don't have access to that team")
		})
	}
}
