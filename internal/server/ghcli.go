package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
)

// GitHub connections that need no GitHub App (github.AddToken): GitHub
// CLI's own sign-in, which Collie runs from Account, or a token pasted
// there. For a Collie without the app (run on a laptop, say), and for
// accounts the app doesn't suit.
//
// For the sign-in, Collie runs `gh auth login --web` where there is a gh:
// in a throwaway container of the agent image, or else the server's own
// (a Mac without Podman, say), with a configuration folder of its own.
// The page shows the one-time code gh prints and GitHub's page to enter
// it on; once the person has, gh gets its token, which Collie keeps as one
// of their connections. No token reaches the browser, and the person's
// agents get it only in the projects that use the connection.

func (s *Server) gitHubCLIRoutes() {
	mx := s.mux
	mx.HandleFunc("POST /api/me/github/cli", s.startGitHubCLI)
	mx.HandleFunc("GET /api/me/github/cli/{id}", s.getGitHubCLI)
	mx.HandleFunc("DELETE /api/me/github/cli/{id}", s.cancelGitHubCLI)
	mx.HandleFunc("POST /api/me/github/token", s.gitHubAddToken)
	mx.HandleFunc("GET /api/me/github/conns/{id}/check", s.gitHubCheck)
}

// How long a sign-in may wait for the person: GitHub's device codes last
// 15 minutes.
const gitHubCLITTL = 15 * time.Minute

// gitHubDevicePage is where GitHub CLI's sign-in has people enter its
// code.
const gitHubDevicePage = github.DefaultWeb + "/login/device"

// ghSignIn runs GitHub CLI's sign-in, writing what gh prints to out, and
// returns the token gh got.
type ghSignIn func(ctx context.Context, out io.Writer) (token string, err error)

// gitHubCLI is how this server runs GitHub CLI's sign-in, or nil when it
// can't.
func (s *Server) gitHubCLI() ghSignIn {
	if s.ghSignIn != nil {
		return s.ghSignIn // tests
	}
	if sb := s.m.Sandbox(); sb != nil && sb.Available() {
		return func(ctx context.Context, out io.Writer) (string, error) { return ghInContainer(ctx, sb, out) }
	}
	if path, err := exec.LookPath("gh"); err == nil {
		return func(ctx context.Context, out io.Writer) (string, error) { return ghOnHost(ctx, path, out) }
	}
	return nil
}

// ghLoginArgs signs gh in to github.com in a browser, git over https, the
// token in its configuration folder rather than a keyring (the server
// user's own, on a Mac).
var ghLoginArgs = []string{"auth", "login", "--hostname", "github.com", "--git-protocol", "https", "--web", "--insecure-storage"}

