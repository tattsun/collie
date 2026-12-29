// Package server exposes the HTTP API, the WebSocket event stream and the
// embedded web UI.
package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/cfaccess"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/help"
	"github.com/tattsun/collie/internal/metrics"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/preview"
	"github.com/tattsun/collie/internal/push"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/term"
	"github.com/tattsun/collie/internal/update"
	"github.com/tattsun/collie/internal/version"
)

type Options struct {
	// Token is the setup token. It only works until the first passkey is
	// registered.
	Token string
	// NoAuth skips sign-in. Only requests made directly on this machine
	// are served then.
	NoAuth bool
	// Desktop is Collie run by the desktop app, for its one user on this
	// machine. The app signs them in with Token, so nothing that would
	// turn the token off or let anyone else in is offered: passkeys,
	// invitations, links to sign in elsewhere (see offOnDesktop).
	Desktop bool
	Web     fs.FS
	// PublicURL pins the origin passkeys are bound to (default: the host the
	// first passkey was registered on).
	PublicURL string
	// Owner is the first admin: the identity of legacy / --no-auth requests.
	Owner string
	// Updater installs new releases (nil: no updates).
	Updater *update.Updater
	// Push sends Web Push notifications (nil: none).
	Push *push.Service
	// GitHub connects users' GitHub accounts (nil: not offered).
	GitHub *github.Service
	// Previews of the agents' servers (see preview.go). PreviewURL is
	// where browsers reach them: "" for the preview ports on the host name
	// a browser reached Collie by directly, ":" for that host name on the
	// PreviewPublic ports, a URL on Collie's own name (its port being the
	// first of PreviewPublic), a wildcard URL for names of their own, or
	// "off".
	PreviewURL string
	// PreviewPorts are the ports Collie serves previews on, one per slot
	// (none: no listeners of their own); PreviewPublic the ports browsers
	// use for them (nil: the same).
	PreviewPorts  []int
	PreviewPublic []int
	// OwnPorts are Collie's own listening ports, never opened as a
	// host-run session's server.
	OwnPorts []int
	// Access, when set, refuses every request (previews too) without a
	// valid Cloudflare Access token (see access.go).
	Access *cfaccess.Verifier
	// Disk watches the free space (nil: not watched).
	Disk *ops.DiskWatch
	// Audit records who did what (nil: nothing is recorded).
	Audit *audit.Log
	// Routes are handlers another build of Collie adds (see Route).
	Routes []Route
	// State adds fields to each user's state (/api/state and the
	// WebSocket's state messages). Collie's own fields win, and nil values
	// are left out.
	State func(u auth.User) map[string]any
	// Intercept sees each API request of a signed-in user (Current says
	// who) before Collie's own routes, and serves it instead of them when
	// it returns true: for instance a request about a project or session
	// that lives elsewhere (see session.Remote).
	Intercept func(w http.ResponseWriter, r *http.Request) bool
	// PreviewElsewhere previews sessions another server runs (nil: none).
	PreviewElsewhere PreviewElsewhere
	// TermsElsewhere are a user's terminals open on another server, in
	// projects this one shows from there (see session.Remote): the user's
	// pages list them with this server's (nil: none). Requests about them
	// are Intercept's; when they change, PushTerms tells the pages.
	TermsElsewhere func(uid string) []term.Info
	// ClaudeMissingElsewhere are the user's projects shown from another
	// server whose agents there would find no way to reach Claude, as
	// that server tells (nil: none): the UI asks for an agent account
	// before sending there, as for this server's projects. When they
	// change, PushClaudeMissing tells the pages.
	ClaudeMissingElsewhere func(uid string) []string
	// Help is the docs the Help screen shows (nil: none).
	Help *help.Library
	// Metrics records how loaded the server is and how much it is used
	// (nil: not recorded).
	Metrics *metrics.Sampler
	// MetricsElsewhere are the metrics of the other servers this one
	// shows projects from (see session.Remote), as each answers GET
	// /api/metrics to u: q.Range for the one whose ID is q.Server, and
	// when q.Others, the latest sample (range "now") of all the others.
	// Each it couldn't ask is there too, offline or with an error (nil:
	// there are none).
	MetricsElsewhere func(ctx context.Context, u auth.User, q MetricsQuery) []ServerMetrics
}

type Server struct {
	m     *session.Manager
	terms *term.Manager
	users *auth.Store
	pk    *auth.Passkeys
	opt   Options
	mux   *http.ServeMux
	gz    sync.Map // static path -> []byte (gzip)

	build       string
	logins      claudeLogins
	awsLogins   awsLogins
	codexLogins codexLogins
	agyLogins   agyLogins
	ghCLILogins ghCLILogins
	ghSignIn    ghSignIn // tests: how GitHub CLI's sign-in runs (nil: gitHubCLI finds gh)
	limit       *limiter // public sign-in endpoints, per client address
	pv          *preview.Proxy
	upstreams   preview.Upstreams
	hostFilter  preview.Filter // which servers on this machine host-run previews reach
	formTargets string         // where forms may go besides Collie (CSP form-action)
	alerts      alerts         // for admins' banner (ops.go)
	bed         bedtimes       // users' bedtimes (bedtime.go)
	health      health         // /healthz (health.go)
	restartMu   sync.Mutex
	pluginsMu   sync.Mutex // the server's, a person's and a group's plugins are read and written in one go
	restartSeen string     // the restart everyone was last told about (ops.go)

	// cmTimer: a claudeMissing refresh is due (see claudeMissingSoon).
	cmMu     sync.Mutex
	cmTimer  *time.Timer
	firewall atomic.Pointer[firewallCheck] // nil: not checked (see firewall.go)
	ctrs     runningContainers             // for the metrics (metrics.go)
	held     heldDownloads                 // admins' downloads of held Homes (heldhomes.go)
	ow       opsWatch                      // its subscriptions to ops events (ops.go)
}

