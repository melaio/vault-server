// SPDX-License-Identifier: AGPL-3.0-only

// The screens Go renders (US-SH1.2.1), with html/template. Their scripts are
// /password-eye.js, a show/hide button on password fields, and, on a sign-up
// waiting for an admin, /signup-wait.js, which polls API-AUTH-SIGNUP-STATUS;
// they work without them:
//
//	SCR-AUTH-SETUP     GET /setup          create the first admin
//	SCR-AUTH-SIGNIN    GET /auth/sign-in   sign in with email and password
//	SCR-AUTH-SIGNIN-CODE  POST /auth/sign-in  the code of two-step verification, after the password
//	SCR-AUTH-SIGNUP    GET /auth/sign-up   create an account (invite link or SIGNUP_MODE)
//	SCR-AUTH-PASSWORD  GET /auth/password  change the password, sign out
//	SCR-AUTH-FORGOT    GET /auth/forgot    ask for a password reset link by email
//	SCR-AUTH-RESET     GET /auth/reset     set a new password from that link
//	SCR-AUTH-TWO-FACTOR  GET /auth/two-factor  two-step verification and backup codes
//	SCR-PAIR-CONNECT   GET /extension/connect  pair a browser (US-SH1.3.1)
//	SCR-AUTH-APP-SIGNIN  GET /app/sign-in  Allow the Melaio app, when another site sent the browser
//
// The admin's screens (SCR-ADMIN-USERS, SCR-ADMIN-LICENSE) live in the
// console under web/ (US-SH3.1.1, US-SH3.2.2).
//
// They link /base.css, the tokens and base styles the console uses too
// (US-SH3.1.1 AC4): web/public/base.css, served from the web vault's build on
// this origin.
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
	Title, ScreenID, Base           string
	Dev                             bool
	Error, Notice                   string
	Email, Name, Next, Invite, Team string
	EmailFixed, OpenSignup          bool
	Closed, Denied, Pending         bool
	HasPassword                     bool

	// Lead is the line under the title (SCR-AUTH-SIGNIN).
	Lead string

	// NoMail: the server has no SMTP_URL, so SCR-AUTH-FORGOT mails nothing.
	// Sent: it answered a request for a link.
	NoMail, Sent bool

	// ResetToken is the link SCR-AUTH-RESET sets the password with.
	ResetToken string

	// OrgName is ORG_NAME, shown under the app's title; Center puts the brand
	// and the title in the middle, as SCR-AUTH-SIGNIN does.
	OrgName string
	Center  bool

	// PendingID is the sign-up waiting for its email code (SCR-AUTH-VERIFY), or
	// the sign-in waiting for its code (SCR-AUTH-SIGNIN-CODE).
	PendingID string

	// WaitToken lets a sign-up waiting for an admin poll
	// API-AUTH-SIGNUP-STATUS (signupwait.go).
	WaitToken string

	User *auth.User

	// Pair is the browser SCR-PAIR-CONNECT asks about.
	Pair *pairView

	// TwoFactor is what SCR-AUTH-TWO-FACTOR shows (twofactor.go).
	TwoFactor *twoFactorView

	// AppPort and AppState are the app sign-in SCR-AUTH-APP-SIGNIN allows.
	AppPort  int
	AppState string
}

type page struct {
	id, title, lead string
	tmpl            *template.Template
}

func newPage(id, title, body string) page {
	t := template.Must(template.Must(template.New("layout").Parse(layoutHTML)).New("body").Parse(body))
	return page{id: id, title: title, tmpl: t}
}

// withLead gives the page a line under its title.
func (p page) withLead(lead string) page {
	p.lead = lead
	return p
}

// centered are the pages of the narrow sign-in card: the brand over the
// title, all in the middle.
var centered = map[string]bool{"signin": true, "forgot": true, "reset": true}

