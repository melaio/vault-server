// SPDX-License-Identifier: AGPL-3.0-only

package web

// US-SH3.4.1: the console opens before its browser is approved, so the team
// routes let the Go pages' session stand in for a device still waiting.

import (
	"strings"
	"testing"
	"time"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/store"
)

func TestTeamRoutesForAWaitingBrowser(t *testing.T) {
	a := newAuthServer(t, nil)
	sess := a.setupAdmin(t)
	var uid string
	must(t, a.store.DB.QueryRow(`SELECT id FROM "user"`).Scan(&uid))
	const tok = "mld_waitingbrowser"
	_, err := a.store.DB.Exec(`INSERT INTO vault_device (id, user_id, name, public_key, fingerprint, kind, token_hash, token_expires_at, created_at)
VALUES ('d-waiting', ?, 'Waiting browser', 'pk', 'fp', 'web', ?, ?, ?)`,
		uid, auth.HashToken(tok), store.Stamp(time.Now().Add(time.Hour)), store.Now())
	must(t, err)

	const waiting = `{"error":"this browser isn't paired yet — unlock the Melaio app to approve it"}`
	if res, body := a.call(t, "GET", "/api/teams", nil, bearer(tok)); res.StatusCode != 403 || strings.TrimSpace(body) != waiting {
		t.Fatalf("a waiting browser without its session = %d %s", res.StatusCode, body)
	}
	both := map[string]string{"Authorization": "Bearer " + tok, "Cookie": sessionCookie + "=" + sess}
	if res, body := a.call(t, "GET", "/api/teams", nil, both); res.StatusCode != 200 || strings.TrimSpace(body) != "[]" {
		t.Fatalf("a waiting browser with its session = %d %s", res.StatusCode, body)
	}

	// Another account's session doesn't stand in for this browser.
	_, err = a.store.DB.Exec(`INSERT INTO "user" (id, name, email) VALUES ('u-other', 'Other', 'other@example.com')`)
	must(t, err)
	_, err = a.store.DB.Exec(`INSERT INTO session (id, expires_at, token, user_id) VALUES ('s-other', ?, ?, 'u-other')`,
		store.Stamp(time.Now().Add(time.Hour)), auth.HashToken("other-session"))
	must(t, err)
	other := map[string]string{"Authorization": "Bearer " + tok, "Cookie": sessionCookie + "=other-session"}
	if res, body := a.call(t, "GET", "/api/teams", nil, other); res.StatusCode != 403 || strings.TrimSpace(body) != waiting {
		t.Fatalf("a waiting browser with another account's session = %d %s", res.StatusCode, body)
	}
}
