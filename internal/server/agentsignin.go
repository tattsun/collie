package server

import (
	"log"
	"net/http"
	neturl "net/url"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
)

// Antigravity's and OpenCode's sign-ins from Account, kept for all of the
// user's projects (sandbox/antigravity.go, sandbox/opencode.go).
//
// Antigravity signs in with Google: Collie runs `agy acp --login` in the
// user's Home container, shows the Google page it offers, and gives it
// the code the person brings back from there; the sign-in it writes
// becomes the user's. Or a Gemini API key, which Collie keeps. OpenCode
// takes API keys for its model providers, which Collie writes as
// `opencode auth login` does. No key or token reaches the browser.

func (s *Server) agentSignInRoutes(mx *http.ServeMux) {
	mx.HandleFunc("GET /api/me/antigravity", s.getAntigravity)
	mx.HandleFunc("DELETE /api/me/antigravity", s.antigravityLogout)
	mx.HandleFunc("PUT /api/me/antigravity/key", s.saveAntigravityKey)
	mx.HandleFunc("POST /api/me/antigravity/login", s.startAntigravityLogin)
	mx.HandleFunc("GET /api/me/antigravity/login/{id}", s.getAntigravityLogin)
	mx.HandleFunc("POST /api/me/antigravity/login/{id}/code", s.antigravityLoginCode)
	mx.HandleFunc("DELETE /api/me/antigravity/login/{id}", s.cancelAntigravityLogin)
	mx.HandleFunc("GET /api/me/opencode", s.getOpenCode)
	mx.HandleFunc("PUT /api/me/opencode/key", s.saveOpenCodeKey)
	mx.HandleFunc("DELETE /api/me/opencode/provider", s.removeOpenCodeProvider)
}

// antigravityStatus is how the user's Antigravity sign-in stands, for
// their pages: Login nil if there is none, Elsewise if their environment
// gives Gemini a key. Nil without containers, and in the desktop app: then
// Antigravity runs with the server user's own sign-in.
type antigravityStatus struct {
	Login    *sandbox.AntigravityLogin `json:"login"`
	Elsewise bool                      `json:"elsewise,omitempty"`
}

func (s *Server) antigravityStatus(uid string) *antigravityStatus {
	sb := s.m.Sandbox()
	if sb == nil || s.opt.Desktop {
		return nil
	}
	st := &antigravityStatus{Elsewise: sb.AntigravityElsewise(uid)}
	if l, ok := sb.AntigravityLoginOf(uid); ok {
		st.Login = &l
	}
	return st
}

// openCodeStatus is which providers the user's OpenCode has credentials
// for, and which their environment gives a key to (Env). Nil without
// containers, and in the desktop app.
type openCodeStatus struct {
	sandbox.OpenCodeAuth
	Env []string `json:"env"`
}

func (s *Server) openCodeStatus(uid string) *openCodeStatus {
	sb := s.m.Sandbox()
	if sb == nil || s.opt.Desktop {
		return nil
	}
	env := sb.OpenCodeEnvProviders(uid)
	if env == nil {
		env = []string{}
	}
	return &openCodeStatus{OpenCodeAuth: sb.OpenCodeAuthOf(uid), Env: env}
}

// PushAgentAccounts tells the users' pages (everyone's, without uids) how
// their Antigravity and OpenCode sign-ins stand now: a build changed them
// (see app.Parts.PushAgentAccounts).
func (s *Server) PushAgentAccounts(uids ...string) { s.pushAgentAccounts(uids...) }

func (s *Server) pushAgentAccounts(uids ...string) {
	if s.m.Sandbox() == nil {
		return
	}
	only := map[string]bool{}
	for _, u := range uids {
		only[u] = true
	}
	msgs := map[string][]byte{}
	s.m.Hub().Each(func(c *session.Client) {
		if len(only) > 0 && !only[c.UserID] {
			return
		}
		b, ok := msgs[c.UserID]
		if !ok {
			b = mustJSON(map[string]any{"t": "agentAccounts", "antigravity": s.antigravityStatus(c.UserID), "opencode": s.openCodeStatus(c.UserID)})
			msgs[c.UserID] = b
		}
		c.Enqueue(b)
	})
}

