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
// default applies to the rest. A project's containers get only the token
// of the connection chosen there (ForProject).
//
// Collie keeps neither the app's private key nor its webhook secret: it
// never acts as the app itself, only as the users who connected.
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

// pendingTTL is how long a started sign-in or app creation may take, and
// maxTries how many codes it may be tried with.
const (
	pendingTTL = 15 * time.Minute
	maxTries   = 5
)

var (
	ErrNoApp        = errors.New("GitHub isn't set up on this Collie yet: an admin can do it in Admin → GitHub")
	ErrAppExists    = errors.New("this Collie already has a GitHub App: remove it first")
	ErrNotLinked    = errors.New("not connected to GitHub")
	ErrUnknownConn  = errors.New("you have no such GitHub connection (any more)")
	ErrBadState     = errors.New("this GitHub sign-in has expired or was started elsewhere: start it again from Collie")
	ErrOtherSignIn  = errors.New("this GitHub sign-in was started on another device or browser: paste the code there")
	ErrNotOurApp    = errors.New("the app GitHub created isn't the one Collie's form described: start again from Admin → GitHub")
	ErrDisconnected = errors.New("GitHub no longer accepts this connection: connect again")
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

// Conn is one of a user's connections: a GitHub account they signed in to.
// Times are Unix seconds; 0 = never.
type Conn struct {
	// ID names the connection: the GitHub account's id, so that signing in
	// to the same account again renews its connection instead of adding
	// another.
	ID             string `json:"id"`
	Label          string `json:"label,omitempty"` // the user's name for it ("" = the login)
	Login          string `json:"login"`
	GitHubID       int64  `json:"githubId"`
	Name           string `json:"name,omitempty"`
	ClientID       string `json:"clientId"` // the app the tokens belong to
	AccessToken    string `json:"accessToken,omitempty"`
	Expires        int64  `json:"expires,omitempty"`
	RefreshToken   string `json:"refreshToken,omitempty"`
	RefreshExpires int64  `json:"refreshExpires,omitempty"`
	ConnectedAt    int64  `json:"connectedAt"`
	// Broken says why the connection stopped working (GitHub refused to
	// renew it): the user connects again.
	Broken string `json:"broken,omitempty"`
}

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
	return &Service{cfg: cfg, pending: map[string]pending{}, locks: map[string]*sync.Mutex{}}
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
// GitHub until its owner deletes it there.
func (s *Service) RemoveApp() error {
	for _, uid := range s.connectedUsers() {
		s.Revoke(uid)
	}
	if err := os.Remove(s.appPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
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
// the user's connection to it (updated): its name and the projects that
// chose it stay. The user's first connection becomes their default.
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
		acct.Conns = slices.DeleteFunc(acct.Conns, func(x Conn) bool { return x.ClientID != a.ClientID })
		if i := acct.find(c.ID); i >= 0 {
			old := acct.Conns[i]
			if old.AccessToken != "" {
				s.revoke(ctx, a, old.AccessToken) // replaced
			}
			c.Label = old.Label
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

// connID is the id of the connection to a GitHub account.
func connID(githubID int64) string { return strconv.FormatInt(githubID, 10) }

// ConnStatus is a connection without its tokens.
type ConnStatus struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Login       string `json:"login"`
	Name        string `json:"name,omitempty"`
	ConnectedAt int64  `json:"connectedAt"`
	Broken      string `json:"broken,omitempty"`
}

// Status is the connection without its tokens.
func (c Conn) Status() ConnStatus {
	return ConnStatus{ID: c.ID, Label: cmp.Or(c.Label, c.Login), Login: c.Login, Name: c.Name, ConnectedAt: c.ConnectedAt, Broken: c.Broken}
}

// View is a user's connections to this Collie's app, and their choices.
type View struct {
	Conns []ConnStatus `json:"conns"`
	// Default is the connection of projects without a choice ("" = none).
	Default string `json:"default"`
	// Projects maps a project's id to the connection chosen there, or None.
	Projects map[string]string `json:"projects"`
}

// Connections reports a user's connections to this Collie's app.
func (s *Service) Connections(uid string) View {
	acct := s.current(uid)
	v := View{Conns: []ConnStatus{}, Projects: map[string]string{}}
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
	return v
}

// current is the user's account with only their connections to the
// current app (none without an app).
func (s *Service) current(uid string) account {
	acct, _ := s.load(uid)
	a, ok := s.App()
	acct.Conns = slices.DeleteFunc(acct.Conns, func(c Conn) bool { return !ok || c.ClientID != a.ClientID })
	return acct
}

// ForProject is the login and current token of the connection the user's
// agents use in a project: the one chosen there, else the default. Both
// are empty when that is none, when the connection is broken or gone, and
// when the user may no longer use Collie. It reads without the user's
// lock (the file is replaced whole), so Changed may call it.
func (s *Service) ForProject(uid, projectID string) (login, token string) {
	if !s.active(uid) {
		return "", ""
	}
	acct := s.current(uid)
	id, chosen := acct.Projects[projectID]
	if !chosen {
		id = acct.Default
	}
	if i := acct.find(id); i >= 0 {
		if c := acct.Conns[i]; c.Broken == "" && c.AccessToken != "" {
			return c.Login, c.AccessToken
		}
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

// checkIn is CheckChoice on an account just loaded.
func (s *Service) checkIn(acct account, id string) error {
	if id == "" || id == None {
		return nil
	}
	a, ok := s.App()
	if i := acct.find(id); i >= 0 && ok && acct.Conns[i].ClientID == a.ClientID {
		return nil
	}
	return ErrUnknownConn
}

// Rename names a connection ("" goes back to its login).
func (s *Service) Rename(uid, id, label string) error {
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > 60 || strings.ContainsFunc(label, unicode.IsControl) {
		return errors.New("a connection's name is one line of up to 60 characters")
	}
	return s.edit(uid, func(acct *account) error {
		i := acct.find(id)
		if i < 0 {
			return ErrUnknownConn
		}
		if label == acct.Conns[i].Login {
			label = ""
		}
		acct.Conns[i].Label = label
		return nil
	})
}

// Disconnect ends one of a user's connections, on GitHub too (revoked
// reports whether GitHub confirmed it). Projects that chose it get no
// GitHub connection until the user chooses another, rather than another
// account's: if it was the default, there is none.
func (s *Service) Disconnect(ctx context.Context, uid, id string) (revoked bool, err error) {
	err = s.edit(uid, func(acct *account) error {
		i := acct.find(id)
		if i < 0 {
			return ErrUnknownConn
		}
		if a, ok := s.App(); ok && acct.Conns[i].ClientID == a.ClientID && acct.Conns[i].Broken == "" {
			c := acct.Conns[i]
			if c.Expires != 0 && s.cfg.Now().Unix() > c.Expires-60 && c.RefreshToken != "" {
				_ = s.refresh(ctx, uid, a, acct, i) // an expired token can't revoke
			}
			revoked = acct.Conns[i].AccessToken != "" && s.revoke(ctx, a, acct.Conns[i].AccessToken)
		}
		acct.Conns = slices.Delete(acct.Conns, i, i+1)
		if acct.Default == id {
			acct.Default = ""
		}
		for p, x := range acct.Projects {
			if x == id {
				acct.Projects[p] = None
			}
		}
		return nil
	})
	return revoked, err
}

// Revoke ends all of a user's connections at once (their tokens leave
// their containers) and revokes the tokens at GitHub in the background:
// for a user who was disabled or deleted, or an app that is removed.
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
		if ok && c.ClientID == a.ClientID && c.AccessToken != "" {
			tokens = append(tokens, c.AccessToken)
		}
	}
	if len(tokens) > 0 {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			for _, t := range tokens {
				s.revoke(ctx, a, t)
			}
		}()
	}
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
	a, ok := s.App()
	if !ok {
		return "", ErrNoApp
	}
	if !s.active(uid) {
		return "", ErrNotLinked
	}
	l := s.userLock(uid)
	l.Lock()
	acct, _ := s.load(uid)
	i := acct.find(id)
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

// RefreshDue renews the tokens that expire within the hour, and has every
// user's projects get the token chosen there again (Changed). A
// connection kept before there could be several is stored in the current
// form on the way.
func (s *Service) RefreshDue(ctx context.Context) {
	a, ok := s.App()
	for _, uid := range s.connectedUsers() {
		if !s.active(uid) {
			s.Revoke(uid)
			continue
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
	if len(acct.Conns) == 0 && acct.Default == "" && len(acct.Projects) == 0 {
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
		if slices.ContainsFunc(s.current(uid).Conns, func(c Conn) bool { return c.Broken == "" }) {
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
