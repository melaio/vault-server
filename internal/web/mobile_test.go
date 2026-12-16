// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// US-P123.2.1 AC2: the connect page's Allow may send the user back to the
// Melaio Vault app's callback, and to no other app's scheme.
func TestAllowFormActionMobile(t *testing.T) {
	rec := httptest.NewRecorder()
	AllowFormAction(rec, "com.melaio.vault://pair")
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self' com.melaio.vault://pair;") {
		t.Fatalf("CSP = %q", csp)
	}
	for _, origin := range []string{"com.evil.vault://pair", "com.melaio.vault://evil", "javascript://x"} {
		rec := httptest.NewRecorder()
		AllowFormAction(rec, origin)
		if csp := rec.Header().Get("Content-Security-Policy"); csp != "" {
			t.Fatalf("%s: CSP = %q, want none", origin, csp)
		}
	}
}
