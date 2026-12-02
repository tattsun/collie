// Package github connects Collie's users to GitHub, so their agents can
// clone, push and open pull requests without a token pasted into the
// environment.
//
// It goes through a GitHub App that belongs to this Collie: an admin
// creates it from a manifest Collie fills in (one form on GitHub), and
// each user then signs in to it. The token a user gets reaches only the
// repositories they installed the app on (or that an organization did),
// with the app's permissions, and lasts eight hours; Collie keeps it fresh
// with the refresh token and hands the current one to the user's agents
// through Publish.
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
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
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

// Conn is a user's connection. Times are Unix seconds; 0 = never.
type Conn struct {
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

// Config wires the service to Collie.
type Config struct {
	DataDir string
	// UserDir is where a user's connection is kept (their own folder,
	// removed with them).
	UserDir func(uid string) string
	// Publish hands a user's current token to their agents; token "" takes
	// it away.
	Publish func(uid, login, token string) error
	// Active reports whether a user may still use Collie (not disabled or
	// deleted); nil: everyone.
	Active func(uid string) bool
	// Web and API are GitHub's addresses (tests point them elsewhere).
	Web, API string
	Client   *http.Client
	Now      func() time.Time
}

// Service is the GitHub connection of every user.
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
	if cfg.Publish == nil {
		cfg.Publish = func(string, string, string) error { return nil }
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
		"name":        appName(o.Hostname()),
		"url":         "https://github.com/tattsun/collie",
		"description": "Lets the agents of " + origin + " work with the repositories their users choose. (Collie setup " + nonce + ")",
		"public":      true,
		// Webhooks aren't used; GitHub wants an address all the same.
		"hook_attributes":          map[string]any{"url": origin + "/github/webhook", "active": false},
		"redirect_url":             origin + AppPath,
		"callback_urls":            []string{origin + CallbackPath},
		"setup_url":                origin + InstalledPath,
		"setup_on_update":          true,
		"request_oauth_on_install": false,
		"default_permissions":      Permissions,
		"default_events":           []string{},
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
func (s *Service) AuthorizeURL(uid, sess string) (string, error) {
	a, ok := s.App()
	if !ok {
		return "", ErrNoApp
	}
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
	return s.cfg.Web + "/login/oauth/authorize?" + q.Encode(), nil
}

// Finish completes a user's sign-in with the code GitHub sent back, in the
// sign-in that started it. The code works only with the PKCE verifier kept
// for that sign-in, so a code from anyone else's is refused by GitHub.
func (s *Service) Finish(ctx context.Context, uid, sess, code, state string) (Conn, error) {
	p, err := s.take(state, uid, sess, "user")
	if err != nil {
		return Conn{}, err
	}
	a, ok := s.App()
	if !ok {
		return Conn{}, ErrNoApp
	}
	if code == "" {
		return Conn{}, errors.New("GitHub sent no code back")
	}
	t, err := s.token(ctx, a, url.Values{"code": {code}, "code_verifier": {p.verifier}})
	if err != nil {
		s.failed(state)
		return Conn{}, err
	}
	var u struct {
		Login string `json:"login"`
		ID    int64  `json:"id"`
		Name  string `json:"name"`
	}
	if err := s.apiCall(ctx, "GET", "/user", t.AccessToken, nil, &u); err != nil {
		return Conn{}, fmt.Errorf("couldn't read your GitHub account: %w", err)
	}
	if !loginRe.MatchString(u.Login) {
		return Conn{}, fmt.Errorf("unexpected GitHub login %q", u.Login)
	}
	now := s.cfg.Now()
	c := Conn{Login: u.Login, GitHubID: u.ID, Name: u.Name, ClientID: a.ClientID, ConnectedAt: now.Unix()}
	t.apply(&c, now)
	l := s.userLock(uid)
	l.Lock()
	defer l.Unlock()
	if old, ok := s.load(uid); ok && old.AccessToken != "" && old.ClientID == a.ClientID {
		s.revoke(ctx, a, old.AccessToken) // replaced
	}
	if err := s.save(uid, c); err != nil {
		return Conn{}, err
	}
	s.done(state)
	return c, nil
}

// Status is a user's connection without its tokens.
type Status struct {
	Login       string `json:"login"`
	Name        string `json:"name,omitempty"`
	ConnectedAt int64  `json:"connectedAt"`
	Broken      string `json:"broken,omitempty"`
}

// Status reports a user's connection to this Collie's app, if any.
func (s *Service) Status(uid string) (Status, bool) {
	c, ok := s.current(uid)
	if !ok {
		return Status{}, false
	}
	return Status{Login: c.Login, Name: c.Name, ConnectedAt: c.ConnectedAt, Broken: c.Broken}, true
}

// current is the user's connection to the current app.
func (s *Service) current(uid string) (Conn, bool) {
	a, ok := s.App()
	if !ok {
		return Conn{}, false
	}
	c, ok := s.load(uid)
	if !ok || c.ClientID != a.ClientID {
		return Conn{}, false
	}
	return c, true
}

// Disconnect ends a user's connection, on GitHub too (revoked reports
// whether GitHub confirmed it).
func (s *Service) Disconnect(ctx context.Context, uid string) (revoked bool, err error) {
	l := s.userLock(uid)
	l.Lock()
	defer l.Unlock()
	c, ok := s.load(uid)
	if !ok {
		return false, ErrNotLinked
	}
	if a, ok := s.App(); ok && c.ClientID == a.ClientID && c.Broken == "" {
		if c.Expires != 0 && s.cfg.Now().Unix() > c.Expires-60 && c.RefreshToken != "" {
			_ = s.refresh(ctx, uid, a, &c) // an expired token can't revoke
		}
		revoked = c.AccessToken != "" && s.revoke(ctx, a, c.AccessToken)
	}
	s.forget(uid)
	return revoked, nil
}

// Revoke ends a user's connection at once (its token leaves their
// containers) and revokes the token at GitHub in the background: for a
// user who was disabled or deleted, or an app that is removed.
func (s *Service) Revoke(uid string) {
	l := s.userLock(uid)
	l.Lock()
	defer l.Unlock()
	c, found := s.load(uid)
	a, ok := s.App()
	s.forget(uid)
	if found && ok && c.ClientID == a.ClientID && c.AccessToken != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			s.revoke(ctx, a, c.AccessToken)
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

// forget removes a user's connection here (the caller holds their lock).
func (s *Service) forget(uid string) {
	if err := s.cfg.Publish(uid, "", ""); err != nil {
		log.Printf("github: %s: %v", uid, err)
	}
	if err := os.Remove(s.connPath(uid)); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("github: %s: %v", uid, err)
	}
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

// refresh renews c's tokens and saves them (the caller holds the user's
// lock). GitHub refusing the refresh token breaks the connection.
func (s *Service) refresh(ctx context.Context, uid string, a App, c *Conn) error {
	t, err := s.token(ctx, a, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.RefreshToken}})
	var oe *oauthError
	if errors.As(err, &oe) {
		log.Printf("github: %s (%s): %v", uid, c.Login, err)
		c.AccessToken, c.RefreshToken, c.Expires, c.RefreshExpires = "", "", 0, 0
		c.Broken = ErrDisconnected.Error()
		_ = s.cfg.Publish(uid, "", "")
		_ = writeJSON(s.connPath(uid), *c)
		return ErrDisconnected
	}
	if err != nil {
		return err
	}
	t.apply(c, s.cfg.Now())
	return s.save(uid, *c)
}

// Token is the user's current token, renewed first if it is about to
// expire.
func (s *Service) Token(ctx context.Context, uid string) (string, error) {
	l := s.userLock(uid)
	l.Lock()
	defer l.Unlock()
	a, ok := s.App()
	if !ok {
		return "", ErrNoApp
	}
	c, ok := s.load(uid)
	if !ok || c.ClientID != a.ClientID {
		return "", ErrNotLinked
	}
	if c.Broken != "" {
		return "", errors.New(c.Broken)
	}
	if !s.active(uid) {
		return "", ErrNotLinked
	}
	if c.Expires != 0 && s.cfg.Now().Add(5*time.Minute).Unix() > c.Expires {
		if c.RefreshToken == "" {
			return "", ErrDisconnected
		}
		if err := s.refresh(ctx, uid, a, &c); err != nil {
			return "", err
		}
	}
	return c.AccessToken, nil
}

// RefreshDue renews the tokens that expire within the hour, and hands
// every user's current one to their agents again.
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
			c, found := s.load(uid)
			if !found {
				return
			}
			if !ok || c.ClientID != a.ClientID {
				// From an app that is gone: nothing to hand out.
				_ = s.cfg.Publish(uid, "", "")
				return
			}
			if c.Broken != "" || c.AccessToken == "" {
				return
			}
			if c.Expires != 0 && s.cfg.Now().Add(refreshMargin).Unix() > c.Expires && c.RefreshToken != "" {
				if err := s.refresh(ctx, uid, a, &c); err != nil {
					log.Printf("github: renewing %s's token: %v", uid, err)
				}
				return
			}
			if err := s.cfg.Publish(uid, c.Login, c.AccessToken); err != nil {
				log.Printf("github: %s: %v", uid, err)
			}
		}()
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

// Repos lists where the user's token reaches.
func (s *Service) Repos(ctx context.Context, uid string) ([]Installation, error) {
	tok, err := s.Token(ctx, uid)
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

func (s *Service) load(uid string) (Conn, bool) {
	var c Conn
	b, err := os.ReadFile(s.connPath(uid))
	if err != nil || json.Unmarshal(b, &c) != nil || c.Login == "" {
		return Conn{}, false
	}
	return c, true
}

// save keeps the connection and hands its token to the user's agents.
func (s *Service) save(uid string, c Conn) error {
	if err := writeJSON(s.connPath(uid), c); err != nil {
		return err
	}
	return s.cfg.Publish(uid, c.Login, c.AccessToken)
}

// connectedUsers lists the users who have a connection file.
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

// Connected counts the users connected to the current app.
func (s *Service) Connected() int {
	n := 0
	for _, uid := range s.connectedUsers() {
		if c, ok := s.current(uid); ok && c.Broken == "" {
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
