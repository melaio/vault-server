// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"strings"
	"testing"
)

// US-SH3.3.1 AC2, AC3, AC6.
func TestSignUpApproveMode(t *testing.T) {
	a := newAuthServer(t, map[string]string{"SIGNUP_MODE": "approve"})
	a.setupAdmin(t)
	if _, body := a.call(t, "GET", "/auth/sign-in", nil, nil); !strings.Contains(body, "/auth/sign-up\"") {
		t.Fatalf("sign-in page has no Create an account link:\n%s", body)
	}
	if res, body := a.call(t, "GET", "/auth/sign-up?signup=1", nil, nil); res.StatusCode != 200 || !strings.Contains(body, `name="password"`) {
		t.Fatalf("sign-up page = %d %s", res.StatusCode, body)
	}
	res, body := a.call(t, "POST", "/auth/sign-up", map[string]string{"email": "p@example.com", "password": "pending password 1"}, nil)
	if res.StatusCode != 202 || !strings.Contains(body, `"pending":true`) || strings.Contains(body, `"token"`) || sessionCookieOf(res) != nil {
		t.Fatalf("approve sign-up = %d %s", res.StatusCode, body)
	}
	res, body = a.call(t, "POST", "/auth/sign-in", map[string]string{"email": "p@example.com", "password": "pending password 1"}, nil)
	if res.StatusCode != 403 || strings.TrimSpace(body) != `{"error":"your account is waiting for an admin"}` {
		t.Fatalf("pending sign-in = %d %s", res.StatusCode, body)
	}
	if _, body := a.call(t, "GET", "/api/server/info", nil, nil); !strings.Contains(body, `"signupMode":"approve"`) {
		t.Fatalf("server info = %s", body)
	}
}

// US-SH3.3.1 AC5: invite mode.
func TestSignUpParamInviteMode(t *testing.T) {
	a := newAuthServer(t, map[string]string{"SIGNUP_MODE": "invite"})
	a.setupAdmin(t)
	res, body := a.call(t, "GET", "/auth/sign-up?signup=1", nil, nil)
	if res.StatusCode != 200 || !strings.Contains(body, "/auth/sign-in\"") || !strings.Contains(body, "Sign-up needs an invite from your admin.") {
		t.Fatalf("?signup=1 in invite mode = %d %s", res.StatusCode, body)
	}
	res, body = a.call(t, "GET", "/auth/sign-up", nil, nil)
	if res.StatusCode != 403 || !strings.Contains(body, "Sign-up needs an invite from your admin.") {
		t.Fatalf("sign-up page in invite mode = %d %s", res.StatusCode, body)
	}
	if _, body := a.call(t, "GET", "/api/server/info", nil, nil); !strings.Contains(body, `"signupMode":"invite"`) {
		t.Fatalf("server info = %s", body)
	}
}
