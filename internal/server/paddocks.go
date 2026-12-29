package server

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/session"
)

// moveCheck is how recent the passkey check must be to move a project to
// another paddock, and for what lets more out of one. It is a window, not
// a check bound to one change: every such change within 2 minutes of a
// passkey check in the same browser session (a sign-in included) passes,
// as it would with a stolen session that has one.
const moveCheck = 2 * time.Minute

// Paddocks: the walls between a user's Homes (session/paddocks.go). Each
// user sees their own and their groups'; the owner (the user, or the
// group's owners) makes, changes and deletes them.
func (s *Server) paddockRoutes() {
	mx := s.mux
	mx.HandleFunc("GET /api/paddocks", s.listPaddocks)
	mx.HandleFunc("POST /api/paddocks", s.createPaddock)
	mx.HandleFunc("PATCH /api/paddocks/{id}", s.patchPaddock)
	mx.HandleFunc("DELETE /api/paddocks/{id}", s.deletePaddock)
	mx.HandleFunc("POST /api/paddocks/{id}/home", s.paddockHome)
	mx.HandleFunc("GET /api/projects/{id}/paddock", s.paddockMovePreview)
	mx.HandleFunc("POST /api/projects/{id}/paddock", s.moveToPaddock)
	mx.HandleFunc("GET /api/paddocks/{id}/github", s.paddockGitHub)
	mx.HandleFunc("PUT /api/paddocks/{id}/github", s.setPaddockGitHub)
	mx.HandleFunc("GET /api/paddocks/{id}/owners", s.paddockOwners)
	mx.HandleFunc("POST /api/paddocks/{id}/owners", s.notePaddockOwners)
	mx.HandleFunc("GET /api/paddocks/{id}/env", s.paddockEnv)
	mx.HandleFunc("PUT /api/paddocks/{id}/env", s.setPaddockEnv)
	mx.HandleFunc("POST /api/paddocks/{id}/env/copy", s.copyPaddockEnv)
	mx.HandleFunc("GET /api/paddocks/{id}/secrets", s.paddockSecrets)
	mx.HandleFunc("PUT /api/paddocks/{id}/secrets", s.setPaddockSecrets)
	mx.HandleFunc("GET /api/paddocks/{id}/github/members", s.paddockMembersGitHub)
	mx.HandleFunc("GET /api/paddocks/{id}/bring", s.paddockBring)
	mx.HandleFunc("PUT /api/paddocks/{id}/bring", s.setPaddockBring)
	mx.HandleFunc("GET /api/paddocks/{id}/plugins", s.paddockPins)
	mx.HandleFunc("POST /api/paddocks/{id}/plugins", s.takePaddockPins)
	mx.HandleFunc("POST /api/paddocks/{id}/plugins/check", s.checkPaddockPins)
	// The user's agent sign-ins for it (paddock_signins.go; the rest of
	// their routes are with Account's, in codexlogin.go and agentsignin.go).
	mx.HandleFunc("GET /api/paddocks/{paddock}/sign-ins", s.getPaddockSignIns)
}

// freshlyVerified checks that the request's session made a passkey check
// within moveCheck, for what widens what leaves a paddock: the page asks
// for the passkey, then sends it again.
func (s *Server) freshlyVerified(w http.ResponseWriter, r *http.Request) bool {
	if s.opt.NoAuth || verifiedWithin(r, moveCheck) {
		return true
	}
	s.reauthFor(w, "confirm it's you with your passkey: this lets more out of the paddock")
	return false
}

// paddockGitHub says how one of my GitHub connections (?conn=, else the
// one I chose for the paddock) fits it; ?check=1 asks GitHub again.
func (s *Server) paddockGitHub(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f, err := s.m.PaddockGitHubFit(actor(r), r.PathValue("id"), q.Get("conn"), q.Get("check") == "1")
	if err != nil {
		gitHubError(w, err)
		return
	}
	writeJSON(w, f)
}

// setPaddockGitHub chooses my GitHub connection for the paddock: one, not
// none, takes a fresh passkey check.
func (s *Server) setPaddockGitHub(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
		// Was: the one the page had ("" none).
		Was *string `json:"was"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if req.ID != "" && req.ID != github.None && !s.freshlyVerified(w, r) {
		return
	}
	f, err := s.m.SetPaddockGitHub(actor(r), r.PathValue("id"), req.ID, req.Was)
	if errors.Is(err, session.ErrPaddockChanged) {
		changedSince(w, err, map[string]string{"conn": f.Conn})
		return
	}
	if err != nil {
		gitHubError(w, err)
		return
	}
	writeJSON(w, f)
}

// paddockOwners says what noting the owners of the paddock's repositories
// again would note (its owner).
func (s *Server) paddockOwners(w http.ResponseWriter, r *http.Request) {
	v, err := s.m.PaddockOwners(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

// errLookAgain: a request that takes what a preview showed came without
// it (a page from before Collie was updated).
const errLookAgain = "look at what it does first: reload the page and try again"

// notePaddockOwners notes the owners of the paddock's repositories again
// (its owner), of those the preview showed them (owners): more of them
// can make more connections fit.
func (s *Server) notePaddockOwners(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Owners *[]string `json:"owners"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if req.Owners == nil {
		httpError(w, 400, errLookAgain)
		return
	}
	if !s.freshlyVerified(w, r) {
		return
	}
	pd, err := s.m.NotePaddockOwners(actor(r), r.PathValue("id"), *req.Owners)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, pd)
}

