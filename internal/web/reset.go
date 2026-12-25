// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/mailer"
)

// errNoMail: without SMTP_URL the server can't mail a reset link.
var errNoMail = errors.New("this server can't send email: ask the admin of this server for help")

// forgotPage shows SCR-AUTH-FORGOT; ?email= fills the field in.
func (s *Server) forgotPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "forgot", pageData{Email: strings.TrimSpace(r.URL.Query().Get("email")), NoMail: s.mailer == nil})
}

// forgot mails a link that sets a new password (API-AUTH-FORGOT). The answer
// is the same whether the address has an account or not.
func (s *Server) forgot(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	d := pageData{Email: strings.TrimSpace(in.get("email")), NoMail: s.mailer == nil}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "forgot", d)
		return
	}
	if s.mailer == nil {
		s.fail(w, r, in, errNoMail, "forgot", d)
		return
	}
	if !s.allowReset(s.cfg.ClientIP(r), d.Email) {
		s.fail(w, r, in, auth.ErrTooManyAttempts, "forgot", d)
		return
	}
	link, err := s.auth.BeginReset(r.Context(), d.Email)
	if err != nil {
		s.fail(w, r, in, err, "forgot", d)
		return
	}
	// A mail that fails is only logged: the answer must not tell the address
	// has an account.
	if link != nil {
		s.mail(r.Context(), "password reset", resetMail(link.Email, s.cfg.URL("/auth/reset?t="+url.QueryEscape(link.Token))))
	}
	if in.json {
		writeJSON(w, http.StatusAccepted, map[string]bool{"sent": true})
		return
	}
	d.Sent = true
	s.render(w, r, http.StatusOK, "forgot", d)
}

// resetMail is the email of API-AUTH-FORGOT, with the link of SCR-AUTH-RESET.
func resetMail(to, link string) mailer.Message {
	mins := strconv.Itoa(int(auth.ResetTTL / time.Minute))
	return bilingualMail(to, "Reset your Melaio Vault password / Đặt lại mật khẩu Melaio Vault",
		"Someone asked to reset the password of your Melaio Vault account. Open this link within "+mins+" minutes to set a new one. If it wasn't you, ignore this email: your password stays the same.",
		"Có người vừa yêu cầu đặt lại mật khẩu tài khoản Melaio Vault của bạn. Mở liên kết này trong "+mins+" phút để đặt mật khẩu mới. Nếu không phải bạn, hãy bỏ qua email này: mật khẩu của bạn không đổi.",
		"Set a new password / Đặt mật khẩu mới", link)
}

// resetPage shows SCR-AUTH-RESET for a live link, SCR-AUTH-FORGOT with the
// problem otherwise.
func (s *Server) resetPage(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("t")
	email, err := s.auth.ResetEmail(r.Context(), tok)
	if err != nil {
		s.fail(w, r, input{}, err, "forgot", pageData{NoMail: s.mailer == nil})
		return
	}
	s.render(w, r, http.StatusOK, "reset", pageData{Email: email, ResetToken: tok})
}

// reset sets the new password of a reset link (API-AUTH-RESET) and signs the
// account out everywhere; a form then gets the sign-in page.
func (s *Server) reset(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	tok := in.get("token")
	d := pageData{ResetToken: tok}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "reset", d)
		return
	}
	ip := s.cfg.ClientIP(r)
	if !s.allowReset(ip, "") {
		s.fail(w, r, in, auth.ErrTooManyAttempts, "reset", d)
		return
	}
	if email, err := s.auth.ResetEmail(r.Context(), tok); err == nil {
		d.Email = email
	}
	userID, err := s.auth.CompleteReset(r.Context(), tok, in.get("password"))
	if errors.Is(err, auth.ErrBadReset) {
		s.fail(w, r, in, err, "forgot", pageData{NoMail: s.mailer == nil})
		return
	}
	if err != nil {
		s.fail(w, r, in, err, "reset", d)
		return
	}
	s.log.Info("password reset", "user_id", userID, "ip", ip)
	if in.json {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	s.render(w, r, http.StatusOK, "signin", pageData{Email: d.Email, Next: "/", OpenSignup: s.cfg.SelfSignup(),
		Notice: "Your password is changed. Sign in with the new one."})
}
