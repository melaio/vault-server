// SPDX-License-Identifier: AGPL-3.0-only

package mailer

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/melaio/vault-server/internal/config"
	"github.com/melaio/vault-server/internal/mailer/mailertest"
)

const (
	user = "vault@example.com"
	pass = "app pass word"
)

// sender points at srv with rawURL, whose %s is srv's host:port.
func sender(t *testing.T, srv *mailertest.Server, rawURL string) *Sender {
	t.Helper()
	u, err := url.Parse(strings.Replace(rawURL, "%s", srv.Addr, 1))
	if err != nil {
		t.Fatal(err)
	}
	s := New(config.SMTP{URL: u, From: "Melaio Vault <vault@example.com>"})
	s.roots = srv.CertPool
	return s
}

var message = Message{
	To:      "ana@example.com",
	Subject: "You're invited to Đội Ops on Melaio / Lời mời vào Đội Ops",
	Text:    "Join / Tham gia:\nhttps://vault.example.com/en/account/teams/invite?token=a-b_c=\n.\nThe end.",
	HTML:    `<p><a href="https://vault.example.com/en/account/teams/invite?token=a-b_c=">Join</a></p>`,
}

// only returns the one email srv took and checks it reads back as message.
func only(t *testing.T, srv *mailertest.Server) mailertest.Received {
	t.Helper()
	got := srv.Messages()
	if len(got) != 1 {
		t.Fatalf("the server took %d emails, want 1", len(got))
	}
	r := got[0]
	if r.From != "vault@example.com" || len(r.To) != 1 || r.To[0] != message.To {
		t.Fatalf("envelope: from %q to %v", r.From, r.To)
	}
	m, err := mailertest.Parse(r.Data)
	if err != nil {
		t.Fatalf("%v in\n%s", err, r.Data)
	}
	if m.From != "vault@example.com" || m.To != message.To || m.Subject != message.Subject {
		t.Fatalf("headers: from %q to %q subject %q", m.From, m.To, m.Subject)
	}
	if m.Text != message.Text || m.HTML != message.HTML {
		t.Fatalf("parts:\n%q\n%q", m.Text, m.HTML)
	}
	if m.Header.Get("Message-ID") == "" || m.Header.Get("Date") == "" || m.Header.Get("MIME-Version") != "1.0" {
		t.Fatalf("missing headers: %v", m.Header)
	}
	return r
}

func TestNewOff(t *testing.T) {
	if New(config.SMTP{}) != nil {
		t.Fatal("a sender without SMTP_URL")
	}
}

// smtp:// with STARTTLS and a password, as Gmail on 587.
func TestSendStartTLS(t *testing.T) {
	srv := mailertest.Start(t, mailertest.Options{StartTLS: true, User: user, Password: pass})
	if err := sender(t, srv, "smtp://vault%40example.com:app%20pass%20word@%s").Send(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if r := only(t, srv); !r.TLS || r.AuthUser != user {
		t.Fatalf("TLS %v, signed in as %q", r.TLS, r.AuthUser)
	}
}

// smtps:// speaks TLS from the start, as Gmail on 465.
func TestSendImplicitTLS(t *testing.T) {
	srv := mailertest.Start(t, mailertest.Options{Implicit: true, User: user, Password: pass})
	if err := sender(t, srv, "smtps://vault%40example.com:app%20pass%20word@%s").Send(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if r := only(t, srv); !r.TLS || r.AuthUser != user {
		t.Fatalf("TLS %v, signed in as %q", r.TLS, r.AuthUser)
	}
}

// A relay without a password may speak plain text.
func TestSendWithoutUser(t *testing.T) {
	srv := mailertest.Start(t, mailertest.Options{})
	if err := sender(t, srv, "smtp://%s").Send(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	if r := only(t, srv); r.TLS || r.AuthUser != "" {
		t.Fatalf("TLS %v, signed in as %q", r.TLS, r.AuthUser)
	}
}

// The password never goes out in clear, even to 127.0.0.1 (which net/smtp
// would allow).
func TestNoPasswordWithoutTLS(t *testing.T) {
	srv := mailertest.Start(t, mailertest.Options{})
	err := sender(t, srv, "smtp://vault%40example.com:secret@%s").Send(context.Background(), message)
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("err = %v, want the STARTTLS refusal", err)
	}
	if n := len(srv.Messages()); n != 0 {
		t.Fatalf("%d emails sent", n)
	}
}

func TestWrongPassword(t *testing.T) {
	srv := mailertest.Start(t, mailertest.Options{StartTLS: true, User: user, Password: pass})
	if err := sender(t, srv, "smtp://vault%40example.com:nope@%s").Send(context.Background(), message); err == nil {
		t.Fatal("a wrong password sent the email")
	}
	if n := len(srv.Messages()); n != 0 {
		t.Fatalf("%d emails sent", n)
	}
}

// A line break in the subject can't add a header.
func TestSubjectAddsNoHeader(t *testing.T) {
	srv := mailertest.Start(t, mailertest.Options{})
	m := message
	m.Subject = "Hi\r\nBcc: evil@example.com"
	if err := sender(t, srv, "smtp://%s").Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	got := srv.Messages()
	if len(got) != 1 {
		t.Fatalf("%d emails", len(got))
	}
	parsed, err := mailertest.Parse(got[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Header.Get("Bcc") != "" || parsed.Subject != "Hi Bcc: evil@example.com" {
		t.Fatalf("Bcc %q, subject %q", parsed.Header.Get("Bcc"), parsed.Subject)
	}
}
