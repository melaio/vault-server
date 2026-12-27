// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// API-SERVER-INFO: GET /api/server/info → 200 {selfHosted: true, edition,
// version, signupMode, orgName} without sign-in (US-SH2.4.1 AC1, US-SH3.3.1
// AC6, docs/api/API-SERVER-INFO.md).
// melaio.com has no such endpoint: the extension treats it as the cloud.
func TestServerInfo(t *testing.T) {
	selfHostOnly(t, "/api/server/info exists only on the self-host server")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			for name, auth := range map[string]string{"anonymous": "", "wrong token": "Bearer mld_wrong"} {
				t.Run(name, func(t *testing.T) {
					req, err := http.NewRequest("GET", tg.base+"/api/server/info", nil)
					if err != nil {
						t.Fatal(err)
					}
					if auth != "" {
						req.Header.Set("Authorization", auth)
					}
					res, err := http.DefaultClient.Do(req)
					if err != nil {
						t.Fatal(err)
					}
					defer res.Body.Close()
					body, _ := io.ReadAll(res.Body)
					if res.StatusCode != 200 {
						t.Fatalf("status %d, body %s", res.StatusCode, body)
					}
					var got map[string]any
					if err := json.Unmarshal(body, &got); err != nil {
						t.Fatalf("body %q is not JSON: %v", body, err)
					}
					edition, _ := got["edition"].(string)
					version, _ := got["version"].(string)
					mode, _ := got["signupMode"].(string)
					if _, ok := got["orgName"].(string); !ok {
						t.Fatalf("body = %s, want an orgName string", body)
					}
					if f, _ := got["features"].(map[string]any); len(f) != 5 {
						t.Fatalf("body = %s, want the five features", body)
					}
					if len(got) != 6 || got["selfHosted"] != true || (edition != "core" && edition != "ee") || version == "" || mode == "" {
						t.Fatalf("body = %s, want {selfHosted:true, edition:core|ee, version, signupMode, orgName, features}", body)
					}
				})
			}
		})
	}
}
