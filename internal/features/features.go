// SPDX-License-Identifier: AGPL-3.0-only

// Package features holds the server's feature toggles (API-ADMIN-FEATURES-GET):
// an admin turns each on or off in the console. They live in server_meta, as
// the team creation policy does, so an upgrade needs no migration. Until an
// admin saves, the FEATURE_* settings apply, and those default to on.
package features

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/melaio/vault-server/internal/store"
)

// The features, by their name in JSON.
const (
	SSHSync          = "sshSync"
	DBSync           = "dbSync"
	Teams            = "teams"
	ShareLinks       = "shareLinks"
	ExtensionPairing = "extensionPairing"

	metaKey = "features"
)

// CodeDisabled is the `code` of a refusal because a feature is off.
const CodeDisabled = "feature_disabled"

// Flags says which features are on.
type Flags struct {
	SSHSync          bool `json:"sshSync"`
	DBSync           bool `json:"dbSync"`
	Teams            bool `json:"teams"`
	ShareLinks       bool `json:"shareLinks"`
	ExtensionPairing bool `json:"extensionPairing"`
}

// Defaults is every feature on.
func Defaults() Flags {
	return Flags{SSHSync: true, DBSync: true, Teams: true, ShareLinks: true, ExtensionPairing: true}
}

// Error is a refusal; Msg is the message clients get. Feature is the feature
// that is off, "" for a request that isn't valid.
type Error struct {
	Status       int
	Msg, Feature string
}

func (e *Error) Error() string { return e.Msg }

func refuse(status int, msg string) error { return &Error{Status: status, Msg: msg} }

// offMsg is what a client gets when a feature is off.
var offMsg = map[string]string{
	SSHSync:          "SSH sync is turned off on this server",
	DBSync:           "database sync is turned off on this server",
	Teams:            "teams are turned off on this server",
	ShareLinks:       "share links are turned off on this server",
	ExtensionPairing: "connecting a new browser extension is turned off on this server",
}

// field is the flag of the feature name, nil when there is no such feature.
func (f *Flags) field(name string) *bool {
	switch name {
	case SSHSync:
		return &f.SSHSync
	case DBSync:
		return &f.DBSync
	case Teams:
		return &f.Teams
	case ShareLinks:
		return &f.ShareLinks
	case ExtensionPairing:
		return &f.ExtensionPairing
	}
	return nil
}

// Check is nil when the feature name is on, a 403 Error when it is off.
func (f Flags) Check(name string) error {
	if on := f.field(name); on == nil || *on {
		return nil
	}
	return &Error{Status: 403, Msg: offMsg[name], Feature: name}
}

// CheckKind is Check for the feature that syncs entries of kind; a kind no
// feature controls is always fine.
func (f Flags) CheckKind(kind string) error {
	switch kind {
	case "ssh", "key", "snippet":
		return f.Check(SSHSync)
	case "db", "broker": // db holds S3 storage too
		return f.Check(DBSync)
	}
	return nil
}

// Of reads the flags: what an admin saved, or def (the FEATURE_* settings)
// when nobody has. A feature the saved value doesn't name takes def's.
func Of(ctx context.Context, st *store.Store, def Flags) (Flags, error) {
	var raw string
	err := st.DB.QueryRowContext(ctx, st.Rebind(`SELECT value FROM server_meta WHERE key = ?`), metaKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return Flags{}, err
	}
	f := def
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		return Flags{}, err
	}
	return f, nil
}

// Set changes the features patch names, keeps the others as they are now, and
// saves them all: from then on the saved value wins over def. 400 for a
// feature that doesn't exist or a value that isn't true or false. An empty
// patch saves nothing.
func Set(ctx context.Context, st *store.Store, def Flags, patch map[string]any) (Flags, error) {
	f, err := Of(ctx, st, def)
	if err != nil {
		return Flags{}, err
	}
	for name, v := range patch {
		flag := f.field(name)
		if flag == nil {
			return Flags{}, refuse(400, "unknown feature: "+name)
		}
		on, ok := v.(bool)
		if !ok {
			return Flags{}, refuse(400, name+" must be true or false")
		}
		*flag = on
	}
	if len(patch) == 0 {
		return f, nil
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return Flags{}, err
	}
	if _, err := st.DB.ExecContext(ctx, st.Rebind(`INSERT INTO server_meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`), metaKey, string(raw)); err != nil {
		return Flags{}, err
	}
	return f, nil
}