var pages = map[string]page{
	"setup":     newPage("SCR-AUTH-SETUP", "Set up this server", setupHTML),
	"signin":    newPage("SCR-AUTH-SIGNIN", "Sign in", signInHTML).withLead("Sign in to open your vault on this server."),
	"forgot":    newPage("SCR-AUTH-FORGOT", "Reset your password", forgotHTML),
	"reset":     newPage("SCR-AUTH-RESET", "Set a new password", resetHTML),
	"codestep":  newPage("SCR-AUTH-SIGNIN-CODE", "Enter your code", codeStepHTML),
	"signup":    newPage("SCR-AUTH-SIGNUP", "Create your account", signUpHTML),
	"password":  newPage("SCR-AUTH-PASSWORD", "Your password", passwordHTML),
	"connect":   newPage("SCR-PAIR-CONNECT", "Connect a browser", connectHTML),
	"verify":    newPage("SCR-AUTH-VERIFY", "Check your email", verifyHTML),
	"appsignin": newPage("SCR-AUTH-APP-SIGNIN", "Sign in the Melaio app", appSignInHTML),
	"twofactor": newPage("SCR-AUTH-TWO-FACTOR", "Two-step verification", twoFactorHTML),
}

// SCR-AUTH-APP-SIGNIN
const appSignInHTML = `<p>A page on another site opened this sign-in of the Melaio app on this computer, as <strong>{{.User.Email}}</strong>.</p>
<p>Allow it only if you just started signing in from the Melaio app.</p>
<form method="post" action="{{.Base}}/app/sign-in">
<input type="hidden" name="port" value="{{.AppPort}}">
<input type="hidden" name="state" value="{{.AppState}}">
<p><button type="submit" id="allow">Allow</button> <a href="{{.Base}}/">Cancel</a></p>
</form>
`

