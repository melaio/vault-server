// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/license"
	"github.com/melaio/vault-server/internal/version"
)

// serverInfoOf calls GET /api/server/info with the given headers and returns
// the status and the decoded body.
func serverInfoOf(t *testing.T, ts *testServer, headers map[string]string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/server/info", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, req)
	res := rec.Result()
	body, _ := io.ReadAll(res.Body)
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := res.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("body %q is not JSON: %v", body, err)
	}
	return res.StatusCode, got
}

// US-SH2.4.1 AC1: no sign-in, {selfHosted: true, edition, version} and,
// since US-SH3.3.1 AC6, signupMode, plus ORG_NAME as orgName; nothing else. A
// wrong token or a stray cookie changes nothing.
func TestServerInfo(t *testing.T) {
	ts := newTestServer(t, nil, true)
	cases := map[string]map[string]string{
		"anonymous":    nil,
		"wrong token":  {"Authorization": "Bearer mld_wrong"},
		"stray cookie": {"Cookie": "better-auth.session_token=nope"},
	}
	for name, headers := range cases {
		t.Run(name, func(t *testing.T) {
			status, got := serverInfoOf(t, ts, headers)
			if status != 200 {
				t.Fatalf("status %d, body %v", status, got)
			}
			if f, _ := got["features"].(map[string]any); len(f) != 5 || f["sshSync"] != true || f["dbSync"] != true || f["teams"] != true || f["shareLinks"] != true || f["extensionPairing"] != true {
				t.Fatalf("features = %v, want all five on", got["features"])
			}
			if len(got) != 6 || got["selfHosted"] != true || got["edition"] != "core" || got["version"] != version.Version || got["signupMode"] != "invite" || got["orgName"] != "" {
				t.Fatalf("body = %v, want {selfHosted:true, edition:core, version:%s, signupMode:invite, orgName:''}", got, version.Version)
			}
		})
	}
}

// ORG_NAME is public: a client shows it under the app's title (P112.2.1).
func TestServerInfoOrgName(t *testing.T) {
	ts := newTestServer(t, map[string]string{"ORG_NAME": "  Acme Corp  "}, true)
	if status, got := serverInfoOf(t, ts, nil); status != 200 || got["orgName"] != "Acme Corp" {
		t.Fatalf("ORG_NAME: %d %v", status, got)
	}
}

type eeChecker struct{}

func (eeChecker) Edition() string { return "ee" }
func (eeChecker) Check(string, time.Time) (license.Status, error) {
	return license.Free(), nil
}

// The edition is the registered Checker's.
func TestServerInfoEdition(t *testing.T) {
	prev := license.Current()
	license.Register(eeChecker{})
	t.Cleanup(func() { license.Register(prev) })
	ts := newTestServer(t, nil, true)
	if status, got := serverInfoOf(t, ts, nil); status != 200 || got["edition"] != "ee" {
		t.Fatalf("with the EE checker: %d %v", status, got)
	}
}
