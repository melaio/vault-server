// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/features"
	"github.com/melaio/vault-server/internal/mailer"
	"github.com/melaio/vault-server/internal/pair"
	"github.com/melaio/vault-server/internal/teams"
)

// US-SH1.5.1: teams, members, invitations, and what an admin's app reads to
// Confirm. Bodies are read as melaio.com reads them: a field of another type,
// or a body that isn't JSON, counts as missing.

const teamBodyMax = 16 << 10

var (
	sinceRE = regexp.MustCompile(`^\d{1,15}$`)
	// inviteLocales are melaio.com's locales, for the invitation link.
	inviteLocales = map[string]bool{"en": true, "vi": true, "ja": true, "zh": true}
)

func readFields(w http.ResponseWriter, r *http.Request) map[string]any {
	var m map[string]any
	if err := readJSONBody(w, r, teamBodyMax, &m); err != nil || m == nil {
		return map[string]any{}
	}
	return m
}

func field(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

// requireAccount runs h for a session or, for the console (US-SH3.4.1), a
// browser's device token: h reads only the account (sess.User). A browser
// still waiting for approval stands in with the Go pages' session cookie,
// for the same account: the console opens before its browser is approved,
// and joining a team or reading its members needs no key. A locked or
// pending account is refused as requireSession refuses.
func (s *Server) requireAccount(h func(http.ResponseWriter, *http.Request, *auth.Session)) http.HandlerFunc {
	session := s.requireSession(h)
	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(bearerToken(r), pair.TokenPrefix) {
			session(w, r)
			return
		}
		c, err := s.caller(w, r)
		if err != nil {
			s.failJSON(w, r, err)
			return
		}
		if !s.allowVault(w, c.UserID) {
			return
		}
		if c.Pending {
			// The console is open on its session before this browser is
			// approved; that session, for the same account, takes its place.
			sess, err := s.sessionFromCookie(w, r)
			if err != nil || sess.User.ID != c.UserID {
				s.failJSON(w, r, pair.ErrNotPaired)
				return
			}
			h(w, r, sess)
			return
		}
		u, err := s.auth.UserByID(r.Context(), c.UserID)
		if errors.Is(err, auth.ErrNoUser) {
			err = auth.ErrNoDevice
		}
		if err != nil {
			s.failJSON(w, r, err)
			return
		}
		h(w, r, &auth.Session{User: *u})
	}
}

