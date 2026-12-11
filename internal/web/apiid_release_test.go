// SPDX-License-Identifier: AGPL-3.0-only

//go:build !dev

package web

import (
	"strings"
	"testing"
)

// A release build sends no X-Api-Id, on any endpoint or other path.
func TestReleaseBuildSendsNoAPIID(t *testing.T) {
	ts := newTestServer(t, nil, true)
	for _, p := range []string{"/healthz", "/api/khong-co", "/"} {
		if res, _ := ts.do(t, "GET", p); res.Header.Get("X-Api-Id") != "" {
			t.Errorf("GET %s sent X-Api-Id %q in a release build", p, res.Header.Get("X-Api-Id"))
		}
	}
}

// A release build shows no SCR-… ID on the pages Go renders.
func TestReleaseBuildHidesScreenID(t *testing.T) {
	ts := newTestServer(t, nil, true)
	for _, p := range []string{"/setup", "/auth/sign-in"} {
		if _, body := ts.do(t, "GET", p); strings.Contains(body, "data-screen-id") || strings.Contains(body, "SCR-") {
			t.Errorf("GET %s shows a screen ID in a release build", p)
		}
	}
}