func (s *Server) getAntigravity(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.antigravityStatus(current(r).ID))
}

func (s *Server) getOpenCode(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.openCodeStatus(current(r).ID))
}

// antigravityLogout signs the user's Antigravity out of all of their
// projects.
func (s *Server) antigravityLogout(w http.ResponseWriter, r *http.Request) {
	if sb := s.m.Sandbox(); sb != nil {
		if err := sb.AntigravityLogout(current(r).ID); err != nil {
			httpError(w, 500, err.Error())
			return
		}
	}
	s.record(r, audit.Entry{Action: audit.AntigravitySignOut, Scope: audit.ScopePersonal})
	s.pushAgentAccounts(current(r).ID)
	ok(w)
}

// The most of an API key taken.
const maxAgentKey = 1024

// cleanAgentKey is an API key as pasted ("" if it can't be one); envVar
// is the variable it may come as (NAME=key).
func cleanAgentKey(key string, envVars ...string) string {
	key = strings.TrimSpace(key)
	for _, v := range envVars {
		if strings.HasPrefix(key, v+"=") {
			key = strings.TrimSpace(strings.Trim(strings.TrimPrefix(key, v+"="), `"'`))
		}
	}
	if key == "" || len(key) > maxAgentKey || strings.IndexFunc(key, func(r rune) bool { return r <= ' ' || r == 0x7f || r == '"' || r == '\'' || r == '\\' }) >= 0 {
		return ""
	}
	return key
}

// saveAntigravityKey makes a Gemini API key the user's Antigravity
// sign-in. Like any change of the accounts the agents use, it takes a
// recent passkey check.
func (s *Server) saveAntigravityKey(w http.ResponseWriter, r *http.Request) {
	sb := s.m.Sandbox()
	if sb == nil {
		httpError(w, 400, "isolation is not available")
		return
	}
	if !s.verified(w, r) {
		return
	}
	var req struct {
		Key string `json:"key"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	key := cleanAgentKey(req.Key, "GEMINI_API_KEY")
	if key == "" {
		httpError(w, 400, "paste the API key as Google AI Studio shows it")
		return
	}
	uid := current(r).ID
	if err := sb.SaveAntigravityKey(uid, key); err != nil {
		fail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.AntigravitySignIn, Scope: audit.ScopePersonal, Detail: map[string]any{"kind": "apiKey"}})
	s.pushAgentAccounts(uid)
	writeJSON(w, s.antigravityStatus(uid))
}

// saveOpenCodeKey gives the user's OpenCode an API key for a provider.
func (s *Server) saveOpenCodeKey(w http.ResponseWriter, r *http.Request) {
	sb := s.m.Sandbox()
	if sb == nil {
		httpError(w, 400, "isolation is not available")
		return
	}
	if !s.verified(w, r) {
		return
	}
	var req struct {
		Provider string `json:"provider"`
		Key      string `json:"key"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if !sandbox.ValidOpenCodeProvider(provider) {
		httpError(w, 400, "give the provider's ID as OpenCode knows it (anthropic, openai, openrouter…)")
		return
	}
	key := cleanAgentKey(req.Key)
	if key == "" {
		httpError(w, 400, "paste the API key as the provider shows it")
		return
	}
	uid := current(r).ID
	if err := sb.SaveOpenCodeKey(uid, provider, key); err != nil {
		fail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.OpenCodeKey, Scope: audit.ScopePersonal, Detail: map[string]any{"provider": provider}})
	s.pushAgentAccounts(uid)
	writeJSON(w, s.openCodeStatus(uid))
}

// removeOpenCodeProvider removes what the user's OpenCode has for a
// provider (?id=), from all of their projects.
func (s *Server) removeOpenCodeProvider(w http.ResponseWriter, r *http.Request) {
	sb := s.m.Sandbox()
	if sb == nil {
		httpError(w, 400, "isolation is not available")
		return
	}
	id := r.URL.Query().Get("id")
	if id == "" || len(id) > 300 {
		httpError(w, 400, "which provider?")
		return
	}
	uid := current(r).ID
	if err := sb.RemoveOpenCodeProvider(uid, id); err != nil {
		fail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.OpenCodeRemove, Scope: audit.ScopePersonal, Detail: map[string]any{"provider": id}})
	s.pushAgentAccounts(uid)
	writeJSON(w, s.openCodeStatus(uid))
}

