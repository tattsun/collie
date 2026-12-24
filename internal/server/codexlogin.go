package server

import (
	"errors"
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

// Codex sign-in from Account, without a terminal. With ChatGPT, Collie
// runs `codex app-server` in the user's Home container and has it start a
// device-code sign-in: the browser gets OpenAI's page and the one-time
// code to enter there, and Codex writes the login it gets through
// ~/.codex/auth.json into the one all of the user's containers share
// (sandbox/codex.go). With an OpenAI API key, Collie writes that login
// itself. Either way no token reaches the browser.

// The same routes under /api/paddocks/{paddock}/ are about the user's
// sign-ins for a paddock (paddock_signins.go).
func (s *Server) codexRoutes(mx *http.ServeMux) {
	for _, base := range signInBases {
		mx.HandleFunc("GET "+base+"/codex", s.getCodex)
		mx.HandleFunc("DELETE "+base+"/codex", s.codexLogout)
		mx.HandleFunc("PUT "+base+"/codex/key", s.saveCodexKey)
		mx.HandleFunc("POST "+base+"/codex/login", s.startCodexLogin)
		mx.HandleFunc("GET "+base+"/codex/login/{id}", s.getCodexLogin)
		mx.HandleFunc("DELETE "+base+"/codex/login/{id}", s.cancelCodexLogin)
	}
}

// How long a sign-in may wait for the person (OpenAI's device codes last
// 15 minutes).
const codexLoginTTL = 15 * time.Minute

// codexStatus is how the user's Codex login stands, for their pages:
// Login nil if there is none, Elsewise if their agents may reach a model
// without one (sandbox.CodexElsewise). Nil without containers, and in the
// desktop app: then Codex runs with the server user's own login (yours,
// on your computer).
type codexStatus struct {
	Login    *sandbox.CodexLogin `json:"login"`
	Elsewise bool                `json:"elsewise,omitempty"`
}

func (s *Server) codexStatus(uid string) *codexStatus {
	return s.codexStatusFor(sandbox.SignIns{User: uid})
}

// codexStatusFor is codexStatus for the user's sign-ins in a paddock.
func (s *Server) codexStatusFor(in sandbox.SignIns) *codexStatus {
	sb := s.m.Sandbox()
	if sb == nil || s.opt.Desktop {
		return nil
	}
	st := &codexStatus{}
	if l, ok := sb.CodexLoginFor(in); ok {
		st.Login = &l
	} else {
		st.Elsewise = sb.CodexElsewiseFor(in)
	}
	return st
}

// PushCodex tells the users' pages (everyone's, without uids) how their
// Codex login stands now: a build changed it (see app.Parts.PushCodex).
func (s *Server) PushCodex(uids ...string) { s.pushCodex(uids...) }

// pushCodex tells the users' pages (everyone's, without uids) how their
// Codex login stands now.
func (s *Server) pushCodex(uids ...string) {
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
			b = mustJSON(map[string]any{"t": "codex", "codex": s.codexStatus(c.UserID)})
			msgs[c.UserID] = b
		}
		c.Enqueue(b)
	})
}

func (s *Server) getCodex(w http.ResponseWriter, r *http.Request) {
	in, ok := s.signIns(w, r)
	if !ok {
		return
	}
	writeJSON(w, s.codexStatusFor(in))
}

// codexLogout signs the user's Codex out of all of their projects (in the
// paddock).
func (s *Server) codexLogout(w http.ResponseWriter, r *http.Request) {
	in, found := s.signIns(w, r)
	if !found {
		return
	}
	if sb := s.m.Sandbox(); sb != nil {
		if err := sb.CodexLogoutFor(in); err != nil {
			httpError(w, 500, err.Error())
			return
		}
	}
	s.record(r, s.signInEntry(in, audit.Entry{Action: audit.CodexSignOut, Scope: audit.ScopePersonal}))
	s.pushSignIns(in)
	ok(w)
}

// The most of an OpenAI API key taken.
const maxCodexKey = 1024

