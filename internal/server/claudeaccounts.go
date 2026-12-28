package server

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/term"
)

func (s *Server) claudeRoutes(mx *http.ServeMux) {
	mx.HandleFunc("GET /api/me/claude/accounts", s.listClaudeAccounts)
	mx.HandleFunc("GET /api/me/claude/used", s.claudeUsed)
	mx.HandleFunc("POST /api/me/claude/accounts", s.saveClaudeAccount)
	mx.HandleFunc("PUT /api/me/claude/accounts/{id}", s.saveClaudeAccount)
	mx.HandleFunc("DELETE /api/me/claude/accounts/{id}", s.deleteClaudeAccount)
	mx.HandleFunc("PUT /api/me/claude/default", s.setClaudeDefault)
	mx.HandleFunc("PUT /api/me/claude/projects/{pid}", s.setClaudeProject)
	mx.HandleFunc("PUT /api/me/claude/paddocks/{id}", s.setClaudePaddock)
	mx.HandleFunc("POST /api/me/claude/token", s.saveClaudeToken)
	mx.HandleFunc("POST /api/me/claude/login", s.startClaudeLogin)
	mx.HandleFunc("GET /api/me/claude/login/{id}", s.getClaudeLogin)
	mx.HandleFunc("POST /api/me/claude/login/{id}/code", s.claudeLoginCode)
	mx.HandleFunc("DELETE /api/me/claude/login/{id}", s.cancelClaudeLogin)
	s.awsLoginRoutes(mx)
}

func (s *Server) listClaudeAccounts(w http.ResponseWriter, r *http.Request) {
	sb := s.m.Sandbox()
	if sb == nil {
		writeJSON(w, sandbox.AccountsView{Accounts: []sandbox.AccountView{}, Projects: map[string]string{}, Paddocks: map[string]string{}})
		return
	}
	v, err := sb.Accounts(current(r).ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

// claudeUsed says what the user's own Claude agents run on, by default and
// in each project and paddock they see: the account they chose, or a key
// that wins over it, and where that is (session.ClaudeUsed).
func (s *Server) claudeUsed(w http.ResponseWriter, r *http.Request) {
	v, err := s.m.ClaudeUsed(actor(r))
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, v)
}

// Adding or changing a Claude account needs a recent passkey check: its
// variables (a base URL, keys) reach every agent that uses it, and would
// keep working for whoever set them after their device is signed out.
func (s *Server) saveClaudeAccount(w http.ResponseWriter, r *http.Request) {
	sb := s.m.Sandbox()
	if sb == nil {
		httpError(w, 400, "isolation is not available")
		return
	}
	if !s.verified(w, r) {
		return
	}
	var in sandbox.AccountInput
	if err := decode(r, &in); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	in.ID = r.PathValue("id")
	id, err := sb.SaveAccount(current(r).ID, in)
	if err != nil {
		fail(w, err)
		return
	}
	s.pushClaudeMissing(current(r).ID)
	keys := []string{}
	for k := range in.Values {
		keys = append(keys, k)
	}
	keys = append(keys, sandbox.EnvKeys(in.Raw)...)
	slices.Sort(keys)
	s.record(r, audit.Entry{Action: audit.ClaudeAccount, Scope: audit.ScopePersonal, Target: "account:" + id,
		TargetName: in.Name, Detail: map[string]any{"kind": in.Kind, "keys": keys, "cleared": in.Clear, "new": in.ID == ""}})
	writeJSON(w, map[string]any{"ok": true, "id": id})
}

func (s *Server) deleteClaudeAccount(w http.ResponseWriter, r *http.Request) {
	sb := s.m.Sandbox()
	if sb == nil {
		httpError(w, 400, "isolation is not available")
		return
	}
	if err := sb.DeleteAccount(current(r).ID, r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	if b := s.m.AWSSSO(); b != nil {
		b.Forget(current(r).ID, r.PathValue("id"))
	}
	s.pushClaudeMissing(current(r).ID)
	s.record(r, audit.Entry{Action: audit.ClaudeAccountDelete, Scope: audit.ScopePersonal, Target: "account:" + r.PathValue("id")})
	ok(w)
}

func (s *Server) setClaudeDefault(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	sb := s.m.Sandbox()
	if err := decode(r, &req); err != nil || sb == nil {
		httpError(w, 400, "bad request")
		return
	}
	if err := sb.SetDefaultAccount(current(r).ID, req.ID); err != nil {
		fail(w, err)
		return
	}
	s.pushClaudeMissing(current(r).ID)
	ok(w)
}

func (s *Server) setClaudeProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if err := s.m.SetClaudeProjectAccount(current(r).ID, r.PathValue("pid"), req.ID); err != nil {
		fail(w, err)
		return
	}
	s.pushClaudeMissing(current(r).ID)
	ok(w)
}

// setClaudePaddock picks which of my Claude accounts my agents use in a
// paddock.
func (s *Server) setClaudePaddock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if err := s.m.SetClaudePaddockAccount(actor(r), r.PathValue("id"), req.ID); err != nil {
		fail(w, err)
		return
	}
	s.pushClaudeMissing(current(r).ID)
	ok(w)
}

