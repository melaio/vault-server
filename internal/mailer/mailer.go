// SPDX-License-Identifier: AGPL-3.0-only

// Package mailer sends the server's emails (team invitations, US-SH1.5.1
// AC5) through the SMTP server of SMTP_URL.
package mailer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/config"
)

// Timeout bounds one email, from dialing to QUIT.
const Timeout = 15 * time.Second

// Message is one email, in plain text and in HTML.
type Message struct {
	To, Subject, Text, HTML string
}

// Sender sends emails through one SMTP server.
type Sender struct {
	addr, host  string
	implicitTLS bool
	user, pass  string
	from        *mail.Address
	// roots verifies the server's certificate; nil is the system's.
	roots *x509.CertPool
}

// New returns the sender of c, or nil when email is off. c was checked by
// config.Load.
func New(c config.SMTP) *Sender {
	if c.URL == nil {
		return nil
	}
	from, err := mail.ParseAddress(c.From)
	if err != nil {
		from = &mail.Address{Address: c.From}
	}
	s := &Sender{addr: c.URL.Host, host: c.URL.Hostname(), implicitTLS: c.URL.Scheme == "smtps", from: from}
	if c.URL.User != nil {
		s.user = c.URL.User.Username()
		s.pass, _ = c.URL.User.Password()
	}
	return s
}

// Send delivers m. The password only goes over TLS: an smtp:// server that
// doesn't offer STARTTLS gets none, and the email fails.
func (s *Sender) Send(ctx context.Context, m Message) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	data, err := s.build(m)
	if err != nil {
		return err
	}
	tlsConf := &tls.Config{ServerName: s.host, RootCAs: s.roots, MinVersion: tls.VersionTLS12}
	var conn net.Conn
	if s.implicitTLS {
		conn, err = (&tls.Dialer{Config: tlsConf}).DialContext(ctx, "tcp", s.addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", s.addr)
	}
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if !s.implicitTLS {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsConf); err != nil {
				return err
			}
		} else if s.user != "" {
			return errors.New("mailer: the SMTP server offers no STARTTLS, so the password isn't sent")
		}
	}
	if s.user != "" {
		if err := c.Auth(smtp.PlainAuth("", s.user, s.pass, s.host)); err != nil {
			return err
		}
	}
	if err := c.Mail(s.from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(m.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// build writes m as a multipart/alternative email, its parts
// quoted-printable and its subject an RFC 2047 encoded word.
func (s *Sender) build(m Message) ([]byte, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, part := range []struct{ contentType, text string }{
		{"text/plain; charset=utf-8", m.Text},
		{"text/html; charset=utf-8", m.HTML},
	} {
		w, err := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {part.contentType}, "Content-Transfer-Encoding": {"quoted-printable"}})
		if err != nil {
			return nil, err
		}
		qp := quotedprintable.NewWriter(w)
		if _, err := qp.Write([]byte(part.text)); err != nil {
			return nil, err
		}
		if err := qp.Close(); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	id := make([]byte, 12)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	domain := s.from.Address[strings.LastIndexByte(s.from.Address, '@')+1:]
	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", s.from.String()},
		{"To", (&mail.Address{Address: m.To}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", oneLine(m.Subject))},
		{"Date", time.Now().Format(time.RFC1123Z)},
		{"Message-ID", "<" + hex.EncodeToString(id) + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", `multipart/alternative; boundary="` + mw.Boundary() + `"`},
	} {
		fmt.Fprintf(&b, "%s: %s\r\n", h[0], h[1])
	}
	b.WriteString("\r\n")
	b.Write(body.Bytes())
	return b.Bytes(), nil
}

// oneLine folds any whitespace, line breaks included, into single spaces,
// so a subject can't add a header.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
