// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"strings"
	"testing"
)

func TestSMTPOff(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.SMTPEnabled() || c.SMTP.URL != nil {
		t.Fatalf("email is on without SMTP_URL: %+v", c.SMTP)
	}
}

func TestSMTPURL(t *testing.T) {
	for _, tc := range []struct{ url, from, scheme, host, wantFrom string }{
		// Gmail: the user is the address, From defaults to it.
		{"smtp://vault%40gmail.com:abcdefghijklmnop@smtp.gmail.com", "", "smtp", "smtp.gmail.com:587", "vault@gmail.com"},
		{"smtps://vault%40gmail.com:pw@smtp.gmail.com", "Melaio Vault <vault@gmail.com>", "smtps", "smtp.gmail.com:465", "Melaio Vault <vault@gmail.com>"},
		{"smtp://mail.internal:2525/", "vault@example.com", "smtp", "mail.internal:2525", "vault@example.com"},
		{"smtp://u:with%20space@smtp.example.com", "vault@example.com", "smtp", "smtp.example.com:587", "vault@example.com"},
	} {
		c, err := Load(env(map[string]string{"SMTP_URL": tc.url, "SMTP_FROM": tc.from}))
		if err != nil {
			t.Fatalf("%s: %v", tc.url, err)
		}
		if !c.SMTPEnabled() || c.SMTP.URL.Scheme != tc.scheme || c.SMTP.URL.Host != tc.host || c.SMTP.URL.Path != "" || c.SMTP.From != tc.wantFrom {
			t.Fatalf("%s: got %s %s from %q, want %s %s from %q", tc.url, c.SMTP.URL.Scheme, c.SMTP.URL.Host, c.SMTP.From, tc.scheme, tc.host, tc.wantFrom)
		}
	}
	c, err := Load(env(map[string]string{"SMTP_URL": "smtp://u:with%20space@smtp.example.com", "SMTP_FROM": "v@example.com"}))
	if err != nil {
		t.Fatal(err)
	}
	if pw, _ := c.SMTP.URL.User.Password(); pw != "with space" {
		t.Fatalf("password = %q, want it percent-decoded", pw)
	}
}

func TestSMTPRefused(t *testing.T) {
	for _, tc := range []struct{ url, from string }{
		{"http://smtp.example.com", "a@example.com"},
		{"smtp://", "a@example.com"},
		{"smtp://user@smtp.example.com", "a@example.com"},             // no password
		{"smtp://:secret@smtp.example.com", "a@example.com"},          // no user
		{"smtp://user:secret@smtp.example.com", ""},                   // the user isn't an address
		{"smtp://smtp.example.com/path", "a@example.com"},             // a path
		{"smtp://smtp.example.com?x=1", "a@example.com"},              // a query
		{"smtp://smtp.example.com", "not an address"},                 // a bad From
		{"", "a@example.com"},                                         // From without a server
		{"smtp://user:secret word@smtp.example.com", "a@example.com"}, // a raw space
	} {
		_, err := Load(env(map[string]string{"SMTP_URL": tc.url, "SMTP_FROM": tc.from}))
		if err == nil {
			t.Fatalf("SMTP_URL %q, SMTP_FROM %q: no error", tc.url, tc.from)
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("the error shows the password: %v", err)
		}
	}
}