func New(m *session.Manager, terms *term.Manager, users *auth.Store, opt Options) *Server {
	s := &Server{m: m, terms: terms, users: users, pk: auth.NewPasskeys(users), opt: opt,
		mux: http.NewServeMux(), limit: newLimiter(20, 20, 10000)}
	if opt.Web != nil {
		if b, err := fs.ReadFile(opt.Web, "index.html"); err == nil {
			sum := sha256.Sum256(b)
			s.build = hex.EncodeToString(sum[:6])
		}
	}
	s.pv = s.newPreview()
	if opt.GitHub != nil {
		if u, err := url.Parse(opt.GitHub.Web()); err == nil && u.Host != "" {
			s.formTargets = " " + u.Scheme + "://" + u.Host
		}
		// Which GitHub connection each project of a user's gets (unless a
		// build set where those come from itself).
		if m.GitHubChoices() == nil {
			m.SetGitHub(opt.GitHub)
		}
		if sb := m.Sandbox(); sb != nil && sb.GitHubTokens() == nil {
			sb.SetGitHub(opt.GitHub)
		}
	}
	terms.OnChange = func() {
		s.pushTerms()
		// A login made in a terminal (claude, /login) may be all an agent needed.
		s.claudeMissingSoon()
		m.ApplyPending() // a closed terminal may have been all that was at work
	}
	m.TermsInUse = terms.InUse
	// (Their sign-ins for paddocks too: the change may be one of those.)
	m.CodexChanged = func(uid string) { s.pushCodex(uid); s.pushPaddockSignIns(uid, "") }
	m.AgentAccountsChanged = func(uid string) { s.pushAgentAccounts(uid); s.pushPaddockSignIns(uid, "") }
	m.TermOpenIn = terms.OpenFor
	m.CloseTerms = func(projectID, userID string) {
		for _, t := range terms.List() {
			if t.Project == projectID && t.User == userID {
				if tt, ok := terms.Get(t.ID); ok {
					tt.Close()
				}
			}
		}
	}
	if m.UserActive == nil { // a build may have set its own (see there)
		m.UserActive = func(uid string) bool {
			u, ok := users.User(uid)
			return ok && !u.Disabled
		}
	}
	if m.Notify == nil { // a build may route some itself (see NotifySession)
		m.Notify = s.notifySession
	}
	if m.NotifyComment == nil {
		m.NotifyComment = s.notifyComment
	}
	m.ProjectsChanged = s.claudeMissingSoon
	if b := m.AWSSSO(); b != nil {
		b.OnEnded = s.notifyAWSSignIn
		b.OnEnding = s.notifyAWSEnding
	}
	if m.NotifySchedule == nil { // (see NotifySchedule)
		m.NotifySchedule = s.notifySchedule
	}
	m.Audit = opt.Audit
	s.recordOps()
	m.ReportRestart()
	if sb := m.Sandbox(); sb != nil {
		sb.OnChange = func() {
			m.Hub().Each(func(c *session.Client) {
				u, _ := users.User(c.UserID)
				c.Enqueue(mustJSON(map[string]any{"t": "sandbox", "sandbox": s.sandboxStatus(u.Admin)}))
			})
		}
	}
	if up := opt.Updater; up != nil {
		up.OnChange = s.pushUpdate
	}
	// Users or groups changed: everyone's view may have changed, and what
	// someone lost (a group, admin rights, their account) ends now: shells,
	// agents and containers too, not only what the browser shows.
	m.LostAccess = s.closeLostTerms // (also when a build's Access changes)
	users.OnChange = func() {
		m.Revalidate(s.stateForID)
		m.EnforceAccess() // terminals too
		if opt.GitHub != nil {
			opt.GitHub.EnforceAccess() // GitHub tokens of disabled or deleted users
		}
	}
	go m.EnforceAccess() // what was lost while Collie wasn't running
	s.watchOps()
	s.watchDisk()
	s.watchBedtimes()
	go s.watchHealth()
	s.routes()
	go func() {
		for range time.Tick(5 * time.Minute) {
			users.Flush()
			opt.Audit.Flush()
		}
	}()
	// What `collie disable` and the like change in auth.json takes effect
	// as a change made here would (OnChange above).
	go func() {
		for range time.Tick(3 * time.Second) {
			users.CheckFile()
		}
	}()
	return s
}

func (s *Server) Handler() http.Handler { return s }

// ---- identity ----

type ctxKey int

const (
	userKey      ctxKey = iota
	sessKey             // the login session's hash ("" for setup-token / --no-auth)
	sessionKey          // the login session (auth.Session)
	legacyKey           // signed in with the setup token (no passkey exists yet)
	vouchedKey          // served by ServeAs: whoever called it answers for the user
	confirmedKey        // ServeAs's caller says the user confirmed it's them with a passkey
)

const (
	// hostSessionCookie is the sign-in cookie over HTTPS. With the
	// __Host- prefix, browsers refuse one set for a narrower path or for
	// the parent domain, and a page's script can't replace it, so a page
	// on another port of this host name (a preview) can't plant its own
	// sign-in in front of it.
	hostSessionCookie = "__Host-collie_sess"
	// sessionCookie is the sign-in cookie over plain HTTP (where __Host-
	// cookies don't exist), and over HTTPS before the switch to the
	// __Host- name.
	sessionCookie = "collie_sess"
	legacyCookie  = "collie_auth"
)

// sessionCookies returns the sign-in cookies a request carries. Over
// HTTPS only __Host- ones count: anything on this host name (a preview on
// another port) can set the plain name, also once the __Host- cookie has
// lapsed. plain reports that they came by the plain name.
func (s *Server) sessionCookies(r *http.Request) (cs []*http.Cookie, plain bool) {
	if cs := r.CookiesNamed(hostSessionCookie); len(cs) > 0 || s.secureCookies(r) {
		return cs, false
	}
	return r.CookiesNamed(sessionCookie), true
}

