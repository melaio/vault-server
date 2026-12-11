// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"net"
	"strings"
	"testing"

	"github.com/melaio/vault-server/internal/mailer/mailertest"
)

// closedAddr is a 127.0.0.1 port nobody listens on: a mail server that's down.
func closedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

// US-SH1.5.1 AC5: with SMTP_URL, API-TEAM-INVITE-CREATE emails the link and
// answers mailed: true. When the mail server fails, the invitation still
// stands: 201, mailed: false and the link to pass on by hand.
func TestTeamInviteMail(t *testing.T) {
	smtpSrv := mailertest.Start(t, mailertest.Options{})
	for _, c := range []struct {
		name, addr string
		mailed     bool
	}{{"sent", smtpSrv.Addr, true}, {"server down", closedAddr(t), false}} {
		t.Run(c.name, func(t *testing.T) {
			for _, tg := range targetsWith(t, map[string]string{"SMTP_URL": "smtp://" + c.addr, "SMTP_FROM": "Melaio Vault <vault@example.com>"}) {
				t.Run(tg.name, func(t *testing.T) {
					owner := setup(t, tg)
					res, body, j := call(t, "POST", tg.base+"/api/teams", map[string]string{"name": "Đội Ops"}, owner)
					id, _ := j["id"].(string)
					if res.StatusCode != 201 || id == "" {
						t.Fatalf("create = %d %s", res.StatusCode, body)
					}
					email := uniqueEmail("mailed")
					res, body, j = call(t, "POST", tg.base+"/api/teams/"+id+"/invites", map[string]string{"email": email, "role": "member"}, owner)
					link, _ := j["link"].(string)
					if res.StatusCode != 201 || link == "" || j["mailed"] != c.mailed {
						t.Fatalf("invite = %d %s, want 201 with mailed %v", res.StatusCode, body, c.mailed)
					}
					if !c.mailed {
						return
					}
					var got *mailertest.Received
					for _, r := range smtpSrv.Messages() {
						if len(r.To) == 1 && r.To[0] == email {
							got = &r
						}
					}
					if got == nil || got.From != "vault@example.com" {
						t.Fatalf("no email from vault@example.com to %s: %v", email, got)
					}
					m, err := mailertest.Parse(got.Data)
					if err != nil {
						t.Fatalf("%v in\n%s", err, got.Data)
					}
					if m.To != email || m.Subject != "You're invited to Đội Ops on Melaio / Lời mời vào Đội Ops" ||
						!strings.Contains(m.Text, link) || !strings.Contains(m.HTML, strings.ReplaceAll(link, "&", "&amp;")) {
						t.Fatalf("email to %q, subject %q, without the link %s:\n%s\n%s", m.To, m.Subject, link, m.Text, m.HTML)
					}
				})
			}
		})
	}
}
