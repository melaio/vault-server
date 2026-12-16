// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"strings"
	"testing"
)

// mobileRedirect is the Melaio Vault app's sign-in callback on iOS and
// Android (P123).
const mobileRedirect = "com.melaio.vault://pair/"

// US-P123.2.1 AC2: the app pairs through its own callback, trades the code
// for a device token, and is listed among the account's devices under the
// phone's name. Any other address on that scheme is refused.
func TestPairMobileApp(t *testing.T) {
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			admin := setup(t, tg)
			for _, redirect := range []string{"com.melaio.vault://evil/", "com.melaio.vault://pair:1/", "com.melaio.vault://u@pair/",
				"com.melaio.vault://pair/x", "com.melaio.vault://pair/?next=1", "com.evil.vault://pair/"} {
				if res, body := approve(t, tg, admin, newBrowser(redirect).form()); res.StatusCode != 400 || body != "Bad redirect" {
					t.Fatalf("redirect %q = %d %s", redirect, res.StatusCode, body)
				}
			}

			b := newBrowser(mobileRedirect)
			f := b.form()
			f.Set("name", "iPhone 15 Pro")
			res, body := approve(t, tg, admin, f)
			code := sentBack(t, res, body, mobileRedirect).Get("code")
			if code == "" {
				t.Fatalf("no code: %s", res.Header.Get("Location"))
			}
			res, body, j := exchange(t, tg, map[string]string{"code": code, "verifier": b.verifier, "publicKey": b.publicKey,
				"fingerprint": b.fingerprint, "redirect": mobileRedirect, "deviceName": "iPhone 15 Pro"})
			token, _ := j["token"].(string)
			deviceID, _ := j["deviceId"].(string)
			if res.StatusCode != 200 || !strings.HasPrefix(token, "mld_") || deviceID == "" {
				t.Fatalf("token = %d %s", res.StatusCode, body)
			}

			res, body, _ = call(t, "GET", tg.base+"/api/vault/devices", nil, admin)
			var list []map[string]any
			if res.StatusCode != 200 {
				t.Fatalf("devices = %d %s", res.StatusCode, body)
			}
			decode(t, body, &list)
			if len(list) != 1 || list[0]["id"] != deviceID || list[0]["name"] != "iPhone 15 Pro" {
				t.Fatalf("devices = %v, want the phone by its name", list)
			}
			if m := getMe(t, tg, token); m.Device == nil || m.Device.ID != deviceID {
				t.Fatalf("me with the phone's token: %+v", m.Device)
			}
		})
	}
}
