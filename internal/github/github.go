// Package github connects Collie's users to GitHub, so their agents can
// clone, push and open pull requests without a token pasted into the
// environment.
//
// It goes through a GitHub App that belongs to this Collie: an admin
// creates it from a manifest Collie fills in (one form on GitHub), and
// each user then signs in to it. The token a user gets reaches only the
// repositories they installed the app on (or that an organization did),
// with the app's permissions, and lasts eight hours; Collie keeps it fresh
// with the refresh token.
//
// A user may connect several GitHub accounts (their own and their
// company's, say), and choose which one each project uses, or none; the
// default applies to the rest. In a paddock (a customer's projects, kept
// apart: session/paddocks.go) the default is the connection chosen for
// that paddock, none until one is. A project's containers get only the
// token of the connection chosen there (ForProject).
//
// Collie keeps neither the app's private key nor its webhook secret: it
// never acts as the app itself, only as the users who connected.
//
// A Collie without the app (one run on a laptop, say), or a user the app
// doesn't suit, connects with a token instead (AddToken): the one GitHub
// CLI gets when it signs in (`gh auth login`, which Collie runs for them),
// or one they paste. Such a connection is a choice like any other, but
// reaches what the token reaches, and Collie can neither renew nor revoke
// it: it keeps the token until the user disconnects, and marks it broken
// once GitHub stops taking it.
package github

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/gitutil"
)

const (
	DefaultWeb = "https://github.com"
	DefaultAPI = "https://api.github.com"
)

// Permissions are what the app asks for: enough to clone, push, and work
// with issues and pull requests, and to read CI results. Never Actions
// write, Workflows, Secrets or Administration, so an agent can't start or
// change a workflow (docs/security.md).
var Permissions = map[string]string{
	"metadata":      "read",
	"contents":      "write",
	"pull_requests": "write",
	"issues":        "write",
	"checks":        "read",
	"statuses":      "read",
	"actions":       "read",
}

// Paths on Collie that GitHub sends the browser back to. They are pages of
// the web app (not /api/), which then call the API from Collie's origin.
const (
	AppPath       = "/github/app"       // after the admin created the app
	CallbackPath  = "/github/callback"  // after a user authorized it
	InstalledPath = "/github/installed" // after a user installed or configured it
)

// refreshMargin is how long before a token expires it is renewed: the
// refresher runs every few minutes, so agents always find one that works.
const refreshMargin = time.Hour

// checkEvery is how often GitHub is asked whether it still takes a token
// connection's token (a user may revoke it there, and GitHub drops a
// token when the same account signs GitHub CLI in too many times).
const checkEvery = time.Hour

// pendingTTL is how long a started sign-in or app creation may take, and
// maxTries how many codes it may be tried with.
const (
	pendingTTL = 15 * time.Minute
	maxTries   = 5
)

var (
	ErrNoApp        = errors.New("GitHub isn't set up on this Collie yet: an admin can do it in Settings → GitHub → GitHub App")
	ErrAppExists    = errors.New("this Collie already has a GitHub App: remove it first")
	ErrNotLinked    = errors.New("not connected to GitHub")
	ErrUnknownConn  = errors.New("you have no such GitHub connection (any more)")
	ErrBadState     = errors.New("this GitHub sign-in has expired or was started elsewhere: start it again from Collie")
	ErrOtherSignIn  = errors.New("this GitHub sign-in was started on another device or browser: paste the code there")
	ErrNotOurApp    = errors.New("the app GitHub created isn't the one Collie's form described: start again from Settings → GitHub → GitHub App")
	ErrDisconnected = errors.New("GitHub no longer accepts this connection: connect again")
	ErrBadToken     = errors.New("GitHub doesn't accept this token")
	ErrNotToken     = errors.New("that doesn't look like a GitHub token (ghp_…, github_pat_… or gho_…)")
	ErrShortToken   = errors.New("this token lasts only hours (a GitHub App's): use GitHub CLI's sign-in or a personal access token")
)

// App is this Collie's GitHub App.
type App struct {
	ID           int64  `json:"id"`
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Owner        string `json:"owner"`
	OwnerType    string `json:"ownerType"` // "User" or "Organization"
	HTMLURL      string `json:"htmlUrl"`
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	CreatedAt    int64  `json:"createdAt"`
	CreatedBy    string `json:"createdBy"` // Collie user id
}

// InstallURL is where a user chooses the repositories the app may reach.
func (a App) InstallURL() string { return strings.TrimRight(a.HTMLURL, "/") + "/installations/new" }

// SettingsURL is the app's settings page on GitHub (for its owner).
func (a App) SettingsURL(web string) string {
	if a.OwnerType == "Organization" {
		return web + "/organizations/" + url.PathEscape(a.Owner) + "/settings/apps/" + url.PathEscape(a.Slug)
	}
	return web + "/settings/apps/" + url.PathEscape(a.Slug)
}

// Kinds of connection (Conn.Kind).
const (
	KindApp   = ""      // through this Collie's GitHub App
	KindGH    = "gh"    // a token GitHub CLI's sign-in got (gh auth login)
	KindToken = "token" // a token the user pasted
)

// Conn is one of a user's connections: a GitHub account they signed in to.
// Times are Unix seconds; 0 = never.
type Conn struct {
	// ID names the connection: the GitHub account's id, so that signing in
	// to the same account again renews its connection instead of adding
	// another. A token for the account is a connection of its own
	// (tokenConnID), next to the app's.
	ID       string `json:"id"`
	Kind     string `json:"kind,omitempty"`
	Label    string `json:"label,omitempty"` // the user's name for it ("" = the login)
	Login    string `json:"login"`
	GitHubID int64  `json:"githubId"`
	Name     string `json:"name,omitempty"`
	// AuthorName and AuthorEmail are who the user's agents commit as where
	// they use this connection ("" = as their profile's gitconfig says).
	AuthorName     string `json:"authorName,omitempty"`
	AuthorEmail    string `json:"authorEmail,omitempty"`
	ClientID       string `json:"clientId,omitempty"` // the app the tokens belong to ("" for a token)
	AccessToken    string `json:"accessToken,omitempty"`
	Expires        int64  `json:"expires,omitempty"` // a token's: the expiry date GitHub gave it
	RefreshToken   string `json:"refreshToken,omitempty"`
	RefreshExpires int64  `json:"refreshExpires,omitempty"`
	// Scopes are a token's OAuth scopes as GitHub lists them ("" for a
	// fine-grained token, which has permissions instead).
	Scopes      string `json:"scopes,omitempty"`
	ConnectedAt int64  `json:"connectedAt"`
	// Broken says why the connection stopped working (GitHub refused to
	// renew it, or no longer takes a token): the user connects again.
	Broken string `json:"broken,omitempty"`
	// Reach is where it reached when Collie last asked GitHub (CheckReach);
	// nil until then, and again once its token is replaced.
	Reach *Reach `json:"reach,omitempty"`
}

// IsToken reports whether the connection is a token of the user's rather
// than the app's.
func (c Conn) IsToken() bool { return c.Kind == KindGH || c.Kind == KindToken }

// None is the choice of no connection: for a project, or as the default.
const None = "none"

// account is what a user keeps (users/<id>/github.json): their
// connections, and which one their agents use where.
type account struct {
	Conns []Conn `json:"conns"`
	// Default is the connection of projects without a choice ("" = none).
	Default string `json:"default,omitempty"`
	// Projects maps a project's id to the connection chosen there, or None.
	Projects map[string]string `json:"projects,omitempty"`
	// Paddocks maps a paddock's id to the connection its projects without
	// a choice (and the user's Home there) use. A paddock that isn't here
	// has none.
	Paddocks map[string]string `json:"paddocks,omitempty"`
}

func (a account) find(id string) int {
	if id == "" || id == None {
		return -1
	}
	return slices.IndexFunc(a.Conns, func(c Conn) bool { return c.ID == id })
}

