// SPDX-License-Identifier: AGPL-3.0-only

package web

// The admin's JSON API under /api/admin (US-SH3.2.1, US-SH3.3.2): accounts,
// roles, locks, sign-ups waiting for approval and invite links. The console
// (web/) calls it; scripts may too.

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/mailer"
	"github.com/melaio/vault-server/internal/pair"
)

// signupNotifyEvery: admins get at most one sign-up email this often
// (US-SH3.3.2 AC3).
const signupNotifyEvery = 10 * time.Minute

// adminAPI runs h for an admin (US-SH3.2.1 AC5): a session, by cookie or
// bearer, or an admin's device token. 401 without one, 403 for anyone else,
// and 403 for a write from another site.
func (s *Server) adminAPI(h func(http.ResponseWriter, *http.Request, *auth.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && !s.fromThisSite(r) {
			writeError(w, http.StatusForbidden, errOtherSite.Error())
			return
		}
		actor, err := s.adminActor(w, r)
		if err != nil {
			s.apiFail(w, r, err)
			return
		}
		h(w, r, actor)
	}
}

func (s *Server) adminActor(w http.ResponseWriter, r *http.Request) (*auth.User, error) {
	ctx := r.Context()
	if tok := bearerToken(r); strings.HasPrefix(tok, pair.TokenPrefix) {
		_, userID, err := s.auth.DeviceByToken(ctx, tok)
		if err != nil {
			return nil, err
		}
		u, err := s.auth.UserByID(ctx, userID)
		if errors.Is(err, auth.ErrNoUser) {
			return nil, auth.ErrNoDevice
		}
		if err != nil {
			return nil, err
		}
		if !u.Admin() {
			return nil, errNotAdmin
		}
		return u, nil
	}
	sess, err := s.session(w, r)
	if err != nil {
		return nil, err
	}
	if !sess.User.Admin() {
		return nil, errNotAdmin
	}
	return &sess.User, nil
}

func (s *Server) apiFail(w http.ResponseWriter, r *http.Request, err error) {
	s.fail(w, r, input{json: true}, err, "", pageData{})
}

func ok(w http.ResponseWriter) { writeJSON(w, http.StatusOK, map[string]bool{"ok": true}) }

// adminUsers answers GET /api/admin/users (API-ADMIN-USERS, AC1).
func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	q := r.URL.Query()
	page, err := s.auth.AdminUsers(r.Context(), auth.UserQuery{Status: q.Get("status"), Q: q.Get("q"), Cursor: q.Get("cursor")})
	if err != nil {
		s.apiFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// adminUserRole answers PATCH /api/admin/users/{id} (API-ADMIN-USER-ROLE, AC4).
func (s *Server) adminUserRole(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	in, okIn := readOrFail(w, r)
	if !okIn {
		return
	}
	id := r.PathValue("id")
	if err := s.auth.SetRole(r.Context(), id, in.get("role")); err != nil {
		s.apiFail(w, r, err)
		return
	}
	s.log.Info("account role changed", "user_id", id, "role", in.get("role"), "by", actor.ID, "ip", s.cfg.ClientIP(r))
	ok(w)
}

// adminLock answers POST /api/admin/users/{id}/lock and /unlock
// (API-ADMIN-USER-LOCK, API-ADMIN-USER-UNLOCK, AC3).
func (s *Server) adminLock(locked bool) http.HandlerFunc {
	return s.adminAPI(func(w http.ResponseWriter, r *http.Request, actor *auth.User) {
		id := r.PathValue("id")
		if err := s.auth.SetLocked(r.Context(), actor.ID, id, locked); err != nil {
			s.apiFail(w, r, err)
			return
		}
		s.log.Info("account lock changed", "user_id", id, "locked", locked, "by", actor.ID, "ip", s.cfg.ClientIP(r))
		ok(w)
	})
}

// adminApprove answers POST /api/admin/users/{id}/approve
// (API-ADMIN-USER-APPROVE, US-SH3.3.2 AC1, AC3).
func (s *Server) adminApprove(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	u, err := s.auth.Approve(r.Context(), r.PathValue("id"))
	if err != nil {
		s.apiFail(w, r, err)
		return
	}
	s.log.Info("sign-up approved", "user_id", u.ID, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	mailed := s.mail(r.Context(), "approval", bilingualMail(u.Email,
		"Your Melaio Vault account is ready / Tài khoản Melaio Vault đã sẵn sàng",
		"An admin approved your account: you can sign in now.",
		"Admin đã duyệt tài khoản của bạn: bạn đăng nhập được rồi.",
		"Sign in / Đăng nhập", s.cfg.URL("/auth/sign-in")))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "mailed": mailed})
}