// ---- signing Antigravity in with Google ----

// How long a sign-in may wait for the person.
const agyLoginTTL = 15 * time.Minute

type agyLogin struct {
	id, uid string
	who     session.Actor // who started it, for the audit log
	stop    chan struct{} // closed to cancel
	once    sync.Once
	codes   chan string

	mu    sync.Mutex
	state string // starting | url | checking | done | error
	url   string // Google's page to sign in on
	// reason an error is shown for: setup (the Home container or
	// Antigravity wouldn't start), expired, refused (Google turned the
	// code down), failed
	reason string
	detail string // what Antigravity or Collie said
}

func (l *agyLogin) snapshot() map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	return map[string]any{"id": l.id, "state": l.state, "url": l.url, "reason": l.reason, "detail": l.detail}
}

func (l *agyLogin) set(state string) {
	l.mu.Lock()
	if l.state != "done" && l.state != "error" {
		l.state = state
	}
	l.mu.Unlock()
}

func (l *agyLogin) fail(reason, detail string) {
	l.mu.Lock()
	if l.state != "done" {
		l.state, l.reason, l.detail = "error", reason, detail
	}
	l.mu.Unlock()
}

func (l *agyLogin) cancel() { l.once.Do(func() { close(l.stop) }) }

type agyLogins struct {
	mu sync.Mutex
	m  map[string]*agyLogin
}

// put adds a sign-in and cancels the user's others: one at a time.
func (c *agyLogins) put(l *agyLogin) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*agyLogin{}
	}
	for id, o := range c.m {
		if o.uid == l.uid {
			o.cancel()
			delete(c.m, id)
		}
	}
	c.m[l.id] = l
}

func (c *agyLogins) get(id, uid string) (*agyLogin, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.m[id]
	if !ok || l.uid != uid {
		return nil, false
	}
	return l, true
}

func (c *agyLogins) drop(l *agyLogin) {
	c.mu.Lock()
	if c.m[l.id] == l {
		delete(c.m, l.id)
	}
	c.mu.Unlock()
}

// officialGoogleLink reports whether the page a sign-in sends the person
// to is Google's sign-in, for Antigravity's page to show the code on:
// `agy` runs in the user's Home container, which their Home agent can
// write to.
func officialGoogleLink(raw string) bool {
	u, err := neturl.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	if strings.ToLower(u.Hostname()) != "accounts.google.com" || !strings.HasPrefix(u.Path, "/o/oauth2/") {
		return false
	}
	return u.Query().Get("redirect_uri") == antigravityCallback
}

// antigravityCallback is Antigravity's page that shows the code.
const antigravityCallback = "https://antigravity.google/oauth-callback"

// startAntigravityLogin starts a Google sign-in; the page polls it.
func (s *Server) startAntigravityLogin(w http.ResponseWriter, r *http.Request) {
	if s.m.Sandbox() == nil {
		httpError(w, 400, "isolation is not available")
		return
	}
	if !s.verified(w, r) {
		return
	}
	a := actor(r)
	l := &agyLogin{id: newLoginID(), uid: a.ID, who: a, stop: make(chan struct{}), codes: make(chan string, 1), state: "starting"}
	s.agyLogins.put(l)
	go s.runAntigravityLogin(l)
	writeJSON(w, l.snapshot())
}

