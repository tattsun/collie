package server

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/session"
)

// GitHub: an admin creates this Collie's GitHub App once; then each user
// connects their GitHub account, and their agents get a token for the
// repositories they chose (package github). With or without the app, a
// user may also connect with GitHub CLI's sign-in or a token (ghcli.go).
func (s *Server) gitHubRoutes() {
	mx := s.mux
	mx.HandleFunc("GET /api/admin/github", s.adminGitHub)
	mx.HandleFunc("POST /api/admin/github/manifest", s.gitHubManifest)
	mx.HandleFunc("POST /api/admin/github/app", s.gitHubCreateApp)
	mx.HandleFunc("DELETE /api/admin/github/app", s.gitHubRemoveApp)
	mx.HandleFunc("GET /api/me/github", s.myGitHub)
	mx.HandleFunc("GET /api/me/github/used", s.gitHubUsed)
	mx.HandleFunc("POST /api/me/github/connect", s.gitHubConnect)
	mx.HandleFunc("POST /api/me/github/finish", s.gitHubFinish)
	mx.HandleFunc("GET /api/me/github/conns/{id}/repos", s.gitHubRepos)
	mx.HandleFunc("PATCH /api/me/github/conns/{id}", s.gitHubEditConn)
	mx.HandleFunc("DELETE /api/me/github/conns/{id}", s.gitHubDisconnect)
	mx.HandleFunc("PUT /api/me/github/default", s.gitHubDefault)
	mx.HandleFunc("PUT /api/me/github/projects/{pid}", s.gitHubProject)
	s.gitHubCLIRoutes()
}

func (s *Server) gitHub(w http.ResponseWriter) (*github.Service, bool) {
	if s.opt.GitHub == nil {
		httpError(w, http.StatusNotFound, "GitHub isn't available on this server")
		return nil, false
	}
	return s.opt.GitHub, true
}

type gitHubAppView struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Owner       string `json:"owner"`
	OwnerType   string `json:"ownerType"`
	URL         string `json:"url"`
	InstallURL  string `json:"installUrl"`
	SettingsURL string `json:"settingsUrl"`
	CreatedAt   int64  `json:"createdAt"`
}

func appView(g *github.Service, a github.App) *gitHubAppView {
	return &gitHubAppView{Name: a.Name, Slug: a.Slug, Owner: a.Owner, OwnerType: a.OwnerType, URL: a.HTMLURL,
		InstallURL: a.InstallURL(), SettingsURL: a.SettingsURL(g.Web()), CreatedAt: a.CreatedAt}
}

func (s *Server) adminGitHub(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found || !requireAdmin(w, r) {
		return
	}
	out := map[string]any{"permissions": github.Permissions}
	if a, ok := g.App(); ok {
		out["app"] = appView(g, a)
		out["connected"] = g.Connected()
	}
	writeJSON(w, out)
}

// sessionHash is the Collie sign-in a request came with ("" before the
// first passkey, when the setup token signs the owner in).
func sessionHash(r *http.Request) string {
	h, _ := r.Context().Value(sessKey).(string)
	return h
}

// gitHubFail answers a failed sign-in step: 409 when it has to be finished
// in the sign-in that started it (the page then shows the code to paste
// there).
func gitHubFail(w http.ResponseWriter, err error) {
	if errors.Is(err, github.ErrOtherSignIn) {
		httpError(w, http.StatusConflict, err.Error())
		return
	}
	fail(w, err)
}

// origin is Collie's address for GitHub to send people back to: the public
// URL if it is set, else the one the browser reached Collie by (checked to
// be one of Collie's own before the request got here).
func (s *Server) origin(r *http.Request) string {
	if u, err := url.Parse(s.opt.PublicURL); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
		return u.Scheme + "://" + u.Host
	}
	if o := r.Header.Get("Origin"); o != "" {
		return o
	}
	scheme := "http"
	if requestHTTPS(r) {
		scheme = "https"
	}
	return (&url.URL{Scheme: scheme, Host: r.Host}).String()
}

func (s *Server) gitHubManifest(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found || !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	var req struct {
		Org string `json:"org"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	action, manifest, err := g.Manifest(current(r).ID, sessionHash(r), s.origin(r), req.Org)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"action": action, "manifest": manifest})
}

func (s *Server) gitHubCreateApp(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found || !requireAdmin(w, r) {
		return
	}
	var req struct {
		Code  string `json:"code"`
		State string `json:"state"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	// The state ties the code to the sign-in that started (with a fresh
	// passkey check); no second check here, as the browser has just come
	// back from GitHub.
	a, err := g.CreateApp(r.Context(), current(r).ID, sessionHash(r), req.Code, req.State)
	if err != nil {
		gitHubFail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.GitHubApp, Scope: audit.ScopeSystem, Detail: map[string]any{"created": true}})
	writeJSON(w, map[string]any{"app": appView(g, a)})
}

func (s *Server) gitHubRemoveApp(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found || !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	if err := g.RemoveApp(); err != nil {
		fail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.GitHubApp, Scope: audit.ScopeSystem, Detail: map[string]any{"created": false}})
	ok(w)
}