// saveClaudeToken stores a pasted `claude setup-token` token (into the
// given subscription account; else, with new, a new one; else the first
// one, else a new one). Without a token, a given account only takes the
// new name and keeps its token.
func (s *Server) saveClaudeToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
		ID    string `json:"id"`
		Name  string `json:"name"`
		New   bool   `json:"new"`
	}
	sb := s.m.Sandbox()
	if err := decode(r, &req); err != nil || sb == nil {
		httpError(w, 400, "bad request")
		return
	}
	if !s.verified(w, r) {
		return
	}
	if req.ID != "" && strings.TrimSpace(req.Token) == "" {
		from, err := sb.RenameAccount(current(r).ID, req.ID, sandbox.KindSubscription, req.Name)
		if err != nil {
			fail(w, err)
			return
		}
		s.m.PushUsage(current(r).ID) // the plan usage is shown under the name
		name := strings.TrimSpace(req.Name)
		s.record(r, audit.Entry{Action: audit.ClaudeAccountRename, Scope: audit.ScopePersonal, Target: "account:" + req.ID,
			TargetName: name, Detail: map[string]any{"kind": sandbox.KindSubscription, "from": from}})
		writeJSON(w, map[string]any{"ok": true, "id": req.ID})
		return
	}
	id, err := sb.SaveSubscriptionToken(current(r).ID, req.ID, req.Name, req.Token, req.New && req.ID == "")
	if err != nil {
		fail(w, err)
		return
	}
	s.pushClaudeMissing(current(r).ID)
	s.record(r, audit.Entry{Action: audit.ClaudeAccount, Scope: audit.ScopePersonal, Target: "account:" + id,
		Detail: map[string]any{"kind": sandbox.KindSubscription, "keys": []string{sandbox.EnvOAuthToken}, "new": req.ID == ""}})
	writeJSON(w, map[string]any{"ok": true, "id": id})
}

// ---- guided sign-in ----

func (s *Server) startClaudeLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   string `json:"id"`  // existing subscription account to refresh
		New  bool   `json:"new"` // else: a new account, not the first one's token
		Name string `json:"name"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	a := actor(r)
	sb := s.m.Sandbox()
	if sb == nil {
		httpError(w, 400, "isolation is not available")
		return
	}
	if !s.verified(w, r) {
		return
	}
	name := strings.TrimSpace(req.Name)
	add := req.New && req.ID == ""
	if add {
		// A name another account has would only fail once the token is back.
		n, err := sb.NewAccountName(a.ID, name, "Claude subscription")
		if err != nil {
			httpError(w, 400, err.Error())
			return
		}
		name = n
	} else if req.ID == "" && name == "" {
		name = "Claude subscription"
	}
	sp := term.Spec{Cols: loginCols, Rows: 40, User: a.ID, Title: "Claude sign-in"}
	home, argv, kill, err := s.m.ClaudeLoginShell(a, "login-"+sp.ID(), []string{"claude", "setup-token"})
	if err != nil {
		httpError(w, 409, err.Error())
		return
	}
	sp.Cwd, sp.Owner, sp.Project, sp.Argv, sp.Kill = home.Path, home.ID, home.ID, argv, kill
	t, err := s.terms.Create(sp)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	l := &claudeLogin{id: newLoginID(), uid: a.ID, name: name, t: t, state: "starting"}
	s.logins.put(l)
	go s.watchLogin(l, func(token string) (string, error) {
		id, err := sb.SaveSubscriptionToken(a.ID, req.ID, name, token, add)
		if err == nil {
			s.pushClaudeMissing(a.ID)
			s.opt.Audit.Record(audit.Entry{Action: audit.ClaudeAccount, Scope: audit.ScopePersonal, Actor: a.ID, ActorName: a.Name,
				IP: a.IP, Device: a.Device, Agent: a.Agent, Target: "account:" + id,
				Detail: map[string]any{"kind": sandbox.KindSubscription, "keys": []string{sandbox.EnvOAuthToken}, "new": req.ID == ""}})
		}
		return id, err
	})
	writeJSON(w, l.snapshot())
}

func (s *Server) getClaudeLogin(w http.ResponseWriter, r *http.Request) {
	l, found := s.logins.get(r.PathValue("id"), current(r).ID)
	if !found {
		httpError(w, 404, "not found")
		return
	}
	writeJSON(w, l.snapshot())
}

func (s *Server) claudeLoginCode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	l, found := s.logins.get(r.PathValue("id"), current(r).ID)
	if !found {
		httpError(w, 404, "not found")
		return
	}
	code := strings.Join(strings.Fields(req.Code), "")
	if code == "" || strings.ContainsAny(code, "\x1b\x00") {
		httpError(w, 400, "paste the code the browser shows")
		return
	}
	// Typed as a paste followed by Enter; sent apart so the CLI's input
	// does not take the Enter as part of the pasted text.
	if err := l.t.Write([]byte(code)); err != nil {
		httpError(w, 409, "the sign-in already ended")
		return
	}
	time.Sleep(150 * time.Millisecond)
	_ = l.t.Write([]byte("\r"))
	writeJSON(w, l.snapshot())
}

func (s *Server) cancelClaudeLogin(w http.ResponseWriter, r *http.Request) {
	if l, found := s.logins.get(r.PathValue("id"), current(r).ID); found {
		l.t.Close()
		s.logins.drop(l.id)
	}
	ok(w)
}
