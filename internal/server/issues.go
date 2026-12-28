package server

import (
	"errors"
	"net/http"

	"github.com/tattsun/collie/internal/session"
)

// Issues and epics: whoever sees a project sees and works on its issues;
// epics belong to a user or a group (session/issues.go).
func (s *Server) issueRoutes() {
	mx := s.mux
	mx.HandleFunc("GET /api/issues", s.listIssues)
	mx.HandleFunc("GET /api/issues/{id}", s.getIssue)
	mx.HandleFunc("POST /api/issues", s.createIssue)
	mx.HandleFunc("PATCH /api/issues/{id}", s.patchIssue)
	mx.HandleFunc("DELETE /api/issues/{id}", s.deleteIssue)
	// Not under /api/projects/{id}: a project run on another server has
	// its issues (and their key) kept here.
	mx.HandleFunc("GET /api/issue-keys/{project}", s.getIssueKey)
	mx.HandleFunc("PUT /api/issue-keys/{project}", s.putIssueKey)
	mx.HandleFunc("GET /api/epics", s.listEpics)
	mx.HandleFunc("POST /api/epics", s.createEpic)
	mx.HandleFunc("PATCH /api/epics/{id}", s.patchEpic)
	mx.HandleFunc("DELETE /api/epics/{id}", s.deleteEpic)
}

func (s *Server) listIssues(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.m.ClientIssues(actor(r).ID))
}

// briefIssues: the page asks for its state with the issues in brief
// (session.BriefIssue). One from before that doesn't, and gets them whole.
func briefIssues(r *http.Request) bool {
	return r.URL.Query().Get("issues") == "brief"
}

func (s *Server) getIssue(w http.ResponseWriter, r *http.Request) {
	x, err := s.m.IssueFor(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeZipJSON(w, r, x)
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

func (s *Server) getIssueKey(w http.ResponseWriter, r *http.Request) {
	k, err := s.m.IssueKeyOf(actor(r).ID, r.PathValue("project"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]string{"key": k})
}

func (s *Server) putIssueKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
		// Was: the key as the page had it.
		Was string `json:"was"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	k, err := s.m.SetIssueKey(actor(r), r.PathValue("project"), req.Key, req.Was)
	if errors.Is(err, session.ErrProjectChanged) {
		changedSince(w, err, map[string]string{"key": k})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]string{"key": k})
}

// listEpics lists the epics the user sees; ?project= only those whose
// projects include it: linked to it, or with issues in it.
func (s *Server) listEpics(w http.ResponseWriter, r *http.Request) {
	if pid := r.URL.Query().Get("project"); pid != "" {
		writeJSON(w, s.m.EpicsOfProject(actor(r).ID, pid))
		return
	}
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