// signedInWith resolves the request's sign-in cookies. If they belong to
// more than one login (a page planted a cookie of someone else's account
// next to the user's own), nobody is signed in: the user's requests must
// never quietly go to another account. secret is the cookie that signed in.
// A sign-in that was given as a __Host- cookie never counts by the plain
// name.
func (s *Server) signedInWith(r *http.Request) (u auth.User, sess auth.Session, secret string, ok bool) {
	cs, plain := s.sessionCookies(r)
	for _, c := range cs {
		_, x, valid := s.users.LookupSession(c.Value)
		if !valid || (plain && x.HostCookie) {
			continue
		}
		if secret != "" && x.Hash != sess.Hash {
			return auth.User{}, auth.Session{}, "", false
		}
		sess, secret = x, c.Value
	}
	if secret == "" {
		return auth.User{}, auth.Session{}, "", false
	}
	u, sess, ok = s.users.SessionUser(secret, clientIP(r))
	return u, sess, secret, ok
}

// identify resolves the signed-in user. Until the first passkey exists the
// setup token signs the owner in; after that only passkey sessions count.
// Nothing about the network a request came from (tailnet, LAN, a proxy's
// headers) signs anyone in. secret is the sign-in cookie, if any.
func (s *Server) identify(r *http.Request) (u auth.User, sess auth.Session, secret string, legacy bool, ok bool) {
	if s.opt.NoAuth {
		u, ok = s.users.User(s.opt.Owner)
		return u, auth.Session{}, "", true, ok
	}
	// Every cookie of the name counts: a page on another port of this host
	// name (a preview) can set one for a narrower path, which the browser
	// sends first.
	if u, sess, secret, ok := s.signedInWith(r); ok {
		return u, sess, secret, false, true
	}
	if s.users.PasskeysExist() {
		return auth.User{}, auth.Session{}, "", false, false
	}
	legacyOK := false
	for _, c := range r.CookiesNamed(legacyCookie) {
		legacyOK = legacyOK || s.tokenOK(c.Value)
	}
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") && s.tokenOK(strings.TrimPrefix(h, "Bearer ")) {
		legacyOK = true
	}
	if !legacyOK {
		return auth.User{}, auth.Session{}, "", false, false
	}
	u, ok = s.users.User(s.opt.Owner)
	return u, auth.Session{}, "", true, ok
}

// screenSetupToken counts a wrong setup token (the cookie /api/login sets,
// or a Bearer header) as a failed sign-in, on any path, until the first
// passkey exists: logged, and against the client's budget like the sign-in
// endpoints. Past the budget even the right token waits; false means the
// request was answered (429). A wrong cookie is cleared, so a browser
// holding an old one fails once rather than on every request.
func (s *Server) screenSetupToken(w http.ResponseWriter, r *http.Request) bool {
	if s.opt.NoAuth {
		return true
	}
	cookies := r.CookiesNamed(legacyCookie)
	bearer, hasBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if len(cookies) == 0 && !hasBearer || s.users.PasskeysExist() {
		return true
	}
	if ok, wait := s.limit.take(limitKey(clientIP(r)), 0); !ok {
		tooMany(w, wait)
		return false
	}
	good := hasBearer && s.tokenOK(bearer)
	for _, c := range cookies {
		good = good || s.tokenOK(c.Value)
	}
	if !good {
		s.authFailed(r, "setup token", nil)
		if len(cookies) > 0 {
			http.SetCookie(w, &http.Cookie{Name: legacyCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
				SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r)})
		}
	}
	return true
}

// verified checks that a sensitive change (adding a way to sign in,
// inviting or managing users, global settings, host access) comes with a
// recent passkey check. If not, it answers 403 with "reauth": the UI asks
// for the passkey (POST /api/auth/verify/…) and retries. This keeps a
// stolen or left-open session from locking its owner out or planting
// lasting access.
func (s *Server) verified(w http.ResponseWriter, r *http.Request) bool {
	if s.opt.NoAuth {
		return true
	}
	if Verified(r) {
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": "confirm it's you with your passkey to make this change", "reauth": true})
	return false
}

func current(r *http.Request) auth.User {
	u, _ := r.Context().Value(userKey).(auth.User)
	return u
}

func actor(r *http.Request) session.Actor {
	u := current(r)
	sess, _ := r.Context().Value(sessionKey).(auth.Session)
	a := session.Actor{ID: u.ID, Name: u.Name, Admin: u.Admin, IP: clientIP(r), Agent: sess.Agent}
	if sess.Hash != "" {
		a.Device = sess.ID()
	}
	return a
}

// record writes what the signed-in user did to the audit log, with where
// it came from.
func (s *Server) record(r *http.Request, e audit.Entry) {
	if s.opt.Audit == nil {
		return
	}
	a := actor(r)
	e.Actor, e.ActorName, e.IP, e.Device, e.Agent = a.ID, a.Name, a.IP, a.Device, a.Agent
	s.opt.Audit.Record(e)
}

// userEntry is an entry about another user (by id), with their name.
func (s *Server) userEntry(uid string, e audit.Entry) audit.Entry {
	e.User = uid
	if u, ok := s.users.User(uid); ok {
		e.UserName = u.Name
	}
	return e
}

// groupEntry is an entry about a group, with its name.
func (s *Server) groupEntry(gid string, e audit.Entry) audit.Entry {
	e.Group = gid
	if e.Scope == "" {
		e.Scope = audit.ScopeGroups
	}
	if g, ok := s.users.Group(gid); ok {
		e.GroupName = g.Name
	}
	return e
}

// public endpoints (no signed-in user required)
var publicAPI = map[string]bool{
	"/api/auth/status":        true,
	"/api/auth/login/begin":   true,
	"/api/auth/login/finish":  true,
	"/api/auth/invite":        true,
	"/api/auth/invite/begin":  true,
	"/api/auth/invite/finish": true,
	"/api/auth/logout":        true,
	"/api/login":              true,
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" && s.opt.Access != nil && direct(r) {
		// A monitor on this machine, behind Cloudflare Access: it says only
		// ok or not ok (others go through Access, with a service token).
		s.healthz(w, r)
		return
	}
	r, done, ok := s.throughAccess(w, r)
	if !ok {
		return
	}
	defer done()
	if s.opt.NoAuth && !direct(r) {
		// Without sign-in, whoever reaches Collie controls the server: serve
		// only this machine's own browser, never a proxy, another host or a
		// page that rebound its DNS name to 127.0.0.1.
		http.Error(w, "collie --no-auth only answers requests to localhost made on this machine", http.StatusForbidden)
		return
	}
	if isHTTPS(r) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	// Agent output is rendered as markdown; even if something slipped past
	// the renderer's escaping, no injected script may run. Forms may go to
	// GitHub too: creating Collie's GitHub App posts its manifest there.
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
		"img-src 'self' data: blob: https:; connect-src 'self' ws: wss:; font-src 'self' data:; object-src 'none'; "+
		"base-uri 'none'; frame-ancestors 'none'; form-action 'self'"+s.formTargets)
	if strings.HasPrefix(r.URL.Path, "/api/") {
		// Every API call (WebSockets too) must be same-origin, whatever its
		// method: the sign-in cookie would otherwise be usable by any site
		// the user visits.
		if !s.sameOrigin(r) {
			httpError(w, http.StatusForbidden, "cross-origin request rejected")
			return
		}
		if authLimited[r.URL.Path] && !s.opt.NoAuth {
			if ok, wait := s.limit.take(limitKey(clientIP(r)), 1); !ok {
				tooMany(w, wait)
				return
			}
		}
		if !s.screenSetupToken(w, r) {
			return
		}
		u, sess, secret, legacy, ok := s.identify(r)
		if !ok && !publicAPI[r.URL.Path] {
			httpError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if ok && sess.Renewed {
			// The sign-in was pushed out on the server: so is the cookie,
			// or it would lapse in the middle of using Collie.
			s.setSessionCookie(w, r, secret)
		}
		if ok {
			ctx := context.WithValue(r.Context(), userKey, u)
			ctx = context.WithValue(ctx, sessKey, sess.Hash)
			ctx = context.WithValue(ctx, sessionKey, sess)
			ctx = context.WithValue(ctx, legacyKey, legacy)
			r = r.WithContext(ctx)
			if s.opt.Intercept != nil && s.opt.Intercept(w, r) {
				return
			}
		}
	}
	s.mux.ServeHTTP(w, r)
}

