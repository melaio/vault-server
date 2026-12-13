// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/config"
	"github.com/melaio/vault-server/internal/store"
	"github.com/melaio/vault-server/internal/web"
)

// US-SH1.3.2: approving, denying and revoking browsers, and the recovery key.

// b64 is n random bytes in standard base64; the first byte is first when > 0.
func b64(n int, first byte) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	if first > 0 {
		b[0] = first
	}
	return base64.StdEncoding.EncodeToString(b)
}

// wrappedKey is a well-formed wrapped key (≥ 61 bytes).
func wrappedKey() string { return b64(92, 0) }

func count(t *testing.T, tg target, query string, args ...any) int {
	t.Helper()
	st := needStore(t, tg)
	var n int
	if err := st.DB.QueryRowContext(context.Background(), st.Rebind(query), args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// approveByApp leaves a browser as the app's wrap does (PUT /api/vault/keys
// with deviceId, US-SH1.4.2 AC2): a personal device key and approved_at.
func approveByApp(t *testing.T, tg target, uid, deviceID string) {
	t.Helper()
	exec(t, tg, `INSERT INTO vault_device_key (owner_kind, owner_id, device_id, key_version, wrapped_key) VALUES ('user', ?, ?, 1, ?)`, uid, deviceID, wrappedKey())
	exec(t, tg, `UPDATE vault_device SET approved_at = ? WHERE id = ?`, store.Now(), deviceID)
}

// foreignDevice is a browser of another account.
func foreignDevice(t *testing.T, tg target) string {
	t.Helper()
	uid, id := newUUID(), newUUID()
	exec(t, tg, `INSERT INTO "user" (id, name, email) VALUES (?, 'Other', ?)`, uid, uid+"@example.com")
	exec(t, tg, `INSERT INTO vault_device (id, user_id, name, public_key, fingerprint, created_at) VALUES (?, ?, 'Theirs', ?, 'AAAAAAAA', ?)`,
		id, uid, newBrowser(extRedirect).publicKey, store.Now())
	return id
}

func decode(t *testing.T, body string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(body), v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
}

// API-VAULT-DEVICES, API-VAULT-DEVICE-REVOKE (AC1), and the app-wrap path
// of approval as its state is left.
func TestVaultDevices(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			a, aID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			w, wID := pairDevice(t, tg, admin, newBrowser(webRedirect(tg)))
			list := func() []map[string]any {
				t.Helper()
				res, body, _ := call(t, "GET", tg.base+"/api/vault/devices", nil, admin)
				var out []map[string]any
				if res.StatusCode != 200 {
					t.Fatalf("devices = %d %s", res.StatusCode, body)
				}
				decode(t, body, &out)
				return out
			}
			l := list()
			if len(l) != 2 || l[0]["id"] != aID || l[1]["id"] != wID || l[0]["name"] != "Chrome on test" || l[0]["publicKey"] == "" ||
				l[0]["fingerprint"] == "" || l[0]["createdAt"] == "" {
				t.Fatalf("devices = %v", l)
			}
			if v, ok := l[1]["approvedAt"]; !ok || v != nil {
				t.Fatalf("pending approvedAt = %v (present %v), want null", v, ok)
			}
			res, body, j := call(t, "GET", tg.base+"/api/vault/devices", nil, a)
			wantError(t, "list by a browser", res, body, j, 403, "a browser can't list devices")
			res, body, j = call(t, "GET", tg.base+"/api/vault/devices", nil, "")
			wantError(t, "list without auth", res, body, j, 401, "sign in first")
			res, body, j = call(t, "DELETE", tg.base+"/api/vault/devices/"+wID, nil, a)
			wantError(t, "revoke by a browser", res, body, j, 403, "use /api/extension/devices from a browser")
			for _, id := range []string{newUUID(), "not-a-uuid"} {
				res, body, j = call(t, "DELETE", tg.base+"/api/vault/devices/"+id, nil, admin)
				wantError(t, "revoke "+id, res, body, j, 404, "that browser isn't there")
			}
			if tg.st != nil {
				res, body, j = call(t, "DELETE", tg.base+"/api/vault/devices/"+foreignDevice(t, tg), nil, admin)
				wantError(t, "another account's browser", res, body, j, 403, "that browser isn't yours")
				// The app's wrap approves w.
				approveByApp(t, tg, uid, wID)
				if m := getMe(t, tg, w); m.Device.Pending {
					t.Fatal("w still pending after the app's wrap")
				}
				if l := list(); l[1]["approvedAt"] == nil {
					t.Fatalf("approvedAt after the app's wrap: %v", l[1])
				}
				startPairing(t, tg, admin, newBrowser(extRedirect))
				exec(t, tg, `UPDATE vault_device_code SET device_id = ? WHERE device_id <> ?`, wID, aID)
			}

			res, body, j = call(t, "DELETE", tg.base+"/api/vault/devices/"+wID, nil, admin)
			if res.StatusCode != 200 || j["ok"] != true {
				t.Fatalf("revoke = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "GET", tg.base+"/api/extension/me", nil, w)
			wantError(t, "revoked token", res, body, j, 401, "sign in first")
			for i, d := range list() {
				if (i == 0 && d["id"] != aID) || d["id"] == wID {
					t.Fatalf("devices after revoke: %v", d)
				}
			}
			if tg.st != nil {
				if n := count(t, tg, `SELECT count(*) FROM vault_device_key WHERE device_id = ?`, wID); n != 0 {
					t.Fatalf("%d device keys left", n)
				}
				if n := count(t, tg, `SELECT count(*) FROM vault_device_code WHERE device_id = ?`, wID); n != 0 {
					t.Fatalf("%d pairing codes left", n)
				}
				if n := count(t, tg, `SELECT count(*) FROM vault_device WHERE id = ? AND token_hash IS NULL AND revoked_at IS NOT NULL`, wID); n != 1 {
					t.Fatal("token not cleared")
				}
				if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_id = ? AND action = 'device.revoke'`, uid); n != 1 {
					t.Fatalf("%d device.revoke lines", n)
				}
			}
		})
	}
}

// API-EXT-PENDING, API-EXT-DEVICE-APPROVE (AC2, AC3): one extension approves
// another.
func TestExtDevicesApprove(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			a, aID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			b, bID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			w, wID := pairDevice(t, tg, admin, newBrowser(webRedirect(tg)))
			pending := func(token string) (*http.Response, string, map[string]any) {
				return call(t, "GET", tg.base+"/api/extension/devices", nil, token)
			}
			res, body, j := pending(admin)
			wantError(t, "pending by the app", res, body, j, 403, "only a paired browser approves browsers here")
			res, body, j = pending(w)
			wantError(t, "pending by the web vault", res, body, j, 403, "the web vault can't approve or deny browsers")
			res, body, j = pending(a)
			wantError(t, "pending by a waiting browser", res, body, j, 403, "a browser waiting for approval can't approve or deny others")
			post := func(token, id string, body any) (*http.Response, string, map[string]any) {
				return call(t, "POST", tg.base+"/api/extension/devices/"+id, body, token)
			}
			personal := map[string]any{"ownerKind": "user", "ownerId": "me", "keyVersion": 1, "wrappedKey": wrappedKey()}
			ok := map[string]any{"keys": []any{personal}}
			res, body, j = post(a, bID, ok)
			wantError(t, "approve by a waiting browser", res, body, j, 403, "a browser waiting for approval can't approve or deny others")
			res, body, j = post(w, bID, ok)
			wantError(t, "approve by the web vault", res, body, j, 403, "the web vault can't approve or deny browsers")

			approveByApp(t, tg, uid, aID)
			res, body, _ = pending(a)
			var got struct {
				Devices []map[string]any `json:"devices"`
			}
			decode(t, body, &got)
			if res.StatusCode != 200 || len(got.Devices) != 2 || got.Devices[0]["id"] != bID || got.Devices[1]["id"] != wID ||
				got.Devices[0]["publicKey"] == "" || got.Devices[0]["fingerprint"] == "" || got.Devices[0]["createdAt"] == "" || got.Devices[0]["name"] != "Chrome on test" {
				t.Fatalf("pending = %d %s", res.StatusCode, body)
			}
			if _, has := got.Devices[0]["approvedAt"]; has {
				t.Fatalf("pending has approvedAt: %s", body)
			}

			res, body, j = post(a, aID, ok)
			wantError(t, "itself", res, body, j, 403, "a browser can't approve or deny itself")
			res, body, j = post(a, newUUID(), ok)
			wantError(t, "unknown", res, body, j, 404, "that browser isn't there")
			res, body, j = post(a, foreignDevice(t, tg), ok)
			wantError(t, "another account's", res, body, j, 403, "that browser isn't yours")
			with := func(k string, v any) map[string]any {
				m := map[string]any{}
				for kk, vv := range personal {
					m[kk] = vv
				}
				m[k] = v
				return map[string]any{"keys": []any{m}}
			}
			many := make([]any, 65)
			for i := range many {
				many[i] = personal
			}
			for what, bad := range map[string]any{
				"no keys": map[string]any{"keys": []any{}}, "65 keys": map[string]any{"keys": many},
				"version 0": with("keyVersion", 0), "version 1.5": with("keyVersion", 1.5), "org": with("ownerKind", "org"),
				"8193 characters": with("wrappedKey", strings.Repeat("A", 8193)), "not JSON": "nope",
			} {
				res, body, j = post(a, bID, bad)
				wantError(t, what, res, body, j, 400, "that request isn't valid")
			}
			for what, bad := range map[string]string{"60 bytes": b64(60, 0), "not base64": strings.Repeat("*", 100), "no padding": strings.TrimRight(b64(62, 0), "=")} {
				res, body, j = post(a, bID, with("wrappedKey", bad))
				wantError(t, what, res, body, j, 400, "that wrapped key isn't valid")
			}
			team := newUUID()
			exec(t, tg, `INSERT INTO team (id, name, slug) VALUES (?, 'Ops', 'ops')`, team)
			teamKey := map[string]any{"ownerKind": "team", "ownerId": team, "keyVersion": 3, "wrappedKey": wrappedKey()}
			res, body, j = post(a, bID, map[string]any{"keys": []any{personal, teamKey}})
			wantError(t, "team of others", res, body, j, 403, "you don't have access to that team")
			if n := count(t, tg, `SELECT count(*) FROM vault_device_key WHERE device_id = ?`, bID); n != 0 {
				t.Fatalf("a refused approval stored %d keys", n)
			}
			exec(t, tg, `INSERT INTO team_member (team_id, user_id, role) VALUES (?, ?, 'member')`, team, uid)
			res, body, j = post(a, bID, map[string]any{"keys": []any{personal, teamKey}})
			if res.StatusCode != 200 || j["ok"] != true || j["deviceId"] != bID {
				t.Fatalf("approve = %d %s", res.StatusCode, body)
			}
			if m := getMe(t, tg, b); m.Device.Pending {
				t.Fatal("b still pending")
			}
			if n := count(t, tg, `SELECT count(*) FROM vault_device_key WHERE device_id = ? AND ((owner_kind = 'user' AND owner_id = ? AND key_version = 1 AND wrapped_key = ?) OR (owner_kind = 'team' AND owner_id = ? AND key_version = 3))`,
				bID, uid, personal["wrappedKey"], team); n != 2 {
				t.Fatalf("%d device keys of b, want 2", n)
			}
			if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE action = 'key.wrap' AND actor_device_id = ? AND target_device_id = ?`, aID, bID); n != 2 {
				t.Fatalf("%d key.wrap lines", n)
			}
			if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_kind = 'user' AND owner_id = ? AND action = 'device.approve' AND actor_device_id = ? AND target_device_id = ?`, uid, aID, bID); n != 1 {
				t.Fatalf("%d device.approve lines", n)
			}
			res, body, j = post(a, bID, ok)
			wantError(t, "again", res, body, j, 409, "that browser is approved already")
			res, body, _ = pending(a)
			decode(t, body, &got)
			if len(got.Devices) != 1 || got.Devices[0]["id"] != wID {
				t.Fatalf("pending after approve = %s", body)
			}
			exec(t, tg, `INSERT INTO vault_keyring (user_id, public_key, wrapped_private_key, salt, iterations, version) VALUES (?, 'pk', 'wrapped', 'salt', 600000, 1)`, uid)
			if res, body, _ = pending(a); res.StatusCode != 200 || strings.TrimSpace(body) != `{"devices":[]}` {
				t.Fatalf("pending with a keyring = %d %s", res.StatusCode, body)
			}
		})
	}
}

// API-EXT-DEVICE-DENY (AC4): an approved browser denies a waiting one; a
// browser revokes itself.
func TestExtDeviceDeny(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			a, aID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			b, bID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			c, cID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			del := func(token, id string) (*http.Response, string, map[string]any) {
				return call(t, "DELETE", tg.base+"/api/extension/devices/"+id, nil, token)
			}
			res, body, j := del(c, bID)
			wantError(t, "deny by a waiting browser", res, body, j, 403, "a browser waiting for approval can't approve or deny others")
			approveByApp(t, tg, uid, aID)
			if res, body, j = del(a, bID); res.StatusCode != 200 || j["ok"] != true {
				t.Fatalf("deny = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "GET", tg.base+"/api/extension/me", nil, b)
			wantError(t, "denied token", res, body, j, 401, "sign in first")
			if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_id = ? AND action = 'device.deny' AND actor_device_id = ? AND target_device_id = ?`, uid, aID, bID); n != 1 {
				t.Fatalf("%d device.deny lines", n)
			}
			res, body, j = del(a, bID)
			wantError(t, "deny again", res, body, j, 404, "that browser isn't there")
			if res, body, j = del(c, cID); res.StatusCode != 200 || j["ok"] != true {
				t.Fatalf("revoke itself = %d %s", res.StatusCode, body)
			}
			res, body, j = call(t, "GET", tg.base+"/api/extension/me", nil, c)
			wantError(t, "self-revoked token", res, body, j, 401, "sign in first")
			if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_id = ? AND action = 'device.revoke'`, uid); n != 1 {
				t.Fatalf("%d device.revoke lines", n)
			}
		})
	}
}

// putRecovery makes the account's recovery key and returns its verifier and blob.
func putRecovery(t *testing.T, tg target, session string, version int) (verifier, blob string) {
	t.Helper()
	verifier, blob = b64(32, 0), b64(61, 1)
	res, body, j := call(t, "PUT", tg.base+"/api/vault/recovery", map[string]any{"verifier": verifier, "blob": blob, "keyVersion": version}, session)
	if res.StatusCode != 200 || j["ok"] != true || j["createdAt"] == nil {
		t.Fatalf("put recovery = %d %s", res.StatusCode, body)
	}
	return verifier, blob
}

// API-VAULT-RECOVERY-GET, API-VAULT-RECOVERY-PUT (AC5).
func TestVaultRecovery(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			a, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))
			w, _ := pairDevice(t, tg, admin, newBrowser(webRedirect(tg)))
			res, body, _ := call(t, "GET", tg.base+"/api/vault/recovery", nil, admin)
			if res.StatusCode != 200 || strings.TrimSpace(body) != `{"recovery":null}` {
				t.Fatalf("no recovery = %d %s", res.StatusCode, body)
			}
			put := func(token string, b map[string]any) (*http.Response, string, map[string]any) {
				return call(t, "PUT", tg.base+"/api/vault/recovery", b, token)
			}
			good := map[string]any{"verifier": b64(32, 0), "blob": b64(61, 1), "keyVersion": 1}
			with := func(k string, v any) map[string]any {
				m := map[string]any{}
				for kk, vv := range good {
					m[kk] = vv
				}
				if v == nil {
					delete(m, k)
				} else {
					m[k] = v
				}
				return m
			}
			for what, bad := range map[string]map[string]any{
				"verifier 31 bytes": with("verifier", b64(31, 0)), "blob 60 bytes": with("blob", b64(60, 1)), "blob 62 bytes": with("blob", b64(62, 1)),
				"blob version 3": with("blob", b64(61, 3)), "version 0": with("keyVersion", 0), "no version": with("keyVersion", nil), "no verifier": with("verifier", nil),
			} {
				res, body, j := put(admin, bad)
				wantError(t, what, res, body, j, 400, "that recovery key isn't valid")
			}
			res, body, j := put(w, good)
			wantError(t, "web vault", res, body, j, 403, "the web vault can't make a recovery key")
			res, body, j = put(a, good)
			wantError(t, "waiting browser", res, body, j, 403, "a browser waiting for approval can't make a recovery key")

			verifier, _ := putRecovery(t, tg, admin, 1)
			res, body, _ = call(t, "GET", tg.base+"/api/vault/recovery", nil, a)
			var got struct {
				Recovery *struct {
					CreatedAt  string `json:"createdAt"`
					KeyVersion int    `json:"keyVersion"`
				} `json:"recovery"`
			}
			decode(t, body, &got)
			if res.StatusCode != 200 || got.Recovery == nil || got.Recovery.KeyVersion != 1 || got.Recovery.CreatedAt == "" {
				t.Fatalf("recovery = %d %s", res.StatusCode, body)
			}
			if tg.st != nil {
				if n := count(t, tg, `SELECT count(*) FROM vault_recovery WHERE user_id = ? AND verifier_hash = ?`, uid, hashHex(verifier)); n != 1 {
					t.Fatal("the verifier isn't kept as its sha256")
				}
				if n := count(t, tg, `SELECT count(*) FROM vault_recovery WHERE verifier_hash = ?`, verifier); n != 0 {
					t.Fatal("the verifier is kept in clear")
				}
				if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_id = ? AND action = 'recovery.set'`, uid); n != 1 {
					t.Fatalf("%d recovery.set lines", n)
				}
			}
			putRecovery(t, tg, admin, 2)
			_, body, _ = call(t, "GET", tg.base+"/api/vault/recovery", nil, admin)
			decode(t, body, &got)
			if got.Recovery == nil || got.Recovery.KeyVersion != 2 {
				t.Fatalf("replaced recovery = %s", body)
			}
		})
	}
}

