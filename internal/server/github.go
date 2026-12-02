package server

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/tattsun/collie/internal/github"
)

// GitHub: an admin creates this Collie's GitHub App once; then each user
// connects their GitHub account, and their agents get a token for the
// repositories they chose (package github).
func (s *Server) gitHubRoutes() {
	mx := s.mux
	mx.HandleFunc("GET /api/admin/github", s.adminGitHub)
	mx.HandleFunc("POST /api/admin/github/manifest", s.gitHubManifest)
	mx.HandleFunc("POST /api/admin/github/app", s.gitHubCreateApp)
	mx.HandleFunc("DELETE /api/admin/github/app", s.gitHubRemoveApp)
	mx.HandleFunc("GET /api/me/github", s.myGitHub)
	mx.HandleFunc("POST /api/me/github/connect", s.gitHubConnect)
	mx.HandleFunc("POST /api/me/github/finish", s.gitHubFinish)
	mx.HandleFunc("GET /api/me/github/repos", s.gitHubRepos)
	mx.HandleFunc("DELETE /api/me/github", s.gitHubDisconnect)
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
	ok(w)
}

func (s *Server) myGitHub(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	out := map[string]any{}
	if a, ok := g.App(); ok {
		out["app"] = map[string]string{"name": a.Name, "url": a.HTMLURL, "installUrl": a.InstallURL()}
		if st, ok := g.Status(current(r).ID); ok {
			out["conn"] = st
		}
	}
	writeJSON(w, out)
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
	c, err := g.Finish(r.Context(), current(r).ID, sessionHash(r), req.Code, req.State)
	if err != nil {
		gitHubFail(w, err)
		return
	}
	st, _ := g.Status(current(r).ID)
	writeJSON(w, map[string]any{"conn": st, "login": c.Login})
}

func (s *Server) gitHubRepos(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	list, err := g.Repos(r.Context(), current(r).ID)
	if errors.Is(err, github.ErrNotLinked) || errors.Is(err, github.ErrNoApp) {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"installations": list})
}

func (s *Server) gitHubDisconnect(w http.ResponseWriter, r *http.Request) {
	g, found := s.gitHub(w)
	if !found {
		return
	}
	revoked, err := g.Disconnect(r.Context(), current(r).ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "revoked": revoked})
}
