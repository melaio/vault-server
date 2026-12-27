// SPDX-License-Identifier: AGPL-3.0-only

// Package web is the HTTP side of the server: the routes that Go answers, the
// pages Go renders, the web vault's static build for every other path, and the
// headers every response carries.
package web

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/melaio/vault-server/internal/auth"
	"github.com/melaio/vault-server/internal/config"
	"github.com/melaio/vault-server/internal/license"
	"github.com/melaio/vault-server/internal/mailer"
	"github.com/melaio/vault-server/internal/pair"
	"github.com/melaio/vault-server/internal/store"
	"github.com/melaio/vault-server/internal/vault"
)

// Server answers HTTP requests.
type Server struct {
	cfg   *config.Config
	store *store.Store
	log   *slog.Logger
	spa   *spa
	auth  *auth.Service
	// pair pairs browsers; tokenLimiter limits API-EXT-TOKEN (US-SH1.3.1).
	pair         *pair.Service
	tokenLimiter *pair.Limiter
	// pairKey signs the connect page's pass from the password step to Allow
	// (US-P116.1.3). New at each start: a pass in flight then asks again.
	pairKey []byte
	// vault syncs entries; vaultLimiter limits its routes (US-SH1.4.1).
	vault        *vault.Service
	vaultLimiter *vault.Limiter
	// shareLimiter limits API-VAULT-SHARE-OPEN per client IP (P126).
	shareLimiter *vault.Limiter
	// mailer emails team invitations; nil without SMTP_URL (US-SH1.5.1 AC5).
	mailer *mailer.Sender
	// signupIPs and signupMails limit API-AUTH-SIGNUP per client IP and per
	// address: each attempt runs argon2 and may mail a code.
	signupIPs, signupMails *auth.Limiter
	// resetIPs and resetMails limit API-AUTH-FORGOT and API-AUTH-RESET the
	// same way: each may mail a link or run argon2.
	resetIPs, resetMails *auth.Limiter
	// license is the license key and the seat limit (SH2).
	license *license.Service
	// notifiedAt is when the admins last got a sign-up email (US-SH3.3.2 AC3).
	notifyMu   sync.Mutex
	notifiedAt time.Time
}

// Route is one endpoint answered by Go. Each has an API-… ID (AGENTS.md).
type Route struct {
	Pattern string // http.ServeMux pattern, e.g. "GET /healthz"
	ID      string // API-…
	Handler http.HandlerFunc
}

// Page is one screen Go renders with html/template (pages.go). Each has an
// SCR-… ID (AGENTS.md).
type Page struct {
	Pattern string
	ID      string // SCR-…
	Handler http.HandlerFunc
}

// New returns the server's handler. On a server without any account it makes
// the setup token of this start and writes it to the log (US-SH1.2.1 AC1).
func New(cfg *config.Config, st *store.Store, log *slog.Logger) http.Handler {
	return newServer(cfg, st, log).handler()
}

func newServer(cfg *config.Config, st *store.Store, log *slog.Logger) *Server {
	s := &Server{cfg: cfg, store: st, log: log, spa: newSPA(cfg.WebDir, log), auth: auth.New(st),
		pair: pair.New(st, cfg.WebVaultOrigins()), tokenLimiter: pair.NewLimiter(nil),
		vault: vault.New(st), vaultLimiter: vault.NewLimiter(nil), mailer: mailer.New(cfg.SMTP)}
	s.pairKey = make([]byte, 32)
	if _, err := rand.Read(s.pairKey); err != nil {
		panic(err)
	}
	s.pair.SetExtensionIDs(cfg.ExtensionIDs)
	s.signupIPs = auth.NewLimiterMax(nil, signupsPerIP)
	s.signupMails = auth.NewLimiterMax(nil, signupsPerEmail)
	s.resetIPs = auth.NewLimiterMax(nil, resetsPerIP)
	s.resetMails = auth.NewLimiterMax(nil, resetsPerEmail)
	s.shareLimiter = vault.NewLimiterMax(nil, vault.ShareOpensPerMinute)
	s.license = license.NewService(st, cfg.LicenseKey)
	s.auth.SetSeatLimit(s.license.Seats)
	s.announceSetup()
	s.announceLicense()
	s.announceInsecure()
	return s
}

// Sign-up attempts allowed per client IP and per address within auth.Window.
const (
	signupsPerIP    = 20
	signupsPerEmail = 5
	// Password reset requests (API-AUTH-FORGOT, API-AUTH-RESET).
	resetsPerIP    = 20
	resetsPerEmail = 3
)