func recoverWith(t *testing.T, tg target, token string, body map[string]any) (*http.Response, string, map[string]any) {
	t.Helper()
	return call(t, "POST", tg.base+"/api/extension/recovery", body, token)
}

// API-EXT-RECOVER (AC6): a waiting browser gets the blob, then approves itself
// with its own wrap of the personal key.
func TestExtRecover(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			verifier, blob := putRecovery(t, tg, admin, 1)
			a, aID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			res, body, j := recoverWith(t, tg, admin, map[string]any{"verifier": verifier})
			wantError(t, "the app", res, body, j, 403, "only a browser waiting for approval uses a recovery key")
			res, body, j = recoverWith(t, tg, a, map[string]any{"verifier": b64(31, 0)})
			wantError(t, "short verifier", res, body, j, 400, "that request isn't valid")
			res, body, j = recoverWith(t, tg, a, map[string]any{"verifier": verifier})
			if res.StatusCode != 200 || j["blob"] != blob || j["keyVersion"] != float64(1) || len(j) != 2 {
				t.Fatalf("blob = %d %s", res.StatusCode, body)
			}
			key := wrappedKey()
			res, body, j = recoverWith(t, tg, a, map[string]any{"verifier": verifier, "keyVersion": 2, "wrappedKey": key})
			wantError(t, "other version", res, body, j, 409, "the recovery key changed meanwhile: type it again")
			res, body, j = recoverWith(t, tg, a, map[string]any{"verifier": verifier, "keyVersion": 1, "wrappedKey": b64(60, 0)})
			wantError(t, "short wrapped key", res, body, j, 400, "that wrapped key isn't valid")
			res, body, j = recoverWith(t, tg, a, map[string]any{"verifier": verifier, "keyVersion": 1, "wrappedKey": key})
			if res.StatusCode != 200 || j["ok"] != true || j["deviceId"] != aID {
				t.Fatalf("recover = %d %s", res.StatusCode, body)
			}
			if m := getMe(t, tg, a); m.Device.Pending {
				t.Fatal("still pending after the recovery")
			}
			res, body, j = recoverWith(t, tg, a, map[string]any{"verifier": verifier})
			wantError(t, "approved, no keyring", res, body, j, 409, "this browser is approved already")
			if n := count(t, tg, `SELECT count(*) FROM vault_device_key WHERE owner_kind = 'user' AND owner_id = ? AND device_id = ? AND key_version = 1 AND wrapped_key = ?`, uid, aID, key); n != 1 {
				t.Fatal("no personal device key")
			}
			for _, action := range []string{"key.wrap", "device.recover"} {
				if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_id = ? AND action = ? AND target_device_id = ?`, uid, action, aID); n != 1 {
					t.Fatalf("%d %s lines", n, action)
				}
			}
		})
	}
}

// API-EXT-RECOVER (AC6): 5 wrong recovery keys an hour, counted in the audit,
// so a restarted server still refuses.
func TestExtRecoverLimit(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			verifier, _ := putRecovery(t, tg, admin, 1)
			a, aID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			for i := 0; i < 5; i++ {
				res, body, j := recoverWith(t, tg, a, map[string]any{"verifier": b64(32, 0)})
				wantError(t, "wrong key", res, body, j, 403, "that recovery key doesn't open this vault")
			}
			res, body, j := recoverWith(t, tg, a, map[string]any{"verifier": verifier})
			wantError(t, "sixth try", res, body, j, 429, "too many wrong recovery keys: try again in an hour")
			if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_id = ? AND action = 'recovery.fail' AND target_device_id = ?`, uid, aID); n != 5 {
				t.Fatalf("%d recovery.fail lines", n)
			}
			again := restarted(t, tg)
			res, body, j = call(t, "POST", again+"/api/extension/recovery", map[string]any{"verifier": verifier}, a)
			wantError(t, "after a restart", res, body, j, 429, "too many wrong recovery keys: try again in an hour")
			exec(t, tg, `UPDATE vault_audit SET at = ? WHERE action = 'recovery.fail'`, store.Stamp(nowMinus(61)))
			if res, body, _ = call(t, "POST", again+"/api/extension/recovery", map[string]any{"verifier": verifier}, a); res.StatusCode != 200 {
				t.Fatalf("an hour later = %d %s", res.StatusCode, body)
			}
		})
	}
}

