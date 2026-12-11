// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"fmt"
	"net"
	"net/mail"
	"net/url"
)

// SMTP is the mail server team invitations are sent through (US-SH1.5.1
// AC5). URL is nil when email is off: the inviter then gets the link to pass
// on by hand.
type SMTP struct {
	// URL is smtp://user:password@host:587 (STARTTLS) or
	// smtps://user:password@host:465 (TLS from the start).
	URL *url.URL
	// From is the From header, e.g. "Melaio Vault <vault@example.com>".
	From string
}

// Default ports of SMTP_URL's schemes.
const (
	DefaultSMTPPort  = "587"
	DefaultSMTPSPort = "465"
)

// parseSMTP reads SMTP_URL and SMTP_FROM. SMTP_FROM defaults to SMTP_URL's
// user when it is an email address, as with Gmail. Errors never quote
// SMTP_URL: it carries a password.
func parseSMTP(rawURL, from string) (SMTP, error) {
	if rawURL == "" {
		if from != "" {
			return SMTP{}, fmt.Errorf("SMTP_FROM is set without SMTP_URL")
		}
		return SMTP{}, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "smtp" && u.Scheme != "smtps") || u.Hostname() == "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return SMTP{}, fmt.Errorf("SMTP_URL must be smtp://user:password@host:port or smtps://…, without path or query; percent-encode the user and password (@ is %%40, a space is %%20)")
	}
	if u.Port() == "" {
		port := DefaultSMTPPort
		if u.Scheme == "smtps" {
			port = DefaultSMTPSPort
		}
		u.Host = net.JoinHostPort(u.Hostname(), port)
	}
	u.Path = ""
	user := ""
	if u.User != nil {
		user = u.User.Username()
		if _, ok := u.User.Password(); !ok || user == "" {
			return SMTP{}, fmt.Errorf("SMTP_URL: give both the user and the password, or neither")
		}
	}
	if from == "" {
		a, err := mail.ParseAddress(user)
		if user == "" || err != nil {
			return SMTP{}, fmt.Errorf("SMTP_FROM is needed when SMTP_URL's user isn't an email address")
		}
		from = a.Address
	}
	if _, err := mail.ParseAddress(from); err != nil {
		return SMTP{}, fmt.Errorf("SMTP_FROM must be an address such as \"Melaio Vault <vault@example.com>\", got %q", from)
	}
	return SMTP{URL: u, From: from}, nil
}

// SMTPEnabled reports whether team invitations are emailed.
func (c *Config) SMTPEnabled() bool { return c.SMTP.URL != nil }