// ServeAs serves r as a request of u, whom the caller identified itself
// (for instance a server it trusts, relaying u's request): r needs no
// sign-in cookie and isn't checked for its origin, and the WebSockets it
// opens aren't closed when a sign-in ends: the caller closes them. u is
// taken as given, admin or not; confirmed says whether u recently
// confirmed it's them with a passkey, as some changes require (see
// Verified).
func (s *Server) ServeAs(w http.ResponseWriter, r *http.Request, u auth.User, confirmed bool) {
	ctx := context.WithValue(context.WithValue(r.Context(), userKey, u), vouchedKey, true)
	r = r.Clone(context.WithValue(ctx, confirmedKey, confirmed))
	r.Header.Del("Cookie")
	r.Header.Del("Authorization")
	r.Header.Del("Origin") // the WebSocket library's own check
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-cache")
	s.mux.ServeHTTP(w, r)
}

// signInCheck re-checks, for a long-lived connection of r, that its
// sign-in still holds (see stillSignedIn); one ServeAs vouched for is
// left to whoever vouched.
func (s *Server) signInCheck(r *http.Request) func() bool {
	if v, _ := r.Context().Value(vouchedKey).(bool); v {
		return func() bool { return true }
	}
	uid := current(r).ID
	sessHash, _ := r.Context().Value(sessKey).(string)
	legacy, _ := r.Context().Value(legacyKey).(bool)
	return func() bool { return s.stillSignedIn(uid, sessHash, legacy) }
}

func requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !current(r).Admin {
		httpError(w, http.StatusForbidden, "admins only")
		return false
	}
	return true
}

// allowedHosts lists the host[:port] values a same-origin browser request
// can carry in its Origin header.
func (s *Server) allowedHosts(r *http.Request) []string {
	var hosts []string
	for _, o := range s.allowedOrigins(r) {
		hosts = append(hosts, o.host)
	}
	return hosts
}

// webOrigin is a scheme and host[:port] browsers reach Collie at.
type webOrigin struct{ scheme, host string }

// allowedOrigins lists the origins a same-origin browser request can carry
// in its Origin header: the scheme counts too, so a page served over plain
// HTTP on Collie's name can't drive the HTTPS one.
func (s *Server) allowedOrigins(r *http.Request) []webOrigin {
	scheme := "http"
	if requestHTTPS(r) {
		scheme = "https"
	}
	out := []webOrigin{{scheme, r.Host}}
	// The address users open (--public-url): a reverse proxy may pass on a
	// different Host.
	if u, err := url.Parse(s.opt.PublicURL); err == nil && u.Host != "" {
		out = append(out, webOrigin{strings.ToLower(u.Scheme), u.Host})
	}
	// Behind a local reverse proxy (tailscale serve) the public name may only
	// arrive in X-Forwarded-Host. Browsers cannot set this header themselves,
	// and it is only trusted from loopback.
	if isLoopback(r.RemoteAddr) {
		if h := r.Header.Get("X-Forwarded-Host"); h != "" {
			out = append(out, webOrigin{scheme, h})
		}
	}
	return out
}

// requestHTTPS reports whether the browser used HTTPS: directly, through
// a local reverse proxy that says so, or through tailscale serve (*.ts.net
// is HTTPS only, and older versions don't say so).
func requestHTTPS(r *http.Request) bool {
	if isHTTPS(r) {
		return true
	}
	if !isLoopback(r.RemoteAddr) {
		return false
	}
	h := r.Host
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
		h = fh
	}
	if x, _, err := net.SplitHostPort(h); err == nil {
		h = x
	}
	return strings.HasSuffix(strings.ToLower(h), ".ts.net")
}

