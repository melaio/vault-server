// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"net/http"
	"strings"
)

// What an allowed cross-origin client may send (SH1 NFR).
const (
	corsHeaders = "Authorization, Content-Type, If-Match, If-None-Match"
	corsMethods = "GET, POST, PUT, PATCH, DELETE"
)

// cors answers the API's CORS for the origins in CORS_ORIGINS: a web vault or
// another client on a different origin calls /api with a Bearer token. A
// session cookie is same-origin only, so credentials are never allowed.
func cors(origins []string, next http.Handler) http.Handler {
	allow := make(map[string]struct{}, len(origins))
	for _, o := range origins {
		allow[o] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.ToLower(r.Header.Get("Origin"))
		_, ok := allow[origin]
		if !ok || (r.URL.Path != "/api" && !strings.HasPrefix(r.URL.Path, "/api/")) {
			next.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", origin)
		h.Add("Vary", "Origin")
		h.Set("Access-Control-Allow-Headers", corsHeaders)
		h.Set("Access-Control-Allow-Methods", corsMethods)
		h.Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