// render answers the page name with status.
func (s *Server) render(w http.ResponseWriter, status int, name string, d pageData) {
	p := pages[name]
	d.Title, d.ScreenID, d.Dev, d.Base = p.title, p.id, devBuild, s.cfg.URL("")
	d.OrgName, d.Center, d.Lead = s.cfg.OrgName, centered[name], p.lead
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
<link rel="icon" type="image/svg+xml" href="{{.Base}}/logo.svg">
<link rel="stylesheet" href="{{.Base}}/base.css">
<script src="{{.Base}}/password-eye.js" defer></script>
{{if .WaitToken}}<script src="{{.Base}}/signup-wait.js" defer></script>{{end}}
<title>{{.Title}} · Melaio Vault</title>
</head>
<body class="go-page">
<main class="screen{{if .Center}} centered{{end}}"{{if .Dev}} data-screen-id="{{.ScreenID}}"{{end}}>
<p class="brand"><img class="brand-logo" src="{{.Base}}/logo.svg" alt="" width="30" height="30"><span class="brand-text"><span>Melaio Vault</span>{{if .OrgName}}<span class="brand-org">{{.OrgName}}</span>{{end}}</span></p>
<h1>{{.Title}}</h1>
{{if .Lead}}<p class="lead">{{.Lead}}</p>{{end}}
{{if .Error}}<p role="alert" id="error" class="problem">{{.Error}}</p>{{end}}
{{if .Notice}}<p role="status" id="notice" class="note">{{.Notice}}</p>{{end}}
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

// SCR-AUTH-SIGNIN; "Forgot password?" opens SCR-AUTH-FORGOT.
const signInHTML = `<form method="post" action="{{.Base}}/auth/sign-in" class="auth-form">
<input type="hidden" name="next" value="{{.Next}}">
<div class="field"><label for="email">Email</label><input id="email" type="email" name="email" value="{{.Email}}" required autocomplete="username"{{if not .Email}} autofocus{{end}}></div>
<div class="field"><div class="field-head"><label for="password">Password</label><a id="forgot" href="{{.Base}}/auth/forgot{{if .Email}}?email={{.Email}}{{end}}">Forgot password?</a></div><input id="password" type="password" name="password" required autocomplete="current-password"{{if .Email}} autofocus{{end}}></div>
<button type="submit" class="block">Sign in</button>
</form>
<p class="switch">New to Melaio Vault? <a href="{{.Base}}/auth/sign-up{{if ne .Next "/"}}?next={{.Next}}{{end}}">Create an account</a></p>
`

// SCR-AUTH-FORGOT; it posts to API-AUTH-FORGOT. The answer is the same
// whether the address has an account or not.
const forgotHTML = `{{if .NoMail}}<p class="help" id="no-mail">This server can't send email, so it can't mail you a reset link. Ask the admin of this server for help.</p>
{{else if .Sent}}<div class="success" role="status" id="sent"><p>If <strong>{{.Email}}</strong> has an account here, we sent it a link to set a new password. The link works for 30 minutes.</p></div>
<p class="help">No email? Check your spam folder, or <a href="{{.Base}}/auth/forgot?email={{.Email}}">ask again</a>.</p>
{{else}}<p class="help">Enter your account's email. We'll send you a link to set a new password.</p>
<form method="post" action="{{.Base}}/auth/forgot" class="auth-form">
<div class="field"><label for="email">Email</label><input id="email" type="email" name="email" value="{{.Email}}" required autocomplete="username" autofocus></div>
<button type="submit" class="block">Send the reset link</button>
</form>{{end}}
<p class="note">This resets your Melaio sign-in password only. Your vault's master password stays the same: nobody, this server included, can reset it.</p>
<p class="switch">Remembered it? <a href="{{.Base}}/auth/sign-in{{if .Email}}?email={{.Email}}{{end}}">Back to sign in</a></p>
`

// SCR-AUTH-RESET; it posts to API-AUTH-RESET.
const resetHTML = `<p class="help">Set a new password for <strong>{{.Email}}</strong>. You'll be signed out everywhere, then sign in with it.</p>
<form method="post" action="{{.Base}}/auth/reset" class="auth-form">
<input type="hidden" name="token" value="{{.ResetToken}}">
<input type="email" value="{{.Email}}" autocomplete="username" hidden readonly>
<div class="field"><label for="password">New password (at least 12 characters)</label><input id="password" type="password" name="password" minlength="12" required autocomplete="new-password" autofocus></div>
<button type="submit" class="block">Set the new password</button>
</form>
<p class="note">Your vault's master password stays the same.</p>
`

// SCR-AUTH-SIGNIN-CODE; it posts to API-AUTH-SIGNIN-CODE. The field takes a
// backup code too, so it isn't limited to 6 digits.
const codeStepHTML = `<p class="help">Enter the 6-digit code from your authenticator app, or one of your backup codes.</p>
<form method="post" action="{{.Base}}/auth/sign-in/code">
<input type="hidden" name="id" value="{{.PendingID}}">
<input type="hidden" name="next" value="{{.Next}}">
<p><label for="code">Code</label><br><input id="code" name="code" autocomplete="one-time-code" maxlength="32" spellcheck="false" required autofocus></p>
<p><button type="submit">Sign in</button></p>
</form>
<p class="help"><a href="{{.Base}}/auth/sign-in{{if ne .Next "/"}}?next={{.Next}}{{end}}">Start again</a></p>
`

// SCR-AUTH-SIGNUP
const signUpHTML = `{{if .Pending}}<div id="signup-wait"{{if .WaitToken}} data-status="{{.Base}}/auth/sign-up/status?t={{.WaitToken}}"{{end}}>
<p role="status" id="pending"><strong>Your account is waiting for an admin to approve it.</strong></p>
<p class="help">We created <strong>{{.Email}}</strong>. You can sign in once an admin of this server approves it.{{if .WaitToken}} This page shows it as soon as it happens.{{end}}</p>
</div>
{{if .WaitToken}}<div id="approved" class="success" role="status" hidden>
<p><strong>An admin approved your account.</strong> You can sign in now as {{.Email}}.</p>
<p><a id="approved-signin" role="button" href="{{.Base}}/auth/sign-in?email={{.Email}}{{if ne .Next "/"}}&amp;next={{.Next}}{{end}}">Sign in</a></p>
</div>{{end}}
{{else if .Closed}}{{if .Invite}}<p>Ask the admin of this server for a new invite link.</p>{{else}}<p>Sign-up needs an invite from your admin.</p>{{end}}{{else}}
<form method="post" action="{{.Base}}/auth/sign-up">
{{if .Invite}}<input type="hidden" name="invite" value="{{.Invite}}">{{end}}{{if .Team}}<input type="hidden" name="team" value="{{.Team}}">{{end}}{{if ne .Next "/"}}<input type="hidden" name="next" value="{{.Next}}">{{end}}{{if .EmailFixed}}<input type="hidden" name="email" value="{{.Email}}">
{{if .Email}}<p>You're invited as <strong>{{.Email}}</strong>.</p>{{end}}
{{else}}<p><label for="email">Email</label><br><input id="email" type="email" name="email" value="{{.Email}}" required autocomplete="username"></p>
{{end}}<p><label for="name">Name</label><br><input id="name" name="name" value="{{.Name}}" maxlength="80" autocomplete="name"></p>
<p><label for="password">Password (at least 12 characters)</label><br><input id="password" type="password" name="password" minlength="12" required autocomplete="new-password"></p>
<p><button type="submit">Create the account</button></p>
</form>{{end}}
<p class="switch">Already have an account? <a href="{{.Base}}/auth/sign-in{{if ne .Next "/"}}?next={{.Next}}{{end}}">Sign in</a></p>
`

// SCR-AUTH-VERIFY: with SMTP set, a sign-up is made only after this code.
const verifyHTML = `<p class="help">We sent a 6-digit code to <strong>{{.Email}}</strong>. Enter it to finish creating your account.</p>
<form method="post" action="{{.Base}}/auth/sign-up/verify">
<input type="hidden" name="id" value="{{.PendingID}}">
{{if .Team}}<input type="hidden" name="team" value="{{.Team}}">{{end}}
{{if ne .Next "/"}}<input type="hidden" name="next" value="{{.Next}}">{{end}}
<p><label for="code">Code</label><br><input id="code" name="code" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" required></p>
<p><button type="submit">Verify and create the account</button></p>
</form>
<p class="help">The code works for 10 minutes. <a href="{{.Base}}/auth/sign-up{{if .Invite}}?invite={{.Invite}}{{if ne .Next "/"}}&amp;next={{.Next}}{{end}}{{else if .Team}}?team={{.Team}}{{if ne .Next "/"}}&amp;next={{.Next}}{{end}}{{else if ne .Next "/"}}?next={{.Next}}{{end}}">Start again</a></p>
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

// SCR-AUTH-TWO-FACTOR; every form posts to API-AUTH-TWO-FACTOR. The key and the
// backup codes are only ever in the answer to a form, never in the GET page.
const twoFactorHTML = `<p>Signed in as {{.User.Email}}.</p>
{{with .TwoFactor}}{{if .Codes}}<p class="help">Keep these backup codes somewhere safe. Each one works once, in place of a code from your app. They are shown only now.</p>
<ul id="backup-codes">{{range .Codes}}
<li><code>{{.}}</code></li>{{end}}
</ul>
<p><a href="{{$.Base}}/auth/two-factor">I saved them</a></p>
{{else if .Secret}}<p class="help">Scan this code with your authenticator app, or type the key in it. Then enter the 6-digit code the app shows.</p>
<p><svg id="qr" role="img" aria-label="QR code for your authenticator app" width="220" height="220" viewBox="0 0 {{.QRSize}} {{.QRSize}}" shape-rendering="crispEdges"><rect width="100%" height="100%" fill="#fff"/><path fill="#000" d="{{.QRPath}}"/></svg></p>
<dl><dt>Key</dt><dd><code id="key">{{.Key}}</code></dd></dl>
<form method="post" action="{{$.Base}}/auth/two-factor">
<input type="hidden" name="step" value="enable">
<input type="hidden" name="secret" value="{{.Secret}}">
<p><label for="code">Code</label><br><input id="code" name="code" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" required autofocus></p>
<p><button type="submit">Turn on</button> <a href="{{$.Base}}/auth/two-factor">Cancel</a></p>
</form>
{{else if .On}}<p id="state">Two-step verification is on.</p>
<form method="post" action="{{$.Base}}/auth/two-factor">
<input type="hidden" name="step" value="backup-codes">
<p class="help">New backup codes replace the ones you have.</p>
<p><label for="password-codes">Password</label><br><input id="password-codes" type="password" name="password" required autocomplete="current-password"></p>
<p><button type="submit">Make new backup codes</button></p>
</form>
<form method="post" action="{{$.Base}}/auth/two-factor">
<input type="hidden" name="step" value="disable">
<p class="help">Turning it off also ends your backup codes.</p>
<p><label for="password-off">Password</label><br><input id="password-off" type="password" name="password" required autocomplete="current-password"></p>
<p><button type="submit">Turn off</button></p>
</form>
{{else if not $.HasPassword}}<p>This account has no Melaio password yet. <a href="{{$.Base}}/auth/password?next=/auth/two-factor">Create one</a> first.</p>
{{else}}<p id="state">Two-step verification is off. Turn it on with an authenticator app on your phone.</p>
<form method="post" action="{{$.Base}}/auth/two-factor">
<input type="hidden" name="step" value="setup">
<p><label for="password">Password</label><br><input id="password" type="password" name="password" required autocomplete="current-password"></p>
<p><button type="submit">Continue</button></p>
</form>
{{end}}{{end}}`

// SCR-PAIR-CONNECT; both steps post to API-PAIR-APPROVE. Deny goes straight
// back to the redirect with error=denied. A browser pairs only with a Melaio
// password (US-P116.1.3): an account with none creates one first; then the
// password (Continue), the code when two-step verification is on (US-P122.3.2),
// and only after the server checked them, Allow.
const connectHTML = `<p>Melaio Vault wants to become a device of {{.User.Email}}.</p>
<dl>
<dt>Browser</dt><dd id="device-name">{{.Pair.Name}}</dd>
<dt>Fingerprint</dt><dd><code id="fingerprint">{{.Pair.Grouped}}</code></dd>
</dl>
{{if .Pair.Problem}}<p role="alert" class="problem" id="problem">{{.Pair.Problem}}</p>
{{if .Pair.Deny}}<p><a id="deny" role="button" href="{{.Pair.Deny}}">Close</a></p>{{end}}{{else}}
{{if .Pair.Error}}<p role="alert" class="problem" id="error">{{.Pair.Error}}</p>{{end}}
{{if not .Pair.HasPassword}}
<form method="post" action="{{.Base}}/auth/password">
<input type="hidden" name="next" value="{{.Pair.Next}}">
<p>Set a password to sign in to Melaio Vault.</p>
<p><label for="email">Email</label><br><input id="email" type="email" value="{{.User.Email}}" readonly autocomplete="username"></p>
<p><label for="password">New password (at least 12 characters)</label><br><input id="password" type="password" name="password" minlength="12" required autocomplete="new-password" autofocus></p>
<p><button type="submit" id="create">Create the password</button> <a id="deny" role="button" href="{{.Pair.Deny}}">Deny</a></p>
</form>{{else}}
<form method="post" action="{{.Base}}/extension/connect/approve">
<input type="hidden" name="challenge" value="{{.Pair.Challenge}}">
<input type="hidden" name="redirect" value="{{.Pair.Redirect}}">
<input type="hidden" name="name" value="{{.Pair.Name}}">
<input type="hidden" name="publicKey" value="{{.Pair.PublicKey}}">
<input type="hidden" name="fingerprint" value="{{.Pair.Fingerprint}}">
{{if .Pair.Passed}}<input type="hidden" name="step" value="allow">
<input type="hidden" name="pass" value="{{.Pair.Pass}}">
<p><button type="submit" id="allow">Allow</button> <a id="deny" role="button" href="{{.Pair.Deny}}">Deny</a></p>
{{else if .Pair.CodeStep}}<input type="hidden" name="step" value="code">
<input type="hidden" name="codeStep" value="{{.Pair.CodeStep}}">
<p class="help">Enter the 6-digit code from your authenticator app, or one of your backup codes.</p>
<p><label for="code">Code</label><br><input id="code" name="code" autocomplete="one-time-code" maxlength="32" spellcheck="false" required autofocus></p>
<p><button type="submit" id="continue">Continue</button> <a id="deny" role="button" href="{{.Pair.Deny}}">Deny</a></p>
{{else}}<input type="hidden" name="step" value="signin">
<p><label for="email">Email</label><br><input id="email" type="email" value="{{.User.Email}}" readonly autocomplete="username"></p>
<p><label for="password">Password</label><br><input id="password" type="password" name="password" required autocomplete="current-password" autofocus></p>
<p><button type="submit" id="continue">Continue</button> <a id="deny" role="button" href="{{.Pair.Deny}}">Deny</a></p>{{end}}
</form>{{end}}{{end}}
<form method="post" action="{{.Base}}/api/auth/sign-out">
<input type="hidden" name="next" value="{{.Pair.Next}}">
<p>Not you? <button type="submit" id="switch-account">Sign in with another account</button></p>
</form>
`
