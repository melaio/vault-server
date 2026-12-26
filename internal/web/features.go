// SPDX-License-Identifier: AGPL-3.0-only

package web

// The feature toggles (API-ADMIN-FEATURES-GET, API-ADMIN-FEATURES-PUT), what
// clients learn of them (API-VAULT-PLAN) and the refusals while one is off.

import (
	"context"
	"errors"
	"html/template"
	"net/http"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/features"
	"github.com/melaio/vault-server/internal/pair"
	"github.com/melaio/vault-server/internal/teams"
)

// flags are the features in force: what an admin saved, else FEATURE_*.
func (s *Server) flags(ctx context.Context) (features.Flags, error) {
	return features.Of(ctx, s.store, s.cfg.Features)
}

// checkFeature is nil when the feature name is on.
func (s *Server) checkFeature(ctx context.Context, name string) error {
	f, err := s.flags(ctx)
	if err != nil {
		return err
	}
	return f.Check(name)
}

// featureOn reports whether the feature name is on; when it is off it answers
// 403 feature_disabled.
func (s *Server) featureOn(w http.ResponseWriter, r *http.Request, name string) bool {
	if err := s.checkFeature(r.Context(), name); err != nil {
		s.vaultFail(w, r, err)
		return false
	}
	return true
}

// writeFeatureError answers a features.Error: {error}, with code and feature
// when it is a feature that is off.
func writeFeatureError(w http.ResponseWriter, e *features.Error) {
	body := map[string]string{"error": e.Msg}
	if e.Feature != "" {
		body["code"], body["feature"] = features.CodeDisabled, e.Feature
	}
	writeJSON(w, e.Status, body)
}

// adminFeatures answers GET /api/admin/features (API-ADMIN-FEATURES-GET).
func (s *Server) adminFeatures(w http.ResponseWriter, r *http.Request, _ *auth.User) {
	f, err := s.flags(r.Context())
	if err != nil {
		s.apiFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// adminFeaturesPut answers PUT /api/admin/features (API-ADMIN-FEATURES-PUT):
// some or all of the features, each true or false.
func (s *Server) adminFeaturesPut(w http.ResponseWriter, r *http.Request, actor *auth.User) {
	var patch map[string]any
	if err := readJSONBody(w, r, teamBodyMax, &patch); err != nil || patch == nil {
		writeError(w, http.StatusBadRequest, "send the features as a JSON object")
		return
	}
	f, err := features.Set(r.Context(), s.store, s.cfg.Features, patch)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	s.log.Info("features changed", "ssh_sync", f.SSHSync, "db_sync", f.DBSync, "teams", f.Teams, "share_links", f.ShareLinks,
		"extension_pairing", f.ExtensionPairing, "by", actor.ID, "ip", s.cfg.ClientIP(r))
	writeJSON(w, http.StatusOK, f)
}

// planTeam is a team of API-TEAM-LIST with whether its vault is in the plan:
// always, on a self-hosted server.
type planTeam struct {
	teams.Team
	Vault bool `json:"vault"`
}

// vaultPlan answers GET /api/vault/plan (API-VAULT-PLAN), as melaio.com does,
// with the server's features.
func (s *Server) vaultPlan(w http.ResponseWriter, r *http.Request) {
	c, ok := s.vaultCaller(w, r)
	if !ok {
		return
	}
	list, err := teams.List(r.Context(), s.store, c.UserID)
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	f, err := s.flags(r.Context())
	if err != nil {
		s.vaultFail(w, r, err)
		return
	}
	out := make([]planTeam, 0, len(list))
	for _, t := range list {
		out = append(out, planTeam{Team: t, Vault: true})
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": "team", "syncAcrossDevices": true, "teams": out, "features": f})
}

// pairingOff is the refusal of a new browser extension or app while
// extensionPairing is off, nil while it is on. The web vault, whose redirect
// is one of its own origins, always pairs: the console an admin turns the
// feature back on in runs on such a pairing.
func (s *Server) pairingOff(ctx context.Context, redirect string) error {
	if target, err := s.pair.Target(redirect); err == nil && s.pair.Kind(target) == pair.KindWeb {
		return nil
	}
	return s.checkFeature(ctx, features.ExtensionPairing)
}

// connectOff shows SCR-PAIR-CONNECT's message while pairing is off, and
// reports whether it answered. It answers 200: Chrome's sign-in window
// (launchWebAuthFlow) drops any 4xx/5xx page.
func (s *Server) connectOff(w http.ResponseWriter, r *http.Request, redirect string) bool {
	err := s.pairingOff(r.Context(), redirect)
	if err == nil {
		return false
	}
	if !errors.As(err, new(*features.Error)) {
		s.fail(w, r, input{}, err, "", pageData{})
		return true
	}
	var v pairView
	if target, err := s.pair.Target(redirect); err == nil {
		v.Deny = template.URL(pair.WithQuery(target, "error", "denied"))
	}
	s.render(w, r, http.StatusOK, "pairoff", pageData{Pair: &v})
	return true
}
