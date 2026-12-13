// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/melaio/vault-server/internal/pair"
)

// US-SH1.3.2: approving, denying and revoking browsers, and the recovery key.

// maxKeysBody bounds an approval: 64 wrapped keys of up to 8192 characters.
const maxKeysBody = 1 << 20

var (
	errBadRequest    error = &pair.Error{Status: http.StatusBadRequest, Msg: "that request isn't valid"}
	errBadRecovery   error = &pair.Error{Status: http.StatusBadRequest, Msg: "that recovery key isn't valid"}
	errBrowserList   error = &pair.Error{Status: http.StatusForbidden, Msg: "a browser can't list devices"}
	errBrowserRevoke error = &pair.Error{Status: http.StatusForbidden, Msg: "use /api/extension/devices from a browser"}
)

func readJSONBody(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	return json.NewDecoder(r.Body).Decode(v)
}

func (s *Server) failJSON(w http.ResponseWriter, r *http.Request, err error) {
	s.fail(w, r, input{json: true}, err, "", pageData{})
}

// appCaller is the caller of /api/vault/devices*: the app's session; a
// device token gets onDevice.
func (s *Server) appCaller(w http.ResponseWriter, r *http.Request, onDevice error) (*pair.Caller, bool) {
	c, err := s.caller(w, r)
	if err == nil && c.DeviceID != "" {
		err = onDevice
	}
	if err != nil {
		s.failJSON(w, r, err)
		return nil, false
	}
	return c, true
}

// anyCaller is a device token or a session; 401 without either.
func (s *Server) anyCaller(w http.ResponseWriter, r *http.Request) (*pair.Caller, bool) {
	w.Header().Set("Cache-Control", "no-store")
	c, err := s.caller(w, r)
	if err != nil {
		s.failJSON(w, r, err)
		return nil, false
	}
	return c, true
}