// originKey is an origin as scheme://host:port, with the default port
// spelled out, so http://x:443 and https://x:80 match nothing.
func originKey(scheme, host string) string {
	scheme, host = strings.ToLower(scheme), strings.ToLower(host)
	if _, _, err := net.SplitHostPort(host); err != nil {
		port := "80"
		if scheme == "https" {
			port = "443"
		}
		host = net.JoinHostPort(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"), port)
	}
	return scheme + "://" + host
}

func normHost(h string) string {
	h = strings.ToLower(h)
	return strings.TrimSuffix(strings.TrimSuffix(h, ":443"), ":80")
}

// sameOrigin rejects cross-origin browser requests (CSRF and cross-site
// WebSocket hijacking). Browsers always send Origin on WebSocket handshakes
// and cross-origin requests; non-browser clients (curl) send neither header.
// Same-site isn't enough: previews of agents' pages live on another port
// of the same host name, which is the same site.
func (s *Server) sameOrigin(r *http.Request) bool {
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		if err != nil || u.Host == "" {
			return false // includes the opaque "null" origin
		}
		got := originKey(u.Scheme, u.Host)
		for _, a := range s.allowedOrigins(r) {
			if got == originKey(a.scheme, a.host) {
				return true
			}
		}
		return false
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site", "same-site":
		return false
	}
	return true
}

// isHTTPS reports whether the browser reached Collie over HTTPS (directly,
// or through a reverse proxy on this machine).
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || (isLoopback(r.RemoteAddr) && r.Header.Get("X-Forwarded-Proto") == "https")
}

// direct reports whether the request was made on this machine, to a local
// name (what --no-auth requires). A proxy on this machine (the web UI's
// dev server) may pass it on, but only if it says the request came from
// this machine too: one listening on the LAN (`vite --host`) passes on
// requests from anyone, with a Host of localhost if they like.
func direct(r *http.Request) bool {
	if !isLoopback(r.RemoteAddr) {
		return false
	}
	for _, h := range []string{"Forwarded", "X-Real-Ip", "Via", "Cf-Connecting-Ip", "Tailscale-User-Login", "Tailscale-Funnel-Request"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	for _, v := range r.Header.Values("X-Forwarded-For") {
		for _, part := range strings.Split(v, ",") {
			if ip := net.ParseIP(strings.TrimSpace(part)); ip == nil || !ip.IsLoopback() {
				return false
			}
		}
	}
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" && !loopbackHost(fh) {
		return false
	}
	return loopbackHost(r.Host)
}

// loopbackHost reports whether host[:port] names this machine's loopback.
func loopbackHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return localName(strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")))
}

func (s *Server) tokenOK(t string) bool {
	return s.opt.Token != "" && subtle.ConstantTimeCompare([]byte(t), []byte(s.opt.Token)) == 1
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// relyingParty works out the origin passkeys are bound to for a request.
func (s *Server) relyingParty(r *http.Request) (auth.RP, error) {
	if s.opt.PublicURL != "" {
		u, err := url.Parse(s.opt.PublicURL)
		if err != nil || u.Host == "" {
			return auth.RP{}, errors.New("invalid --public-url")
		}
		return auth.RP{ID: u.Hostname(), Origin: u.Scheme + "://" + u.Host}, nil
	}
	host := r.Host
	if isLoopback(r.RemoteAddr) {
		if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
			host = fh
		}
	}
	hostname := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		hostname = h
	}
	https := r.TLS != nil || (isLoopback(r.RemoteAddr) && (r.Header.Get("X-Forwarded-Proto") == "https" || strings.HasSuffix(hostname, ".ts.net")))
	var rp auth.RP
	switch {
	case hostname == "localhost":
		scheme := "http"
		if https {
			scheme = "https"
		}
		rp = auth.RP{ID: "localhost", Origin: scheme + "://" + host}
	case https:
		rp = auth.RP{ID: hostname, Origin: "https://" + normHost(host)}
	default:
		return auth.RP{}, errors.New("passkeys need HTTPS: open Collie at its https:// address (served with --domain, tailscale serve or a reverse proxy), or at http://localhost on the machine it runs on")
	}
	if id, origin := s.users.RP(); id != "" && (id != rp.ID || origin != rp.Origin) {
		return auth.RP{}, errors.New("passkeys are registered for " + origin + " — open Collie there")
	}
	return rp, nil
}

// secureCookies reports whether the browser reached Collie over HTTPS, so
// that its sign-in cookie is a Secure __Host- one.
func (s *Server) secureCookies(r *http.Request) bool {
	rp, _ := s.relyingParty(r)
	return isHTTPS(r) || strings.HasPrefix(rp.Origin, "https://")
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, secret string) {
	name, secure := sessionCookie, s.secureCookies(r)
	if secure {
		name = hostSessionCookie
	}
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: secret, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: int(auth.SessionTTL.Seconds()),
		Secure: secure,
	})
	if secure {
		// The plain name could be shadowed; it is no longer used here.
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true})
	}
	// The legacy token cookie is no longer needed.
	http.SetCookie(w, &http.Cookie{Name: legacyCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure})
}

// clearSessionCookies expires every sign-in cookie (over HTTPS, the
// __Host- one becomes the signed-out placeholder).
//
// The deleting cookies are Secure over HTTPS only: over plain HTTP a
// browser ignores a Secure one (the cookie would stay).
func (s *Server) clearSessionCookies(w http.ResponseWriter, r *http.Request) {
	secure := s.secureCookies(r)
	if secure {
		setSignedOut(w)
	} else {
		http.SetCookie(w, &http.Cookie{Name: hostSessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true})
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure})
	http.SetCookie(w, &http.Cookie{Name: legacyCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure})
}

// signedOutValue is the __Host- cookie of a browser nobody is signed in
// in. While the browser holds it (HttpOnly), a page on another port of
// Collie's host name can't create one holding someone else's sign-in, and
// a plain-named one it plants doesn't count (sessionCookies).
const signedOutValue = "-"

func setSignedOut(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: hostSessionCookie, Value: signedOutValue, Path: "/", HttpOnly: true, Secure: true,
		SameSite: http.SameSiteLaxMode, MaxAge: 400 * 24 * 3600})
}

