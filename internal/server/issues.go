package server

import (
	"net/http"

	"github.com/tattsun/collie/internal/session"
)

// Issues and epics: whoever sees a project sees and works on its issues;
// epics belong to a user or a group (session/issues.go).
func (s *Server) issueRoutes() {
	mx := s.mux
	mx.HandleFunc("GET /api/issues", s.listIssues)
	mx.HandleFunc("POST /api/issues", s.createIssue)
	mx.HandleFunc("PATCH /api/issues/{id}", s.patchIssue)
	mx.HandleFunc("DELETE /api/issues/{id}", s.deleteIssue)
	mx.HandleFunc("GET /api/epics", s.listEpics)
	mx.HandleFunc("POST /api/epics", s.createEpic)
	mx.HandleFunc("PATCH /api/epics/{id}", s.patchEpic)
	mx.HandleFunc("DELETE /api/epics/{id}", s.deleteEpic)
}

func (s *Server) listIssues(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.m.ClientIssues(actor(r).ID))
}

func (s *Server) createIssue(w http.ResponseWriter, r *http.Request) {
	var req session.IssueReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	x, err := s.m.CreateIssue(actor(r), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, x)
}

func (s *Server) patchIssue(w http.ResponseWriter, r *http.Request) {
	var req session.IssueReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	x, err := s.m.PatchIssue(actor(r), r.PathValue("id"), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, x)
}

func (s *Server) deleteIssue(w http.ResponseWriter, r *http.Request) {
	if err := s.m.DeleteIssue(actor(r), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) listEpics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.m.ClientEpics(actor(r).ID))
}

func (s *Server) createEpic(w http.ResponseWriter, r *http.Request) {
	var req session.EpicReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	e, err := s.m.CreateEpic(actor(r), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, e)
}

func (s *Server) patchEpic(w http.ResponseWriter, r *http.Request) {
	var req session.EpicReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	e, err := s.m.PatchEpic(actor(r), r.PathValue("id"), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, e)
}

func (s *Server) deleteEpic(w http.ResponseWriter, r *http.Request) {
	if err := s.m.DeleteEpic(actor(r), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}