// restarted starts a second server over tg's database, as after a restart,
// and returns its base URL.
func restarted(t *testing.T, tg target) string {
	t.Helper()
	st := needStore(t, tg)
	dir := t.TempDir()
	cfg, err := config.Load(func(k string) string {
		if k == "WEB_DIR" {
			return dir
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(web.New(cfg, st, slog.New(slog.DiscardHandler)))
	t.Cleanup(srv.Close)
	return srv.URL
}

// API-EXT-RECOVER (AC6) on an approved browser: with a keyring it gets the
// blob and replaces its personal key; without one, 409.
func TestExtRecoverApproved(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			verifier, blob := putRecovery(t, tg, admin, 1)
			a, aID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			approveByApp(t, tg, uid, aID)
			res, body, j := recoverWith(t, tg, a, map[string]any{"verifier": verifier})
			wantError(t, "no keyring", res, body, j, 409, "this browser is approved already")
			exec(t, tg, `INSERT INTO vault_keyring (user_id, public_key, wrapped_private_key, salt, iterations, version) VALUES (?, 'pk', 'wrapped', 'salt', 600000, 1)`, uid)
			res, body, j = recoverWith(t, tg, a, map[string]any{"verifier": verifier})
			if res.StatusCode != 200 || j["blob"] != blob {
				t.Fatalf("blob = %d %s", res.StatusCode, body)
			}
			approved := count(t, tg, `SELECT count(*) FROM vault_device WHERE id = ? AND approved_at IS NOT NULL`, aID)
			key := wrappedKey()
			res, body, j = recoverWith(t, tg, a, map[string]any{"verifier": verifier, "keyVersion": 1, "wrappedKey": key})
			if res.StatusCode != 200 || j["ok"] != true || j["deviceId"] != aID || approved != 1 {
				t.Fatalf("recover = %d %s", res.StatusCode, body)
			}
			if n := count(t, tg, `SELECT count(*) FROM vault_device_key WHERE device_id = ? AND owner_kind = 'user' AND key_version = 1 AND wrapped_key = ?`, aID, key); n != 1 {
				t.Fatal("the personal device key wasn't replaced")
			}
			if n := count(t, tg, `SELECT count(*) FROM vault_device_key WHERE device_id = ?`, aID); n != 1 {
				t.Fatalf("%d device keys, want 1", n)
			}
		})
	}
}