// ghEnv is what gh runs with besides its configuration folder: no colors,
// no prompts, no update notices, no usage data to GitHub.
var ghEnv = []string{"NO_COLOR=1", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_TELEMETRY=disabled"}

// ghConfig is gh's configuration for the sign-in. As settings rather than
// flags, which a gh from before them (a Mac's own may be any version) would
// refuse; it ignores settings it doesn't know.
//
//   - expiring_credentials: from 2.108, gh asks for a token that lasts
//     hours, and renews it itself. Collie takes the token out of gh and
//     keeps it, so it needs one that lasts.
//   - clipboard: from 2.101, gh copies the code to the clipboard, which on
//     a Mac is the server's, and says so in other words.
//   - version "1": nothing to migrate (gh 2.40 to 2.100).
const ghConfig = "version: \"1\"\nexpiring_credentials: disabled\nclipboard: disabled\n"

// ghConfigDir makes a configuration folder for one sign-in, which the
// caller removes.
func ghConfigDir() (string, error) {
	dir, err := os.MkdirTemp("", "collie-gh-")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yml"), []byte(ghConfig), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

// ghInContainer runs the sign-in in a throwaway container of the agent
// image, with the internet and nothing of anyone's but a folder for gh's
// configuration, from which the token is read.
func ghInContainer(ctx context.Context, sb *sandbox.Manager, out io.Writer) (string, error) {
	image, err := sb.WaitImage("", 5*time.Minute, nil)
	if err != nil {
		return "", &ghSetupError{err}
	}
	dir, err := ghConfigDir()
	if err != nil {
		return "", &ghSetupError{err}
	}
	defer os.RemoveAll(dir)
	const mnt = "/collie-gh"
	script := "exec 2>&1; gh " + strings.Join(ghLoginArgs, " ") + ` </dev/null && gh auth token --hostname github.com >"$GH_CONFIG_DIR/token"`
	res, err := sb.RunOnce(ctx, sandbox.RunSpec{
		Image:   image,
		Cmd:     []string{"/bin/sh", "-c", script},
		User:    sandbox.ServerUser(),
		Env:     append([]string{"HOME=/tmp", "GH_CONFIG_DIR=" + mnt}, ghEnv...),
		Mounts:  []sandbox.Mount{{Src: dir, Dst: mnt, Write: true}},
		Network: sandbox.NetInternet,
		Timeout: gitHubCLITTL + time.Minute,
		Stdout:  out,
		Name:    "collie-gh-login-",
	})
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil:
		return "", &ghSetupError{err}
	case res.Exit != 0:
		return "", &ghExitError{res.Exit}
	}
	b, err := os.ReadFile(filepath.Join(dir, "token"))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// ghOnHost runs the sign-in with the server's own gh, in a configuration
// folder of its own, without any token or browser the server's
// environment names.
func ghOnHost(ctx context.Context, path string, out io.Writer) (string, error) {
	dir, err := ghConfigDir()
	if err != nil {
		return "", &ghSetupError{err}
	}
	defer os.RemoveAll(dir)
	var env []string
	for _, kv := range os.Environ() {
		switch k, _, _ := strings.Cut(kv, "="); k {
		case "GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_HOST", "GH_CONFIG_DIR", "GH_BROWSER", "BROWSER":
		default:
			env = append(env, kv)
		}
	}
	env = append(append(env, "GH_CONFIG_DIR="+dir), ghEnv...)
	login := exec.CommandContext(ctx, path, ghLoginArgs...)
	login.Env, login.Stdout, login.Stderr = env, out, out
	if err := login.Run(); err != nil {
		var ee *exec.ExitError
		switch {
		case ctx.Err() != nil:
			return "", ctx.Err()
		case errors.As(err, &ee):
			return "", &ghExitError{ee.ExitCode()}
		}
		return "", &ghSetupError{err}
	}
	tok := exec.CommandContext(ctx, path, "auth", "token", "--hostname", "github.com")
	tok.Env = env
	b, err := tok.Output()
	if err != nil {
		return "", fmt.Errorf("gh auth token: %w", err)
	}
	return strings.TrimSpace(string(b)), nil
}

// ghSetupError: gh couldn't be started (no image, no container).
type ghSetupError struct{ err error }

func (e *ghSetupError) Error() string { return e.err.Error() }

// ghExitError: gh ended without signing in.
type ghExitError struct{ code int }

func (e *ghExitError) Error() string { return fmt.Sprintf("gh exited with %d", e.code) }

// ---- a sign-in in progress ----

type ghCLILogin struct {
	id, uid string
	who     session.Actor // who started it, for the audit log
	cancel  context.CancelFunc

	mu       sync.Mutex
	state    string // starting | code | done | error
	userCode string
	expires  time.Time
	// reason an error is shown for: setup (gh couldn't be started),
	// expired, refused (gh ended without a token: the code expired, or the
	// person cancelled on GitHub), failed
	reason, detail string
	conn           github.ConnStatus // done: the connection made or renewed
	updated        bool
	tail           []string // the last lines gh printed
}

func (l *ghCLILogin) snapshot() map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	v := map[string]any{"id": l.id, "state": l.state, "url": gitHubDevicePage, "userCode": l.userCode, "reason": l.reason, "detail": l.detail}
	if !l.expires.IsZero() {
		v["expiresAt"] = l.expires.UnixMilli()
	}
	if l.state == "done" {
		v["conn"], v["login"], v["updated"] = l.conn, l.conn.Login, l.updated
	}
	return v
}

func (l *ghCLILogin) fail(reason, detail string) {
	l.mu.Lock()
	if l.state != "done" {
		l.state, l.reason, l.detail = "error", reason, detail
	}
	l.mu.Unlock()
}

var (
	// "First copy your one-time code: ABCD-1234", or, should gh copy it to
	// the clipboard all the same, "One-time code (ABCD-1234) copied …".
	ghCodeRe = regexp.MustCompile(`(?i)\bone-time code(?:: | \()([A-Z0-9]{4}-[A-Z0-9]{4})\b`)
	ansiRe   = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
)

// line takes in a line gh printed: the one-time code, or something to
// show should it fail.
func (l *ghCLILogin) line(s string) {
	s = strings.TrimSpace(ansiRe.ReplaceAllString(s, ""))
	if s == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if m := ghCodeRe.FindStringSubmatch(s); m != nil && l.userCode == "" && l.state == "starting" {
		l.state, l.userCode, l.expires = "code", m[1], time.Now().Add(gitHubCLITTL)
		return
	}
	if len(l.tail) == 5 {
		l.tail = l.tail[1:]
	}
	l.tail = append(l.tail, s)
}

func (l *ghCLILogin) said() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.tail, "\n")
}

