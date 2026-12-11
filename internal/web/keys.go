// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"math"
	"net/http"
	"strconv"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/pair"
	"github.com/melaio/vault-server/internal/vault"
)

// US-SH1.4.2: wrapped keys, the identity, the account's keyring and team key
// rotation.

// allowVault applies the account's limit of the vault routes.
func (s *Server) allowVault(w http.ResponseWriter, userID string) bool {
	if ok, wait := s.vaultLimiter.Allow(userID); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		writeError(w, http.StatusTooManyRequests, "too many requests")
		return false
	}
	return true
}

// keysCaller is a device token, waiting for approval or not, or a session,
// within the account's limit.
func (s *Server) keysCaller(w http.ResponseWriter, r *http.Request) (*pair.Caller, bool) {
	c, ok := s.anyCaller(w, r)
	if !ok || !s.allowVault(w, c.UserID) {
		return nil, false
	}
	return c, true
}

// vaultKeys lists the keys wrapped for the caller (API-VAULT-KEYS-LIST, AC1).
func (s *Server) vaultKeys(w http.ResponseWriter, r *http.Request) {
	c, ok := s.keysCaller(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	keys, err := s.vault.Keys(r.Context(), c, q.Get("ownerKind"), q.Get("ownerId"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

// vaultKeysPut stores a wrapped key (API-VAULT-KEYS-WRAP, AC2).
func (s *Server) vaultKeysPut(w http.ResponseWriter, r *http.Request) {
	c, ok := s.keysCaller(w, r)
	if !ok {
		return
	}
	var body vault.KeyBody
	if err := readJSONBody(w, r, vault.MaxKeyBody, &body); err != nil {
		s.vaultFail(w, r, vault.ErrBadRequest)
		return
	}
	if err := s.vault.PutKey(r.Context(), c, body, s.cfg.ClientIP(r)); err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// vaultIdentity answers the caller's public key, or with ?email= a
// teammate's (API-VAULT-IDENTITY-GET, AC3). Sessions only.
func (s *Server) vaultIdentity(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.allowVault(w, sess.User.ID) {
		return
	}
	var id *vault.Identity
	var err error
	if email := r.URL.Query().Get("email"); email != "" {
		id, err = s.vault.IdentityOf(r.Context(), sess.User.ID, email)
	} else {
		id, err = s.vault.MyIdentity(r.Context(), sess.User.ID)
	}
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, id)
}

// vaultIdentityPut stores the caller's public key (API-VAULT-IDENTITY-PUT,
// AC3). Sessions only.
func (s *Server) vaultIdentityPut(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !s.allowVault(w, sess.User.ID) {
		return
	}
	var body struct {
		PublicKey *string `json:"publicKey"`
	}
	if err := readJSONBody(w, r, vault.MaxKeyBody, &body); err != nil || !vault.ValidIdentityBody(body.PublicKey) {
		s.vaultFail(w, r, vault.ErrBadRequest)
		return
	}
	if err := s.vault.SetIdentity(r.Context(), sess.User.ID, *body.PublicKey, s.cfg.ClientIP(r)); err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// vaultKeyring answers the caller's keyring (API-VAULT-KEYRING-GET, AC4).
func (s *Server) vaultKeyring(w http.ResponseWriter, r *http.Request) {
	c, ok := s.keysCaller(w, r)
	if !ok {
		return
	}
	k, err := s.vault.KeyringOf(r.Context(), c.UserID)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, k)
}

// vaultKeyringPut stores the caller's keyring (API-VAULT-KEYRING-PUT, AC5).
func (s *Server) vaultKeyringPut(w http.ResponseWriter, r *http.Request) {
	c, ok := s.keysCaller(w, r)
	if !ok {
		return
	}
	var body vault.KeyringBody
	if err := readJSONBody(w, r, vault.MaxKeyBody, &body); err != nil {
		s.vaultFail(w, r, vault.ErrBadKeyring)
		return
	}
	version, err := s.vault.PutKeyring(r.Context(), c, body, s.cfg.ClientIP(r))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": version})
}

// vaultRotate publishes a new team key (API-VAULT-ROTATE, AC6). Sessions only.
func (s *Server) vaultRotate(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !s.allowVault(w, sess.User.ID) {
		return
	}
	var body vault.RotateBody
	if err := readJSONBody(w, r, vault.MaxKeyBody, &body); err != nil {
		s.vaultFail(w, r, vault.ErrBadRequest)
		return
	}
	v, err := s.vault.Rotate(r.Context(), sess.User.ID, body, s.cfg.ClientIP(r))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"keyVersion": v})
}