// vaultDevices lists the account's browsers for the app (API-VAULT-DEVICES, AC1).
func (s *Server) vaultDevices(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	c, ok := s.appCaller(w, r, errBrowserList)
	if !ok {
		return
	}
	list, err := s.pair.Devices(r.Context(), c.UserID)
	if err != nil {
		s.failJSON(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// vaultDeviceRevoke revokes a browser from the app (API-VAULT-DEVICE-REVOKE, AC1).
func (s *Server) vaultDeviceRevoke(w http.ResponseWriter, r *http.Request) {
	c, ok := s.appCaller(w, r, errBrowserRevoke)
	if !ok {
		return
	}
	if err := s.pair.Revoke(r.Context(), c.UserID, r.PathValue("id"), s.cfg.ClientIP(r)); err != nil {
		s.failJSON(w, r, err)
		return
	}
	s.log.Info("browser revoked", "user_id", c.UserID, "device_id", r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// extensionPending lists the browsers waiting for approval (API-EXT-PENDING, AC2).
func (s *Server) extensionPending(w http.ResponseWriter, r *http.Request) {
	c, ok := s.anyCaller(w, r)
	if !ok {
		return
	}
	// P117 (US-P117.1.1): ?all=1 names every browser of the account, metadata
	// only; without it the answer stays the waiting list older extensions know.
	if r.URL.Query().Get("all") == "1" {
		browsers, err := s.pair.Browsers(r.Context(), c)
		if err != nil {
			s.failJSON(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, browsers)
		return
	}
	list, err := s.pair.Pending(r.Context(), c)
	if err != nil {
		s.failJSON(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": list})
}

// extensionApprove approves a waiting browser from an approved one
// (API-EXT-DEVICE-APPROVE, AC3).
func (s *Server) extensionApprove(w http.ResponseWriter, r *http.Request) {
	c, ok := s.anyCaller(w, r)
	if !ok {
		return
	}
	var body struct {
		Keys []pair.Wrap `json:"keys"`
	}
	if err := readJSONBody(w, r, maxKeysBody, &body); err != nil || !pair.ValidWraps(body.Keys) {
		s.failJSON(w, r, errBadRequest)
		return
	}
	id := r.PathValue("id")
	if err := s.pair.Approve(r.Context(), c, id, body.Keys, s.cfg.ClientIP(r)); err != nil {
		s.failJSON(w, r, err)
		return
	}
	s.log.Info("browser approved", "user_id", c.UserID, "device_id", id, "by_device", c.DeviceID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deviceId": id})
}

// extensionDeviceDelete denies another browser still waiting, or revokes the
// caller's own (API-EXT-DEVICE-DENY, AC4). The app may revoke any of its own.
func (s *Server) extensionDeviceDelete(w http.ResponseWriter, r *http.Request) {
	c, ok := s.anyCaller(w, r)
	if !ok {
		return
	}
	id, ip := r.PathValue("id"), s.cfg.ClientIP(r)
	var err error
	if c.DeviceID != "" && c.DeviceID != id {
		err = s.pair.Deny(r.Context(), c, id, ip)
	} else {
		err = s.pair.Revoke(r.Context(), c.UserID, id, ip)
	}
	if err != nil {
		s.failJSON(w, r, err)
		return
	}
	s.log.Info("browser denied or revoked", "user_id", c.UserID, "device_id", id, "by_device", c.DeviceID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// vaultRecovery answers when the recovery key was made (API-VAULT-RECOVERY-GET, AC5).
func (s *Server) vaultRecovery(w http.ResponseWriter, r *http.Request) {
	c, ok := s.anyCaller(w, r)
	if !ok {
		return
	}
	rec, err := s.pair.RecoveryOf(r.Context(), c.UserID)
	if err != nil {
		s.failJSON(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery": rec})
}

// vaultRecoveryPut replaces the recovery key (API-VAULT-RECOVERY-PUT, AC5).
func (s *Server) vaultRecoveryPut(w http.ResponseWriter, r *http.Request) {
	c, ok := s.anyCaller(w, r)
	if !ok {
		return
	}
	var body struct {
		Verifier   string `json:"verifier"`
		Blob       string `json:"blob"`
		KeyVersion int    `json:"keyVersion"`
	}
	if err := readJSONBody(w, r, maxBody, &body); err != nil || !pair.ValidVerifier(body.Verifier) ||
		!pair.ValidBlob(body.Blob) || !pair.ValidKeyVersion(body.KeyVersion) {
		s.failJSON(w, r, errBadRecovery)
		return
	}
	at, err := s.pair.SetRecovery(r.Context(), c, body.Verifier, body.Blob, body.KeyVersion, s.cfg.ClientIP(r))
	if err != nil {
		s.failJSON(w, r, err)
		return
	}
	s.log.Info("recovery key replaced", "user_id", c.UserID, "by_device", c.DeviceID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "createdAt": at})
}

// extensionRecover opens the personal vault on a browser with the recovery
// key (API-EXT-RECOVER, AC6). No mail is sent: this server has no SMTP yet,
// and the audit and API-EXT-ME's recovered tell the account's other browsers.
func (s *Server) extensionRecover(w http.ResponseWriter, r *http.Request) {
	c, ok := s.anyCaller(w, r)
	if !ok {
		return
	}
	var body struct {
		Verifier   string  `json:"verifier"`
		KeyVersion *int    `json:"keyVersion"`
		WrappedKey *string `json:"wrappedKey"`
	}
	if err := readJSONBody(w, r, maxBody, &body); err != nil || !pair.ValidVerifier(body.Verifier) ||
		(body.KeyVersion != nil && !pair.ValidKeyVersion(*body.KeyVersion)) ||
		(body.WrappedKey != nil && (*body.WrappedKey == "" || len(*body.WrappedKey) > 8192)) {
		s.failJSON(w, r, errBadRequest)
		return
	}
	ip := s.cfg.ClientIP(r)
	res, err := s.pair.Recover(r.Context(), c, pair.RecoverOpts{Verifier: body.Verifier, KeyVersion: body.KeyVersion, WrappedKey: body.WrappedKey, IP: ip})
	if err != nil {
		if errStatus(err) == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", strconv.Itoa(int(pair.RecoverWindow.Seconds())))
		}
		s.failJSON(w, r, err)
		return
	}
	if res.OK {
		s.log.Warn("vault opened with the recovery key", "user_id", c.UserID, "device_id", c.DeviceID, "ip", ip)
	}
	writeJSON(w, http.StatusOK, res)
}