func nowMinus(minutes int) time.Time { return time.Now().Add(-time.Duration(minutes) * time.Minute) }

// P117 (US-P117.1.1): ?all=1 names every browser of the account, metadata only.
func TestExtDevicesAll(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			a, aID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			b, bID := pairDevice(t, tg, admin, newBrowser(extRedirect))
			w, wID := pairDevice(t, tg, admin, newBrowser(webRedirect(tg)))
			approveByApp(t, tg, uid, aID)

			res, body, _ := call(t, "GET", tg.base+"/api/extension/devices?all=1", nil, a)
			var got struct {
				Keyring bool `json:"keyring"`
				Devices []struct {
					ID          string  `json:"id"`
					Fingerprint string  `json:"fingerprint"`
					ApprovedAt  *string `json:"approvedAt"`
					This        bool    `json:"this"`
					PublicKey   string  `json:"publicKey"`
				} `json:"devices"`
			}
			decode(t, body, &got)
			if res.StatusCode != 200 || got.Keyring || len(got.Devices) != 3 {
				t.Fatalf("all = %d %s", res.StatusCode, body)
			}
			this := map[string]bool{}
			for _, d := range got.Devices {
				this[d.ID] = d.This
				if d.PublicKey != "" || d.Fingerprint == "" {
					t.Fatalf("a row carries a key or no code: %s", body)
				}
				if d.ID == aID && d.ApprovedAt == nil {
					t.Fatalf("the approved browser has no approvedAt: %s", body)
				}
				if (d.ID == bID || d.ID == wID) && d.ApprovedAt != nil {
					t.Fatalf("a waiting browser has approvedAt: %s", body)
				}
			}
			if !this[aID] || this[bID] || this[wID] {
				t.Fatalf("this = %v", this)
			}

			// A waiting browser and the web vault still get the waiting list's refusal.
			res, body, j := call(t, "GET", tg.base+"/api/extension/devices?all=1", nil, b)
			wantError(t, "all by a waiting browser", res, body, j, 403, "a browser waiting for approval can't approve or deny others")
			res, body, j = call(t, "GET", tg.base+"/api/extension/devices?all=1", nil, w)
			wantError(t, "all by the web vault", res, body, j, 403, "the web vault can't approve or deny browsers")

			// Without all=1 the waiting list is unchanged.
			res, body, _ = call(t, "GET", tg.base+"/api/extension/devices", nil, a)
			var old struct {
				Devices []map[string]any `json:"devices"`
			}
			decode(t, body, &old)
			if res.StatusCode != 200 || len(old.Devices) != 2 || old.Devices[0]["id"] != bID || old.Devices[1]["id"] != wID {
				t.Fatalf("waiting = %d %s", res.StatusCode, body)
			}

			// A keyring turns keyring on and lists the same browsers.
			exec(t, tg, `INSERT INTO vault_keyring (user_id, public_key, wrapped_private_key, salt, iterations, version) VALUES (?, 'pk', 'wrapped', 'salt', 600000, 1)`, uid)
			res, body, _ = call(t, "GET", tg.base+"/api/extension/devices?all=1", nil, a)
			var withRing struct {
				Keyring bool             `json:"keyring"`
				Devices []map[string]any `json:"devices"`
			}
			decode(t, body, &withRing)
			if res.StatusCode != 200 || !withRing.Keyring || len(withRing.Devices) != 3 {
				t.Fatalf("all with a keyring = %d %s", res.StatusCode, body)
			}
		})
	}
}