// holdSignInCookie gives a browser that opens Collie over HTTPS signed out
// the placeholder, and a signed-in one whose sign-in was just pushed out
// its cookie again.
func (s *Server) holdSignInCookie(w http.ResponseWriter, r *http.Request) {
	if s.opt.NoAuth {
		return
	}
	if _, sess, secret, ok := s.signedInWith(r); ok {
		if sess.Renewed {
			s.setSessionCookie(w, r, secret)
		}
		return
	}
	if s.secureCookies(r) && len(r.CookiesNamed(hostSessionCookie)) == 0 {
		setSignedOut(w)
	}
}

// ---- state & websocket ----

type userInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Admin       bool   `json:"admin,omitempty"`
	// Avatar: the room's character for their agents (SessionPrefs.Avatar).
	Avatar string `json:"avatar,omitempty"`
}

type groupInfo struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Members map[string]string `json:"members"`
	MyRole  string            `json:"myRole,omitempty"`
}

func (s *Server) sandboxStatus(admin bool) any {
	sb := s.m.Sandbox()
	if sb == nil {
		return map[string]any{"available": false}
	}
	st := sb.Status()
	if !admin {
		st.Log, st.Shared = "", ""
		for i := range st.Images {
			st.Images[i].Log = ""
		}
	}
	return st
}

func (s *Server) groupsFor(u auth.User) []groupInfo {
	out := []groupInfo{}
	for _, g := range s.users.Groups() {
		role := g.Members[u.ID]
		if role == "" && !u.Admin {
			continue
		}
		out = append(out, groupInfo{ID: g.ID, Name: g.Name, Members: g.Members, MyRole: role})
	}
	return out
}

func (s *Server) directory() []userInfo {
	out := []userInfo{}
	for _, x := range s.users.Users() {
		if !x.Disabled {
			out = append(out, userInfo{ID: x.ID, Name: x.Name, DisplayName: x.DisplayName, Admin: x.Admin, Avatar: s.m.SessionPrefs(x.ID).Avatar})
		}
	}
	return out
}

// stateFor is all a page starts with, with the issues in brief if it asks
// for them so (briefIssues).
func (s *Server) stateFor(u auth.User, legacy, brief bool) map[string]any {
	cfg := s.m.Config()
	a := session.Actor{ID: u.ID, Name: u.Name, Admin: u.Admin}
	// Every user has a Home (without podman only admins, as it then runs on the host).
	_, _ = s.m.EnsureHome(a)
	root, _ := s.m.OwnerRoot(a, "")
	var issues any
	if brief {
		issues = s.m.ClientBriefIssues(u.ID)
	} else {
		issues = s.m.ClientIssues(u.ID)
	}
	st := map[string]any{
		"t":         "state",
		"me":        userInfo{ID: u.ID, Name: u.Name, DisplayName: u.DisplayName, Admin: u.Admin},
		"projects":  s.m.ClientProjects(u.ID),
		"sessions":  s.m.ClientSessions(u.ID),
		"schedules": s.m.ClientSchedules(u.ID),
		"issues":    issues,
		"epics":     s.m.ClientEpics(u.ID),
		"paddocks":  s.m.ClientPaddocks(u.ID),
		"groups":    s.groupsFor(u),
		"users":     s.directory(),
		"agentCaps": s.m.ClientCapsFor(u.ID),
		"usage":     s.m.UsageFor(u.ID),
		"modes":     agentModes(),
		"efforts":   agentEfforts(),
		"prefs":     s.m.SessionPrefs(u.ID),
		"agents":    s.m.AgentsAvailable(), // by where they run: "container", "host"
		"root":      root,
		"rootBase":  cfg.ProjectRoot,
		"terms":     s.termsFor(u.ID),
		"sandbox":   s.sandboxStatus(u.Admin),
		"version":   version.Version,
		"build":     s.build,
		"legacy":    legacy,
		"passkeys":  len(u.Passkeys),
		"desktop":   s.opt.Desktop,
		"update":    s.updateStatus(u.Admin),
		// Projects where the user's Claude sessions would have no account.
		"claudeMissing": s.claudeMissing(u.ID),
		"claudeLost":    s.claudeLost(u.ID),  // of them, those whose chosen account was deleted
		"codex":         s.codexStatus(u.ID), // how the user's Codex login stands (null without containers)
		"antigravity":   s.antigravityStatus(u.ID),
		"opencode":      s.openCodeStatus(u.ID),
		// Their sign-ins for each paddock they see (paddock_signins.go).
		"paddockSignIns": s.paddockSignInsOf(u.ID),
		"ops":            s.opsStatus(u.Admin),
		"security":       s.securityFor(u),
		// What the user may do that the server's settings decide.
		"canCreateGroups": s.canCreateGroups(u),
		// Whether the room shows for those who haven't chosen (prefs.room).
		"roomDefault": s.m.Store().Settings().RoomOn(),
		// Whether everyone, not only admins, sees the server's metrics.
		"metricsPublic": s.m.Store().Settings().MetricsPublic,
		// What the server is called in place of Collie ("": Collie).
		"serverName": s.m.Store().Settings().Name,
	}
	s.addedState(u, st)
	return st
}

// updateStatus is shown to admins only.
func (s *Server) updateStatus(admin bool) any {
	if !admin || s.opt.Updater == nil {
		return nil
	}
	return s.opt.Updater.Status()
}

func (s *Server) pushUpdate() {
	st := s.updateStatus(true)
	msg := mustJSON(map[string]any{"t": "update", "update": st})
	s.m.Hub().Each(func(c *session.Client) {
		if u, ok := s.users.User(c.UserID); ok && u.Admin {
			c.Enqueue(msg)
		}
	})
	s.announceRestart()
}

// stateForID is used when re-sending state after users/groups changed;
// nil means the user is gone (the connection is closed).
func (s *Server) stateForID(uid string, brief bool) any {
	u, ok := s.users.User(uid)
	if !ok || u.Disabled {
		return nil
	}
	return s.stateFor(u, false, brief)
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	legacy, _ := r.Context().Value(legacyKey).(bool)
	writeZipJSON(w, r, s.stateFor(current(r), legacy, briefIssues(r)))
}