// allowSignUp counts one sign-up attempt from ip for email and reports whether
// it may go on: a script can't use the server to mail an address over and over
// or to burn its CPU on argon2.
func (s *Server) allowSignUp(ip, email string) bool {
	return allowMail(s.signupIPs, s.signupMails, ip, email)
}

// allowReset is allowSignUp for password reset requests.
func (s *Server) allowReset(ip, email string) bool {
	return allowMail(s.resetIPs, s.resetMails, ip, email)
}

// allowMail counts one attempt from ip for email ("": none) and reports
// whether it may go on.
func allowMail(ips, mails *auth.Limiter, ip, email string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	if ips.Blocked(ip) || (email != "" && mails.Blocked(email)) {
		return false
	}
	ips.Fail(ip)
	if email != "" {
		mails.Fail(email)
	}
	return true
}

// maxRequestBody bounds every request body; handlers set tighter limits of
// their own. The largest legitimate body is a key rotation.
const maxRequestBody = vault.MaxKeyBody

// limitBody caps the body of every request at max bytes.
func limitBody(max int64, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody {
			r.Body = http.MaxBytesReader(w, r.Body, max)
		}
		next.ServeHTTP(w, r)
	})
}

// announceInsecure warns when EXTENSION_IDS is empty, and when PUBLIC_URL is
// http on a host other than this machine: session cookies then go without the
// Secure flag and HSTS is off.
func (s *Server) announceInsecure() {
	if len(s.cfg.ExtensionIDs) == 0 {
		s.log.Warn("EXTENSION_IDS is empty: any Chrome extension the user approves can receive a pairing code; set it to your extension's id")
	}
	u := s.cfg.PublicURL
	if u.Scheme == "https" {
		return
	}
	host := u.Hostname()
	if host == "localhost" {
		return
	}
	if a, err := netip.ParseAddr(host); err == nil && a.IsLoopback() {
		return
	}
	s.log.Warn("PUBLIC_URL is http: session cookies are sent without the Secure flag and HSTS is off; set PUBLIC_URL to the https address users open",
		"public_url", u.String())
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	for _, rt := range s.Routes() {
		mux.Handle(rt.Pattern, withAPIID(rt.ID, rt.Handler))
	}
	for _, pg := range s.Pages() {
		mux.Handle(pg.Pattern, pg.Handler)
	}
	mux.HandleFunc("/", s.fallback)
	var h http.Handler = mux
	if len(s.cfg.CORSOrigins) > 0 {
		h = cors(s.cfg.CORSOrigins, h)
	}
	return securityHeaders(s.cfg.PublicURL.Scheme == "https", limitBody(maxRequestBody, h))
}

// announceSetup writes the setup token to the log when the server has no
// account yet: a new one at each start.
func (s *Server) announceSetup() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tok, err := s.auth.StartSetup(ctx)
	if err != nil {
		s.log.Warn("couldn't check whether the server has an account", "err", err)
		return
	}
	if tok != "" {
		s.log.Warn("this server has no account yet: open the setup page and enter this setup token to create the first admin",
			"setup_url", s.cfg.URL("/setup"), "setup_token", tok)
	}
}

