// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"net/http"
	"strings"

	"github.com/melaio/vault-server/internal/pair"
)

// pageCSP is the Content-Security-Policy of every response: the web vault and
// the pages Go renders need nothing else, and JSON needs even less. It also
// forbids framing on every response (US-SH1.1.1 AC8).
const pageCSP = "default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// securityHeaders sets the headers every response carries. hsts is true when
// PUBLIC_URL is https.
func securityHeaders(hsts bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", pageCSP)
		if hsts {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// AllowFormAction lets the page being answered post its form to one more
// origin, besides its own: /extension/connect* sends the user back to the
// request's valid redirect origin (US-SH1.3.1 AC2). origin must already be
// validated; anything that is not a bare scheme://host[:port] is ignored.
func AllowFormAction(w http.ResponseWriter, origin string) {
	if origin == "" || strings.ContainsAny(origin, " ;,'\"\t\r\n") ||
		!(strings.HasPrefix(origin, "https://") || strings.HasPrefix(origin, "http://") ||
			strings.HasPrefix(origin, "chrome-extension://") ||
			origin == pair.MobileScheme+"://"+pair.MobileHost) ||
		strings.Count(origin, "/") != 2 {
		return
	}
	w.Header().Set("Content-Security-Policy",
		strings.Replace(pageCSP, "form-action 'self'", "form-action 'self' "+origin, 1))
}