// adminReject answers POST /api/admin/users/{id}/reject
// (API-ADMIN-USER-REJECT, US-SH3.3.2 AC2). No email goes out.
func (s *Server) adminReject(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	u, err := s.auth.Reject(r.Context(), r.PathValue("id"))
	if err != nil {
		s.apiFail(w, r, err)
		return
	}
	s.log.Info("sign-up rejected", "user_id", u.ID, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	ok(w)
}

// adminInvites answers GET /api/admin/invites (API-ADMIN-INVITES, AC2).
func (s *Server) adminInvites(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	list, err := s.auth.Invites(r.Context())
	if err != nil {
		s.apiFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": list})
}

// adminInviteCreate answers POST /api/admin/invites (API-ADMIN-INVITE, AC2):
// a single-use link, for an email or for anyone, emailed when it has one and
// SMTP is set.
func (s *Server) adminInviteCreate(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	in, okIn := readOrFail(w, r)
	if !okIn {
		return
	}
	inv, err := s.auth.CreateInvite(r.Context(), actor.ID, in.get("email"))
	if err != nil {
		s.apiFail(w, r, err)
		return
	}
	link := s.cfg.URL("/auth/sign-up?invite=" + url.QueryEscape(inv.Token))
	s.log.Info("invite link created", "invite_id", inv.ID, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	mailed := false
	if inv.Email != "" {
		mailed = s.mail(r.Context(), "invite link", bilingualMail(inv.Email,
			"You're invited to Melaio Vault / Lời mời dùng Melaio Vault",
			"You're invited to create an account on this Melaio Vault server. The link works once, for 7 days.",
			"Bạn được mời tạo tài khoản trên server Melaio Vault này. Link dùng một lần, trong 7 ngày.",
			"Create your account / Tạo tài khoản", link))
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": inv.ID, "email": inv.Email, "expiresAt": inv.ExpiresAt,
		"url": link, "link": link, "mailed": mailed})
}

// adminInviteRevoke answers DELETE /api/admin/invites/{id}
// (API-ADMIN-INVITE-REVOKE, AC2).
func (s *Server) adminInviteRevoke(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	id := r.PathValue("id")
	if err := s.auth.RevokeInvite(r.Context(), id); err != nil {
		s.apiFail(w, r, err)
		return
	}
	s.log.Info("invite link revoked", "invite_id", id, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	ok(w)
}

// notifySignup emails every admin that a sign-up waits, at most once per
// signupNotifyEvery (US-SH3.3.2 AC3). Nothing without SMTP.
func (s *Server) notifySignup(ctx context.Context) {
	if s.mailer == nil {
		return
	}
	s.notifyMu.Lock()
	if !s.notifiedAt.IsZero() && time.Since(s.notifiedAt) < signupNotifyEvery {
		s.notifyMu.Unlock()
		return
	}
	s.notifiedAt = time.Now()
	s.notifyMu.Unlock()
	to, err := s.auth.AdminEmails(ctx)
	if err != nil {
		s.log.Warn("sign-up notice: list the admins", "err", err)
		return
	}
	link := s.cfg.URL("/admin/users?status=pending")
	for _, email := range to {
		s.mail(ctx, "sign-up notice", bilingualMail(email,
			"Sign-ups wait for approval / Có đăng ký chờ duyệt",
			"Someone signed up on your Melaio Vault server and waits for an admin to approve them.",
			"Có người vừa đăng ký trên server Melaio Vault của bạn và đang chờ admin duyệt.",
			"Review sign-ups / Xem đăng ký", link))
	}
}

// mail sends m when SMTP is set and reports whether it went; a failure is
// only logged.
func (s *Server) mail(ctx context.Context, what string, m mailer.Message) bool {
	if s.mailer == nil {
		return false
	}
	if err := s.mailer.Send(ctx, m); err != nil {
		s.log.Warn(what+" email failed", "err", err)
		return false
	}
	return true
}

// bilingualMail is a short email in English and Vietnamese with one link.
func bilingualMail(to, subject, en, vi, action, link string) mailer.Message {
	return mailer.Message{
		To:      to,
		Subject: subject,
		Text:    fmt.Sprintf("%s\n%s\n\n%s\n", en, vi, link),
		HTML: fmt.Sprintf("<p>%s<br>%s</p><p><a href=\"%s\">%s</a></p>",
			html.EscapeString(en), html.EscapeString(vi), html.EscapeString(link), html.EscapeString(action)),
	}
}