// Routes lists every endpoint Go answers. Later stories add theirs here.
func (s *Server) Routes() []Route {
	return []Route{
		{"GET /healthz", "API-SYS-HEALTH", s.health},

		// US-SH2.4.1 AC1: tells a client this is a self-hosted server.
		{"GET /api/server/info", "API-SERVER-INFO", s.serverInfo},

		// US-SH1.2.1: local accounts and sessions.
		{"POST /setup", "API-AUTH-SETUP", s.setup},
		{"POST /auth/sign-in", "API-AUTH-SIGNIN", s.signIn},
		{"POST /auth/sign-in/code", "API-AUTH-SIGNIN-CODE", s.signInCode},
		{"POST /auth/sign-up", "API-AUTH-SIGNUP", s.signUp},
		{"POST /auth/sign-up/verify", "API-AUTH-SIGNUP-VERIFY", s.verifySignUp},
		{"GET /auth/sign-up/status", "API-AUTH-SIGNUP-STATUS", s.signUpStatus},
		{"POST /auth/password", "API-AUTH-PASSWORD", s.changePassword},
		// Forgot password: a reset link by email.
		{"POST /auth/forgot", "API-AUTH-FORGOT", s.forgot},
		{"POST /auth/reset", "API-AUTH-RESET", s.reset},
		{"POST /auth/two-factor", "API-AUTH-TWO-FACTOR", s.changeTwoFactor},
		{"POST /api/auth/sign-out", "API-AUTH-SIGNOUT", s.signOut},
		{"GET /api/auth/get-session", "API-AUTH-SESSION", s.getSession},
		{"GET /app/sign-in", "API-AUTH-APP-SIGNIN", s.appSignIn},
		{"POST /app/sign-in", "API-AUTH-APP-SIGNIN-CONFIRM", s.appSignInConfirm},

		// SH3: the admin's JSON API (US-SH3.2.1, US-SH3.3.2).
		{"GET /api/admin/users", "API-ADMIN-USERS", s.adminAPI(s.adminUsers)},
		{"PATCH /api/admin/users/{id}", "API-ADMIN-USER-ROLE", s.adminAPI(s.adminUserRole)},
		{"POST /api/admin/users/{id}/lock", "API-ADMIN-USER-LOCK", s.adminLock(true)},
		{"POST /api/admin/users/{id}/unlock", "API-ADMIN-USER-UNLOCK", s.adminLock(false)},
		{"POST /api/admin/users/{id}/approve", "API-ADMIN-USER-APPROVE", s.adminAPI(s.adminApprove)},
		{"POST /api/admin/users/{id}/reject", "API-ADMIN-USER-REJECT", s.adminAPI(s.adminReject)},
		// Advanced account management (API-ADMIN-USER, ...).
		{"GET /api/admin/users/export", "API-ADMIN-USERS-EXPORT", s.adminAPI(s.adminUsersExport)},
		{"POST /api/admin/users/bulk", "API-ADMIN-USERS-BULK", s.adminAPI(s.adminUsersBulk)},
		{"GET /api/admin/users/{id}", "API-ADMIN-USER", s.adminAPI(s.adminUser)},
		// US-P133.1.1: what the account could open in the teams' vaults.
		{"GET /api/admin/users/{id}/offboarding", "API-ADMIN-USER-OFFBOARDING", s.adminAPI(s.adminUserOffboarding)},
		{"DELETE /api/admin/users/{id}", "API-ADMIN-USER-DELETE", s.adminAPI(s.adminUserDelete)},
		{"DELETE /api/admin/users/{id}/sessions", "API-ADMIN-USER-SESSIONS-DELETE", s.adminAPI(s.adminUserSessionsDelete)},
		{"DELETE /api/admin/users/{id}/sessions/{sid}", "API-ADMIN-USER-SESSION-DELETE", s.adminAPI(s.adminUserSessionDelete)},
		{"DELETE /api/admin/users/{id}/devices/{did}", "API-ADMIN-USER-DEVICE-DELETE", s.adminAPI(s.adminUserDeviceDelete)},
		{"GET /api/admin/invites", "API-ADMIN-INVITES", s.adminAPI(s.adminInvites)},
		{"POST /api/admin/invites", "API-ADMIN-INVITE", s.adminAPI(s.adminInviteCreate)},
		{"DELETE /api/admin/invites/{id}", "API-ADMIN-INVITE-REVOKE", s.adminAPI(s.adminInviteRevoke)},

		// US-SH3.4.2: the server admin's view of the teams.
		{"GET /api/admin/teams", "API-ADMIN-TEAMS", s.adminAPI(s.adminTeams)},
		{"GET /api/admin/teams/{id}", "API-ADMIN-TEAM", s.adminAPI(s.adminTeam)},
		{"DELETE /api/admin/teams/{id}/members/{userId}", "API-ADMIN-TEAM-MEMBER-REMOVE", s.adminAPI(s.adminTeamRemove)},
		{"DELETE /api/admin/teams/{id}/invites/{inviteId}", "API-ADMIN-TEAM-INVITE-REVOKE", s.adminAPI(s.adminTeamInviteRevoke)},

		// The host's permission to create teams.
		{"GET /api/admin/team-policy", "API-ADMIN-TEAM-POLICY-GET", s.adminAPI(s.adminTeamPolicy)},
		{"PUT /api/admin/team-policy", "API-ADMIN-TEAM-POLICY-PUT", s.adminAPI(s.adminTeamPolicyPut)},

		// The server's feature toggles.
		{"GET /api/admin/features", "API-ADMIN-FEATURES-GET", s.adminAPI(s.adminFeatures)},
		{"PUT /api/admin/features", "API-ADMIN-FEATURES-PUT", s.adminAPI(s.adminFeaturesPut)},

		// Read-only server activity log (vault_audit and team_audit).
		{"GET /api/admin/activity", "API-ADMIN-ACTIVITY", s.adminAPI(s.adminActivity)},

		// US-SH2.1.2: the license key.
		{"GET /api/admin/license", "API-ADMIN-LICENSE-GET", s.adminLicense},
		{"PUT /api/admin/license", "API-ADMIN-LICENSE-PUT", s.adminLicensePut},
		{"DELETE /api/admin/license", "API-ADMIN-LICENSE-DELETE", s.adminLicenseDelete},

		// US-SH1.3.1: pairing browsers and device tokens.
		{"POST /extension/connect/approve", "API-PAIR-APPROVE", s.connectApprove},
		{"POST /api/extension/token", "API-EXT-TOKEN", s.extensionToken},
		// US-P129.1.1: signing in inside the extension.
		{"GET /api/extension/sign-in", "API-EXT-SIGNIN-INFO", s.extSignInInfo},
		{"POST /api/extension/sign-in", "API-EXT-SIGNIN", s.extSignIn},
		{"POST /api/extension/sign-in/code", "API-EXT-SIGNIN-CODE", s.extSignInCode},
		{"GET /api/extension/me", "API-EXT-ME", s.extensionMe},

		// US-SH1.3.2: approving, denying and revoking browsers; the recovery key.
		{"GET /api/vault/devices", "API-VAULT-DEVICES", s.vaultDevices},
		{"DELETE /api/vault/devices/{id}", "API-VAULT-DEVICE-REVOKE", s.vaultDeviceRevoke},
		{"GET /api/extension/devices", "API-EXT-PENDING", s.extensionPending},
		{"POST /api/extension/devices/{id}", "API-EXT-DEVICE-APPROVE", s.extensionApprove},
		{"DELETE /api/extension/devices/{id}", "API-EXT-DEVICE-DENY", s.extensionDeviceDelete},
		{"GET /api/vault/recovery", "API-VAULT-RECOVERY-GET", s.vaultRecovery},
		{"PUT /api/vault/recovery", "API-VAULT-RECOVERY-PUT", s.vaultRecoveryPut},
		{"POST /api/extension/recovery", "API-EXT-RECOVER", s.extensionRecover},

		// US-SH1.4.1: syncing vault entries and the trash.
		{"GET /api/vault", "API-VAULT-CHANGES", s.vaultChanges},
		{"PUT /api/vault/entries/{id}", "API-VAULT-ENTRY-PUT", s.vaultEntryPut},
		{"DELETE /api/vault/entries/{id}", "API-VAULT-ENTRY-DELETE", s.vaultEntryDelete},
		{"POST /api/vault/entries/{id}/restore", "API-VAULT-ENTRY-RESTORE", s.vaultEntryRestore},
		{"GET /api/vault/trash", "API-VAULT-TRASH", s.vaultTrash},
		// What the account may use: its teams and the server's features.
		{"GET /api/vault/plan", "API-VAULT-PLAN", s.vaultPlan},

		// P126 (US-P126.1.2): links that share a copy of one entry for a while.
		{"POST /api/vault/shares", "API-VAULT-SHARE-CREATE", s.shareCreate},
		{"GET /api/vault/shares", "API-VAULT-SHARE-LIST", s.shareList},
		{"DELETE /api/vault/shares/{id}", "API-VAULT-SHARE-REVOKE", s.shareRevoke},
		{"POST /api/vault/shares/{id}/open", "API-VAULT-SHARE-OPEN", s.shareOpen},

		// US-SH1.4.2: wrapped keys, the identity, the account's keyring and
		// team key rotation.
		{"GET /api/vault/keys", "API-VAULT-KEYS-LIST", s.vaultKeys},
		{"PUT /api/vault/keys", "API-VAULT-KEYS-WRAP", s.vaultKeysPut},
		{"GET /api/vault/identity", "API-VAULT-IDENTITY-GET", s.requireSession(s.vaultIdentity)},
		{"PUT /api/vault/identity", "API-VAULT-IDENTITY-PUT", s.requireSession(s.vaultIdentityPut)},
		{"GET /api/vault/keyring", "API-VAULT-KEYRING-GET", s.vaultKeyring},
		{"PUT /api/vault/keyring", "API-VAULT-KEYRING-PUT", s.vaultKeyringPut},
		{"POST /api/vault/rotate", "API-VAULT-ROTATE", s.requireSession(s.vaultRotate)},

		// US-SH1.5.1; the list comes early so US-SH1.2.1 can check bearer
		// sessions on it.
		// US-SH3.4.1: a session or, for the console, an approved browser's
		// device token (requireAccount).
		{"GET /api/teams", "API-TEAM-LIST", s.requireAccount(s.listTeams)},
		{"GET /api/teams/permissions", "API-TEAM-PERMISSIONS", s.requireAccount(s.teamPermissions)},
		{"POST /api/teams", "API-TEAM-CREATE", s.requireAccount(s.createTeam)},
		{"PATCH /api/teams/{id}", "API-TEAM-RENAME", s.requireAccount(s.renameTeam)},
		{"DELETE /api/teams/{id}", "API-TEAM-DELETE", s.requireAccount(s.deleteTeam)},
		{"GET /api/teams/{id}/members", "API-TEAM-MEMBERS", s.requireAccount(s.teamMembers)},
		{"PATCH /api/teams/{id}/members/{userId}", "API-TEAM-MEMBER-ROLE", s.requireAccount(s.memberRole)},
		{"DELETE /api/teams/{id}/members/{userId}", "API-TEAM-MEMBER-REMOVE", s.requireAccount(s.removeMember)},
		// POST /api/teams/{id}/invites; see createInvite for the {action}.
		{"POST /api/teams/{id}/{action}", "API-TEAM-INVITE-CREATE", s.requireAccount(s.createInvite)},
		{"GET /api/teams/{id}/invites", "API-TEAM-INVITES", s.requireAccount(s.teamInvites)},
		{"DELETE /api/teams/{id}/invites/{inviteId}", "API-TEAM-INVITE-REVOKE", s.requireAccount(s.revokeTeamInvite)},
		{"GET /api/teams/invites", "API-TEAM-INVITES-MINE", s.requireAccount(s.myInvites)},
		// /invites/preview/{token}, not /invites/{token}: the latter conflicts
		// with /api/teams/{id}/members in the ServeMux.
		{"GET /api/teams/invites/preview/{token}", "API-TEAM-INVITE-PREVIEW", s.requireAccount(s.previewInvite)},
		{"POST /api/teams/invites/{token}", "API-TEAM-INVITE-ACCEPT", s.requireAccount(s.acceptInvite)},
		{"GET /api/vault/teams/{id}/pending", "API-VAULT-TEAM-PENDING", s.vaultTeamPending},
		// P114 (US-P114.3.2): who may sign the team's keys.
		{"GET /api/vault/teams/{id}/signers", "API-VAULT-TEAM-SIGNERS", s.vaultTeamSigners},
		{"PATCH /api/vault/teams/{id}", "API-VAULT-TEAM-AUTOCONFIRM", s.vaultTeamAutoConfirm},
		{"GET /api/vault/events", "API-VAULT-EVENTS", s.vaultEvents},
	}
}

