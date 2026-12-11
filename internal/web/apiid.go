// SPDX-License-Identifier: AGPL-3.0-only

package web

import "net/http"

// withAPIID answers each request of an endpoint with its X-Api-Id header in a
// dev build (go build -tags dev). A release build sends no header.
func withAPIID(id string, h http.Handler) http.Handler {
	if !devBuild {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Api-Id", id)
		h.ServeHTTP(w, r)
	})
}
