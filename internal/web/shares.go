// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"

	"github.com/melaio/vault-server/internal/features"
	"github.com/melaio/vault-server/internal/vault"
)

// P126 (US-P126.1.2): links that share a copy of one entry for a while. The
// access code and the ciphertext are never written to the log.

// shareCreate keeps a new link (API-VAULT-SHARE-CREATE).
func (s *Server) shareCreate(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vaultCaller(w, r)
	if !ok {
		return
	}
	if !s.featureOn(w, r, features.ShareLinks) {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, vault.ShareMaxBody))
	if err != nil {
		if errors.As(err, new(*http.MaxBytesError)) {
			s.vaultFail(w, r, vault.ErrShareTooLarge)
		} else {
			s.vaultFail(w, r, vault.ErrNotJSON)
		}
		return
	}
	in, err := vault.ParseShare(raw)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	sh, err := s.vault.CreateShare(r.Context(), c.UserID, in)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	s.log.Info("share link created", "user_id", c.UserID, "share_id", sh.ID, "expires_at", sh.ExpiresAt, "max_views", sh.MaxViews)
	writeJSON(w, http.StatusCreated, map[string]string{"id": sh.ID, "expiresAt": sh.ExpiresAt, "url": s.cfg.URL("/s/" + sh.ID)})
}

// shareList lists the caller's links that still open (API-VAULT-SHARE-LIST).
func (s *Server) shareList(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vaultCaller(w, r)
	if !ok {
		return
	}
	list, err := s.vault.Shares(r.Context(), c.UserID)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"shares": list})
}

// shareRevoke deletes one of the caller's links (API-VAULT-SHARE-REVOKE).
func (s *Server) shareRevoke(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vaultCaller(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := s.vault.RevokeShare(r.Context(), c.UserID, id); err != nil {
		s.vaultFail(w, r, err)
		return
	}
	s.log.Info("share link revoked", "user_id", c.UserID, "share_id", id)
	w.WriteHeader(http.StatusNoContent)
}

// shareOpen hands the copy to whoever has the link (API-VAULT-SHARE-OPEN): no
// account, a limit per client IP. Every open that fails gets the same 404.
func (s *Server) shareOpen(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if ok, wait := s.shareLimiter.Allow(s.cfg.ClientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		writeError(w, http.StatusTooManyRequests, "too many requests")
		return
	}
	if !s.featureOn(w, r, features.ShareLinks) {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, vault.ShareOpenMaxBody))
	switch {
	case errors.As(err, new(*http.MaxBytesError)):
		s.vaultFail(w, r, vault.ErrTooLarge)
		return
	case err != nil || !json.Valid(raw):
		s.vaultFail(w, r, vault.ErrNotJSON)
		return
	}
	var in struct {
		Access string `json:"access"`
	}
	// Another shape leaves Access empty: a wrong access code.
	_ = json.Unmarshal(raw, &in)
	opened, err := s.vault.OpenShare(r.Context(), r.PathValue("id"), in.Access)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, opened)
}