// Pages lists every screen Go renders.
func (s *Server) Pages() []Page {
	return []Page{
		{"GET /setup", "SCR-AUTH-SETUP", s.setupPage},
		{"GET /auth/sign-in", "SCR-AUTH-SIGNIN", s.signInPage},
		{"GET /auth/sign-in/code", "SCR-AUTH-SIGNIN-CODE", s.signInCodePage},
		{"GET /auth/sign-up", "SCR-AUTH-SIGNUP", s.signUpPage},
		{"GET /auth/sign-up/verify", "SCR-AUTH-VERIFY", s.verifySignUpPage},
		{"GET /auth/password", "SCR-AUTH-PASSWORD", s.passwordPage},
		{"GET /auth/forgot", "SCR-AUTH-FORGOT", s.forgotPage},
		{"GET /auth/reset", "SCR-AUTH-RESET", s.resetPage},
		{"GET /auth/two-factor", "SCR-AUTH-TWO-FACTOR", s.twoFactorPage},
		{"GET /extension/connect", "SCR-PAIR-CONNECT", s.connectPage},
	}
}

// isGoPath reports whether a request belongs to Go rather than to the web
// vault: /api/*, /auth/*, /app/sign-in, /extension/connect*, /setup and
// /healthz, and /admin* except GET and HEAD, which are the console's screens
// (US-SH3.1.1).
func isGoPath(method, p string) bool {
	under := func(prefix string) bool { return p == prefix || strings.HasPrefix(p, prefix+"/") }
	adminWrite := strings.HasPrefix(p, "/admin") && method != http.MethodGet && method != http.MethodHead
	return under("/api") || under("/auth") || under("/app/sign-in") || under("/setup") ||
		p == "/healthz" || strings.HasPrefix(p, "/extension/connect") || adminWrite
}

// fallback answers what no route matched: a JSON 404 on Go's paths, the web
// vault on every other.
func (s *Server) fallback(w http.ResponseWriter, r *http.Request) {
	if isGoPath(r.Method, r.URL.Path) {
		writeError(w, http.StatusNotFound, "Not found")
		return
	}
	s.spa.ServeHTTP(w, r)
}