// Config wires the service to Collie.
type Config struct {
	DataDir string
	// UserDir is where a user's connections are kept (their own folder,
	// removed with them).
	UserDir func(uid string) string
	// Changed is told that what a user's agents get from GitHub may have
	// changed (a token renewed or revoked, a choice made), so that each of
	// their projects gets the token chosen there again (ForProject).
	Changed func(uid string)
	// Active reports whether a user may still use Collie (not disabled or
	// deleted); nil: everyone.
	Active func(uid string) bool
	// PaddockOf is the paddock a project is in ("" the default one, and
	// for a project it doesn't know); nil: every project is in the
	// default one.
	PaddockOf func(projectID string) string
	// PaddockFits reports whether the user's connection id may be used in
	// a paddock, from what it was last found to reach (nil: never
	// checked); nil: every connection may.
	PaddockFits func(uid, paddock, id string, reach *Reach) bool
	// Web and API are GitHub's addresses (tests point them elsewhere).
	Web, API string
	Client   *http.Client
	Now      func() time.Time
}

// Service is the GitHub connections of every user.
type Service struct {
	cfg Config

	mu      sync.Mutex
	pending map[string]pending
	locks   map[string]*sync.Mutex
	checked map[string]time.Time  // token connections (uid/id) → when GitHub last took them
	cond    map[string]condAnswer // answers kept with their ETag (pulls.go)
}

// pending is a sign-in or app creation in progress. It belongs to the
// Collie sign-in (session) that started it.
type pending struct {
	uid      string
	sess     string
	kind     string // "app" or "user"
	verifier string // PKCE, for "user"
	nonce    string // in the manifest's description, for "app"
	tries    int
	exp      time.Time
}

// New returns the service. Nothing is read until it is used.
func New(cfg Config) *Service {
	if cfg.Web == "" {
		cfg.Web = DefaultWeb
	}
	if cfg.API == "" {
		cfg.API = DefaultAPI
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 30 * time.Second}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Changed == nil {
		cfg.Changed = func(string) {}
	}
	return &Service{cfg: cfg, pending: map[string]pending{}, locks: map[string]*sync.Mutex{}, checked: map[string]time.Time{}}
}

// Web is GitHub's web address.
func (s *Service) Web() string { return s.cfg.Web }

func (s *Service) appPath() string { return filepath.Join(s.cfg.DataDir, "github", "app.json") }

func (s *Service) connPath(uid string) string {
	return filepath.Join(s.cfg.UserDir(uid), "github.json")
}

func (s *Service) userLock(uid string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.locks[uid]
	if l == nil {
		l = &sync.Mutex{}
		s.locks[uid] = l
	}
	return l
}

// App returns this Collie's GitHub App, if there is one.
func (s *Service) App() (App, bool) {
	var a App
	b, err := os.ReadFile(s.appPath())
	if err != nil || json.Unmarshal(b, &a) != nil || a.ClientID == "" {
		return App{}, false
	}
	return a, true
}

// ---- creating the app (admins) ----

var loginRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

// Manifest starts creating the app: the browser posts manifest (as the
// form field "manifest") to action, on GitHub, and GitHub sends it back to
// origin+AppPath with a code for CreateApp. org, if set, is the
// organization that will own the app (the admin must be one of its
// owners); otherwise it is the admin's own account. sess is the admin's
// Collie sign-in, which alone can finish it.
func (s *Service) Manifest(uid, sess, origin, org string) (action, manifest string, err error) {
	if _, ok := s.App(); ok {
		return "", "", ErrAppExists
	}
	o, err := url.Parse(origin)
	if err != nil || (o.Scheme != "https" && o.Scheme != "http") || o.Host == "" || (o.Path != "" && o.Path != "/") || o.RawQuery != "" {
		return "", "", fmt.Errorf("can't tell Collie's address (%q)", origin)
	}
	origin = o.Scheme + "://" + o.Host
	org = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(org), "@"))
	if org != "" && !loginRe.MatchString(org) {
		return "", "", fmt.Errorf("%q isn't a GitHub organization name", org)
	}
	// The nonce comes back with the app GitHub makes, which shows it was
	// made from this form: a code for someone else's app, pasted where this
	// one waits, is refused.
	nonce := randomString(8)
	m := map[string]any{
		"name":                     appName(o.Hostname()),
		"url":                      "https://github.com/tattsun/collie",
		"description":              "Lets the agents of " + origin + " work with the repositories their users choose. (Collie setup " + nonce + ")",
		"public":                   true,
		"redirect_url":             origin + AppPath,
		"callback_urls":            []string{origin + CallbackPath},
		"setup_url":                origin + InstalledPath,
		"setup_on_update":          true,
		"request_oauth_on_install": false,
		"default_permissions":      Permissions,
		"default_events":           []string{},
	}
	// Webhooks aren't used, and the hook is optional, but it has been sent
	// (inactive) since the start. GitHub refuses its URL, even an inactive
	// one, at an address it can't reach from the internet, such as
	// http://localhost: leave it out there.
	if !onlyLocal(o.Hostname()) {
		m["hook_attributes"] = map[string]any{"url": origin + "/github/webhook", "active": false}
	}
	b, _ := json.Marshal(m)
	state, err := s.begin(pending{uid: uid, sess: sess, kind: "app", nonce: nonce})
	if err != nil {
		return "", "", err
	}
	action = s.cfg.Web + "/settings/apps/new"
	if org != "" {
		action = s.cfg.Web + "/organizations/" + url.PathEscape(org) + "/settings/apps/new"
	}
	return action + "?state=" + url.QueryEscape(state), string(b), nil
}