// termsFor are uid's terminals: here, and elsewhere (see
// Options.TermsElsewhere).
func (s *Server) termsFor(uid string) []term.Info {
	out := []term.Info{}
	for _, t := range s.terms.List() {
		if t.User == uid {
			out = append(out, t)
		}
	}
	if s.opt.TermsElsewhere != nil && uid != "" {
		for _, t := range s.opt.TermsElsewhere(uid) {
			if t.User == uid {
				out = append(out, t)
			}
		}
	}
	return out
}

func (s *Server) pushTerms() {
	s.m.Hub().Each(func(c *session.Client) {
		c.Enqueue(mustJSON(map[string]any{"t": "terms", "terms": s.termsFor(c.UserID)}))
	})
}

// PushTerms tells uid's pages their terminals again: those elsewhere
// changed (see Options.TermsElsewhere).
func (s *Server) PushTerms(uid string) {
	var b []byte
	s.m.Hub().Each(func(c *session.Client) {
		if c.UserID != uid {
			return
		}
		if b == nil {
			b = mustJSON(map[string]any{"t": "terms", "terms": s.termsFor(uid)})
		}
		c.Enqueue(b)
	})
}

func (s *Server) acceptWS(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	// Exact hosts only (sameOrigin has already checked this in ServeHTTP;
	// the library check is a second layer). Glob characters are escaped so
	// e.g. IPv6 literals match literally.
	var patterns []string
	for _, h := range s.allowedHosts(r) {
		patterns = append(patterns, globEscape.Replace(h))
	}
	return websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns:  patterns,
		CompressionMode: websocket.CompressionContextTakeover,
	})
}

var globEscape = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`, `]`, `\]`)

// stillSignedIn re-checks a connection's login (sessions can be revoked and
// the legacy sign-in stops working once passkeys exist).
func (s *Server) stillSignedIn(uid, sessHash string, legacy bool) bool {
	if s.opt.NoAuth {
		return true
	}
	if sessHash != "" {
		return s.users.SessionValid(sessHash)
	}
	if legacy {
		u, ok := s.users.User(uid)
		return ok && !u.Disabled && !s.users.PasskeysExist()
	}
	return false
}

var pong = []byte(`{"t":"pong"}`)

func (s *Server) ws(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	sessHash, _ := r.Context().Value(sessKey).(string)
	legacy, _ := r.Context().Value(legacyKey).(bool)
	signedIn := s.signInCheck(r)
	c, err := s.acceptWS(w, r)
	if err != nil {
		return
	}
	c.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	hub := s.m.Hub()
	client := session.NewClient(u.ID, sessHash, func() {
		cancel()
		_ = c.Close(websocket.StatusPolicyViolation, "disconnected")
	})
	client.BriefIssues = briefIssues(r)
	// What is broadcast while the state is put together comes after it.
	client.Hold()
	hub.Add(client)
	defer hub.Remove(client)

	init := s.stateFor(u, legacy, client.BriefIssues)
	init["t"] = "init"
	client.Init(s.m.ClientProjects(u.ID), s.m.ClientSessions(u.ID))
	client.Start(mustJSON(init))

	go func() {
		ping := time.NewTicker(25 * time.Second)
		defer ping.Stop()
		checks := 0
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-client.Send:
				wctx, wcancel := context.WithTimeout(ctx, 15*time.Second)
				err := c.Write(wctx, websocket.MessageText, b)
				wcancel()
				if err != nil {
					cancel()
					return
				}
			case <-ping.C:
				if checks++; checks%2 == 0 && !signedIn() {
					_ = c.Close(4401, "signed out")
					cancel()
					return
				}
				pctx, pcancel := context.WithTimeout(ctx, 15*time.Second)
				err := c.Ping(pctx)
				pcancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

	a := session.Actor{ID: u.ID, Name: u.Name, Admin: u.Admin}
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		var msg struct {
			T   string `json:"t"`
			SID string `json:"sid"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.T {
		case "ping":
			// The page asks whether the socket still works (a phone back
			// from the background): the answer comes after what is queued.
			client.Enqueue(pong)
		case "sub":
			if err := s.m.Subscribe(client, msg.SID); err != nil {
				client.Enqueue(mustJSON(map[string]any{"t": "suberr", "sid": msg.SID, "error": err.Error()}))
			}
		case "unsub":
			s.m.Unsubscribe(client, msg.SID)
		case "seen":
			s.m.Seen(a, msg.SID)
		case "comments_seen":
			s.m.CommentsSeen(a, msg.SID)
		case "vis":
			// Whether the page is in front of the user and in use, and its
			// browser's Web Push registration: pushes hold back while
			// they use Collie (see notifySession).
			var vis struct {
				V    bool   `json:"v"`
				F    bool   `json:"f"`
				Idle int64  `json:"idle"` // ms since their last input
				SID  string `json:"sid"`
				N    bool   `json:"n"`
				Push string `json:"push"`
			}
			if json.Unmarshal(data, &vis) == nil && len(vis.Push) <= 64 && len(vis.SID) <= 64 {
				client.SetPresence(session.Page{Visible: vis.V, Focused: vis.F, Session: vis.SID, Notifies: vis.N, PushID: vis.Push,
					Idle: time.Duration(min(max(vis.Idle, 0), int64(24*time.Hour/time.Millisecond))) * time.Millisecond})
			}
		}
	}
}

func (s *Server) routes() {
	mx := s.mux
	mx.HandleFunc("GET /healthz", s.healthz)
	mx.HandleFunc("GET /api/state", s.state)
	mx.HandleFunc("GET /api/ws", s.ws)
	mx.HandleFunc("POST /api/admin/firewall/check", s.checkFirewallNow)
	s.authRoutes()
	s.apiRoutes()
	s.workFilesRoutes()
	s.scheduleRoutes()
	s.issueRoutes()
	s.paddockRoutes()
	s.heldRoutes()
	s.pluginRoutes()
	s.pushRoutes()
	s.gitHubRoutes()
	s.previewRoutes()
	s.opsRoutes()
	s.metricsRoutes()
	s.auditRoutes()
	s.desktopRoutes()
	if s.opt.Help != nil {
		h := s.opt.Help.Handler()
		mx.Handle("GET /api/help", h)
		mx.Handle("GET /api/help/{file...}", h)
	}
	s.addedRoutes()
	mx.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { httpError(w, 404, "not found") })
	mx.HandleFunc("/", s.static)
}

