package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/session"
)

// moveCheck is how recent the passkey check must be to move a project to
// another paddock: the user confirms it's them for this move.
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
}

func (s *Server) listPaddocks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.m.ClientPaddocks(actor(r).ID))
}

// createPaddock: hosts on its allowlist reach out of its Homes, so they
// take a recent passkey check, as widening one does.
func (s *Server) createPaddock(w http.ResponseWriter, r *http.Request) {
	var req session.PaddockReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if req.NetAllow != nil && len(*req.NetAllow) > 0 && !s.verified(w, r) {
		return
	}
	pd, err := s.m.CreatePaddock(actor(r), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, pd)
}

func (s *Server) patchPaddock(w http.ResponseWriter, r *http.Request) {
	var req session.PaddockReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if req.NetAllow != nil && !s.verified(w, r) {
		return
	}
	pd, err := s.m.PatchPaddock(actor(r), r.PathValue("id"), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, pd)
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
// a passkey check made for it (moveCheck).
func (s *Server) moveToPaddock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		To      string   `json:"to"`
		Archive []string `json:"archive"`
		Delete  []string `json:"delete"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if !s.opt.NoAuth && !verifiedWithin(r, moveCheck) {
		s.reauth(w)
		return
	}
	mv, err := s.m.MoveToPaddock(actor(r), r.PathValue("id"), req.To, req.Archive, req.Delete)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, mv)
}

// reauth answers as verified does without a recent check: the page asks
// for the passkey, then sends the request again.
func (s *Server) reauth(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": "confirm it's you with your passkey to move the project", "reauth": true})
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