// createTeam makes a team (API-TEAM-CREATE, AC1).
func (s *Server) createTeam(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !s.featureOn(w, r, features.Teams) {
		return
	}
	t, err := teams.Create(r.Context(), s.store, sess.User.ID, field(readFields(w, r), "name"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

// renameTeam renames a team (API-TEAM-RENAME, AC2).
func (s *Server) renameTeam(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	t, err := teams.Rename(r.Context(), s.store, sess.User.ID, r.PathValue("id"), field(readFields(w, r), "name"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// deleteTeam deletes a team softly (API-TEAM-DELETE, AC2).
func (s *Server) deleteTeam(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if err := teams.Delete(r.Context(), s.store, sess.User.ID, r.PathValue("id")); err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// teamMembers lists a team's members (API-TEAM-MEMBERS, AC3).
func (s *Server) teamMembers(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	list, err := teams.Members(r.Context(), s.store, sess.User.ID, r.PathValue("id"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// memberRole sets a member's role, with an optional endorsement (API-TEAM-MEMBER-ROLE, AC3).
func (s *Server) memberRole(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	body := readFields(w, r)
	var endorsement *string
	if v, ok := body["endorsement"]; ok && v != nil {
		e, _ := v.(string) // another type is "", which isn't valid
		endorsement = &e
	}
	out, err := teams.ChangeRole(r.Context(), s.store, sess.User.ID, r.PathValue("id"), r.PathValue("userId"), field(body, "role"), endorsement)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// removeMember takes someone out of a team, or the caller (API-TEAM-MEMBER-REMOVE, AC4).
func (s *Server) removeMember(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if err := teams.Remove(r.Context(), s.store, sess.User.ID, r.PathValue("id"), r.PathValue("userId")); err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// createInvite invites an address (API-TEAM-INVITE-CREATE, AC5). Its pattern
// is POST /api/teams/{id}/{action}: /api/teams/{id}/invites would conflict
// with /api/teams/invites/{token} in the ServeMux. The link has melaio.com's
// path. With SMTP_URL the link is emailed too; mailed says whether it went.
// The invitation stands either way: a failed email only costs the inviter
// passing the link on by hand, as on melaio.com.
func (s *Server) createInvite(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if r.PathValue("action") != "invites" {
		writeError(w, http.StatusNotFound, "Not found")
		return
	}
	body := readFields(w, r)
	role := "member"
	if v, ok := body["role"]; ok && v != nil {
		role, _ = v.(string)
	}
	locale := field(body, "locale")
	if !inviteLocales[locale] {
		locale = "en"
	}
	inv, err := teams.CreateInvite(r.Context(), s.store, sess.User.ID, r.PathValue("id"), field(body, "email"), role)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	s.log.Info("team invite created", "invite_id", inv.ID, "team_id", r.PathValue("id"), "by", sess.User.ID)
	link := s.cfg.URL("/" + locale + "/account/teams/invite?token=" + url.QueryEscape(inv.Token))
	mailed := false
	if s.mailer != nil {
		if err := s.mailer.Send(r.Context(), inviteMail(inv, link)); err != nil {
			s.log.Warn("team invite email failed", "invite_id", inv.ID, "err", err)
		} else {
			mailed = true
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": inv.ID, "email": inv.Email, "role": inv.Role, "expiresAt": inv.ExpiresAt,
		"link": link, "mailed": mailed})
}

// inviteMail is an invitation's email, in melaio.com's words.
func inviteMail(inv *teams.NewInvite, link string) mailer.Message {
	name, safeName, safeLink := inv.TeamName, html.EscapeString(inv.TeamName), html.EscapeString(link)
	return mailer.Message{
		To:      inv.Email,
		Subject: fmt.Sprintf("You're invited to %s on Melaio / Lời mời vào %s", name, name),
		Text: fmt.Sprintf("You've been invited to the \"%s\" team on Melaio.\nBạn được mời vào team \"%s\" trên Melaio.\n\nJoin / Tham gia:\n%s\n\n"+
			"The invitation expires in 7 days. / Lời mời hết hạn sau 7 ngày.", name, name, link),
		HTML: fmt.Sprintf("<p>You've been invited to the <strong>%s</strong> team on Melaio.<br>Bạn được mời vào team <strong>%s</strong> trên Melaio.</p>"+
			"<p><a href=\"%s\">Join the team / Tham gia</a></p><p>The invitation expires in 7 days. / Lời mời hết hạn sau 7 ngày.</p>", safeName, safeName, safeLink),
	}
}

// teamInvites lists a team's open invitations (API-TEAM-INVITES).
func (s *Server) teamInvites(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	list, err := teams.Invites(r.Context(), s.store, sess.User.ID, r.PathValue("id"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// revokeTeamInvite deletes an open invitation, for the team's admins and
// owners (API-TEAM-INVITE-REVOKE, US-SH3.4.1 AC2).
func (s *Server) revokeTeamInvite(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if err := teams.RevokeInvite(r.Context(), s.store, sess.User.ID, r.PathValue("id"), r.PathValue("inviteId")); err != nil {
		s.vaultFail(w, r, err)
		return
	}
	s.log.Info("team invitation revoked", "team_id", r.PathValue("id"), "invite_id", r.PathValue("inviteId"), "by", sess.User.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// myInvites lists the open invitations to the caller (API-TEAM-INVITES-MINE, AC5).
func (s *Server) myInvites(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	list, err := teams.Mine(r.Context(), s.store, sess.User.Email)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// acceptInvite joins the caller to a team (API-TEAM-INVITE-ACCEPT, AC5).
func (s *Server) acceptInvite(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	t, err := teams.Accept(r.Context(), s.store, sess.User.ID, sess.User.Email, r.PathValue("token"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// previewInvite reads the invitation a link carries, before the caller
// accepts it (API-TEAM-INVITE-PREVIEW): the team, the role offered, the
// expiry and who invited them, so SCR-TEAMS-LIST can name them.
func (s *Server) previewInvite(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	out, err := teams.Preview(r.Context(), s.store, sess.User.Email, r.PathValue("token"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// teamCaller is a session or an approved browser, within the account's limit.
func (s *Server) teamCaller(w http.ResponseWriter, r *http.Request) (*pair.Caller, bool) {
	c, ok := s.anyCaller(w, r)
	if !ok {
		return nil, false
	}
	if c.Pending {
		s.failJSON(w, r, pair.ErrNotPaired)
		return nil, false
	}
	return c, s.allowVault(w, c.UserID)
}

// vaultTeamPending lists who waits for a Confirm (API-VAULT-TEAM-PENDING, AC7).
func (s *Server) vaultTeamPending(w http.ResponseWriter, r *http.Request) {
	c, ok := s.teamCaller(w, r)
	if !ok {
		return
	}
	out, err := teams.Pending(r.Context(), s.store, c.UserID, r.PathValue("id"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// vaultTeamSigners lists the team's admins with their signing keys and
// endorsements, for any member (API-VAULT-TEAM-SIGNERS, P114 US-P114.3.2).
func (s *Server) vaultTeamSigners(w http.ResponseWriter, r *http.Request) {
	c, ok := s.teamCaller(w, r)
	if !ok {
		return
	}
	out, err := teams.Signers(r.Context(), s.store, c.UserID, r.PathValue("id"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// vaultTeamAutoConfirm sets the team's autoConfirm flag (API-VAULT-TEAM-AUTOCONFIRM, AC9).
func (s *Server) vaultTeamAutoConfirm(w http.ResponseWriter, r *http.Request) {
	c, ok := s.teamCaller(w, r)
	if !ok {
		return
	}
	on, isBool := readFields(w, r)["autoConfirm"].(bool)
	if !isBool {
		writeError(w, http.StatusBadRequest, "autoConfirm is true or false")
		return
	}
	id := r.PathValue("id")
	if err := teams.SetAutoConfirm(r.Context(), s.store, c.UserID, id, on); err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "autoConfirm": on})
}

// vaultEvents lists the waiting-member events after ?since= (API-VAULT-EVENTS, AC10).
func (s *Server) vaultEvents(w http.ResponseWriter, r *http.Request) {
	c, ok := s.teamCaller(w, r)
	if !ok {
		return
	}
	since := "0"
	if q := r.URL.Query(); q.Has("since") {
		since = q.Get("since")
	}
	if !sinceRE.MatchString(since) {
		writeError(w, http.StatusBadRequest, "since is an event id")
		return
	}
	n, _ := strconv.ParseInt(since, 10, 64)
	page, err := teams.Events(r.Context(), s.store, c.UserID, n)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}