// ---- static ----

// named is a file of the web UI with the server's name in place of
// "Collie", for the files that name the app before any of its code runs:
// the page's title and the name iOS suggests for a Home Screen app
// (index.html), and the web app manifest's (what Android and desktop
// browsers call an installed app). ok is false for every other file.
func named(p string, data []byte, name string) (_ []byte, ok bool) {
	switch p {
	case "index.html":
		esc := html.EscapeString(name)
		data = bytes.Replace(data, []byte("<title>Collie</title>"), []byte("<title>"+esc+"</title>"), 1)
		data = bytes.Replace(data, []byte(`<meta name="apple-mobile-web-app-title" content="Collie" />`),
			[]byte(`<meta name="apple-mobile-web-app-title" content="`+esc+`" />`), 1)
		return data, true
	case "manifest.webmanifest":
		var m map[string]any
		if json.Unmarshal(data, &m) != nil {
			return data, true
		}
		m["name"], m["short_name"] = name, name
		b, err := json.Marshal(m)
		if err != nil {
			return data, true
		}
		return b, true
	}
	return data, false
}

// diagramFrame is the web UI's page where Mermaid draws diagrams.
const diagramFrame = "diagram-frame.html"

var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// diagramFrameCSP is the policy of the diagram frame's page: sandboxed and
// offline as sandboxScriptCSP, but what runs is only the page's script (by
// its hash) and what that loads from a blob (Mermaid, which Collie's page
// hands it). Nothing a diagram says runs, not even a handler.
func diagramFrameCSP(page []byte) string {
	src := "'none'"
	if m := inlineScript.FindSubmatch(page); m != nil {
		sum := sha256.Sum256(m[1])
		src = "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "' blob:"
	}
	return "sandbox allow-scripts; default-src 'none'; script-src " + src + "; style-src 'unsafe-inline'; img-src data:; font-src data:; " +
		"base-uri 'none'; form-action 'none'; frame-ancestors 'self'; webrtc 'block'"
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if s.opt.Web == nil {
		http.Error(w, "web UI not built", 500)
		return
	}
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if p == "" {
		p = "index.html"
	}
	data, err := fs.ReadFile(s.opt.Web, p)
	if err != nil {
		// SPA fallback
		p = "index.html"
		data, err = fs.ReadFile(s.opt.Web, p)
		if err != nil {
			http.Error(w, "not found", 404)
			return
		}
	}
	ctype := mime.TypeByExtension(filepath.Ext(p))
	if ctype == "" {
		ctype = http.DetectContentType(data)
	}
	if p == "index.html" {
		s.holdSignInCookie(w, r)
	}
	gzKey := p
	if name := s.m.Store().Settings().Name; name != "" {
		if b, ok := named(p, data, name); ok {
			data, gzKey = b, p+"\x00"+name
		}
	}
	w.Header().Set("Content-Type", ctype)
	if p == diagramFrame {
		// Mermaid draws there what Markdown says (web/src/diagram.ts): in
		// the sandbox of an HTML page from an agent, with scripts on only
		// in Collie's frame, and then only the page's own.
		csp := sandboxCSP
		if r.Header.Get("Sec-Fetch-Dest") == "iframe" {
			csp = diagramFrameCSP(data)
		}
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Add("Vary", "Sec-Fetch-Dest")
	}
	if strings.HasPrefix(p, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	compressible := strings.HasPrefix(ctype, "text/") || strings.Contains(ctype, "javascript") ||
		strings.Contains(ctype, "json") || strings.Contains(ctype, "svg")
	if compressible && len(data) > 1024 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		gz, ok := s.gz.Load(gzKey)
		if !ok {
			var buf bytes.Buffer
			zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
			_, _ = zw.Write(data)
			_ = zw.Close()
			gz = buf.Bytes()
			s.gz.Store(gzKey, gz)
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
		data = gz.([]byte)
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

// ---- helpers ----

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func decode(r *http.Request, v any) error {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		return errors.New("content-type must be application/json")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 8<<20))
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write json: %v", err)
	}
}

// zipFrom is the size from which writeZipJSON compresses an answer: a
// smaller one fits in a packet or two either way.
const zipFrom = 2 << 10

// writeZipJSON is writeJSON for an answer that may be long (the whole
// state, hundreds of messages, a large diff, thousands of models),
// compressed where the page takes it: a phone may be far away.
//
// Only for answers without tokens, sign-in codes and links: the size of a
// compressed one tells a little about what is in it. zip_test.go lists who
// calls this.
func writeZipJSON(w http.ResponseWriter, r *http.Request, v any) {
	var b bytes.Buffer
	if err := json.NewEncoder(&b).Encode(v); err != nil {
		log.Printf("write json: %v", err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("Vary", "Accept-Encoding")
	if b.Len() < zipFrom || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		_, _ = w.Write(b.Bytes())
		return
	}
	h.Set("Content-Encoding", "gzip")
	zw, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	_, err := zw.Write(b.Bytes())
	if err = errors.Join(err, zw.Close()); err != nil {
		log.Printf("write json: %v", err)
	}
}

func httpError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	// (A cache in front, such as Cloudflare's, keeps no answer of Collie's
	// API for anyone else.)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": msg})
}

// fail maps manager errors to HTTP statuses.
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, session.ErrNotFound), errors.Is(err, auth.ErrNotFound):
		httpError(w, http.StatusNotFound, "not found")
	case errors.Is(err, session.ErrForbidden):
		httpError(w, http.StatusForbidden, err.Error())
	default:
		httpError(w, http.StatusBadRequest, err.Error())
	}
}