// myGitHub is the user's connections and choices: app if there is this
// Collie's GitHub App to connect through, cli if GitHub CLI's sign-in can
// run here. conn is one that works (the default, if it does), for pages
// that only ask whether there is one. author is who their profile says
// commits in containers are by, where the connection doesn't say.
func (s *Server) myGitHub(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	v := g.Connections(current(r).ID)
	out := map[string]any{"conns": v.Conns, "default": v.Default, "projects": v.Projects, "paddocks": v.Paddocks, "cli": s.gitHubCLI() != nil}
	if a, ok := g.App(); ok {
		out["app"] = map[string]string{"name": a.Name, "url": a.HTMLURL, "installUrl": a.InstallURL()}
	}
	if c, ok := workingConn(v); ok {
		out["conn"] = c
	}
	if sb := s.m.Sandbox(); sb != nil {
		name, email := sb.GitIdentity(current(r).ID)
		out["author"] = map[string]string{"name": name, "email": email}
	}
	writeJSON(w, out)
}

// gitHubUsed says what the user's own agents use on GitHub, by default and
// in each project and paddock they see: their connection, or a token in a
// variable, and where that is (session.GitHubUsed). It asks GitHub nothing.
func (s *Server) gitHubUsed(w http.ResponseWriter, r *http.Request) {
	if _, found := s.gitHub(w); !found {
		return
	}
	v, err := s.m.GitHubUsed(actor(r))
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, v)
}

func workingConn(v github.View) (github.ConnStatus, bool) {
	var first *github.ConnStatus
	for i, c := range v.Conns {
		if c.Broken != "" {
			continue
		}
		if c.ID == v.Default {
			return c, true
		}
		if first == nil {
			first = &v.Conns[i]
		}
	}
	if first == nil {
		return github.ConnStatus{}, false
	}
	return *first, true
}

// gitHubError answers a request about a connection.
func gitHubError(w http.ResponseWriter, err error) {
	if errors.Is(err, github.ErrUnknownConn) {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	fail(w, err)
}

func (s *Server) gitHubConnect(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	u, err := g.AuthorizeURL(current(r).ID, sessionHash(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"url": u})
}

func (s *Server) gitHubFinish(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	var req struct {
		Code  string `json:"code"`
		State string `json:"state"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	c, updated, err := g.Finish(r.Context(), current(r).ID, sessionHash(r), req.Code, req.State)
	if err != nil {
		gitHubFail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.GitHubConnect, Scope: audit.ScopePersonal, Target: "github:" + c.ID, Detail: map[string]any{"login": c.Login, "updated": updated}})
	// Which account GitHub signed in: the one signed in on github.com in
	// that browser, which may not be the one the user meant.
	writeJSON(w, map[string]any{"conn": c.Status(), "login": c.Login, "updated": updated})
}

func (s *Server) gitHubRepos(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	list, err := g.Repos(r.Context(), current(r).ID, r.PathValue("id"))
	if errors.Is(err, github.ErrUnknownConn) || errors.Is(err, github.ErrNoApp) {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"installations": list})
}

// gitHubEditConn changes a connection's name, and the name and email of
// commits where it is used (what the request leaves out stays). Neither is
// a credential, or runs or lets out anything, so it asks for no passkey;
// the record says that the commits' changed, not to what.
func (s *Server) gitHubEditConn(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	var req github.ConnEdit
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	uid, id := current(r).ID, r.PathValue("id")
	authored, err := g.Edit(uid, id, req)
	if err != nil {
		gitHubError(w, err)
		return
	}
	if authored {
		d := map[string]any{}
		for _, c := range g.Connections(uid).Conns {
			if c.ID == id {
				d["login"] = c.Login
			}
		}
		s.record(r, audit.Entry{Action: audit.GitHubAuthor, Scope: audit.ScopePersonal, Target: "github:" + id, Detail: d})
	}
	ok(w)
}

func (s *Server) gitHubDisconnect(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	revoked, err := g.Disconnect(r.Context(), current(r).ID, r.PathValue("id"))
	if err != nil {
		gitHubError(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.GitHubDisconnect, Scope: audit.ScopePersonal, Target: "github:" + r.PathValue("id")})
	writeJSON(w, map[string]any{"ok": true, "revoked": revoked})
}

// gitHubDefault chooses the connection of the user's projects without a
// choice (id "none" or "": none).
func (s *Server) gitHubDefault(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := g.SetDefault(current(r).ID, req.ID); err != nil {
		gitHubError(w, err)
		return
	}
	ok(w)
}

// gitHubProject chooses the connection of the user's agents in a project
// (id "none", or "" for the default). In a paddock, anything but none
// takes a fresh passkey check, and the answer says how it fits there.
func (s *Server) gitHubProject(w http.ResponseWriter, r *http.Request) {
	if _, found := s.gitHub(w); !found {
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	pid := r.PathValue("pid")
	if req.ID != github.None && s.m.PaddockProject(current(r).ID, pid) && !s.freshlyVerified(w, r) {
		return
	}
	f, err := s.m.ChooseGitHubProject(actor(r), pid, req.ID, s.opt.NoAuth || verifiedWithin(r, moveCheck))
	if errors.Is(err, session.ErrFreshPaddock) {
		// It moved into a paddock since the check above.
		s.reauthFor(w, "confirm it's you with your passkey: this lets more out of the paddock")
		return
	}
	if err != nil {
		gitHubError(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "fit": f})
}
