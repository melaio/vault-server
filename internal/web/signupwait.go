// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/vault-server/internal/auth"
)

// A sign-up waiting for an admin (US-SH3.3.1) is shown on SCR-AUTH-SIGNUP,
// which polls API-AUTH-SIGNUP-STATUS with the token it got here and, once an
// admin approved the account, offers the sign-in page with the email filled
// in. The token names that one account, so the endpoint tells nothing about
// any other address. It is signed with pairKey, made at each start: after a
// restart the page stops polling and the person signs in by hand.

// signupWaitTTL is how long a waiting page may poll.
const signupWaitTTL = 7 * 24 * time.Hour

func (s *Server) waitMac(userID string, until int64) string {
	m := hmac.New(sha256.New, s.pairKey)
	fmt.Fprintf(m, "vault-signup-wait\n%s\n%d", userID, until)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// signupWaitToken is the token the waiting page polls with: the account's id,
// until when it works, and their MAC.
func (s *Server) signupWaitToken(userID string, now time.Time) string {
	until := now.Add(signupWaitTTL).Unix()
	return userID + "." + strconv.FormatInt(until, 10) + "." + s.waitMac(userID, until)
}

// signupWaitUser returns the account a token from signupWaitToken names, if it
// is still good.
func (s *Server) signupWaitUser(tok string, now time.Time) (string, bool) {
	rest, mac, ok := cutLast(tok)
	if !ok {
		return "", false
	}
	id, untilText, ok := cutLast(rest)
	if !ok || id == "" {
		return "", false
	}
	until, err := strconv.ParseInt(untilText, 10, 64)
	if err != nil || until < now.Unix() || until > now.Add(signupWaitTTL).Unix() {
		return "", false
	}
	return id, hmac.Equal([]byte(mac), []byte(s.waitMac(id, until)))
}

// cutLast splits s around its last dot.
func cutLast(s string) (before, after string, ok bool) {
	i := strings.LastIndexByte(s, '.')
	if i < 0 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

// signUpStatus answers whether the waiting account is approved yet
// (API-AUTH-SIGNUP-STATUS).
func (s *Server) signUpStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := s.signupWaitUser(r.URL.Query().Get("t"), time.Now())
	if !ok {
		writeError(w, http.StatusGone, "this page can't check the account any more: sign in instead")
		return
	}
	_, err := s.auth.UserByID(r.Context(), id)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]bool{"approved": true})
	case errors.Is(err, auth.ErrNoUser):
		writeJSON(w, http.StatusOK, map[string]bool{"approved": false})
	default:
		s.log.Error("sign-up status", "err", err)
		writeError(w, http.StatusInternalServerError, "something went wrong")
	}
}