// lines is an io.Writer that hands each complete line to fn.
type lines struct {
	mu  sync.Mutex
	buf []byte
	fn  func(string)
}

func (w *lines) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexAny(w.buf, "\r\n")
		if i < 0 {
			break
		}
		w.fn(string(w.buf[:i]))
		w.buf = w.buf[i+1:]
	}
	if len(w.buf) > 4096 {
		w.fn(string(w.buf))
		w.buf = nil
	}
	return len(p), nil
}

type ghCLILogins struct {
	mu sync.Mutex
	m  map[string]*ghCLILogin
}

// put adds a sign-in and cancels the user's others: one at a time.
func (c *ghCLILogins) put(l *ghCLILogin) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*ghCLILogin{}
	}
	for id, o := range c.m {
		if o.uid == l.uid {
			o.cancel()
			delete(c.m, id)
		}
	}
	c.m[l.id] = l
}

func (c *ghCLILogins) get(id, uid string) (*ghCLILogin, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.m[id]
	if !ok || l.uid != uid {
		return nil, false
	}
	return l, true
}

func (c *ghCLILogins) drop(l *ghCLILogin) {
	c.mu.Lock()
	if c.m[l.id] == l {
		delete(c.m, l.id)
	}
	c.mu.Unlock()
}

// startGitHubCLI starts GitHub CLI's sign-in; the page polls it. Like any
// change of the accounts the agents use, it takes a recent passkey check.
func (s *Server) startGitHubCLI(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	run := s.gitHubCLI()
	if run == nil {
		httpError(w, http.StatusBadRequest, "signing in with GitHub CLI needs Podman or gh on the server: paste a token instead")
		return
	}
	if !s.verified(w, r) {
		return
	}
	a := actor(r)
	ctx, cancel := context.WithTimeout(context.Background(), gitHubCLITTL+2*time.Minute)
	l := &ghCLILogin{id: newLoginID(), uid: a.ID, who: a, cancel: cancel, state: "starting"}
	s.ghCLILogins.put(l)
	go s.runGitHubCLI(ctx, g, run, l)
	writeJSON(w, l.snapshot())
}