// onlyLocal reports whether host is a name or address that GitHub can't
// reach from the internet: localhost, a private, loopback or link-local
// address (or Tailscale's 100.64.0.0/10), or a LAN name.
func onlyLocal(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	if a, err := netip.ParseAddr(h); err == nil {
		a = a.Unmap()
		return !a.IsGlobalUnicast() || a.IsPrivate() || cgnat.Contains(a)
	}
	if !strings.Contains(h, ".") {
		return true // localhost, or a LAN name without a domain
	}
	for _, s := range []string{".localhost", ".local", ".lan", ".internal", ".home.arpa"} {
		if strings.HasSuffix(h, s) {
			return true
		}
	}
	return false
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// appName is the name the form starts with (GitHub allows 34 characters,
// unique across GitHub; the admin may change it there).
func appName(host string) string {
	label, _, _ := strings.Cut(host, ".")
	if label == "" || label == "localhost" || strings.Trim(label, "0123456789") == "" {
		return "Collie"
	}
	n := "Collie (" + label + ")"
	if len(n) > 34 {
		n = n[:33] + ")"
	}
	return n
}

// CreateApp finishes creating the app with the code GitHub sent back, in
// the sign-in that started it.
func (s *Service) CreateApp(ctx context.Context, uid, sess, code, state string) (App, error) {
	p, err := s.take(state, uid, sess, "app")
	if err != nil {
		return App{}, err
	}
	if _, ok := s.App(); ok {
		return App{}, ErrAppExists
	}
	if code == "" || strings.ContainsAny(code, "/?#") {
		return App{}, errors.New("GitHub sent no code back")
	}
	var r struct {
		ID           int64  `json:"id"`
		Slug         string `json:"slug"`
		Name         string `json:"name"`
		Description  string `json:"description"`
		HTMLURL      string `json:"html_url"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		Owner        struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"owner"`
	}
	if err := s.apiCall(ctx, "POST", "/app-manifests/"+url.PathEscape(code)+"/conversions", "", nil, &r); err != nil {
		s.failed(state)
		return App{}, fmt.Errorf("GitHub didn't finish creating the app: %w", err)
	}
	if !strings.Contains(r.Description, "(Collie setup "+p.nonce+")") {
		s.failed(state)
		return App{}, ErrNotOurApp
	}
	if r.ClientID == "" || r.ClientSecret == "" || r.Slug == "" {
		return App{}, errors.New("GitHub's answer has no client ID or secret")
	}
	a := App{ID: r.ID, Slug: r.Slug, Name: r.Name, Owner: r.Owner.Login, OwnerType: r.Owner.Type,
		HTMLURL: cmp.Or(r.HTMLURL, s.cfg.Web+"/apps/"+r.Slug), ClientID: r.ClientID, ClientSecret: r.ClientSecret,
		CreatedAt: s.cfg.Now().Unix(), CreatedBy: uid}
	if err := writeJSON(s.appPath(), a); err != nil {
		return App{}, err
	}
	s.done(state)
	return a, nil
}

// RemoveApp forgets the app and every user's connection to it, and
// revokes their tokens at GitHub (in the background). The app stays on
// GitHub until its owner deletes it there. Connections with a token of
// the user's stay; projects that chose one of the app's get none, as
// after Disconnect.
func (s *Service) RemoveApp() error {
	a, ok := s.App()
	for _, uid := range s.connectedUsers() {
		var tokens []string
		err := s.edit(uid, func(acct *account) error {
			for _, c := range acct.Conns {
				if !c.IsToken() {
					if ok && c.ClientID == a.ClientID && c.AccessToken != "" {
						tokens = append(tokens, c.AccessToken)
					}
					forget(acct, c.ID)
				}
			}
			acct.Conns = slices.DeleteFunc(acct.Conns, func(c Conn) bool { return !c.IsToken() })
			return nil
		})
		if err != nil {
			log.Printf("github: %s: %v", uid, err)
		}
		s.revokeLater(a, tokens)
	}
	if err := os.Remove(s.appPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// forget makes the projects that chose connection id use none, and takes
// it away as the default and as a paddock's.
func forget(acct *account, id string) {
	if acct.Default == id {
		acct.Default = ""
	}
	for p, x := range acct.Projects {
		if x == id {
			acct.Projects[p] = None
		}
	}
	for pd, x := range acct.Paddocks {
		if x == id {
			delete(acct.Paddocks, pd)
		}
	}
}

// ---- connecting a user ----

// AuthorizeURL starts a user's sign-in: the browser goes there, and GitHub
// sends it back to the app's callback with a code for Finish. That is the
// callback URL in the app's settings on GitHub (no redirect_uri), so an
// admin who moves Collie changes it there. sess is the user's Collie
// sign-in, which alone can finish it.
//
// GitHub authorizes whichever account is signed in on github.com in that
// browser. When the user has connected one already, GitHub is asked to
// show its account picker (prompt=select_account), so that they can pick
// another account they are signed in to there.
func (s *Service) AuthorizeURL(uid, sess string) (string, error) {
	a, ok := s.App()
	if !ok {
		return "", ErrNoApp
	}
	another := len(s.current(uid).Conns) > 0
	verifier := randomString(32)
	state, err := s.begin(pending{uid: uid, sess: sess, kind: "user", verifier: verifier})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id":             {a.ClientID},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	if another {
		q.Set("prompt", "select_account")
	}
	return s.cfg.Web + "/login/oauth/authorize?" + q.Encode(), nil
}

// Finish completes a user's sign-in with the code GitHub sent back, in the
// sign-in that started it. The code works only with the PKCE verifier kept
// for that sign-in, so a code from anyone else's is refused by GitHub.
//
// The GitHub account that signed in becomes a new connection, or renews
// the user's connection to it (updated): its name, its commit name and
// email, and the projects that chose it stay. The user's first connection
// becomes their default.
func (s *Service) Finish(ctx context.Context, uid, sess, code, state string) (c Conn, updated bool, err error) {
	p, err := s.take(state, uid, sess, "user")
	if err != nil {
		return Conn{}, false, err
	}
	a, ok := s.App()
	if !ok {
		return Conn{}, false, ErrNoApp
	}
	if code == "" {
		return Conn{}, false, errors.New("GitHub sent no code back")
	}
	t, err := s.token(ctx, a, url.Values{"code": {code}, "code_verifier": {p.verifier}})
	if err != nil {
		s.failed(state)
		return Conn{}, false, err
	}
	var u struct {
		Login string `json:"login"`
		ID    int64  `json:"id"`
		Name  string `json:"name"`
	}
	if err := s.apiCall(ctx, "GET", "/user", t.AccessToken, nil, &u); err != nil {
		return Conn{}, false, fmt.Errorf("couldn't read your GitHub account: %w", err)
	}
	if !loginRe.MatchString(u.Login) || u.ID <= 0 {
		return Conn{}, false, fmt.Errorf("unexpected GitHub account %q", u.Login)
	}
	now := s.cfg.Now()
	c = Conn{ID: connID(u.ID), Login: u.Login, GitHubID: u.ID, Name: u.Name, ClientID: a.ClientID, ConnectedAt: now.Unix()}
	t.apply(&c, now)
	err = s.edit(uid, func(acct *account) error {
		// Connections to an app that is gone are of no use any more.
		acct.Conns = slices.DeleteFunc(acct.Conns, func(x Conn) bool { return !x.IsToken() && x.ClientID != a.ClientID })
		if i := acct.find(c.ID); i >= 0 {
			old := acct.Conns[i]
			if old.AccessToken != "" {
				s.revoke(ctx, a, old.AccessToken) // replaced
			}
			c.keep(old)
			acct.Conns[i] = c
			updated = true
			return nil
		}
		acct.Conns = append(acct.Conns, c)
		if len(acct.Conns) == 1 {
			acct.Default = c.ID
		}
		return nil
	})
	if err != nil {
		return Conn{}, false, err
	}
	s.done(state)
	return c, updated, nil
}

// keep takes over what the user set on old, the connection that c renews.
func (c *Conn) keep(old Conn) {
	c.Label, c.AuthorName, c.AuthorEmail = old.Label, old.AuthorName, old.AuthorEmail
}

// connID is the id of the connection to a GitHub account.
func connID(githubID int64) string { return strconv.FormatInt(githubID, 10) }

// ConnStatus is a connection without its tokens.
type ConnStatus struct {
	ID          string `json:"id"`
	Kind        string `json:"kind,omitempty"`
	Label       string `json:"label"`
	Login       string `json:"login"`
	GitHubID    int64  `json:"githubId"`
	Name        string `json:"name,omitempty"`
	AuthorName  string `json:"authorName,omitempty"`
	AuthorEmail string `json:"authorEmail,omitempty"`
	ConnectedAt int64  `json:"connectedAt"`
	Broken      string `json:"broken,omitempty"`
	// A token's: what sort it is (TokenType), its OAuth scopes and expiry.
	TokenType string   `json:"tokenType,omitempty"`
	Scopes    []string `json:"scopes,omitempty"`
	Expires   int64    `json:"expires,omitempty"`
	// Reach is where it reached when last checked (nil: not yet).
	Reach *Reach `json:"reach,omitempty"`
}

// Status is the connection without its tokens.
func (c Conn) Status() ConnStatus {
	st := ConnStatus{ID: c.ID, Kind: c.Kind, Label: cmp.Or(c.Label, c.Login), Login: c.Login, GitHubID: c.GitHubID, Name: c.Name,
		AuthorName: c.AuthorName, AuthorEmail: c.AuthorEmail, ConnectedAt: c.ConnectedAt, Broken: c.Broken, Reach: c.Reach}
	if c.IsToken() {
		st.TokenType, st.Scopes, st.Expires = TokenType(c.AccessToken), splitScopes(c.Scopes), c.Expires
	}
	return st
}

// View is a user's connections to this Collie's app, and their choices.
type View struct {
	Conns []ConnStatus `json:"conns"`
	// Default is the connection of projects without a choice ("" = none).
	Default string `json:"default"`
	// Projects maps a project's id to the connection chosen there, or None.
	Projects map[string]string `json:"projects"`
	// Paddocks maps a paddock's id to its connection (none if not there).
	Paddocks map[string]string `json:"paddocks"`
}

// Connections reports a user's connections to this Collie's app.
func (s *Service) Connections(uid string) View {
	acct := s.current(uid)
	v := View{Conns: []ConnStatus{}, Projects: map[string]string{}, Paddocks: map[string]string{}}
	for _, c := range acct.Conns {
		v.Conns = append(v.Conns, c.Status())
	}
	if acct.find(acct.Default) >= 0 {
		v.Default = acct.Default
	}
	for p, id := range acct.Projects {
		if acct.find(id) < 0 {
			id = None
		}
		v.Projects[p] = id
	}
	for pd, id := range acct.Paddocks {
		if acct.find(id) >= 0 {
			v.Paddocks[pd] = id
		}
	}
	return v
}

// current is the user's account with only the connections that can work:
// their tokens, and their connections to the current app.
func (s *Service) current(uid string) account {
	acct, _ := s.load(uid)
	a, ok := s.App()
	acct.Conns = slices.DeleteFunc(acct.Conns, func(c Conn) bool { return !usable(c, a, ok) })
	return acct
}

// usable reports whether c can work with this Collie's app (a, if ok).
func usable(c Conn, a App, ok bool) bool { return c.IsToken() || ok && c.ClientID == a.ClientID }

// ForProject is the login and current token of the connection the user's
// agents use in a project: the one chosen there, else the default (for a
// project in a paddock: the paddock's, none unless chosen). Both are
// empty when that is none, when the connection is broken or gone, and
// when the user may no longer use Collie. It reads without the user's
// lock (the file is replaced whole), so Changed may call it.
func (s *Service) ForProject(uid, projectID string) (login, token string) {
	if !s.active(uid) {
		return "", ""
	}
	acct := s.current(uid)
	id := s.choiceIn(acct, projectID)
	if i := acct.find(id); i >= 0 {
		if c := acct.Conns[i]; c.Broken == "" && c.AccessToken != "" && s.fits(uid, s.paddockOf(projectID), c) {
			return c.Login, c.AccessToken
		}
	}
	return "", ""
}

// fits reports whether c may be used in paddock ("" the default one,
// where every connection may).
func (s *Service) fits(uid, paddock string, c Conn) bool {
	if paddock == "" || s.cfg.PaddockFits == nil {
		return true
	}
	return s.cfg.PaddockFits(uid, paddock, c.ID, c.Reach)
}

// ForPaddockHome is the login and current token of the connection the
// user chose for a paddock, which their Home there uses: a Home has no
// choice of its own. Empty as in ForProject.
func (s *Service) ForPaddockHome(uid, paddock string) (login, token string) {
	if paddock == "" || !s.active(uid) {
		return "", ""
	}
	acct := s.current(uid)
	if i := acct.find(acct.Paddocks[paddock]); i >= 0 {
		if c := acct.Conns[i]; c.Broken == "" && c.AccessToken != "" && s.fits(uid, paddock, c) {
			return c.Login, c.AccessToken
		}
	}
	return "", ""
}

// choiceIn is the connection (or None, or "") acct uses in the project.
func (s *Service) choiceIn(acct account, projectID string) string {
	if id, chosen := acct.Projects[projectID]; chosen {
		return id
	}
	if pd := s.paddockOf(projectID); pd != "" {
		return acct.Paddocks[pd]
	}
	return acct.Default
}

func (s *Service) paddockOf(projectID string) string {
	if s.cfg.PaddockOf == nil {
		return ""
	}
	return s.cfg.PaddockOf(projectID)
}

// UsedIn is the connection the user's agents use in the project ("" for
// none): as ForProject, whether or not it works now.
func (s *Service) UsedIn(uid, projectID string) string {
	acct := s.current(uid)
	id := s.choiceIn(acct, projectID)
	if acct.find(id) < 0 {
		return ""
	}
	return id
}

// AuthorForProject is the commit name and email of the connection the
// user's agents use in the project, each "" if it has none, as if there
// is no connection. Unlike ForProject, it doesn't matter whether the
// connection works now, or fits the project's paddock: commits don't
// change their author while a token is renewed.
func (s *Service) AuthorForProject(uid, projectID string) (name, email string) {
	acct := s.current(uid)
	return acct.author(s.choiceIn(acct, projectID))
}

// AuthorForPaddockHome is AuthorForProject for the user's Home in a
// paddock, which uses the connection chosen for the paddock.
func (s *Service) AuthorForPaddockHome(uid, paddock string) (name, email string) {
	if paddock == "" {
		return "", ""
	}
	acct := s.current(uid)
	return acct.author(acct.Paddocks[paddock])
}

// author is the commit name and email of the connection id.
func (a account) author(id string) (name, email string) {
	if i := a.find(id); i >= 0 {
		return a.Conns[i].AuthorName, a.Conns[i].AuthorEmail
	}
	return "", ""
}

// Tokens lists all of the user's current tokens (to keep them out of
// messages others may see).
func (s *Service) Tokens(uid string) []string {
	acct, _ := s.load(uid)
	var out []string
	for _, c := range acct.Conns {
		if c.AccessToken != "" {
			out = append(out, c.AccessToken)
		}
	}
	return out
}

// CheckChoice tells whether id is a choice the user can make for a
// project: one of their connections, None, or "" (the default).
func (s *Service) CheckChoice(uid, id string) error {
	if id == "" || id == None || s.current(uid).find(id) >= 0 {
		return nil
	}
	return ErrUnknownConn
}

// SetProject chooses the connection the user's agents use in a project:
// id, None, or "" for the default.
func (s *Service) SetProject(uid, projectID, id string) error {
	if projectID == "" {
		return errors.New("no project")
	}
	return s.edit(uid, func(acct *account) error {
		if err := s.checkIn(*acct, id); err != nil {
			return err
		}
		if id == "" {
			delete(acct.Projects, projectID)
			return nil
		}
		if acct.Projects == nil {
			acct.Projects = map[string]string{}
		}
		acct.Projects[projectID] = id
		return nil
	})
}

// ProjectChoices counts the users who chose a connection (or none) for
// the project itself.
func (s *Service) ProjectChoices(projectID string) int {
	n := 0
	for _, uid := range s.connectedUsers() {
		if _, ok := s.current(uid).Projects[projectID]; ok {
			n++
		}
	}
	return n
}

// DropProject forgets every user's own choice for the project, and says
// how many there were. Collie does when the project moves to another
// paddock: a connection chosen for it there (where that took no passkey
// check, say) doesn't follow it; it uses the one chosen for the paddock
// it went to.
func (s *Service) DropProject(projectID string) int {
	n := 0
	for _, uid := range s.connectedUsers() {
		if _, ok := s.current(uid).Projects[projectID]; !ok {
			continue
		}
		dropped := false
		if err := s.edit(uid, func(acct *account) error {
			if _, ok := acct.Projects[projectID]; ok {
				delete(acct.Projects, projectID)
				dropped = true
			}
			return nil
		}); err != nil {
			log.Printf("github: %s's choice for %s: %v", uid, projectID, err)
		}
		if dropped {
			n++
		}
	}
	return n
}

// SetDefault chooses the connection of projects without a choice: id, or
// None (or "").
func (s *Service) SetDefault(uid, id string) error {
	return s.edit(uid, func(acct *account) error {
		if err := s.checkIn(*acct, id); err != nil {
			return err
		}
		if id == None {
			id = ""
		}
		acct.Default = id
		return nil
	})
}

// SetPaddock chooses the connection of the user's projects without a
// choice in a paddock, and of their Home there: id, or None (or "").
func (s *Service) SetPaddock(uid, paddock, id string) error {
	if paddock == "" {
		return errors.New("no paddock")
	}
	return s.edit(uid, func(acct *account) error {
		if err := s.checkIn(*acct, id); err != nil {
			return err
		}
		if id == "" || id == None {
			delete(acct.Paddocks, paddock)
			return nil
		}
		if acct.Paddocks == nil {
			acct.Paddocks = map[string]string{}
		}
		acct.Paddocks[paddock] = id
		return nil
	})
}

// PaddockChoice is the connection the user chose for a paddock ("" none).
func (s *Service) PaddockChoice(uid, paddock string) string {
	acct := s.current(uid)
	if id := acct.Paddocks[paddock]; acct.find(id) >= 0 {
		return id
	}
	return ""
}

// PaddockUsers lists the users with a choice for the paddock, or for one
// of these projects (its).
func (s *Service) PaddockUsers(paddock string, projects []string) []string {
	var out []string
	for _, uid := range s.connectedUsers() {
		acct, _ := s.load(uid)
		_, in := acct.Paddocks[paddock]
		for _, pid := range projects {
			_, chose := acct.Projects[pid]
			in = in || chose
		}
		if in {
			out = append(out, uid)
		}
	}
	return out
}

// ForgetPaddock forgets the user's choices for the paddock and for these
// projects (its), and says how many there were: they left the group whose
// paddock it is, and choose again should they join again.
func (s *Service) ForgetPaddock(uid, paddock string, projects []string) int {
	if !slices.Contains(s.PaddockUsers(paddock, projects), uid) {
		return 0
	}
	n := 0
	err := s.edit(uid, func(acct *account) error {
		if _, ok := acct.Paddocks[paddock]; ok {
			delete(acct.Paddocks, paddock)
			n++
		}
		for _, pid := range projects {
			if _, ok := acct.Projects[pid]; ok {
				delete(acct.Projects, pid)
				n++
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("github: %s's choices for paddock %s: %v", uid, paddock, err)
	}
	return n
}

// checkIn is CheckChoice on an account just loaded.
func (s *Service) checkIn(acct account, id string) error {
	if id == "" || id == None {
		return nil
	}
	a, ok := s.App()
	if i := acct.find(id); i >= 0 && usable(acct.Conns[i], a, ok) {
		return nil
	}
	return ErrUnknownConn
}

// ConnEdit is what Edit changes of a connection (nil: nothing).
type ConnEdit struct {
	// Label is the user's name for it ("" goes back to its login).
	Label *string `json:"label"`
	// AuthorName and AuthorEmail are who commits where it is used are by
	// ("" goes back to the user's profile).
	AuthorName  *string `json:"authorName"`
	AuthorEmail *string `json:"authorEmail"`
}

// Rename names a connection ("" goes back to its login).
func (s *Service) Rename(uid, id, label string) error {
	_, err := s.Edit(uid, id, ConnEdit{Label: &label})
	return err
}

// Edit changes what the user sets on a connection, all of e or nothing.
// authored reports whether its commit name or email is another now.
func (s *Service) Edit(uid, id string, e ConnEdit) (authored bool, err error) {
	for _, f := range []struct {
		v     *string
		clean func(string) (string, error)
	}{{e.Label, cleanLabel}, {e.AuthorName, gitutil.CleanAuthorName}, {e.AuthorEmail, gitutil.CleanAuthorEmail}} {
		if f.v == nil {
			continue
		}
		if _, err := f.clean(*f.v); err != nil {
			return false, err
		}
	}
	err = s.edit(uid, func(acct *account) error {
		i := acct.find(id)
		if i < 0 {
			return ErrUnknownConn
		}
		c := &acct.Conns[i]
		if e.Label != nil {
			if c.Label, _ = cleanLabel(*e.Label); c.Label == c.Login {
				c.Label = ""
			}
		}
		was := *c
		if e.AuthorName != nil {
			c.AuthorName, _ = gitutil.CleanAuthorName(*e.AuthorName)
		}
		if e.AuthorEmail != nil {
			c.AuthorEmail, _ = gitutil.CleanAuthorEmail(*e.AuthorEmail)
		}
		authored = c.AuthorName != was.AuthorName || c.AuthorEmail != was.AuthorEmail
		return nil
	})
	return authored, err
}

// Disconnect ends one of a user's connections, on GitHub too (revoked
// reports whether GitHub confirmed it; never for a token, which only its
// owner can revoke there). Projects that chose it get no GitHub
// connection until the user chooses another, rather than another
// account's: if it was the default, there is none.
func (s *Service) Disconnect(ctx context.Context, uid, id string) (revoked bool, err error) {
	err = s.edit(uid, func(acct *account) error {
		i := acct.find(id)
		if i < 0 {
			return ErrUnknownConn
		}
		if a, ok := s.App(); ok && !acct.Conns[i].IsToken() && acct.Conns[i].ClientID == a.ClientID && acct.Conns[i].Broken == "" {
			c := acct.Conns[i]
			if c.Expires != 0 && s.cfg.Now().Unix() > c.Expires-60 && c.RefreshToken != "" {
				_ = s.refresh(ctx, uid, a, acct, i) // an expired token can't revoke
			}
			revoked = acct.Conns[i].AccessToken != "" && s.revoke(ctx, a, acct.Conns[i].AccessToken)
		}
		acct.Conns = slices.Delete(acct.Conns, i, i+1)
		forget(acct, id)
		return nil
	})
	return revoked, err
}

// Revoke ends all of a user's connections at once (their tokens leave
// their containers) and revokes the app's tokens at GitHub in the
// background: for a user who was disabled or deleted. Their own tokens
// Collie only forgets: GitHub lets only their owner revoke them.
func (s *Service) Revoke(uid string) {
	l := s.userLock(uid)
	l.Lock()
	acct, _ := s.load(uid)
	a, ok := s.App()
	if err := os.Remove(s.connPath(uid)); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("github: %s: %v", uid, err)
	}
	l.Unlock()
	s.cfg.Changed(uid)
	var tokens []string
	for _, c := range acct.Conns {
		if ok && !c.IsToken() && c.ClientID == a.ClientID && c.AccessToken != "" {
			tokens = append(tokens, c.AccessToken)
		}
	}
	s.revokeLater(a, tokens)
}

// revokeLater revokes the app's tokens at GitHub in the background.
func (s *Service) revokeLater(a App, tokens []string) {
	if len(tokens) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for _, t := range tokens {
			s.revoke(ctx, a, t)
		}
	}()
}

// EnforceAccess revokes the connections of users who may no longer use
// Collie (disabled or deleted). Collie then renews nothing for them.
func (s *Service) EnforceAccess() {
	for _, uid := range s.connectedUsers() {
		if !s.active(uid) {
			s.Revoke(uid)
		}
	}
}

func (s *Service) active(uid string) bool { return s.cfg.Active == nil || s.cfg.Active(uid) }

// revoke takes back a token on GitHub. Only that one: the same GitHub
// account may be connected to other Collie users too.
func (s *Service) revoke(ctx context.Context, a App, token string) bool {
	body, _ := json.Marshal(map[string]string{"access_token": token})
	req, err := http.NewRequestWithContext(ctx, "DELETE", s.cfg.API+"/applications/"+url.PathEscape(a.ClientID)+"/token", bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.SetBasicAuth(a.ClientID, a.ClientSecret)
	setHeaders(req)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.cfg.Client.Do(req)
	if err != nil {
		log.Printf("github: revoke: %v", err)
		return false
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		log.Printf("github: revoke: %s", resp.Status)
		return false
	}
	return true
}

// ---- tokens ----

type tokenResponse struct {
	AccessToken           string `json:"access_token"`
	ExpiresIn             int64  `json:"expires_in"`
	RefreshToken          string `json:"refresh_token"`
	RefreshTokenExpiresIn int64  `json:"refresh_token_expires_in"`
	Error                 string `json:"error"`
	ErrorDescription      string `json:"error_description"`
}

func (t tokenResponse) apply(c *Conn, now time.Time) {
	c.AccessToken = t.AccessToken
	c.Expires, c.RefreshToken, c.RefreshExpires = 0, "", 0
	if t.ExpiresIn > 0 {
		c.Expires = now.Unix() + t.ExpiresIn
	}
	if t.RefreshToken != "" {
		c.RefreshToken = t.RefreshToken
		if t.RefreshTokenExpiresIn > 0 {
			c.RefreshExpires = now.Unix() + t.RefreshTokenExpiresIn
		}
	}
	c.Broken = ""
}

// oauthError is GitHub refusing a code or refresh token (rather than not
// answering).
type oauthError struct{ code, desc string }

func (e *oauthError) Error() string {
	if e.desc != "" {
		return "GitHub: " + e.desc
	}
	return "GitHub: " + e.code
}

var tokenRe = regexp.MustCompile(`^[A-Za-z0-9_]{20,255}$`)

// token asks GitHub for a user token (a code or refresh token in v).
func (s *Service) token(ctx context.Context, a App, v url.Values) (tokenResponse, error) {
	var t tokenResponse
	v.Set("client_id", a.ClientID)
	v.Set("client_secret", a.ClientSecret)
	req, err := http.NewRequestWithContext(ctx, "POST", s.cfg.Web+"/login/oauth/access_token", strings.NewReader(v.Encode()))
	if err != nil {
		return t, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.cfg.Client.Do(req)
	if err != nil {
		return t, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err := json.Unmarshal(b, &t); err != nil {
		return t, fmt.Errorf("GitHub: %s", resp.Status)
	}
	if t.Error != "" {
		return t, &oauthError{t.Error, t.ErrorDescription}
	}
	if resp.StatusCode != http.StatusOK || !tokenRe.MatchString(t.AccessToken) || (t.RefreshToken != "" && !tokenRe.MatchString(t.RefreshToken)) {
		return t, fmt.Errorf("GitHub: unexpected answer (%s)", resp.Status)
	}
	return t, nil
}

// refresh renews the tokens of acct's connection i and saves acct (the
// caller holds the user's lock, and tells Changed). GitHub refusing the
// refresh token breaks the connection.
func (s *Service) refresh(ctx context.Context, uid string, a App, acct *account, i int) error {
	c := &acct.Conns[i]
	t, err := s.token(ctx, a, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.RefreshToken}})
	var oe *oauthError
	if errors.As(err, &oe) {
		log.Printf("github: %s (%s): %v", uid, c.Login, err)
		c.AccessToken, c.RefreshToken, c.Expires, c.RefreshExpires = "", "", 0, 0
		c.Broken = ErrDisconnected.Error()
		_ = s.save(uid, *acct)
		return ErrDisconnected
	}
	if err != nil {
		return err
	}
	t.apply(c, s.cfg.Now())
	return s.save(uid, *acct)
}

// Token is the current token of one of the user's connections, renewed
// first if it is about to expire.
func (s *Service) Token(ctx context.Context, uid, id string) (string, error) {
	if !s.active(uid) {
		return "", ErrNotLinked
	}
	l := s.userLock(uid)
	l.Lock()
	acct, _ := s.load(uid)
	i := acct.find(id)
	if i >= 0 && acct.Conns[i].IsToken() {
		c := acct.Conns[i]
		l.Unlock()
		if c.Broken != "" {
			return "", errors.New(c.Broken)
		}
		return c.AccessToken, nil
	}
	a, ok := s.App()
	if !ok {
		l.Unlock()
		return "", ErrNoApp
	}
	if i < 0 || acct.Conns[i].ClientID != a.ClientID {
		l.Unlock()
		return "", ErrUnknownConn
	}
	c := acct.Conns[i]
	if c.Broken != "" {
		l.Unlock()
		return "", errors.New(c.Broken)
	}
	if c.Expires == 0 || s.cfg.Now().Add(5*time.Minute).Unix() <= c.Expires {
		l.Unlock()
		return c.AccessToken, nil
	}
	err := ErrDisconnected
	if c.RefreshToken != "" {
		err = s.refresh(ctx, uid, a, &acct, i)
	}
	l.Unlock()
	if err != nil {
		if errors.Is(err, ErrDisconnected) {
			s.cfg.Changed(uid)
		}
		return "", err
	}
	s.cfg.Changed(uid)
	return acct.Conns[i].AccessToken, nil
}

// RefreshDue renews the tokens that expire within the hour, asks GitHub
// whether it still takes the tokens of the users' own that it hasn't been
// asked about for an hour, has every user's projects get the token
// chosen there again (Changed), and then asks where the connections used
// in paddocks reach (refreshReach), which can take a while. A connection
// kept before there could be several is stored in the current form on
// the way.
func (s *Service) RefreshDue(ctx context.Context) {
	a, ok := s.App()
	users := s.connectedUsers()
	defer func() {
		// Within a budget, so that a slow GitHub doesn't hold up the next
		// round of renewals: what's left is asked about then.
		rctx, cancel := context.WithTimeout(ctx, reachBudget)
		defer cancel()
		for _, uid := range users {
			if s.active(uid) && rctx.Err() == nil {
				s.refreshReach(rctx, uid)
			}
		}
	}()
	for _, uid := range users {
		if !s.active(uid) {
			s.Revoke(uid)
			continue
		}
		for _, c := range s.current(uid).Conns {
			if c.IsToken() && c.Broken == "" && s.cfg.Now().Sub(s.lastChecked(uid, c.ID)) >= checkEvery {
				if _, err := s.Check(ctx, uid, c.ID); err != nil && !errors.Is(err, ErrDisconnected) {
					log.Printf("github: checking %s's token for %s: %v", uid, c.Login, err)
				}
			}
		}
		func() {
			l := s.userLock(uid)
			l.Lock()
			defer l.Unlock()
			acct, legacy := s.load(uid)
			if legacy {
				if err := s.save(uid, acct); err != nil {
					log.Printf("github: %s: %v", uid, err)
				}
			}
			if !ok {
				return
			}
			for i, c := range acct.Conns {
				if c.ClientID != a.ClientID || c.Broken != "" || c.AccessToken == "" {
					continue
				}
				if c.Expires != 0 && s.cfg.Now().Add(refreshMargin).Unix() > c.Expires && c.RefreshToken != "" {
					if err := s.refresh(ctx, uid, a, &acct, i); err != nil {
						log.Printf("github: renewing %s's token for %s: %v", uid, c.Login, err)
					}
				}
			}
		}()
		s.cfg.Changed(uid)
	}
}

// Run renews tokens until ctx ends.
func (s *Service) Run(ctx context.Context, every time.Duration) {
	s.RefreshDue(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.RefreshDue(ctx)
		}
	}
}

// ---- tokens of the user's own ----

// tokenConnID is the id of the first connection to a GitHub account with
// a token, however it came (KindGH or KindToken), next to the app's.
// Others, with names of their own (TokenOpts.Label), add a suffix.
func tokenConnID(githubID int64) string { return "token-" + strconv.FormatInt(githubID, 10) }

// TokenType tells what sort of token GitHub issued, by its prefix:
// "oauth" (an OAuth app's, as GitHub CLI's sign-in gets), "classic" or
// "fine-grained" (personal access tokens), or "" (an older form).
func TokenType(token string) string {
	switch {
	case strings.HasPrefix(token, "gho_"):
		return "oauth"
	case strings.HasPrefix(token, "ghp_"):
		return "classic"
	case strings.HasPrefix(token, "github_pat_"):
		return "fine-grained"
	}
	return ""
}

// tokenOwner is what GitHub says about a token: whose it is, its scopes,
// and when it expires (Unix seconds; 0 never, or not said).
type tokenOwner struct {
	Login   string
	ID      int64
	Name    string
	Scopes  string
	Expires int64
}

// whose asks GitHub whose token is. ErrBadToken: GitHub doesn't take it.
func (s *Service) whose(ctx context.Context, token string) (tokenOwner, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", s.cfg.API+"/user", nil)
	if err != nil {
		return tokenOwner{}, err
	}
	setHeaders(req)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.cfg.Client.Do(req)
	if err != nil {
		return tokenOwner{}, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized {
		return tokenOwner{}, ErrBadToken
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &e)
		return tokenOwner{}, &apiError{resp.StatusCode, e.Message}
	}
	var u struct {
		Login string `json:"login"`
		ID    int64  `json:"id"`
		Name  string `json:"name"`
	}
	if err := json.Unmarshal(b, &u); err != nil || !loginRe.MatchString(u.Login) || u.ID <= 0 {
		return tokenOwner{}, fmt.Errorf("unexpected GitHub account %q", u.Login)
	}
	o := tokenOwner{Login: u.Login, ID: u.ID, Name: u.Name, Scopes: strings.Join(splitScopes(resp.Header.Get("X-OAuth-Scopes")), ", ")}
	if v := resp.Header.Get("GitHub-Authentication-Token-Expiration"); v != "" {
		for _, layout := range []string{"2006-01-02 15:04:05 MST", "2006-01-02 15:04:05 -0700", time.RFC3339} {
			if t, err := time.Parse(layout, v); err == nil {
				o.Expires = t.Unix()
				break
			}
		}
	}
	return o, nil
}

func splitScopes(v string) []string {
	var out []string
	for _, x := range strings.Split(v, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// AddToken makes a token of the user's one of their connections (kind
// KindGH or KindToken), once GitHub says whose it is. A token for an
// account they connected with a token before, without a name of its own,
// renews that connection (updated): its name and the projects that chose
// it stay; unless a paddock uses that one (UsedInPaddock), as a new token
// can reach more: it is a connection of its own then. Their first
// connection becomes their default.
func (s *Service) AddToken(ctx context.Context, uid, token, kind string) (c Conn, updated bool, err error) {
	return s.AddTokenAs(ctx, uid, token, kind, TokenOpts{})
}

// TokenOpts say which connection a token makes (AddTokenAs).
type TokenOpts struct {
	// Label names a connection of its own: several tokens for the same
	// GitHub account sit side by side (one per customer's organization,
	// say), each with its name. A token for the account whose connection
	// has that name already renews it.
	Label string
	// Replace is a token connection the token renews: the same account's.
	Replace string
	// Fresh: the person confirmed it's them just now (the server's check
	// for what lets more out of a paddock). Renewing, by Replace or by
	// name, a connection a paddock uses takes it (ErrFreshCheck).
	Fresh bool
}

// ErrFreshCheck: renewing a connection that a paddock uses takes a fresh
// passkey check, since the new token can reach more.
var ErrFreshCheck = errors.New("this connection is used in a paddock: renewing it takes a fresh passkey check")

// ErrOtherAccount: a token meant to renew a connection is another
// account's.
var ErrOtherAccount = errors.New("this token is for another GitHub account than the connection it was to renew")

// maxTokenConns is how many token connections a user keeps.
const maxTokenConns = 30

// AddTokenAs is AddToken, with a name or the connection it renews.
func (s *Service) AddTokenAs(ctx context.Context, uid, token, kind string, opt TokenOpts) (c Conn, updated bool, err error) {
	if kind != KindGH && kind != KindToken {
		return Conn{}, false, fmt.Errorf("unknown kind of connection %q", kind)
	}
	label, err := cleanLabel(opt.Label)
	if err != nil {
		return Conn{}, false, err
	}
	token = strings.TrimSpace(token)
	for _, p := range []string{"ghu_", "ghs_", "ghr_"} {
		if strings.HasPrefix(token, p) {
			return Conn{}, false, ErrShortToken
		}
	}
	if !tokenRe.MatchString(token) {
		return Conn{}, false, ErrNotToken
	}
	if !s.active(uid) {
		return Conn{}, false, ErrNotLinked
	}
	o, err := s.whose(ctx, token)
	if err != nil {
		return Conn{}, false, err
	}
	now := s.cfg.Now()
	c = Conn{ID: tokenConnID(o.ID), Kind: kind, Login: o.Login, GitHubID: o.ID, Name: o.Name, AccessToken: token,
		Expires: o.Expires, Scopes: o.Scopes, ConnectedAt: now.Unix()}
	err = s.edit(uid, func(acct *account) error {
		used := s.paddockUsed(*acct)
		i := -1
		switch {
		case opt.Replace != "":
			if i = acct.find(opt.Replace); i < 0 || !acct.Conns[i].IsToken() {
				return ErrUnknownConn
			}
			if acct.Conns[i].GitHubID != o.ID {
				return ErrOtherAccount
			}
			if used[acct.Conns[i].ID] && acct.Conns[i].AccessToken != token && !opt.Fresh {
				return ErrFreshCheck
			}
		default:
			// The same token, or the account's token connection with that
			// name (none: the one without a name of its own, if no
			// paddock uses it).
			i = slices.IndexFunc(acct.Conns, func(x Conn) bool { return x.IsToken() && x.AccessToken == token })
			if i < 0 {
				i = slices.IndexFunc(acct.Conns, func(x Conn) bool {
					return x.IsToken() && x.GitHubID == o.ID && strings.EqualFold(x.Label, label) && (label != "" || !used[x.ID])
				})
				if i >= 0 && used[acct.Conns[i].ID] && !opt.Fresh {
					return ErrFreshCheck
				}
			}
		}
		if i >= 0 {
			c.ID = acct.Conns[i].ID
			c.keep(acct.Conns[i])
			if label != "" && !strings.EqualFold(label, c.Label) {
				c.Label = label
			}
			acct.Conns[i] = c
			updated = true
			return nil
		}
		n := 0
		for _, x := range acct.Conns {
			if x.IsToken() {
				n++
			}
		}
		if n >= maxTokenConns {
			return fmt.Errorf("at most %d token connections each", maxTokenConns)
		}
		// The account's first token connection has its old id; others one
		// of their own.
		for acct.find(c.ID) >= 0 {
			c.ID = tokenConnID(o.ID) + "-" + randomString(3)
		}
		c.Label = label
		acct.Conns = append(acct.Conns, c)
		if acct.Default == "" && len(s.usableIn(*acct)) == 1 {
			acct.Default = c.ID
		}
		return nil
	})
	if err != nil {
		return Conn{}, false, err
	}
	s.setChecked(uid, c.ID, now)
	return c, updated, nil
}

// cleanLabel checks a connection's name.
func cleanLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > 60 || strings.ContainsFunc(label, unicode.IsControl) {
		return "", errors.New("a connection's name is one line of up to 60 characters")
	}
	return label, nil
}

// usableIn lists the connections of acct that can work.
func (s *Service) usableIn(acct account) []Conn {
	a, ok := s.App()
	return slices.DeleteFunc(slices.Clone(acct.Conns), func(c Conn) bool { return !usable(c, a, ok) })
}

// Check asks GitHub whether it still takes the token of one of the user's
// token connections, and notes what it says about it now (the account's
// login and name, the token's scopes). GitHub no longer taking it breaks
// the connection (ErrDisconnected).
func (s *Service) Check(ctx context.Context, uid, id string) (ConnStatus, error) {
	acct := s.current(uid)
	i := acct.find(id)
	if i < 0 || !acct.Conns[i].IsToken() {
		return ConnStatus{}, ErrUnknownConn
	}
	c := acct.Conns[i]
	if c.Broken != "" {
		return c.Status(), nil
	}
	o, err := s.whose(ctx, c.AccessToken)
	if err != nil && !errors.Is(err, ErrBadToken) {
		return c.Status(), err
	}
	s.setChecked(uid, id, s.cfg.Now())
	refused := err != nil || o.ID != c.GitHubID
	if !refused && o.Login == c.Login && o.Name == c.Name && o.Scopes == c.Scopes && o.Expires == c.Expires {
		return c.Status(), nil
	}
	// Under the user's lock, and only if it is still the token asked about.
	var out Conn
	err = s.edit(uid, func(acct *account) error {
		i := acct.find(id)
		if i < 0 || acct.Conns[i].AccessToken != c.AccessToken {
			return ErrUnknownConn
		}
		x := &acct.Conns[i]
		if refused {
			log.Printf("github: %s (%s): GitHub no longer takes the token", uid, x.Login)
			x.AccessToken, x.Broken = "", ErrDisconnected.Error()
		} else {
			x.Login, x.Name, x.Scopes, x.Expires = o.Login, o.Name, o.Scopes, o.Expires
		}
		out = *x
		return nil
	})
	if errors.Is(err, ErrUnknownConn) {
		return ConnStatus{}, err
	}
	if out.Broken != "" {
		return out.Status(), ErrDisconnected
	}
	return out.Status(), err
}

func (s *Service) lastChecked(uid, id string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checked[uid+"/"+id]
}

func (s *Service) setChecked(uid, id string, t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checked[uid+"/"+id] = t
}

// ---- what a user's token reaches ----

// Installation is an account the app is installed on that the user can
// reach through it.
type Installation struct {
	Account string   `json:"account"`
	Type    string   `json:"type"` // "User" or "Organization"
	All     bool     `json:"all"`  // every repository of the account
	Repos   []string `json:"repos,omitempty"`
	More    int      `json:"more,omitempty"` // repositories not listed
	Manage  string   `json:"manage,omitempty"`
}

// Repos lists where one of the user's connections reaches.
func (s *Service) Repos(ctx context.Context, uid, id string) ([]Installation, error) {
	tok, err := s.Token(ctx, uid, id)
	if err != nil {
		return nil, err
	}
	var inst struct {
		Installations []struct {
			ID      int64 `json:"id"`
			Account struct {
				Login string `json:"login"`
				Type  string `json:"type"`
			} `json:"account"`
			RepositorySelection string `json:"repository_selection"`
			HTMLURL             string `json:"html_url"`
		} `json:"installations"`
	}
	if err := s.apiCall(ctx, "GET", "/user/installations?per_page=100", tok, nil, &inst); err != nil {
		var ae *apiError
		if errors.As(err, &ae) && ae.status == http.StatusUnauthorized {
			return nil, ErrDisconnected
		}
		return nil, err
	}
	out := []Installation{}
	for i, in := range inst.Installations {
		v := Installation{Account: in.Account.Login, Type: in.Account.Type, All: in.RepositorySelection == "all", Manage: in.HTMLURL}
		if !v.All && i < 10 {
			var rs struct {
				Total int `json:"total_count"`
				Repos []struct {
					FullName string `json:"full_name"`
				} `json:"repositories"`
			}
			if err := s.apiCall(ctx, "GET", fmt.Sprintf("/user/installations/%d/repositories?per_page=100", in.ID), tok, nil, &rs); err != nil {
				return nil, err
			}
			for _, r := range rs.Repos {
				v.Repos = append(v.Repos, r.FullName)
			}
			sort.Strings(v.Repos)
			v.More = max(0, rs.Total-len(v.Repos))
		}
		out = append(out, v)
	}
	return out, nil
}

// ---- storage ----

// load reads the user's account. legacy: the file holds the one
// connection Collie kept before there could be several, which becomes
// their first connection and the default (so every project goes on
// using it).
func (s *Service) load(uid string) (acct account, legacy bool) {
	b, err := os.ReadFile(s.connPath(uid))
	if err != nil || json.Unmarshal(b, &acct) != nil {
		return account{}, false
	}
	if len(acct.Conns) == 0 {
		var c Conn
		if json.Unmarshal(b, &c) == nil && c.Login != "" && c.ID == "" {
			c.ID = connID(c.GitHubID)
			return account{Conns: []Conn{c}, Default: c.ID}, true
		}
	}
	acct.Conns = slices.DeleteFunc(acct.Conns, func(c Conn) bool { return c.ID == "" || c.ID == None || c.Login == "" })
	return acct, false
}

// save keeps the account (and drops the file once there is nothing in it).
func (s *Service) save(uid string, acct account) error {
	if len(acct.Conns) == 0 && acct.Default == "" && len(acct.Projects) == 0 && len(acct.Paddocks) == 0 {
		if err := os.Remove(s.connPath(uid)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeJSON(s.connPath(uid), acct)
}

// edit changes the user's account under their lock, saves it, and tells
// Changed.
func (s *Service) edit(uid string, fn func(*account) error) error {
	l := s.userLock(uid)
	l.Lock()
	acct, _ := s.load(uid)
	err := fn(&acct)
	if err == nil {
		err = s.save(uid, acct)
	}
	l.Unlock()
	if err == nil {
		s.cfg.Changed(uid)
	}
	return err
}

// connectedUsers lists the users who have a connections file.
func (s *Service) connectedUsers() []string {
	entries, _ := os.ReadDir(filepath.Dir(s.cfg.UserDir("x")))
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			if _, err := os.Stat(s.connPath(e.Name())); err == nil {
				out = append(out, e.Name())
			}
		}
	}
	return out
}

// Connected counts the users with a working connection to the current
// app.
func (s *Service) Connected() int {
	n := 0
	for _, uid := range s.connectedUsers() {
		if slices.ContainsFunc(s.current(uid).Conns, func(c Conn) bool { return !c.IsToken() && c.Broken == "" }) {
			n++
		}
	}
	return n
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---- pending sign-ins ----

func (s *Service) begin(p pending) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.cfg.Now()
	n := 0
	for k, v := range s.pending {
		if now.After(v.exp) {
			delete(s.pending, k)
		} else if v.uid == p.uid {
			n++
		}
	}
	if n >= 20 {
		return "", errors.New("too many GitHub sign-ins started: try again in a while")
	}
	state := randomString(24)
	p.exp = now.Add(pendingTTL)
	s.pending[state] = p
	return state, nil
}

// take finds a pending sign-in, which must be the user's own and of kind,
// and is finished only in the sign-in (sess) that started it: elsewhere
// the user pastes the code there. It stays until done, so a code mistyped
// or refused can be tried again (up to maxTries). Someone else's is
// dropped: it may be a link sent to lure them into connecting their
// GitHub account to the sender's Collie account.
func (s *Service) take(state, uid, sess, kind string) (pending, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pending[state]
	if !ok || s.cfg.Now().After(p.exp) || p.uid != uid || p.kind != kind {
		delete(s.pending, state)
		return pending{}, ErrBadState
	}
	if p.sess != sess {
		return pending{}, ErrOtherSignIn
	}
	return p, nil
}

// failed counts a code that didn't work for a pending sign-in.
func (s *Service) failed(state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.pending[state]; ok {
		if p.tries++; p.tries >= maxTries {
			delete(s.pending, state)
		} else {
			s.pending[state] = p
		}
	}
}

// done ends a pending sign-in.
func (s *Service) done(state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pending, state)
}

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---- GitHub's REST API ----

func setHeaders(req *http.Request) {
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Collie")
}

// apiError is a REST API call GitHub answered with an error status.
type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string {
	if e.message != "" {
		return fmt.Sprintf("GitHub: %s (%d)", e.message, e.status)
	}
	return fmt.Sprintf("GitHub: %d %s", e.status, http.StatusText(e.status))
}

func (s *Service) apiCall(ctx context.Context, method, path, token string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.cfg.API+path, rd)
	if err != nil {
		return err
	}
	setHeaders(req)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.cfg.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &e)
		return &apiError{resp.StatusCode, e.Message}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}
