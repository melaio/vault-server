// SPDX-License-Identifier: AGPL-3.0-only

//go:build dev

package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A dev build (go test -tags dev) answers every endpoint with its X-Api-Id.
func TestDevBuildSendsAPIID(t *testing.T) {
	ts := newTestServer(t, nil, true)
	for _, rt := range (&Server{}).Routes() {
		method, path, _ := strings.Cut(rt.Pattern, " ")
		rec := httptest.NewRecorder()
		ts.h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		if got := rec.Header().Get("X-Api-Id"); got != rt.ID {
			t.Errorf("%s X-Api-Id = %q, want %q", rt.Pattern, got, rt.ID)
		}
	}
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x/y", nil))
	if got := rec.Header().Get("X-Api-Id"); got != "" {
		t.Errorf("a web vault page sent X-Api-Id %q", got)
	}
}

// A dev build marks each page Go renders with its SCR-… ID.
func TestDevBuildShowsScreenID(t *testing.T) {
	ts := newTestServer(t, nil, true)
	for _, p := range []struct{ path, id string }{{"/setup", "SCR-AUTH-SETUP"}, {"/auth/sign-in", "SCR-AUTH-SIGNIN"}} {
		_, body := ts.do(t, "GET", p.path)
		if !strings.Contains(body, `data-screen-id="`+p.id+`"`) || !strings.Contains(body, `<small id="screen-id">`+p.id+`</small>`) {
			t.Errorf("GET %s has no %s badge: %s", p.path, p.id, body)
		}
	}
}