func (s *Server) runAntigravityLogin(l *agyLogin) {
	defer func() { time.AfterFunc(2*time.Minute, func() { s.agyLogins.drop(l) }) }()
	cfg, homeID, err := s.m.AntigravityLoginConfig(l.who, "agy-login-"+l.id)
	if err != nil {
		l.fail("setup", err.Error())
		return
	}
	since := time.Now()
	lg, err := agent.StartAntigravityLogin(cfg)
	if err != nil {
		log.Printf("antigravity sign-in of %s: %v", l.uid, err)
		l.fail("setup", err.Error())
		return
	}
	defer func() { go lg.Close() }()
	u, err := lg.URL(2 * time.Minute)
	switch {
	case err != nil:
		log.Printf("antigravity sign-in of %s: %v", l.uid, err)
		l.fail("setup", err.Error())
		return
	case !officialGoogleLink(u):
		log.Printf("antigravity sign-in of %s: refused the sign-in page %q (not Google's)", l.uid, u)
		l.fail("failed", "Antigravity offered a sign-in page that isn't Google's")
		return
	}
	l.mu.Lock()
	l.url = u
	l.mu.Unlock()
	l.set("url")
	timeout := time.NewTimer(agyLoginTTL)
	defer timeout.Stop()
	sent := false
	for {
		select {
		case <-l.stop:
			return
		case <-timeout.C:
			l.fail("expired", "")
			return
		case code := <-l.codes:
			if err := lg.Code(code); err != nil {
				l.fail("failed", err.Error())
				return
			}
			sent = true
			l.set("checking")
		case <-lg.Exited():
			switch err := lg.Result(); {
			case err == nil:
				s.antigravitySignedIn(l, homeID, since)
			case sent:
				l.fail("refused", err.Error())
			default:
				l.fail("failed", err.Error())
			}
			return
		}
	}
}

// antigravitySignedIn ends a sign-in that went through: what Antigravity
// wrote in the Home container becomes the user's.
func (s *Server) antigravitySignedIn(l *agyLogin, homeID string, since time.Time) {
	if err := s.m.Sandbox().AdoptAntigravitySignIn(homeID, l.uid, since); err != nil {
		log.Printf("antigravity sign-in of %s: %v", l.uid, err)
		l.fail("failed", "Antigravity said it signed in, but Collie finds no new sign-in")
		return
	}
	l.mu.Lock()
	l.state = "done"
	l.mu.Unlock()
	if s.opt.Audit != nil {
		a := l.who
		s.opt.Audit.Record(audit.Entry{Action: audit.AntigravitySignIn, Scope: audit.ScopePersonal, Actor: a.ID, ActorName: a.Name,
			IP: a.IP, Device: a.Device, Agent: a.Agent, Detail: map[string]any{"kind": "google"}})
	}
	s.pushAgentAccounts(l.uid)
}

func (s *Server) getAntigravityLogin(w http.ResponseWriter, r *http.Request) {
	l, found := s.agyLogins.get(r.PathValue("id"), current(r).ID)
	if !found {
		httpError(w, 404, "not found")
		return
	}
	v := l.snapshot()
	if v["state"] == "done" {
		v["antigravity"] = s.antigravityStatus(l.uid)
	}
	writeJSON(w, v)
}

// The most of a code (or of the address of the page it is on) taken.
const maxAgyCode = 4096

// antigravityLoginCode gives the sign-in the code the person got from
// Google.
func (s *Server) antigravityLoginCode(w http.ResponseWriter, r *http.Request) {
	l, found := s.agyLogins.get(r.PathValue("id"), current(r).ID)
	if !found {
		httpError(w, 404, "not found")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	code := strings.TrimSpace(req.Code)
	if code == "" || len(code) > maxAgyCode || strings.IndexFunc(code, func(r rune) bool { return r < ' ' || r == 0x7f }) >= 0 {
		httpError(w, 400, "paste the code Google showed you")
		return
	}
	l.mu.Lock()
	state := l.state
	l.mu.Unlock()
	if state != "url" {
		httpError(w, 409, "this sign-in isn't waiting for a code")
		return
	}
	select {
	case l.codes <- code:
	default:
		httpError(w, 409, "this sign-in has a code already")
		return
	}
	writeJSON(w, l.snapshot())
}

func (s *Server) cancelAntigravityLogin(w http.ResponseWriter, r *http.Request) {
	if l, found := s.agyLogins.get(r.PathValue("id"), current(r).ID); found {
		l.cancel()
		s.agyLogins.drop(l)
	}
	ok(w)
}