func (s *Server) runGitHubCLI(ctx context.Context, g *github.Service, run ghSignIn, l *ghCLILogin) {
	defer l.cancel()
	defer func() { time.AfterFunc(2*time.Minute, func() { s.ghCLILogins.drop(l) }) }()
	token, err := run(ctx, &lines{fn: l.line})
	if err != nil {
		var se *ghSetupError
		var ee *ghExitError
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			l.fail("failed", "cancelled")
		case ctx.Err() != nil:
			l.fail("expired", "")
		case errors.As(err, &se):
			log.Printf("github: GitHub CLI's sign-in of %s: %v", l.uid, err)
			l.fail("setup", err.Error())
		case errors.As(err, &ee):
			l.fail("refused", l.said())
		default:
			log.Printf("github: GitHub CLI's sign-in of %s: %v", l.uid, err)
			l.fail("failed", err.Error())
		}
		return
	}
	c, updated, err := g.AddToken(ctx, l.uid, token, github.KindGH)
	if err != nil {
		log.Printf("github: GitHub CLI's sign-in of %s: %v", l.uid, err)
		l.fail("failed", err.Error())
		return
	}
	l.mu.Lock()
	l.state, l.conn, l.updated = "done", c.Status(), updated
	l.mu.Unlock()
	if s.opt.Audit != nil {
		a := l.who
		s.opt.Audit.Record(audit.Entry{Action: audit.GitHubConnect, Scope: audit.ScopePersonal, Actor: a.ID, ActorName: a.Name,
			IP: a.IP, Device: a.Device, Agent: a.Agent, Target: "github:" + c.ID, Detail: map[string]any{"login": c.Login, "updated": updated, "kind": c.Kind}})
	}
}

func (s *Server) getGitHubCLI(w http.ResponseWriter, r *http.Request) {
	l, found := s.ghCLILogins.get(r.PathValue("id"), current(r).ID)
	if !found {
		httpError(w, http.StatusNotFound, "not found")
		return
	}
	writeJSON(w, l.snapshot())
}

func (s *Server) cancelGitHubCLI(w http.ResponseWriter, r *http.Request) {
	if l, found := s.ghCLILogins.get(r.PathValue("id"), current(r).ID); found {
		l.cancel()
		s.ghCLILogins.drop(l)
	}
	ok(w)
}

// gitHubAddToken makes a pasted token one of the user's connections. It
// takes a recent passkey check, like the sign-in; renewing a connection a
// paddock uses, a fresh one (the new token can reach more).
func (s *Server) gitHubAddToken(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found || !s.verified(w, r) {
		return
	}
	var req struct {
		Token string `json:"token"`
		// Label names a connection of its own (another token for the same
		// account sits beside it); Replace is a connection it renews.
		Label   string `json:"label"`
		Replace string `json:"replace"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	token := strings.TrimSpace(req.Token)
	for _, p := range []string{"GH_TOKEN=", "GITHUB_TOKEN="} {
		token = strings.Trim(strings.TrimPrefix(token, p), `"'`)
	}
	fresh := s.opt.NoAuth || verifiedWithin(r, moveCheck)
	c, updated, err := g.AddTokenAs(r.Context(), current(r).ID, token, github.KindToken, github.TokenOpts{Label: req.Label, Replace: req.Replace, Fresh: fresh})
	switch {
	case errors.Is(err, github.ErrFreshCheck):
		s.reauthFor(w, "confirm it's you with your passkey: this lets more out of the paddock")
		return
	case errors.Is(err, github.ErrUnknownConn):
		httpError(w, http.StatusNotFound, err.Error())
		return
	case errors.Is(err, github.ErrBadToken), errors.Is(err, github.ErrNotToken), errors.Is(err, github.ErrShortToken), errors.Is(err, github.ErrOtherAccount):
		httpError(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, github.ErrNotLinked):
		httpError(w, http.StatusForbidden, err.Error())
		return
	case err != nil:
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.record(r, audit.Entry{Action: audit.GitHubConnect, Scope: audit.ScopePersonal, Target: "github:" + c.ID, Detail: map[string]any{"login": c.Login, "updated": updated, "kind": c.Kind}})
	writeJSON(w, map[string]any{"conn": c.Status(), "login": c.Login, "updated": updated})
}

// gitHubCheck asks GitHub about a token connection now (whether it still
// takes it, its scopes).
func (s *Server) gitHubCheck(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	st, err := g.Check(r.Context(), current(r).ID, r.PathValue("id"))
	switch {
	case errors.Is(err, github.ErrUnknownConn):
		httpError(w, http.StatusNotFound, err.Error())
	case err != nil && !errors.Is(err, github.ErrDisconnected):
		httpError(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, map[string]any{"conn": st})
	}
}
