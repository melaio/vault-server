// SPDX-License-Identifier: AGPL-3.0-only

// The screens Go renders (US-SH1.2.1), with html/template and no script:
//
//	SCR-AUTH-SETUP     GET /setup          create the first admin
//	SCR-AUTH-SIGNIN    GET /auth/sign-in   sign in with email and password
//	SCR-AUTH-SIGNUP    GET /auth/sign-up   create an account from an invite link
//	SCR-AUTH-PASSWORD  GET /auth/password  change the password, sign out
//	SCR-ADMIN-USERS    GET /admin/users    accounts, invite links, lock
//	SCR-ADMIN-LICENSE  GET /admin/license  plan, seats, license key (US-SH2.1.2)
//	SCR-PAIR-CONNECT   GET /extension/connect  pair a browser (US-SH1.3.1)
//
// A dev build puts data-screen-id and a corner badge with the SCR-… ID on
// each; a release build doesn't.

package web

import (
	"bytes"
	"html/template"
	"net/http"

	"github.com/melaio/vault-server/internal/auth"
)

// pageData is what every page template reads.
type pageData struct {
	Title, ScreenID, Base     string
	Dev                       bool
	Error, Notice             string
	Email, Name, Next, Invite string
	EmailFixed, OpenSignup    bool
	Closed, Denied            bool
	HasPassword               bool

	User                    *auth.User
	Users                   []auth.UserRow
	InviteLink, InviteEmail string

	// Pair is the browser SCR-PAIR-CONNECT asks about.
	Pair *pairView

	// License is what SCR-ADMIN-LICENSE shows.
	License *licensePage
}

type page struct {
	id, title string
	tmpl      *template.Template
}

func newPage(id, title, body string) page {
	t := template.Must(template.Must(template.New("layout").Parse(layoutHTML)).New("body").Parse(body))
	return page{id: id, title: title, tmpl: t}
}

var pages = map[string]page{
	"setup":    newPage("SCR-AUTH-SETUP", "Set up this server", setupHTML),
	"signin":   newPage("SCR-AUTH-SIGNIN", "Sign in", signInHTML),
	"signup":   newPage("SCR-AUTH-SIGNUP", "Create your account", signUpHTML),
	"password": newPage("SCR-AUTH-PASSWORD", "Your password", passwordHTML),
	"users":    newPage("SCR-ADMIN-USERS", "Accounts", usersHTML),
	"license":  newPage("SCR-ADMIN-LICENSE", "License", licenseHTML),
	"connect":  newPage("SCR-PAIR-CONNECT", "Connect a browser", connectHTML),
}

