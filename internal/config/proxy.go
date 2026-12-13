// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"net/http"
	"net/netip"
	"strings"
)

// trusted reports whether a is one of the TRUST_PROXY proxies.
func (c *Config) trusted(a netip.Addr) bool {
	a = a.Unmap()
	for _, p := range c.TrustProxy {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// peer is the address of the TCP peer of r.
func peer(r *http.Request) (netip.Addr, bool) {
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		return ap.Addr().Unmap(), true
	}
	if a, err := netip.ParseAddr(r.RemoteAddr); err == nil {
		return a.Unmap(), true
	}
	return netip.Addr{}, false
}

// ClientIP returns the IP of the client that sent r; this is the IP written to
// sessions and the audit log and used by rate limits. X-Forwarded-For counts
// only when the TCP peer is a TRUST_PROXY proxy: then the list is read from the
// right, past every trusted proxy, and the first other address is the client.
// A proxy that sends only X-Real-IP is understood too. Otherwise the headers
// are ignored and the peer is the client.
func (c *Config) ClientIP(r *http.Request) string {
	p, ok := peer(r)
	if !ok {
		return ""
	}
	if !c.trusted(p) {
		return p.String()
	}
	client := p
	seen := false
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		client, seen = a.Unmap(), true
		if !c.trusted(client) {
			break
		}
	}
	// Some proxies send X-Real-IP only.
	if !seen {
		if a, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP"))); err == nil {
			client = a.Unmap()
		}
	}
	return client.String()
}

// Scheme returns "https" or "http": the scheme the client used. X-Forwarded-Proto
// counts only when the TCP peer is a TRUST_PROXY proxy.
func (c *Config) Scheme(r *http.Request) string {
	if p, ok := peer(r); ok && c.trusted(p) {
		switch strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))) {
		case "https":
			return "https"
		case "http":
			return "http"
		}
	}
	if r.TLS != nil {
		return "https"
	}
	return "http"
}