// saveCodexKey makes an OpenAI API key the user's Codex login. Like any
// change of the accounts the agents use, it takes a recent passkey check.
func (s *Server) saveCodexKey(w http.ResponseWriter, r *http.Request) {
	sb := s.m.Sandbox()
	if sb == nil {
		httpError(w, 400, "isolation is not available")
		return
	}
	in, found := s.signIns(w, r)
	if !found {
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
	key := strings.TrimSpace(req.Key)
	if strings.HasPrefix(key, "OPENAI_API_KEY=") {
		key = strings.Trim(strings.TrimPrefix(key, "OPENAI_API_KEY="), `"'`)
	}
	if key == "" || len(key) > maxCodexKey || strings.IndexFunc(key, func(r rune) bool { return r <= ' ' || r == 0x7f || r == '"' || r == '\'' }) >= 0 {
		httpError(w, 400, "paste the API key as OpenAI shows it (sk-…)")
		return
	}
	if err := sb.SaveCodexAPIKeyFor(in, key); err != nil {
		fail(w, err)
		return
	}
	s.record(r, s.signInEntry(in, audit.Entry{Action: audit.CodexSignIn, Scope: audit.ScopePersonal, Detail: map[string]any{"kind": "apiKey"}}))
	s.pushSignIns(in)
	writeJSON(w, s.codexStatusFor(in))
}

// ---- signing in with ChatGPT ----

type codexLogin struct {
	id, uid string
	in      sandbox.SignIns // the sign-ins it is for (uid's, in a paddock)
	who     session.Actor   // who started it, for the audit log
	stop    chan struct{}   // closed to cancel
	once    sync.Once

	mu       sync.Mutex
	state    string // starting | code | done | error
	url      string // OpenAI's page to enter the code on
	userCode string
	expires  time.Time
	// reason an error is shown for: old (the agent image's Codex can't),
	// expired, refused (OpenAI said no, or the person did), setup (the
	// Home container or Codex wouldn't start), failed
	reason string
	detail string // what Codex or Collie said, for setup and failed
}

func (l *codexLogin) snapshot() map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	host := ""
	if u, err := neturl.Parse(l.url); err == nil {
		host = u.Hostname()
	}
	v := map[string]any{"id": l.id, "state": l.state, "url": l.url, "host": host, "userCode": l.userCode, "reason": l.reason, "detail": l.detail}
	if !l.expires.IsZero() {
		v["expiresAt"] = l.expires.UnixMilli()
	}
	return v
}

func (l *codexLogin) fail(reason, detail string) {
	l.mu.Lock()
	if l.state != "done" {
		l.state, l.reason, l.detail = "error", reason, detail
	}
	l.mu.Unlock()
}

func (l *codexLogin) cancel() { l.once.Do(func() { close(l.stop) }) }

type codexLogins struct {
	mu sync.Mutex
	m  map[string]*codexLogin
}

// put adds a sign-in and cancels the user's others: one at a time.
func (c *codexLogins) put(l *codexLogin) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*codexLogin{}
	}
	for id, o := range c.m {
		if o.uid == l.uid {
			o.cancel()
			delete(c.m, id)
		}
	}
	c.m[l.id] = l
}

func (c *codexLogins) get(id, uid string) (*codexLogin, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.m[id]
	if !ok || l.uid != uid {
		return nil, false
	}
	return l, true
}

func (c *codexLogins) drop(l *codexLogin) {
	c.mu.Lock()
	if c.m[l.id] == l {
		delete(c.m, l.id)
	}
	c.mu.Unlock()
}

// officialCodexLink reports whether the page a sign-in sends the person
// to is OpenAI's: the app-server runs in the user's Home container, where
// their Home agent could have put a program of its own in Codex's place.
func officialCodexLink(raw string) bool {
	u, err := neturl.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	// Only OpenAI's sign-in host: other pages of theirs hold what people
	// wrote (shared chats, the forum).
	return strings.ToLower(u.Hostname()) == "auth.openai.com"
}

// startCodexLogin starts a ChatGPT sign-in; the page polls it.
func (s *Server) startCodexLogin(w http.ResponseWriter, r *http.Request) {
	if s.m.Sandbox() == nil {
		httpError(w, 400, "isolation is not available")
		return
	}
	in, found := s.signIns(w, r)
	if !found {
		return
	}
	if !s.verified(w, r) {
		return
	}
	a := actor(r)
	l := &codexLogin{id: newLoginID(), uid: a.ID, in: in, who: a, stop: make(chan struct{}), state: "starting"}
	s.codexLogins.put(l)
	go s.runCodexLogin(l)
	writeJSON(w, l.snapshot())
}

