// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"testing"
)

// P116 (US-P116.4.2): the recovery blob starts with a version byte, 0x01 for
// the personal vault key or 0x02 for the account keyring's private key, both
// 61 bytes; the server checks only that and answers the blob as it came. No
// database check, so it runs on melaio-web's dev server too: BASE_URL,
// CONTRACT_UPSTREAM=1 and SESSION_TOKEN (that account's recovery key is
// replaced).

// recoveryBlob is n random bytes whose first is version, in base64.
func recoveryBlob(n int, version byte) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	b[0] = version
	return base64.StdEncoding.EncodeToString(b)
}

// API-VAULT-KEYRING-PUT with the recovery key (US-P116.4.1 AC5): a forgotten
// master password on an account whose recovery key holds the personal vault key
// only. The right verifier replaces the keyring with another public key at the
// next version, stores the personal key wrapped for it with its MAC and drops
// the team keys wrapped for the old one: each team Confirms the account again.
func TestKeyringRecoveryReset(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			uid := userID(t, tg, admin)
			needStore(t, tg)
			res, body, j := call(t, "PUT", tg.base+"/api/vault/keyring", keyringBody(b64(32, 0), b64(60, 0), 1), admin)
			wantOK(t, "keyring", res, body, j)
			res, body, j = putKey(t, tg, admin, personalKey(1))
			wantOK(t, "personal key", res, body, j)
			team := newTeam(t, tg, uid, "member")
			exec(t, tg, `INSERT INTO vault_member_key (owner_kind, owner_id, user_id, key_version, wrapped_key) VALUES ('team', ?, ?, 3, ?)`, team, uid, wrappedKey())
			verifier, _ := putRecovery(t, tg, admin, 1)
			browser, _ := pairDevice(t, tg, admin, newBrowser(extRedirect))

			fresh, mac := b64(32, 0), b64(32, 0)
			reset := func(v string, version, keyVersion int) map[string]any {
				b := keyringBody(fresh, b64(60, 0), version)
				b["recoveryVerifier"] = v
				b["personalKey"] = map[string]any{"keyVersion": keyVersion, "wrappedKey": wrappedKey(), "mac": mac}
				return b
			}
			put := func(b map[string]any) (*http.Response, string, map[string]any) {
				return call(t, "PUT", tg.base+"/api/vault/keyring", b, browser)
			}
			res, body, j = put(keyringBody(fresh, b64(60, 0), 2))
			wantError(t, "another public key without the recovery key", res, body, j, 409, "this account has another keyring: read it again and open it with your passphrase")
			noMac := reset(verifier, 2, 1)
			delete(noMac["personalKey"].(map[string]any), "mac")
			res, body, j = put(noMac)
			wantError(t, "a personal key without its MAC", res, body, j, 400, "that keyring isn't valid")
			res, body, j = put(reset(b64(32, 0), 2, 1))
			wantError(t, "a wrong recovery key", res, body, j, 403, "that recovery key doesn't open this vault")
			if n := count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_id = ? AND action = 'recovery.fail'`, uid); n != 1 {
				t.Fatalf("recovery.fail lines = %d, want 1", n)
			}
			res, body, j = put(reset(verifier, 2, 2))
			wantError(t, "a personal key at another version than the recovery key's", res, body, j, 409, "the recovery key changed meanwhile: type it again")
			res, body, j = put(reset(verifier, 5, 1))
			wantError(t, "not the next keyring version", res, body, j, 409, "this account has another keyring: read it again and open it with your passphrase")
			if count(t, tg, `SELECT count(*) FROM vault_keyring WHERE user_id = ? AND public_key = ?`, uid, fresh) != 0 {
				t.Fatal("a refused reset changed the keyring")
			}

			res, body, j = put(reset(verifier, 2, 1))
			if res.StatusCode != 200 || j["ok"] != true || j["version"] != float64(2) {
				t.Fatalf("reset = %d %s", res.StatusCode, body)
			}
			_, body, j = call(t, "GET", tg.base+"/api/vault/keyring", nil, admin)
			if j["publicKey"] != fresh || j["version"] != float64(2) || j["previous"] != nil {
				t.Fatalf("keyring after the reset = %s", body)
			}
			if count(t, tg, `SELECT count(*) FROM vault_identity WHERE user_id = ? AND public_key = ?`, uid, fresh) != 1 {
				t.Fatal("the identity isn't the new keyring's")
			}
			if count(t, tg, `SELECT count(*) FROM vault_member_key WHERE user_id = ? AND owner_kind = 'team'`, uid) != 0 {
				t.Fatal("the team keys of the old keyring stayed")
			}
			if count(t, tg, `SELECT count(*) FROM vault_team_event WHERE user_id = ? AND kind = 'member.keyring'`, uid) < 1 {
				t.Fatal("the team isn't asked to Confirm again")
			}
			wantAuth(t, "the personal key", keyAt(t, tg, admin, "", "user", 1, "account"), mac, "")
			if count(t, tg, `SELECT count(*) FROM vault_audit WHERE owner_id = ? AND action = 'keyring.reset'`, uid) != 1 {
				t.Fatal("no keyring.reset line")
			}
		})
	}
}

// API-VAULT-RECOVERY-PUT, API-EXT-RECOVER (US-P116.4.2 AC1, AC2, AC5).
func TestRecoveryBlobVersions(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			session := appSession(t, tg)
			put := func(verifier, blob string) (*http.Response, string, map[string]any) {
				return call(t, "PUT", tg.base+"/api/vault/recovery", map[string]any{"verifier": verifier, "blob": blob, "keyVersion": 1}, session)
			}
			for what, blob := range map[string]string{
				"version 0": recoveryBlob(61, 0), "version 3": recoveryBlob(61, 3), "version 0xff": recoveryBlob(61, 0xff),
				"v2 of 60 bytes": recoveryBlob(60, 2), "v2 of 62 bytes": recoveryBlob(62, 2),
			} {
				res, body, j := put(b64(32, 0), blob)
				wantError(t, what, res, body, j, 400, "that recovery key isn't valid")
			}
			for _, version := range []byte{1, 2} {
				verifier, blob := b64(32, 0), recoveryBlob(61, version)
				res, body, j := put(verifier, blob)
				if res.StatusCode != 200 || j["ok"] != true {
					t.Fatalf("put blob v%d = %d %s", version, res.StatusCode, body)
				}
				// US-P116.4.1 AC6: GET names the blob's version, so a client asks for a new key over a v1.
				res, body, j = call(t, "GET", tg.base+"/api/vault/recovery", nil, session)
				if rec, _ := j["recovery"].(map[string]any); res.StatusCode != 200 || rec == nil || rec["blobVersion"] != float64(version) {
					t.Fatalf("GET after blob v%d = %d %s", version, res.StatusCode, body)
				}
				browser, _ := pairDevice(t, tg, session, newBrowser(extRedirect))
				res, body, j = recoverWith(t, tg, browser, map[string]any{"verifier": verifier})
				if res.StatusCode != 200 || j["blob"] != blob || j["keyVersion"] != float64(1) {
					t.Fatalf("blob v%d back = %d %s, want %s", version, res.StatusCode, body, blob)
				}
			}
		})
	}
}