// render answers the page name with status.
func (s *Server) render(w http.ResponseWriter, status int, name string, d pageData) {
	p := pages[name]
	d.Title, d.ScreenID, d.Dev, d.Base = p.title, p.id, devBuild, s.cfg.URL("")
	var buf bytes.Buffer
	if err := p.tmpl.ExecuteTemplate(&buf, "layout", d); err != nil {
		s.log.Error("render page", "page", name, "err", err)
		writeError(w, http.StatusInternalServerError, "something went wrong")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

const layoutHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · Melaio Vault</title>
</head>
<body>
<main{{if .Dev}} data-screen-id="{{.ScreenID}}"{{end}}>
<h1>{{.Title}}</h1>
{{if .Error}}<p role="alert" id="error">{{.Error}}</p>{{end}}
{{if .Notice}}<p role="status" id="notice">{{.Notice}}</p>{{end}}
{{template "body" .}}
</main>
{{if .Dev}}<small id="screen-id">{{.ScreenID}}</small>{{end}}
</body>
</html>
`

// SCR-AUTH-SETUP
const setupHTML = `<p>This server has no account yet. Create its first admin with the setup token from the server's log.</p>
<form method="post" action="{{.Base}}/setup">
<p><label for="token">Setup token</label><br><input id="token" name="token" required autocomplete="off" spellcheck="false"></p>
<p><label for="email">Email</label><br><input id="email" type="email" name="email" value="{{.Email}}" required autocomplete="username"></p>
<p><label for="name">Name</label><br><input id="name" name="name" value="{{.Name}}" maxlength="80" autocomplete="name"></p>
<p><label for="password">Password (at least 12 characters)</label><br><input id="password" type="password" name="password" minlength="12" required autocomplete="new-password"></p>
<p><button type="submit">Create the admin</button></p>
</form>
`

// SCR-AUTH-SIGNIN
const signInHTML = `<form method="post" action="{{.Base}}/auth/sign-in">
<input type="hidden" name="next" value="{{.Next}}">
<p><label for="email">Email</label><br><input id="email" type="email" name="email" value="{{.Email}}" required autocomplete="username"></p>
<p><label for="password">Password</label><br><input id="password" type="password" name="password" required autocomplete="current-password"></p>
<p><button type="submit">Sign in</button></p>
</form>
{{if .OpenSignup}}<p><a href="{{.Base}}/auth/sign-up">Create an account</a></p>{{end}}
`

// SCR-AUTH-SIGNUP
const signUpHTML = `{{if .Closed}}<p>Ask the admin of this server for a new invite link.</p>{{else}}
<form method="post" action="{{.Base}}/auth/sign-up">
{{if .EmailFixed}}<input type="hidden" name="invite" value="{{.Invite}}"><input type="hidden" name="email" value="{{.Email}}">
{{if .Email}}<p>You're invited as <strong>{{.Email}}</strong>.</p>{{end}}
{{else}}<p><label for="email">Email</label><br><input id="email" type="email" name="email" value="{{.Email}}" required autocomplete="username"></p>
{{end}}<p><label for="name">Name</label><br><input id="name" name="name" value="{{.Name}}" maxlength="80" autocomplete="name"></p>
<p><label for="password">Password (at least 12 characters)</label><br><input id="password" type="password" name="password" minlength="12" required autocomplete="new-password"></p>
<p><button type="submit">Create the account</button></p>
</form>{{end}}
<p><a href="{{.Base}}/auth/sign-in">I already have an account</a></p>
`

// SCR-AUTH-PASSWORD. An account without a Melaio password creates it here,
// without a current one (US-P116.1.3).
const passwordHTML = `<p>Signed in as {{.User.Email}}.</p>
{{if .HasPassword}}<form method="post" action="{{.Base}}/auth/password">
<input type="hidden" name="next" value="{{.Next}}">
<p><label for="current">Current password</label><br><input id="current" type="password" name="current" required autocomplete="current-password"></p>
<p><label for="password">New password (at least 12 characters)</label><br><input id="password" type="password" name="password" minlength="12" required autocomplete="new-password"></p>
<p><button type="submit">Change the password</button></p>
</form>{{else}}
<p>This account has no Melaio password yet. Create one to open the vault with it: it is your Melaio sign-in password, not the vault's master password, and Melaio never stores it in your vault.</p>
<form method="post" action="{{.Base}}/auth/password">
<input type="hidden" name="next" value="{{.Next}}">
<p><label for="password">New password (at least 12 characters)</label><br><input id="password" type="password" name="password" minlength="12" required autocomplete="new-password"></p>
<p><button type="submit">Create the password</button></p>
</form>{{end}}
<form method="post" action="{{.Base}}/api/auth/sign-out"><p><button type="submit">Sign out</button></p></form>
`

// SCR-ADMIN-USERS
const usersHTML = `{{if not .Denied}}
<h2>Invite someone</h2>
{{if .InviteLink}}<p>Send this link to {{.InviteEmail}}. It works once, for 7 days.</p>
<p><input id="invite-link" name="invite-link" readonly size="80" value="{{.InviteLink}}" aria-label="Invite link"></p>{{end}}
<form method="post" action="{{.Base}}/admin/invites">
<p><label for="email">Email</label><br><input id="email" type="email" name="email" value="{{.Email}}" required></p>
<p><button type="submit">Create an invite link</button></p>
</form>
<h2>Accounts</h2>
<table>
<thead><tr><th scope="col">Email</th><th scope="col">Name</th><th scope="col">Role</th><th scope="col">Created</th><th scope="col">State</th><th scope="col"><span hidden>Action</span></th></tr></thead>
<tbody>
{{range .Users}}<tr><td>{{.Email}}</td><td>{{.Name}}</td><td>{{if eq .Role "root"}}admin{{else}}member{{end}}</td><td>{{.CreatedAt}}</td><td>{{if .Locked}}locked{{else}}active{{end}}</td>
<td>{{if ne .ID $.User.ID}}<form method="post" action="{{$.Base}}/admin/users/{{.ID}}/{{if .Locked}}unlock{{else}}lock{{end}}"><button type="submit">{{if .Locked}}Unlock{{else}}Lock{{end}}</button></form>{{end}}</td></tr>
{{end}}</tbody>
</table>
{{end}}
{{if not .Denied}}<p><a href="{{.Base}}/admin/license">License and seats</a></p>{{end}}
<p><a href="{{.Base}}/auth/password">Change your password</a></p>
<form method="post" action="{{.Base}}/api/auth/sign-out"><p><button type="submit">Sign out</button></p></form>
`

// SCR-PAIR-CONNECT; Allow calls API-PAIR-APPROVE. Deny goes straight back to
// the redirect with error=denied. A browser pairs only with a Melaio
// password (US-P116.1.3): an account with none creates one first.
const connectHTML = `<p>Melaio Vault wants to become a device of {{.User.Email}}.</p>
<dl>
<dt>Browser</dt><dd id="device-name">{{.Pair.Name}}</dd>
<dt>Fingerprint</dt><dd><code id="fingerprint">{{.Pair.Grouped}}</code></dd>
</dl>
{{if .Pair.Problem}}<p role="alert" id="problem">{{.Pair.Problem}}</p>{{else}}
{{if .Pair.Error}}<p role="alert" id="error">{{.Pair.Error}}</p>{{end}}
<p>Check that the browser shows the same fingerprint. After you allow it, the browser has its own key; it reads no entry until it gets the vault key.</p>
{{if not .Pair.HasPassword}}
<form method="post" action="{{.Base}}/auth/password">
<input type="hidden" name="next" value="{{.Pair.Next}}">
<p>This account has no Melaio password: create one first. It is your Melaio sign-in password, not the vault's master password, and Melaio never stores it in your vault.</p>
<p><label for="password">New Melaio password (at least 12 characters)</label><br><input id="password" type="password" name="password" minlength="12" required autocomplete="new-password"></p>
<p><button type="submit" id="create">Create the password</button> <a id="deny" role="button" href="{{.Pair.Deny}}">Deny</a></p>
</form>{{else}}
<form method="post" action="{{.Base}}/extension/connect/approve">
<input type="hidden" name="challenge" value="{{.Pair.Challenge}}">
<input type="hidden" name="redirect" value="{{.Pair.Redirect}}">
<input type="hidden" name="name" value="{{.Pair.Name}}">
<input type="hidden" name="publicKey" value="{{.Pair.PublicKey}}">
<input type="hidden" name="fingerprint" value="{{.Pair.Fingerprint}}">
<p><label for="password">Melaio password</label><br><input id="password" type="password" name="password" required autocomplete="current-password"><br><small>Your Melaio sign-in password, not your vault's master password. Melaio never stores it in your vault.</small></p>
<p><button type="submit" id="allow">Allow</button> <a id="deny" role="button" href="{{.Pair.Deny}}">Deny</a></p>
</form>{{end}}{{end}}
<p>Not you? <a href="{{.Base}}/auth/password">Open your account</a>.</p>
`

// SCR-ADMIN-LICENSE; its forms call API-ADMIN-LICENSE-FORM.
const licenseHTML = `{{if not .Denied}}{{with .License}}
<dl>
<dt>Plan</dt><dd id="plan">{{.Plan}}</dd>
<dt>Users</dt><dd id="seats">{{.Used}} / {{.Seats}}</dd>
{{if .Customer}}<dt>Customer</dt><dd id="customer">{{.Customer}}</dd>{{end}}
{{if .LicenseID}}<dt>License ID</dt><dd><code id="license-id">{{.LicenseID}}</code></dd>{{end}}
{{if .Expires}}<dt>Expires</dt><dd id="expires">{{.Expires}}</dd>{{end}}
</dl>
{{if .Warning}}<p id="warning"><strong>{{.Warning}}</strong></p>{{end}}
{{if .FromEnv}}<p>The key comes from the LICENSE_KEY setting: change it there.</p>{{else}}
<form method="post" action="{{$.Base}}/admin/license">
<p><label for="key">License key</label><br><textarea id="key" name="key" rows="4" cols="80" required spellcheck="false" autocomplete="off"></textarea></p>
<p><button type="submit">Save the key</button></p>
</form>
{{if eq .Source "admin"}}<form method="post" action="{{$.Base}}/admin/license"><input type="hidden" name="action" value="remove"><p><button type="submit">Remove the key</button></p></form>{{end}}
{{end}}{{end}}{{end}}
<p><a href="{{.Base}}/admin/users">Accounts</a></p>
`
