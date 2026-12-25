// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"rsc.io/qr"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/pair"
)

var errBadStep = errors.New("step must be setup, enable, disable or backup-codes")

// twoFactorView is what SCR-AUTH-TWO-FACTOR shows.
type twoFactorView struct {
	On bool
	// Secret is the key of a setup waiting for its first code; Key is the same
	// in groups of four, to type by hand. QRPath draws its QR code, in a square
	// of QRSize.
	Secret, Key string
	QRPath      string
	QRSize      int
	// Codes are new backup codes, shown this once.
	Codes []string
}

// qrQuiet is the white border a QR code needs, in modules.
const qrQuiet = 4

// setup makes v show the key and the QR code of secret. The code is an SVG
// path in the page: the CSP allows no data: image.
func (v *twoFactorView) setup(email, secret string) error {
	c, err := qr.Encode(auth.TwoFactorURI(email, secret), qr.M)
	if err != nil {
		return err
	}
	var b strings.Builder
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			start := x
			for c.Black(x, y) {
				x++
			}
			if n := x - start; n > 0 {
				fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", start+qrQuiet, y+qrQuiet, n, n)
			}
		}
	}
	v.Secret, v.Key = secret, pair.Group(secret)
	v.QRPath, v.QRSize = b.String(), c.Size+2*qrQuiet
	return nil
}

// twoFactorData is SCR-AUTH-TWO-FACTOR as the account stands.
func (s *Server) twoFactorData(r *http.Request, u *auth.User) (pageData, error) {
	d := pageData{User: u, TwoFactor: &twoFactorView{}}
	var err error
	if d.HasPassword, err = s.auth.HasPassword(r.Context(), u.ID); err != nil {
		return d, err
	}
	d.TwoFactor.On, err = s.auth.TwoFactorOn(r.Context(), u.ID)
	return d, err
}

// twoFactorPage shows SCR-AUTH-TWO-FACTOR: turn two-step verification on or
// off, or make new backup codes (US-P122.3.1).
func (s *Server) twoFactorPage(w http.ResponseWriter, r *http.Request) {
	sess, err := s.session(w, r)
	if err != nil {
		s.toSignIn(w, r, "/auth/two-factor", err)
		return
	}
	d, err := s.twoFactorData(r, &sess.User)
	if err != nil {
		s.fail(w, r, input{}, err, "", pageData{})
		return
	}
	s.render(w, r, http.StatusOK, "twofactor", d)
}

// changeTwoFactor takes one step of SCR-AUTH-TWO-FACTOR (API-AUTH-TWO-FACTOR):
// setup, enable, disable or backup-codes. All but enable ask for the password;
// enable asks for the key that only the password step shows.
func (s *Server) changeTwoFactor(w http.ResponseWriter, r *http.Request) {
	in, ok := readOrFail(w, r)
	if !ok {
		return
	}
	if !s.fromThisSite(r) {
		s.fail(w, r, in, errOtherSite, "", pageData{})
		return
	}
	sess, err := s.session(w, r)
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	u := sess.User
	d, err := s.twoFactorData(r, &u)
	if err != nil {
		s.fail(w, r, in, err, "", pageData{})
		return
	}
	var done string // what the log says changed
	var answer any = map[string]bool{"ok": true}
	switch step := in.get("step"); step {
	case "setup":
		var secret string
		if secret, err = s.auth.BeginTwoFactor(r.Context(), u.ID, in.get("password")); err == nil {
			answer = map[string]string{"secret": secret, "uri": auth.TwoFactorURI(u.Email, secret)}
			err = d.TwoFactor.setup(u.Email, secret)
		}
	case "enable":
		secret := in.get("secret")
		d.TwoFactor.Codes, err = s.auth.EnableTwoFactor(r.Context(), u.ID, secret, in.get("code"))
		if errors.Is(err, auth.ErrBadCode) && !in.json {
			// The secret sent was the setup's: show it again for another try.
			if qrErr := d.TwoFactor.setup(u.Email, secret); qrErr != nil {
				err = qrErr
			}
		}
		if err == nil {
			done, d.TwoFactor.On = "two-step verification on", true
			d.Notice = "Two-step verification is on."
			answer = map[string][]string{"backupCodes": d.TwoFactor.Codes}
		}
	case "disable":
		if err = s.auth.DisableTwoFactor(r.Context(), u.ID, in.get("password")); err == nil {
			done, d.TwoFactor.On = "two-step verification off", false
			d.Notice = "Two-step verification is off."
		}
	case "backup-codes":
		if d.TwoFactor.Codes, err = s.auth.NewBackupCodes(r.Context(), u.ID, in.get("password")); err == nil {
			done = "new backup codes"
			d.Notice = "You have new backup codes. The old ones no longer work."
			answer = map[string][]string{"backupCodes": d.TwoFactor.Codes}
		}
	default:
		err = errBadStep
	}
	if err != nil {
		s.fail(w, r, in, err, "twofactor", d)
		return
	}
	if done != "" {
		s.log.Info(done, "user_id", u.ID, "ip", s.cfg.ClientIP(r))
	}
	if in.json {
		writeJSON(w, http.StatusOK, answer)
		return
	}
	s.render(w, r, http.StatusOK, "twofactor", d)
}
