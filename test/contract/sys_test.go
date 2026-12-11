// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

// API-SYS-HEALTH: GET /healthz → 200 {"ok":true}. The original has no such
// endpoint (docs/api/API-SYS-HEALTH.md).
func TestSysHealth(t *testing.T) {
	selfHostOnly(t, "/healthz exists only on the self-host server")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			res, body := get(t, tg.base+"/healthz")
			if res.StatusCode != 200 {
				t.Fatalf("status %d, body %s", res.StatusCode, body)
			}
			var got map[string]any
			if err := json.Unmarshal(body, &got); err != nil {
				t.Fatalf("body %q is not JSON: %v", body, err)
			}
			if len(got) != 1 || got["ok"] != true {
				t.Fatalf("body = %s, want {\"ok\":true}", body)
			}
		})
	}
}

// An /api path that does not exist answers 404 {"error":…}, never the web
// vault's index.html.
func TestUnknownAPIPath(t *testing.T) {
	selfHostOnly(t, "the original answers its framework's 404 page")
	for _, tg := range targets(t) {
		t.Run(tg.name, func(t *testing.T) {
			res, body := get(t, tg.base+"/api/khong-co")
			if res.StatusCode != 404 {
				t.Fatalf("status %d", res.StatusCode)
			}
			if !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
				t.Fatalf("Content-Type %q", res.Header.Get("Content-Type"))
			}
			var got map[string]any
			if err := json.Unmarshal(body, &got); err != nil {
				t.Fatalf("body %q is not JSON: %v", body, err)
			}
			if msg, ok := got["error"].(string); !ok || msg == "" {
				t.Fatalf("body = %s, want {\"error\":…}", body)
			}
		})
	}
}
