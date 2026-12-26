// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"

	"github.com/melaio/vault-server/internal/features"
	"github.com/melaio/vault-server/internal/pair"
	"github.com/melaio/vault-server/internal/teams"
	"github.com/melaio/vault-server/internal/vault"
)

// US-SH1.4.1: syncing vault entries, the trash and its purge.

// vaultFail answers err; a vault.Error keeps its code, a teams.Error
// (US-SH1.5.1) answers the same {error}.
func (s *Server) vaultFail(w http.ResponseWriter, r *http.Request, err error) {
	var fe *features.Error
	if errors.As(err, &fe) {
		writeFeatureError(w, fe)
		return
	}
	var te *teams.Error
	if errors.As(err, &te) {
		writeJSON(w, te.Status, map[string]string{"error": te.Msg})
		return
	}
	var ve *vault.Error
	if errors.As(err, &ve) {
		body := map[string]string{"error": ve.Msg}
		if ve.Code != "" {
			body["code"] = ve.Code
		}
		writeJSON(w, ve.Status, body)
		return
	}
	s.failJSON(w, r, err)
}

// vaultCaller is the caller of the entry routes: a paired browser or a
// session (AC9), within the account's limit (AC7).
func (s *Server) vaultCaller(w http.ResponseWriter, r *http.Request) (*pair.Caller, bool) {
	c, ok := s.anyCaller(w, r)
	if !ok {
		return nil, false
	}
	if err := c.RequirePaired(); err != nil {
		s.failJSON(w, r, err)
		return nil, false
	}
	if ok, wait := s.vaultLimiter.Allow(c.UserID); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		writeError(w, http.StatusTooManyRequests, "too many requests")
		return nil, false
	}
	return c, true
}

// vaultOwner is the vault the query names, which the caller may read, or
// write when write is set (AC6).
func (s *Server) vaultOwner(w http.ResponseWriter, r *http.Request, c *pair.Caller, write bool) (vault.Owner, bool) {
	o, err := vault.OwnerFrom(c.UserID, r.URL.Query())
	// With teams off a team vault is read only.
	if err == nil && write && o.Kind == "team" {
		err = s.checkFeature(r.Context(), features.Teams)
	}
	if err == nil {
		err = s.vault.Access(r.Context(), c.UserID, o, write)
	}
	if err != nil {
		s.vaultFail(w, r, err)
		return o, false
	}
	return o, true
}

// vaultChanges lists the entries changed after `since` (API-VAULT-CHANGES, AC1).
func (s *Server) vaultChanges(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vaultCaller(w, r)
	if !ok {
		return
	}
	o, ok := s.vaultOwner(w, r, c, false)
	if !ok {
		return
	}
	since, err := vault.DecodeCursor(r.URL.Query().Get("since"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	page, err := s.vault.Changes(r.Context(), o, since)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// readEntryBody reads a PUT body up to vault.MaxBodyBytes (AC7).
func readEntryBody(w http.ResponseWriter, r *http.Request) (*vault.Body, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, vault.MaxBodyBytes))
	if err != nil {
		if errors.As(err, new(*http.MaxBytesError)) {
			return nil, vault.ErrTooLarge
		}
		return nil, vault.ErrNotJSON
	}
	return vault.ParseBody(raw)
}

// vaultEntryPut creates or updates an entry (API-VAULT-ENTRY-PUT, AC2).
func (s *Server) vaultEntryPut(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vaultCaller(w, r)
	if !ok {
		return
	}
	o, ok := s.vaultOwner(w, r, c, true)
	if !ok {
		return
	}
	body, err := readEntryBody(w, r)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	flags, err := s.flags(r.Context())
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	res, err := s.vault.Put(r.Context(), vault.PutOpts{
		ActorID: c.UserID, Owner: o, ID: r.PathValue("id"), Body: body, IP: s.cfg.ClientIP(r),
		IfMatch: r.Header.Get("If-Match"), IfNoneMatch: r.Header.Get("If-None-Match"), CheckKind: flags.CheckKind,
	})
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	if !res.OK {
		writeJSON(w, http.StatusConflict, map[string]any{"error": res.Reason, "current": res.Current})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": res.ID, "version": res.Version, "updatedAt": res.UpdatedAt})
}

// vaultEntryDelete moves an entry to the trash, or with `?purge=1` deletes
// one of the trash for good (API-VAULT-ENTRY-DELETE, AC3).
func (s *Server) vaultEntryDelete(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vaultCaller(w, r)
	if !ok {
		return
	}
	o, ok := s.vaultOwner(w, r, c, true)
	if !ok {
		return
	}
	id, ip := r.PathValue("id"), s.cfg.ClientIP(r)
	var err error
	if r.URL.Query().Get("purge") == "1" {
		err = s.vault.Purge(r.Context(), c.UserID, o, id, ip)
	} else {
		err = s.vault.Delete(r.Context(), c.UserID, o, id, ip)
	}
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// vaultEntryRestore brings an entry back from the trash
// (API-VAULT-ENTRY-RESTORE, AC4).
func (s *Server) vaultEntryRestore(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vaultCaller(w, r)
	if !ok {
		return
	}
	o, ok := s.vaultOwner(w, r, c, true)
	if !ok {
		return
	}
	e, err := s.vault.Restore(r.Context(), c.UserID, o, r.PathValue("id"), s.cfg.ClientIP(r))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

// vaultTrash lists the trash, newest first (API-VAULT-TRASH, AC5).
func (s *Server) vaultTrash(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vaultCaller(w, r)
	if !ok {
		return
	}
	o, ok := s.vaultOwner(w, r, c, false)
	if !ok {
		return
	}
	before, err := vault.DecodeCursor(r.URL.Query().Get("before"))
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	page, err := s.vault.Trash(r.Context(), o, before)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}