// copyPaddockEnv copies some of my variables (from My environment, or
// mine for the paddock from) into mine for the paddock: what a move
// suggests. They reach inside it: a fresh passkey check.
func (s *Server) copyPaddockEnv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From string   `json:"from"`
		Keys []string `json:"keys"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if !s.freshlyVerified(w, r) {
		return
	}
	copied, err := s.m.CopyPaddockEnv(actor(r), r.PathValue("id"), req.From, req.Keys)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"copied": copied})
}

// paddockEnv is my own variables for the paddock (instead of My
// environment there), and the keys of My environment that reach in.
func (s *Server) paddockEnv(w http.ResponseWriter, r *http.Request) {
	v, err := s.m.PaddockEnv(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	// ?names=1: only what they are called, for a page that says how many
	// there are.
	if r.URL.Query().Get("names") == "1" {
		v.Env = ""
	}
	writeJSON(w, v)
}

// setPaddockEnv saves my variables for the paddock. They reach inside it,
// so saving takes a fresh passkey check, and would keep working for
// whoever set them after their device is signed out (as My environment).
func (s *Server) setPaddockEnv(w http.ResponseWriter, r *http.Request) {
	if !s.freshlyVerified(w, r) {
		return
	}
	var req struct {
		Env string `json:"env"`
		// Was: the variables as the page had them.
		Was *string `json:"was"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	err := s.m.SetPaddockEnv(actor(r), r.PathValue("id"), req.Env, req.Was)
	if errors.Is(err, session.ErrPaddockChanged) {
		now, _ := s.m.PaddockEnv(actor(r), r.PathValue("id"))
		changedSince(w, err, now)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// paddockSecrets names a paddock's secrets (never their values).
func (s *Server) paddockSecrets(w http.ResponseWriter, r *http.Request) {
	v, err := s.m.PaddockSecrets(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

// setPaddockSecrets: any change takes a recent passkey check, as project
// secrets do; giving a value, one within moveCheck (it reaches every
// member's agents in the paddock).
func (s *Server) setPaddockSecrets(w http.ResponseWriter, r *http.Request) {
	var req session.PaddockSecretsReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if !s.verified(w, r) {
		return
	}
	req.Fresh = s.opt.NoAuth || verifiedWithin(r, moveCheck)
	pd, err := s.m.SetPaddockSecrets(actor(r), r.PathValue("id"), req)
	if s.widenRefused(w, err) {
		return
	}
	if errors.Is(err, session.ErrPaddockChanged) {
		now, _ := s.m.PaddockSecrets(actor(r), r.PathValue("id"))
		changedSince(w, err, now)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, pd)
}

// paddockBring is what of mine I may bring into the paddock, and do.
func (s *Server) paddockBring(w http.ResponseWriter, r *http.Request) {
	v, err := s.m.PaddockBring(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

// paddockPins: the pinned plugins of the paddock (its group's and mine),
// with the updates and drops the last check found.
func (s *Server) paddockPins(w http.ResponseWriter, r *http.Request) {
	v, err := s.m.PaddockPins(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

// checkPaddockPins checks them now (it takes a while).
func (s *Server) checkPaddockPins(w http.ResponseWriter, r *http.Request) {
	v, err := s.m.CheckPaddockPins(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

// takePaddockPins takes updates in, which takes a passkey check within
// moveCheck, or clears what the page says was dropped.
func (s *Server) takePaddockPins(w http.ResponseWriter, r *http.Request) {
	var req session.PaddockPinsReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	req.Fresh = s.opt.NoAuth || verifiedWithin(r, moveCheck)
	v, err := s.m.TakePaddockPins(actor(r), r.PathValue("id"), req)
	if s.widenRefused(w, err) {
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

// setPaddockBring sets what of mine comes into the paddock: turning on
// what wasn't takes a passkey check within moveCheck.
func (s *Server) setPaddockBring(w http.ResponseWriter, r *http.Request) {
	var req session.PaddockBringReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	req.Fresh = s.opt.NoAuth || verifiedWithin(r, moveCheck)
	v, err := s.m.SetPaddockBring(actor(r), r.PathValue("id"), req)
	if s.widenRefused(w, err) {
		return
	}
	if errors.Is(err, session.ErrPaddockChanged) {
		changedSince(w, err, v)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

// paddockMembersGitHub: how each member's GitHub connection fits a
// paddock, for its owner (the server knows a group's members).
func (s *Server) paddockMembersGitHub(w http.ResponseWriter, r *http.Request) {
	members := func(gid string) []string {
		g, _ := s.users.Group(gid)
		return slices.Collect(maps.Keys(g.Members))
	}
	v, err := s.m.PaddockMembersGitHub(actor(r), r.PathValue("id"), members)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) listPaddocks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.m.ClientPaddocks(actor(r).ID))
}

// createPaddock: hosts on its allowlist, or the whole internet, reach out
// of its Homes, so they take a passkey check within moveCheck, as widening
// what an existing one lets out does (session.ErrFreshWiden).
func (s *Server) createPaddock(w http.ResponseWriter, r *http.Request) {
	var req session.PaddockReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	req.Fresh = s.opt.NoAuth || verifiedWithin(r, moveCheck)
	pd, err := s.m.CreatePaddock(actor(r), req)
	if s.widenRefused(w, err) {
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, pd)
}

// patchPaddock: a change to its allowlist takes a passkey check (as it
// always did), and one that lets more out (a host added, the whole
// internet) one within moveCheck.
func (s *Server) patchPaddock(w http.ResponseWriter, r *http.Request) {
	var req session.PaddockReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if req.NetAllow != nil && !s.verified(w, r) {
		return
	}
	req.Fresh = s.opt.NoAuth || verifiedWithin(r, moveCheck)
	pd, err := s.m.PatchPaddock(actor(r), r.PathValue("id"), req)
	if s.widenRefused(w, err) {
		return
	}
	if errors.Is(err, session.ErrPaddockChanged) {
		changedSince(w, err, pd)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, pd)
}

// widenRefused asks for the passkey when err says the change needs a check
// within moveCheck.
func (s *Server) widenRefused(w http.ResponseWriter, err error) bool {
	if !errors.Is(err, session.ErrFreshWiden) {
		return false
	}
	s.reauthFor(w, "confirm it's you with your passkey: this lets more out of the paddock")
	return true
}

// deletePaddock deletes its Homes too (conversations and memory).
func (s *Server) deletePaddock(w http.ResponseWriter, r *http.Request) {
	if !s.verified(w, r) {
		return
	}
	if err := s.m.DeletePaddock(actor(r), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// paddockHome is the user's Home in the paddock, made on first use.
func (s *Server) paddockHome(w http.ResponseWriter, r *http.Request) {
	p, err := s.m.EnsureHomeIn(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, p)
}

// paddockMovePreview says what moving the project to the paddock ?to=
// ("" the default one) would take along, leave behind or be kept from.
func (s *Server) paddockMovePreview(w http.ResponseWriter, r *http.Request) {
	mv, err := s.m.PaddockMovePreview(actor(r), r.PathValue("id"), r.URL.Query().Get("to"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, mv)
}

// moveToPaddock moves the project, archiving or deleting the Home
// conversations the user chose of those that may have read it. It takes
// a passkey check within moveCheck.
func (s *Server) moveToPaddock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		To      string   `json:"to"`
		Archive []string `json:"archive"`
		Delete  []string `json:"delete"`
		// GitHubOwners: those the preview showed (githubOwners), the
		// only ones the paddock notes.
		GitHubOwners *[]string `json:"githubOwners"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if req.To != "" && req.GitHubOwners == nil {
		httpError(w, 400, errLookAgain)
		return
	}
	mr := session.MoveReq{Archive: req.Archive, Delete: req.Delete}
	if req.GitHubOwners != nil {
		mr.GitHubOwners = *req.GitHubOwners
	}
	if !s.opt.NoAuth && !verifiedWithin(r, moveCheck) {
		s.reauthFor(w, "confirm it's you with your passkey to move the project")
		return
	}
	mv, err := s.m.MoveToPaddock(actor(r), r.PathValue("id"), req.To, mr)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, mv)
}

// reauthFor answers as verified does without a recent check: the page
// asks for the passkey, then sends the request again.
func (s *Server) reauthFor(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": msg, "reauth": true})
}

// verifiedWithin is Verified, with a check at most d old.
func verifiedWithin(r *http.Request, d time.Duration) bool {
	if !Verified(r) {
		return false
	}
	if legacy, _ := r.Context().Value(legacyKey).(bool); legacy {
		return true
	}
	if c, _ := r.Context().Value(confirmedKey).(bool); c {
		return true
	}
	sess, _ := r.Context().Value(sessionKey).(auth.Session)
	return time.Since(time.UnixMilli(sess.VerifiedAt)) < d
}