func (s *Server) runCodexLogin(l *codexLogin) {
	defer func() { time.AfterFunc(2*time.Minute, func() { s.codexLogins.drop(l) }) }()
	cfg, err := s.m.CodexLoginConfig(l.who, l.in.Paddock, "codex-login-"+l.id)
	if err != nil {
		l.fail("setup", err.Error())
		return
	}
	// What there was before: the sign-in is to write a login anew.
	before, had := s.m.Sandbox().CodexLoginFor(l.in)
	acct, err := agent.StartCodexAccount(cfg)
	if err != nil {
		log.Printf("codex sign-in of %s: %v", l.uid, err)
		l.fail("setup", err.Error())
		return
	}
	defer func() { go acct.Close() }()
	select {
	case <-l.stop:
		return
	default:
	}
	dc, err := acct.DeviceCode()
	switch {
	case errors.Is(err, agent.ErrCodexNoDeviceCode):
		l.fail("old", "")
		return
	case err != nil:
		log.Printf("codex sign-in of %s: %v", l.uid, err)
		l.fail("failed", err.Error())
		return
	case !officialCodexLink(dc.URL):
		log.Printf("codex sign-in of %s: refused the sign-in page %q (not OpenAI's)", l.uid, dc.URL)
		l.fail("failed", "Codex offered a sign-in page that isn't OpenAI's")
		return
	}
	l.mu.Lock()
	l.state, l.url, l.userCode, l.expires = "code", dc.URL, dc.Code, time.Now().Add(codexLoginTTL)
	l.mu.Unlock()
	timeout := time.NewTimer(codexLoginTTL)
	defer timeout.Stop()
	ended := func(d agent.CodexLoginDone) bool {
		if d.LoginID != "" && dc.LoginID != "" && d.LoginID != dc.LoginID {
			return false // another sign-in's
		}
		if !d.OK {
			l.fail("refused", d.Error)
		} else {
			s.codexSignedIn(l, before.At, had)
		}
		return true
	}
	for {
		select {
		case <-l.stop:
			acct.Cancel(dc.LoginID)
			return
		case <-timeout.C:
			acct.Cancel(dc.LoginID)
			l.fail("expired", "")
			return
		case <-acct.Exited():
			// It may have said how the sign-in ended just before.
			for drained := false; !drained; {
				select {
				case d := <-acct.Done():
					if ended(d) {
						return
					}
				default:
					drained = true
				}
			}
			l.fail("failed", "Codex stopped before the sign-in ended")
			return
		case d := <-acct.Done():
			if ended(d) {
				return
			}
		}
	}
}

// codexSignedIn ends a sign-in that went through (before: when the login
// there was before was written, if had). Codex wrote the login through
// the link in the Home container; should it have put a file of its own
// there instead, preparing it again takes that file in.
func (s *Server) codexSignedIn(l *codexLogin, before int64, had bool) {
	sb := s.m.Sandbox()
	if home, err := s.m.EnsureHomeIn(l.who, l.in.Paddock); err == nil {
		if err := sb.PrepareCodex(home.ID, l.uid); err != nil {
			log.Printf("codex sign-in of %s: %v", l.uid, err)
		}
	}
	if now, ok := sb.CodexLoginFor(l.in); !ok || had && now.At == before {
		l.fail("failed", "Codex said it signed in, but Collie finds no new login")
		return
	}
	l.mu.Lock()
	l.state = "done"
	l.mu.Unlock()
	if s.opt.Audit != nil {
		a := l.who
		s.opt.Audit.Record(s.signInEntry(l.in, audit.Entry{Action: audit.CodexSignIn, Scope: audit.ScopePersonal, Actor: a.ID, ActorName: a.Name,
			IP: a.IP, Device: a.Device, Agent: a.Agent, Detail: map[string]any{"kind": "chatgpt"}}))
	}
	s.pushSignIns(l.in)
}

func (s *Server) getCodexLogin(w http.ResponseWriter, r *http.Request) {
	in, seen := s.signIns(w, r)
	if !seen {
		return
	}
	l, found := s.codexLogins.get(r.PathValue("id"), current(r).ID)
	if !found || l.in != in {
		httpError(w, 404, "not found")
		return
	}
	v := l.snapshot()
	if v["state"] == "done" {
		v["codex"] = s.codexStatusFor(l.in)
	}
	writeJSON(w, v)
}

func (s *Server) cancelCodexLogin(w http.ResponseWriter, r *http.Request) {
	in, seen := s.signIns(w, r)
	if !seen {
		return
	}
	if l, found := s.codexLogins.get(r.PathValue("id"), current(r).ID); found && l.in == in {
		l.cancel()
		s.codexLogins.drop(l)
	}
	ok(w)
}
