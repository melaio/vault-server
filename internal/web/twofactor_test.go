// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"net/url"
	"regexp"
	"strconv"
	"testing"

	"rsc.io/qr"

	"github.com/melaio/vault-server/internal/auth"
)

// US-P122.3.1 AC1: the page's SVG draws the QR code of the otpauth address,
// module by module, inside its white border.
func TestTwoFactorQR(t *testing.T) {
	const email, secret = "someone@example.com", "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	uri := auth.TwoFactorURI(email, secret)
	u, err := url.Parse(uri)
	must(t, err)
	q := u.Query()
	if u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/Melaio Vault:"+email || q.Get("secret") != secret ||
		q.Get("issuer") != "Melaio Vault" || q.Get("algorithm") != "SHA1" || q.Get("digits") != "6" || q.Get("period") != "30" {
		t.Fatalf("uri = %s", uri)
	}

	var v twoFactorView
	must(t, v.setup(email, secret))
	if v.Secret != secret || v.Key != "GEZD GNBV GY3T QOJQ GEZD GNBV GY3T QOJQ" {
		t.Errorf("key = %q, %q", v.Secret, v.Key)
	}
	black := map[[2]int]bool{}
	for _, m := range regexp.MustCompile(`M(\d+) (\d+)h(\d+)v1h-\d+z`).FindAllStringSubmatch(v.QRPath, -1) {
		x, _ := strconv.Atoi(m[1])
		y, _ := strconv.Atoi(m[2])
		n, _ := strconv.Atoi(m[3])
		for i := range n {
			black[[2]int{x + i, y}] = true
		}
	}
	c, err := qr.Encode(uri, qr.M)
	must(t, err)
	if v.QRSize != c.Size+8 {
		t.Fatalf("size = %d, want %d", v.QRSize, c.Size+8)
	}
	for y := range v.QRSize {
		for x := range v.QRSize {
			if black[[2]int{x, y}] != c.Black(x-4, y-4) {
				t.Fatalf("module %d,%d differs", x, y)
			}
		}
	}
}
