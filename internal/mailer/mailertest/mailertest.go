// SPDX-License-Identifier: AGPL-3.0-only

// Package mailertest is a small SMTP server for tests. It keeps every email
// it takes, can offer STARTTLS or speak TLS from the start, and can require
// AUTH PLAIN.
package mailertest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"
)

// Options shape the server.
type Options struct {
	// StartTLS offers STARTTLS; Implicit speaks TLS from the first byte
	// (smtps). Neither: plain text.
	StartTLS, Implicit bool
	// User and Password, when set, are required with AUTH PLAIN, which is
	// offered over TLS only.
	User, Password string
}

// Received is one email the server took.
type Received struct {
	From     string
	To       []string
	Data     string
	TLS      bool
	AuthUser string
}

// Server is a running test SMTP server.
type Server struct {
	// Addr is its host:port.
	Addr string
	// CertPool trusts its certificate.
	CertPool *x509.CertPool
	opts     Options
	tlsConf  *tls.Config
	mu       sync.Mutex
	got      []Received
}

// Start runs a server on 127.0.0.1 until the test ends.
func Start(t testing.TB, o Options) *Server {
	t.Helper()
	cert, pool, err := newCert()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Addr: ln.Addr().String(), CertPool: pool, opts: o, tlsConf: &tls.Config{Certificates: []tls.Certificate{cert}}}
	var wg sync.WaitGroup
	t.Cleanup(func() {
		ln.Close()
		wg.Wait()
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				s.serve(conn)
			}()
		}
	}()
	return s
}

// Messages returns the emails taken so far.
func (s *Server) Messages() []Received {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Received(nil), s.got...)
}

func (s *Server) serve(conn net.Conn) {
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	isTLS := s.opts.Implicit
	if isTLS {
		conn = tls.Server(conn, s.tlsConf)
	}
	defer func() { conn.Close() }()
	tp := textproto.NewConn(conn)
	reply := func(format string, args ...any) { tp.PrintfLine(format, args...) }
	var authUser string
	var cur Received
	reply("220 mailertest ESMTP")
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		verb, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO", "HELO":
			ext := []string{"mailertest"}
			if s.opts.StartTLS && !isTLS {
				ext = append(ext, "STARTTLS")
			}
			if s.opts.User != "" && isTLS {
				ext = append(ext, "AUTH PLAIN")
			}
			for i, e := range ext {
				sep := "-"
				if i == len(ext)-1 {
					sep = " "
				}
				reply("250%s%s", sep, e)
			}
		case "STARTTLS":
			if !s.opts.StartTLS || isTLS {
				reply("502 5.5.1 not offered")
				continue
			}
			reply("220 2.0.0 go ahead")
			conn = tls.Server(conn, s.tlsConf)
			tp = textproto.NewConn(conn)
			isTLS = true
		case "AUTH":
			mech, resp, _ := strings.Cut(arg, " ")
			raw, _ := base64.StdEncoding.DecodeString(resp)
			parts := strings.Split(string(raw), "\x00")
			if s.opts.User == "" || !isTLS || !strings.EqualFold(mech, "PLAIN") || len(parts) != 3 ||
				parts[1] != s.opts.User || parts[2] != s.opts.Password {
				reply("535 5.7.8 authentication failed")
				continue
			}
			authUser = parts[1]
			reply("235 2.7.0 accepted")
		case "MAIL":
			if s.opts.User != "" && authUser == "" {
				reply("530 5.7.0 authentication required")
				continue
			}
			cur = Received{From: addrOf(arg), TLS: isTLS, AuthUser: authUser}
			reply("250 2.1.0 ok")
		case "RCPT":
			cur.To = append(cur.To, addrOf(arg))
			reply("250 2.1.5 ok")
		case "DATA":
			reply("354 go ahead")
			data, err := tp.ReadDotBytes()
			if err != nil {
				return
			}
			cur.Data = string(data)
			s.mu.Lock()
			s.got = append(s.got, cur)
			s.mu.Unlock()
			cur = Received{}
			reply("250 2.0.0 queued")
		case "RSET", "NOOP":
			reply("250 2.0.0 ok")
		case "QUIT":
			reply("221 2.0.0 bye")
			return
		default:
			reply("502 5.5.2 unknown command")
		}
	}
}

// addrOf reads the address of "FROM:<a@b> PARAM=…" or "TO:<a@b>".
func addrOf(arg string) string {
	_, a, _ := strings.Cut(arg, ":")
	a = strings.TrimSpace(a)
	if i := strings.IndexByte(a, ' '); i >= 0 {
		a = a[:i]
	}
	return strings.Trim(a, "<>")
}

// Mail is an email read back: its addresses, its decoded subject, and its
// text and HTML parts with \n line ends.
type Mail struct {
	From, To, Subject, Text, HTML string
	Header                        mail.Header
}

// Parse reads a multipart/alternative email the server took.
func Parse(data string) (*Mail, error) {
	msg, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		return nil, err
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil {
		return nil, err
	}
	from, err := mail.ParseAddress(msg.Header.Get("From"))
	if err != nil {
		return nil, err
	}
	to, err := mail.ParseAddress(msg.Header.Get("To"))
	if err != nil {
		return nil, err
	}
	m := &Mail{From: from.Address, To: to.Address, Subject: subject, Header: msg.Header}
	mediaType, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		return nil, err
	}
	if mediaType != "multipart/alternative" {
		return nil, errors.New("mailertest: the email is " + mediaType + ", not multipart/alternative")
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	for {
		p, err := mr.NextPart() // quoted-printable is decoded here
		if err == io.EOF {
			return m, nil
		}
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(p)
		if err != nil {
			return nil, err
		}
		text := strings.ReplaceAll(string(body), "\r\n", "\n")
		switch ct, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type")); ct {
		case "text/plain":
			m.Text = text
		case "text/html":
			m.HTML = text
		}
	}
}

// newCert makes a self-signed certificate for 127.0.0.1 and localhost.
func newCert() (tls.Certificate, *x509.CertPool, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "mailertest"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
		DNSNames:              []string{"localhost"},
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool, nil
}
