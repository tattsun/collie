package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/term"
)

func agentModes() any   { return agent.Modes }
func agentEfforts() any { return agent.Efforts }

func (s *Server) apiRoutes() {
	mx := s.mux
	mx.HandleFunc("POST /api/projects", s.createProject)
	mx.HandleFunc("DELETE /api/projects/{id}", s.deleteProject)
	mx.HandleFunc("PATCH /api/projects/{id}", s.patchProject)
	mx.HandleFunc("POST /api/projects/{id}/stop", s.stopProject)
	mx.HandleFunc("POST /api/projects/{id}/restart", s.restartProject)
	mx.HandleFunc("POST /api/projects/{id}/clone", s.cloneProject)
	mx.HandleFunc("GET /api/projects/{id}/container", s.projectContainer)
	mx.HandleFunc("GET /api/projects/{id}/runtime", s.projectRuntime)
	mx.HandleFunc("GET /api/projects/{id}/opencode/models", s.openCodeModels)
	mx.HandleFunc("GET /api/opencode/providers", s.openCodeProviders)
	mx.HandleFunc("GET /api/projects/{id}/env", s.getProjectEnv)
	mx.HandleFunc("PUT /api/projects/{id}/env", s.putProjectEnv)
	mx.HandleFunc("GET /api/projects/{id}/network", s.projectNetwork)
	mx.HandleFunc("GET /api/projects/{id}/old-memory", s.getOldMemory)
	mx.HandleFunc("DELETE /api/projects/{id}/old-memory", s.emptyOldMemory)
	mx.HandleFunc("GET /api/projects/{id}/changes", s.projectChanges)
	mx.HandleFunc("GET /api/dirs", s.dirs)

	mx.HandleFunc("POST /api/sessions", s.createSession)
	mx.HandleFunc("GET /api/sessions/finished", s.finishedSessions)
	mx.HandleFunc("POST /api/sessions/archive", s.archiveSessions)
	mx.HandleFunc("GET /api/sessions/archived-worktrees", s.archivedWorktrees)
	mx.HandleFunc("POST /api/sessions/remove-worktrees", s.removeWorktrees)
	mx.HandleFunc("PATCH /api/sessions/{id}", s.patchSession)
	mx.HandleFunc("DELETE /api/sessions/{id}", s.deleteSession)
	mx.HandleFunc("POST /api/sessions/{id}/continue", s.continueSession)
	mx.HandleFunc("POST /api/sessions/{id}/messages", s.sendMessage)
	mx.HandleFunc("POST /api/sessions/{id}/interrupt", s.interrupt)
	mx.HandleFunc("POST /api/sessions/{id}/stop", s.stop)
	mx.HandleFunc("POST /api/sessions/{id}/auto-continue", s.autoContinue)
	mx.HandleFunc("DELETE /api/sessions/{id}/auto-continue", s.cancelAutoContinue)
	mx.HandleFunc("POST /api/sessions/{id}/tasks/{task}/stop", s.stopTask)
	mx.HandleFunc("GET /api/sessions/{id}/tasks/{task}/output", s.taskOutput)
	mx.HandleFunc("POST /api/sessions/{id}/mcp/signin", s.mcpSignIn)
	mx.HandleFunc("POST /api/sessions/{id}/mcp/paste", s.mcpPaste)
	mx.HandleFunc("POST /api/sessions/{id}/mcp/reconnect", s.mcpReconnect)
	mx.HandleFunc("GET /api/sessions/{id}/mcp/off", s.mcpOffable)
	mx.HandleFunc("POST /api/sessions/{id}/mcp/off", s.mcpTurnOff)
	mx.HandleFunc("POST /api/mcp/return", s.mcpReturn)
	mx.HandleFunc("DELETE /api/sessions/{id}/watching/{sid}", s.unwatch)
	mx.HandleFunc("GET /api/sessions/{id}/asks/{ask}", s.askAsWritten)
	mx.HandleFunc("POST /api/sessions/{id}/asks/{ask}", s.reply)
	mx.HandleFunc("POST /api/sessions/{id}/asks/{ask}/revoke", s.revokeHomeAnswer)
	mx.HandleFunc("POST /api/sessions/{id}/done-asks/{item}", s.answerDoneAsk)
	mx.HandleFunc("GET /api/sessions/{id}/items", s.items)
	mx.HandleFunc("GET /api/sessions/{id}/changes", s.sessionChanges)
	mx.HandleFunc("POST /api/sessions/{id}/checks", s.startCheck)
	mx.HandleFunc("POST /api/sessions/{id}/checks/{cid}/stop", s.stopCheck)
	mx.HandleFunc("POST /api/sessions/{id}/pr/send-failed", s.sendFailedChecks)
	mx.HandleFunc("GET /api/sessions/{id}/checks/{cid}/log", s.checkLog)
	mx.HandleFunc("GET /api/sessions/{id}/worktree-status", s.worktreeStatus)
	mx.HandleFunc("POST /api/sessions/{id}/worktree", s.restoreWorktree)
	mx.HandleFunc("GET /api/sessions/{id}/comments", s.listComments)
	mx.HandleFunc("POST /api/sessions/{id}/comments", s.addComment)
	mx.HandleFunc("PATCH /api/sessions/{id}/comments/{cid}", s.editComment)
	mx.HandleFunc("DELETE /api/sessions/{id}/comments/{cid}", s.deleteComment)
	mx.HandleFunc("POST /api/sessions/{id}/threads/{tid}/resolve", s.resolveThread)
	mx.HandleFunc("POST /api/sessions/{id}/reactions", s.react)
	mx.HandleFunc("PATCH /api/me/session-prefs", s.patchSessionPrefs)
	mx.HandleFunc("POST /api/me/bedtime/skip", s.skipBedtime)
	mx.HandleFunc("GET /api/me/home-answers", s.getHomeAnswers)
	mx.HandleFunc("PUT /api/me/home-answers", s.putHomeAnswers)
	mx.HandleFunc("POST /api/me/home-answers", s.addHomeAnswer)
	mx.HandleFunc("PUT /api/me/home-answers/{id}", s.changeHomeAnswer)
	mx.HandleFunc("DELETE /api/me/home-answers/{id}", s.deleteHomeAnswer)

	mx.HandleFunc("POST /api/uploads", s.upload)
	mx.HandleFunc("GET /api/uploads/{name}", s.getUpload)
	mx.HandleFunc("POST /api/files", s.uploadFile)
	mx.HandleFunc("GET /api/files/{id}", s.getFile)

	mx.HandleFunc("GET /api/terms", s.listTerms)
	mx.HandleFunc("POST /api/terms", s.createTerm)
	mx.HandleFunc("DELETE /api/terms/{id}", s.deleteTerm)
	mx.HandleFunc("GET /api/terms/{id}/ws", s.termWS)
}

func ok(w http.ResponseWriter) { writeJSON(w, map[string]any{"ok": true}) }

// changedSince answers that what the user changed isn't any more what they
// changed it from, with what it is now: the page shows that and asks.
func changedSince(w http.ResponseWriter, err error, now any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "now": now})
}

// ---- the signed-in user's preferences for new sessions ----

func (s *Server) patchSessionPrefs(w http.ResponseWriter, r *http.Request) {
	var req session.SessionPrefsPatch
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	// The instructions reach every agent the user starts, schedules' too,
	// and would keep doing so after a stolen session is signed out: like My
	// environment, changing them takes a recent passkey check.
	uid := current(r).ID
	instructions := req.Instructions != nil && session.InstructionsText(*req.Instructions) != s.m.SessionPrefs(uid).Instructions
	if instructions && !s.verified(w, r) {
		return
	}
	before := s.m.SessionPrefs(uid).Bedtime
	p, err := s.m.PatchSessionPrefs(uid, req)
	if errors.Is(err, session.ErrInstructionsChanged) {
		changedSince(w, err, s.m.SessionPrefs(uid))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	if instructions {
		s.record(r, audit.Entry{Action: audit.InstructionsPersonal, Scope: audit.ScopePersonal, Detail: map[string]any{"cleared": p.Instructions == ""}})
	}
	// Bedtime holds every push, those about the account's security too
	// (until it ends): the activity shows who changed it.
	if b := p.Bedtime; b != nil && (before == nil || b.On != before.On || b.Start != before.Start || b.End != before.End) {
		s.record(r, audit.Entry{Action: audit.Bedtime, Scope: audit.ScopePersonal, Detail: map[string]any{"on": b.On, "start": b.Start, "end": b.End}})
	}
	if req.Avatar != nil {
		// others' rooms draw this user's agents with it
		s.m.Hub().Broadcast(map[string]any{"t": "users", "users": s.directory()})
	}
	writeJSON(w, p)
}

// ---- projects ----

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var req session.CreateProjectReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	// Registering a server folder or running agents on the host reaches
	// beyond any container (on a server without podman, that is where a
	// project without a runtime runs).
	if a := actor(r); a.Admin && (req.Kind == "existing" || s.m.RuntimeFor(a, req) == "host") && !s.verified(w, r) {
		return
	}
	// A GitHub connection chosen for a project made in a paddock widens
	// what leaves it, as choosing one there later does.
	if req.Paddock != "" && req.GitHub != "" && req.GitHub != github.None && !s.freshlyVerified(w, r) {
		return
	}
	// So does cloning into one from a host its allowlist hasn't.
	req.Fresh = s.opt.NoAuth || verifiedWithin(r, moveCheck)
	p, err := s.m.CreateProject(actor(r), req)
	if s.widenRefused(w, err) {
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, p)
}

// cloneProject clones a project whose clone failed again.
func (s *Server) cloneProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"` // "" = the one it was cloned from
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	// A host-run project's clone runs on the server, with its credentials,
	// as making the project did.
	a := actor(r)
	if a.Admin && s.m.HostProject(a, r.PathValue("id")) && !s.verified(w, r) {
		return
	}
	p, err := s.m.RetryClone(a, r.PathValue("id"), req.URL)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, p)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	if err := s.m.DeleteProject(actor(r), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) patchProject(w http.ResponseWriter, r *http.Request) {
	var req session.PatchProjectReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if req.Runtime != nil && *req.Runtime == "host" && actor(r).Admin && !s.verified(w, r) {
		return
	}
	// Containers inside reach more of the kernel: turning them on needs
	// the passkey too (saving a project that has them already doesn't).
	if req.Nested != nil && *req.Nested && actor(r).Admin {
		if p, ok := s.m.Store().Project(r.PathValue("id")); ok && !p.Nested && !s.verified(w, r) {
			return
		}
	}
	// So does a GPU: agents reach its kernel driver.
	if req.GPU != nil && *req.GPU != "" && actor(r).Admin {
		if p, ok := s.m.Store().Project(r.PathValue("id")); ok && p.GPU != *req.GPU && !s.verified(w, r) {
			return
		}
	}
	// Letting more out of a project in a paddock (the whole internet, a
	// host its allowlist hadn't) takes a check made for it, as widening
	// the paddock does (session.ErrFreshWiden).
	req.Fresh = s.opt.NoAuth || verifiedWithin(r, moveCheck)
	p, err := s.m.PatchProject(actor(r), r.PathValue("id"), req)
	if s.widenRefused(w, err) {
		return
	}
	if errors.Is(err, session.ErrProjectChanged) {
		changedSince(w, err, p)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, p)
}

// stopProject stops all agents and shells of a project (only one member's,
// with user); with kill, its containers are killed immediately (emergency
// stop).
func (s *Server) stopProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kill bool   `json:"kill"`
		User string `json:"user"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	id := r.PathValue("id")
	if err := s.m.StopProject(actor(r), id, req.User, req.Kill); err != nil {
		fail(w, err)
		return
	}
	for _, t := range s.terms.List() {
		if t.Project == id && (req.User == "" || t.User == req.User) {
			if tt, ok := s.terms.Get(t.ID); ok {
				tt.Close()
			}
		}
	}
	ok(w)
}

// restartProject restarts the project's containers that wait to apply new
// settings or a new image (only one member's, with user).
func (s *Server) restartProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		User string `json:"user"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	users, err := s.m.RestartContainers(actor(r), r.PathValue("id"), req.User)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"restarted": len(users)})
}

// projectContainer reports the project's containers (all members') usage.
// projectRuntime is how the containers and agents of the server running
// the project stand: what the state says of this server's (sandbox,
// agents). The project's settings and its new sessions go by it, so a
// project shown from another server (see session.Remote), whose requests
// that server answers, goes by that server's.
func (s *Server) projectRuntime(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	p, found := s.m.Store().Project(r.PathValue("id"))
	if !found || !s.m.ProjectVisible(a.ID, p) {
		fail(w, session.ErrNotFound)
		return
	}
	writeJSON(w, map[string]any{"sandbox": s.sandboxStatus(a.Admin), "agents": s.m.AgentsAvailable()})
}

func (s *Server) projectContainer(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	p, found := s.m.Store().Project(r.PathValue("id"))
	if !found || !s.m.ProjectVisible(a.ID, p) {
		fail(w, session.ErrNotFound)
		return
	}
	sb := s.m.Sandbox()
	if sb == nil {
		writeJSON(w, []any{})
		return
	}
	list := sb.Inspect(p.ID, "")
	res := []map[string]any{}
	for _, c := range list {
		u, _ := s.users.User(c.UserID)
		b, _ := json.Marshal(c)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		m["userName"] = u.DisplayName
		m["mine"] = c.UserID == a.ID
		res = append(res, m)
	}
	writeJSON(w, res)
}

// getProjectEnv: every member sees the names of the project's secrets
// their agents get; whoever manages it, the values.
func (s *Server) getProjectEnv(w http.ResponseWriter, r *http.Request) {
	env, err := s.m.ProjectEnv(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	// ?names=1: only what they are called, for a page that says how many
	// there are.
	if r.URL.Query().Get("names") == "1" {
		env.Env = ""
	}
	writeJSON(w, env)
}

// putProjectEnv: the secrets reach every member's agents, so changing them
// takes a recent passkey check.
func (s *Server) putProjectEnv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Env string `json:"env"`
		// Was: the secrets as the page had them.
		Was *string `json:"was"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if !s.verified(w, r) {
		return
	}
	err := s.m.SetProjectEnv(actor(r), r.PathValue("id"), req.Env, req.Was)
	if errors.Is(err, session.ErrProjectChanged) {
		now, _ := s.m.ProjectEnv(actor(r), r.PathValue("id"))
		changedSince(w, err, now)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	s.pushClaudeMissing() // its members': everyone connected, for simplicity
	ok(w)
}

// getOldMemory: what a group project's members shared as Claude's memory
// before each got their own, for those who manage the project.
func (s *Server) getOldMemory(w http.ResponseWriter, r *http.Request) {
	mem, err := s.m.OldMemory(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, mem)
}

func (s *Server) emptyOldMemory(w http.ResponseWriter, r *http.Request) {
	if err := s.m.EmptyOldMemory(actor(r), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// projectNetwork lists the destinations the project's containers asked for
// recently (allowed or blocked).
func (s *Server) projectNetwork(w http.ResponseWriter, r *http.Request) {
	recent, err := s.m.NetworkLog(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"recent": recent})
}

func (s *Server) projectChanges(w http.ResponseWriter, r *http.Request) {
	ch, err := s.m.ProjectChanges(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeZipJSON(w, r, ch)
}

func (s *Server) dirs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"root": s.m.Config().ProjectRoot, "dirs": s.m.SuggestDirs(actor(r))})
}

// ---- sessions ----

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var req session.CreateSessionReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	sess, err := s.m.CreateSession(actor(r), req)
	if err != nil && sess.ID == "" {
		fail(w, err)
		return
	}
	writeJSON(w, s.m.ForUser(sess, actor(r).ID))
}

// continueSession starts a session of the user's own that continues
// someone else's (which is view-only for them).
func (s *Server) continueSession(w http.ResponseWriter, r *http.Request) {
	var req session.ContinueReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	sess, err := s.m.ContinueSession(actor(r), r.PathValue("id"), req)
	if err != nil && sess.ID == "" {
		fail(w, err)
		return
	}
	writeJSON(w, sess)
}

func (s *Server) patchSession(w http.ResponseWriter, r *http.Request) {
	var req session.PatchSessionReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	sess, err := s.m.Patch(actor(r), r.PathValue("id"), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, s.m.ForUser(sess, actor(r).ID))
}

// finishedSessions says which of the user's sessions are finished (see
// session.FinishedSessions), in one project with ?project=.
func (s *Server) finishedSessions(w http.ResponseWriter, r *http.Request) {
	rep, err := s.m.FinishedSessions(actor(r), r.URL.Query().Get("project"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, rep)
}

// archiveSessions archives (or brings back) several of the user's
// sessions at once.
func (s *Server) archiveSessions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs      []string `json:"ids"`
		Archived *bool    `json:"archived"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	res, err := s.m.ArchiveSessions(actor(r), req.IDs, req.Archived == nil || *req.Archived)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	writeJSON(w, res)
}

// archivedWorktrees lists the user's archived sessions whose worktree is
// still there, with their size and whether they can be removed (one
// session with ?session=, some with ?ids=a,b, one project's with
// ?project=). ?check=1 starts a container that isn't running to look.
func (s *Server) archivedWorktrees(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wq := session.WorktreesQuery{Session: q.Get("session"), Project: q.Get("project"), Check: q.Get("check") == "1"}
	if ids := q.Get("ids"); ids != "" {
		wq.IDs = strings.Split(ids, ",")
	}
	rep, err := s.m.ArchivedWorktreesOf(actor(r), wq)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, rep)
}

// removeWorktrees removes the worktree folders of some of the user's
// archived sessions, keeping their branches and conversations.
func (s *Server) removeWorktrees(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	res, err := s.m.RemoveWorktrees(actor(r), req.IDs)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	writeJSON(w, res)
}

// restoreWorktree makes a session's removed worktree again from its branch.
func (s *Server) restoreWorktree(w http.ResponseWriter, r *http.Request) {
	sess, err := s.m.RestoreWorktree(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, s.m.ForUser(sess, actor(r).ID))
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	rm := r.URL.Query().Get("worktree") != "keep"
	if err := s.m.DeleteSession(actor(r), r.PathValue("id"), rm); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) sendMessage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text   string   `json:"text"`
		Images []string `json:"images"`
		Files  []string `json:"files"`
		// Quotes are comments of the session quoted before the text.
		Quotes []string `json:"quotes"`
		// Replies are the agent's messages, or passages of them, it answers.
		Replies []session.ReplyReq `json:"replies"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if err := s.m.SendQuoting(actor(r), r.PathValue("id"), req.Text, req.Images, req.Files, session.Quoting{Comments: req.Quotes, Replies: req.Replies}); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// ---- comments (see session/comments.go) ----

func (s *Server) listComments(w http.ResponseWriter, r *http.Request) {
	threads, err := s.m.Threads(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"threads": threads})
}

func (s *Server) addComment(w http.ResponseWriter, r *http.Request) {
	var req session.CommentReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	t, err := s.m.AddComment(actor(r), r.PathValue("id"), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, t)
}

func (s *Server) editComment(w http.ResponseWriter, r *http.Request) {
	var req session.CommentReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	t, err := s.m.EditComment(actor(r), r.PathValue("id"), r.PathValue("cid"), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, t)
}

func (s *Server) deleteComment(w http.ResponseWriter, r *http.Request) {
	if err := s.m.DeleteComment(actor(r), r.PathValue("id"), r.PathValue("cid")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) resolveThread(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Resolved bool `json:"resolved"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	t, err := s.m.ResolveThread(actor(r), r.PathValue("id"), r.PathValue("tid"), req.Resolved)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, t)
}

func (s *Server) react(w http.ResponseWriter, r *http.Request) {
	var req session.ReactReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	res, err := s.m.React(actor(r), r.PathValue("id"), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, res)
}

func (s *Server) interrupt(w http.ResponseWriter, r *http.Request) {
	if err := s.m.Interrupt(actor(r), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// autoContinue has Collie go on by itself with a session that hit its
// plan's usage limit, once that resets; cancelAutoContinue takes it back.
func (s *Server) autoContinue(w http.ResponseWriter, r *http.Request) {
	s.replySession(w, r, s.m.AutoContinue)
}

func (s *Server) cancelAutoContinue(w http.ResponseWriter, r *http.Request) {
	s.replySession(w, r, s.m.CancelAutoContinue)
}

func (s *Server) replySession(w http.ResponseWriter, r *http.Request, f func(session.Actor, string) (model.Session, error)) {
	sess, err := f(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, s.m.ForUser(sess, actor(r).ID))
}

func (s *Server) stopTask(w http.ResponseWriter, r *http.Request) {
	if err := s.m.StopTask(actor(r), r.PathValue("id"), r.PathValue("task")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) taskOutput(w http.ResponseWriter, r *http.Request) {
	out, err := s.m.TaskOutput(actor(r), r.PathValue("id"), r.PathValue("task"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, out)
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	if err := s.m.Stop(actor(r), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// unwatch stops a Home conversation from being told about a session.
func (s *Server) unwatch(w http.ResponseWriter, r *http.Request) {
	if err := s.m.Unwatch(actor(r), r.PathValue("id"), r.PathValue("sid")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// askAsWritten gives a session's owner a request that waits for them without
// masking (see session.AskAsWritten).
func (s *Server) askAsWritten(w http.ResponseWriter, r *http.Request) {
	ask, err := s.m.AskAsWritten(actor(r), r.PathValue("id"), r.PathValue("ask"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, ask)
}

func (s *Server) reply(w http.ResponseWriter, r *http.Request) {
	var req agent.Reply
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if err := s.m.Reply(actor(r), r.PathValue("id"), r.PathValue("ask"), req); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// revokeHomeAnswer takes back the answer the user's Home agent gave to a
// question, answering it again (see session.RevokeHomeAnswer).
func (s *Server) revokeHomeAnswer(w http.ResponseWriter, r *http.Request) {
	var req session.RevokeReq
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if err := s.m.RevokeHomeAnswer(actor(r), r.PathValue("id"), r.PathValue("ask"), req); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// answerDoneAsk answers the user's Home agent's request to mark issues
// Done (see session.AnswerDoneAsk): only the user, from Collie.
func (s *Server) answerDoneAsk(w http.ResponseWriter, r *http.Request) {
	var req session.DoneAskReply
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	da, err := s.m.AnswerDoneAsk(actor(r), r.PathValue("id"), r.PathValue("item"), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, da)
}

// ---- which questions the user's Home agent may answer for them ----

func (s *Server) getHomeAnswers(w http.ResponseWriter, r *http.Request) {
	uid := current(r).ID
	out := map[string]any{"rules": s.m.AnswerRules(uid)}
	if off := s.m.HomeAnswersOff(uid); off != "" {
		out["off"] = off
	}
	writeJSON(w, out)
}

// putHomeAnswers saves the user's rules. Their Home agent answers for
// them by these, and a stolen sign-in could widen them to steer the
// user's sessions through it: adding or widening a rule takes a recent
// passkey check, like the instructions for all sessions. Deleting or
// narrowing one doesn't.
func (s *Server) putHomeAnswers(w http.ResponseWriter, r *http.Request) {
	var req struct {
		// Paddock: the rules of that paddock's Home ("" the default one).
		Paddock string                 `json:"paddock"`
		Rules   []session.AnswerRuleIn `json:"rules"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	saved, err := s.m.SetAnswerRules(current(r).ID, req.Paddock, req.Rules, s.opt.NoAuth || Verified(r))
	s.savedAnswerRules(w, r, saved, err)
}

// The same for one rule: what the page doesn't know of the others stays.

func (s *Server) addHomeAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paddock string `json:"paddock"`
		session.AnswerRuleIn
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	saved, err := s.m.AddAnswerRule(current(r).ID, req.Paddock, req.AnswerRuleIn, s.opt.NoAuth || Verified(r))
	s.savedAnswerRules(w, r, saved, err)
}

func (s *Server) changeHomeAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		session.AnswerRuleIn
		// Was: the rule as the page had it.
		Was session.AnswerRuleIn `json:"was"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	req.ID = r.PathValue("id")
	saved, err := s.m.ChangeAnswerRule(current(r).ID, req.AnswerRuleIn, req.Was, s.opt.NoAuth || Verified(r))
	s.savedAnswerRules(w, r, saved, err)
}

func (s *Server) deleteHomeAnswer(w http.ResponseWriter, r *http.Request) {
	saved, err := s.m.DeleteAnswerRule(current(r).ID, r.PathValue("id"))
	s.savedAnswerRules(w, r, saved, err)
}

// savedAnswerRules answers with all of the user's rules as they are now,
// and what to warn of.
func (s *Server) savedAnswerRules(w http.ResponseWriter, r *http.Request, saved session.AnswerRules, err error) {
	if errors.Is(err, session.ErrRulesNeedCheck) {
		s.verified(w, r) // answers 403 with "reauth"
		return
	}
	if errors.Is(err, session.ErrRuleChanged) {
		changedSince(w, err, s.m.AnswerRules(current(r).ID))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	if saved.Added+saved.Changed+saved.Removed > 0 {
		e := audit.Entry{Action: audit.HomeRules, Scope: audit.ScopePersonal,
			Detail: map[string]any{"added": saved.Added, "changed": saved.Changed, "removed": saved.Removed, "widened": saved.Widened}}
		if saved.Paddock != "" {
			e.Detail["paddock"] = saved.Paddock
		}
		s.record(r, e)
	}
	saved.Rules = s.m.AnswerRules(current(r).ID)
	writeJSON(w, saved)
}

func (s *Server) items(w http.ResponseWriter, r *http.Request) {
	before, _ := strconv.Atoi(r.URL.Query().Get("before"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 300
	}
	items, start, err := s.m.Items(actor(r), r.PathValue("id"), before, limit)
	if err != nil {
		fail(w, err)
		return
	}
	writeZipJSON(w, r, map[string]any{"items": items, "start": start})
}

func (s *Server) sessionChanges(w http.ResponseWriter, r *http.Request) {
	ch, err := s.m.Changes(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeZipJSON(w, r, ch)
}

// startCheck runs the project's check command on the session's committed
// work (session/checks.go); the session's record follows how it goes.
func (s *Server) startCheck(w http.ResponseWriter, r *http.Request) {
	c, err := s.m.StartCheck(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, c)
}

// sendFailedChecks sends the failed checks of the session's pull request to
// its agent (session/pulls.go).
func (s *Server) sendFailedChecks(w http.ResponseWriter, r *http.Request) {
	if err := s.m.SendFailedChecks(r.Context(), actor(r), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) stopCheck(w http.ResponseWriter, r *http.Request) {
	if err := s.m.StopCheck(actor(r), r.PathValue("id"), r.PathValue("cid")); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// checkLog is the end of what a check printed, or, with ?download=1, all
// its log keeps, as a text file.
func (s *Server) checkLog(w http.ResponseWriter, r *http.Request) {
	sid, cid := r.PathValue("id"), r.PathValue("cid")
	if r.URL.Query().Get("download") == "" {
		out, err := s.m.CheckLog(actor(r), sid, cid)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, out)
		return
	}
	text, err := s.m.CheckLogFile(actor(r), sid, cid)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="check-`+cid+`.log"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = io.WriteString(w, text)
}

// worktreeStatus says what deleting the session would lose (asked before
// deleting).
func (s *Server) worktreeStatus(w http.ResponseWriter, r *http.Request) {
	st, err := s.m.WorktreeStatus(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	if !st.Worktree {
		writeJSON(w, map[string]any{"worktree": false})
		return
	}
	writeJSON(w, st)
}

// ---- uploads ----

// Uploads and attached files are fetched by their random names, but only
// by those who may see them: in a session they can see (shared sessions'
// members), or, until it is sent, the one who uploaded it. Anyone else
// gets 404, as if it didn't exist.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 25<<20)
	f, _, err := r.FormFile("file")
	if err != nil {
		httpError(w, 400, "missing file")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	name, err := s.m.SaveUploadBy(current(r).ID, data)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	writeJSON(w, map[string]any{"id": name, "url": "/api/uploads/" + name})
}

// Agents' HTML pages and SVG images are never served as documents of
// Collie's origin, where a script in them could act as the user. The CSP
// sandbox gives them an opaque origin even when opened directly (no
// cookies, storage or same-origin requests; the API refuses null and
// cross-site origins), and forbids forms, popups, dialogs and navigating
// the app. Nothing is loaded from the network or from other URLs, so
// nothing leaks out either. Scripts stay off unless the viewer asks for
// them (?js=1, HTML only) in Collie's own viewer frame; they then run
// inline-only, still sandboxed and offline (where the browser supports
// blocking WebRTC). Opened as a page of its own, a document could navigate
// itself away with what it read, so there scripts never run.
const (
	sandboxCSP = "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:; font-src data:; " +
		"base-uri 'none'; form-action 'none'; frame-ancestors 'self'; webrtc 'block'"
	sandboxScriptCSP = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval'; style-src 'unsafe-inline'; " +
		"img-src data: blob:; media-src data: blob:; font-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'; webrtc 'block'"
)

func (s *Server) getUpload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	p, ok := s.m.UploadPath(name)
	if !ok || !s.m.UploadVisible(current(r).ID, name) {
		httpError(w, 404, "not found")
		return
	}
	h := w.Header()
	h.Set("Content-Type", session.UploadType(name))
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if session.UploadActive(name) {
		csp := sandboxCSP
		if r.URL.Query().Get("js") == "1" && strings.HasSuffix(name, ".html") && r.Header.Get("Sec-Fetch-Dest") == "iframe" {
			csp = sandboxScriptCSP
		}
		h.Set("Content-Security-Policy", csp)
		h.Set("Referrer-Policy", "no-referrer")
		h.Add("Vary", "Sec-Fetch-Dest")
	}
	http.ServeFile(w, r, p)
}

// Attached files are any other file a user attaches to a message. Like
// uploads, only those who may see them fetch them. They are only ever
// downloaded, never shown as a page of Collie's origin.
func (s *Server) uploadFile(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, session.MaxFile+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		httpError(w, 400, "missing file")
		return
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				httpError(w, 413, session.ErrFileTooBig.Error())
			} else {
				httpError(w, 400, "missing file")
			}
			return
		}
		if part.FormName() != "file" {
			part.Close()
			continue
		}
		f, err := s.m.SaveFileBy(current(r).ID, part.FileName(), part)
		part.Close()
		var tooBig *http.MaxBytesError
		switch {
		case errors.Is(err, session.ErrFileTooBig), errors.As(err, &tooBig):
			httpError(w, 413, session.ErrFileTooBig.Error())
		case err != nil:
			httpError(w, 500, err.Error())
		default:
			writeJSON(w, f)
		}
		return
	}
}

func (s *Server) getFile(w http.ResponseWriter, r *http.Request) {
	p, f, ok := s.m.AttachedFile(r.PathValue("id"))
	if !ok || !s.m.FileVisible(current(r).ID, f.ID) {
		httpError(w, 404, "not found")
		return
	}
	fh, err := os.Open(p)
	if err != nil {
		httpError(w, 404, "not found")
		return
	}
	defer fh.Close()
	fi, err := fh.Stat()
	if err != nil {
		httpError(w, 500, err.Error())
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	disp := mime.FormatMediaType("attachment", map[string]string{"filename": f.Name})
	if disp == "" {
		disp = "attachment"
	}
	h.Set("Content-Disposition", disp)
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	http.ServeContent(w, r, "", fi.ModTime(), fh)
}

// ---- terminals (each visible only to the user who opened it) ----

func (s *Server) listTerms(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.termsFor(current(r).ID))
}

func (s *Server) createTerm(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProjectID string `json:"projectId"`
		SessionID string `json:"sessionId"`
		Cols      int    `json:"cols"`
		Rows      int    `json:"rows"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	a := actor(r)
	sp := term.Spec{Cols: req.Cols, Rows: req.Rows, User: a.ID}
	projectID := req.ProjectID
	if req.SessionID != "" {
		sess, found := s.m.Store().Session(req.SessionID)
		if !found || !s.m.SessionVisible(a.ID, sess) {
			fail(w, session.ErrNotFound)
			return
		}
		// A session's terminal works in its folder, as its agent does:
		// other people's sessions are view-only.
		if sess.Owner != a.ID {
			fail(w, session.ErrViewOnly)
			return
		}
		if sess.Worktree && sess.WorktreeRemoved {
			httpError(w, 409, session.ErrWorktreeRemoved.Error())
			return
		}
		sp.Cwd, sp.Title, sp.Owner = sess.Cwd, sess.Title, sess.ID
		projectID = sess.ProjectID
	}
	p, found := s.m.Store().Project(projectID)
	if !found || !s.m.ProjectVisible(a.ID, p) {
		fail(w, session.ErrNotFound)
		return
	}
	if req.SessionID == "" {
		sp.Cwd, sp.Title, sp.Owner = p.Path, p.Name, p.ID
	}
	sp.Project = p.ID
	if p.Isolated() {
		// The shell runs inside the user's container for the project.
		if err := s.m.EnsureContainer(p, a.ID); err != nil {
			httpError(w, 409, err.Error())
			return
		}
		s.m.SyncPluginsAsync(p, a.ID, sp.Cwd)
		s.m.SyncOpenCodeAsync(p, a.ID, nil)
		sp.Argv, sp.Kill = s.m.Sandbox().Exec(p.ID, a.ID, sp.Cwd, "term-"+sp.ID(), true, nil, []string{"bash", "-l"})
	} else if !a.Admin {
		httpError(w, 403, "only admins can open shells on the server itself")
		return
	} else if s.m.PaddockHostRun(p) {
		httpError(w, 409, "this project is in a paddock, and a project there runs only in a container: make it run in a container (Settings), or move it to the default paddock")
		return
	} else {
		sp.Env = s.m.HostEnv(p, a.ID)
	}
	if req.SessionID != "" {
		// Its worktree isn't removed while the terminal opens in it (and
		// isn't removed while one is open: see session.RemoveWorktrees).
		done, err := s.m.HoldWorktree(req.SessionID)
		if err != nil {
			httpError(w, 409, err.Error())
			return
		}
		defer done()
	}
	t, err := s.terms.Create(sp)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	s.m.SyncOpenCodeAsync(p, a.ID, t.Done())
	writeJSON(w, t.Info)
}

func (s *Server) ownTerm(r *http.Request) (*term.Term, bool) {
	t, ok := s.terms.Get(r.PathValue("id"))
	if !ok || t.User != current(r).ID || !s.termAllowed(t.Info) {
		return nil, false
	}
	return t, true
}

// termAllowed reports whether a terminal's user may still use it, as when
// it was opened: the project (and the session, for a session's terminal)
// is still theirs to see, and a shell on the server itself is still an
// admin's (by the sessions' Access, as for agents: a build may know users
// this server's store doesn't).
func (s *Server) termAllowed(t term.Info) bool {
	p, ok := s.m.Store().Project(t.Project)
	if !ok || !s.m.MayUse(t.User, p) {
		return false
	}
	if !t.Isolated && !s.m.IsAdmin(t.User) {
		return false
	}
	if t.Owner != "" && t.Owner != p.ID {
		sess, ok := s.m.Store().Session(t.Owner)
		if !ok || sess.Owner != t.User || !s.m.SessionVisible(t.User, sess) {
			return false
		}
	}
	return true
}

// closeLostTerms closes the terminals whose users lost them.
func (s *Server) closeLostTerms() {
	for _, info := range s.terms.List() {
		if !s.termAllowed(info) {
			if t, ok := s.terms.Get(info.ID); ok {
				t.Close()
			}
		}
	}
}

func (s *Server) deleteTerm(w http.ResponseWriter, r *http.Request) {
	if t, ok := s.ownTerm(r); ok {
		t.Close()
	}
	ok(w)
}

func (s *Server) termWS(w http.ResponseWriter, r *http.Request) {
	t, found := s.ownTerm(r)
	if !found {
		httpError(w, 404, "terminal not found")
		return
	}
	signedIn := s.signInCheck(r)
	c, err := s.acceptWS(w, r)
	if err != nil {
		return
	}
	c.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	seen, unseen, ch, detach := t.Attach()
	defer detach()
	// A shell can be quiet for long: pings keep proxies in front of Collie
	// (Cloudflare closes idle WebSockets after about 100 seconds) from
	// cutting it, and find connections that died.
	go func() {
		ping := time.NewTicker(30 * time.Second)
		defer ping.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ping.C:
				pctx, pcancel := context.WithTimeout(ctx, 15*time.Second)
				err := c.Ping(pctx)
				pcancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	go func() {
		defer cancel()
		// The first message is always the scrollback a terminal has seen
		// (empty or not): the page reads it without answering the queries
		// in it again (Term.Attach). What none has seen comes after it, as
		// new output.
		if err := c.Write(ctx, websocket.MessageBinary, seen); err != nil {
			return
		}
		if len(unseen) > 0 {
			if err := c.Write(ctx, websocket.MessageBinary, unseen); err != nil {
				return
			}
		}
		check := time.NewTicker(time.Minute)
		defer check.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-check.C:
				if !signedIn() {
					_ = c.Close(4401, "signed out")
					return
				}
				if !s.termAllowed(t.Info) {
					t.Close()
					_ = c.Close(4000, "no longer allowed")
					return
				}
			case b, ok := <-ch:
				if !ok {
					select {
					case <-t.Done():
						_ = c.Close(4000, "exited")
					default:
						_ = c.Close(4001, "resync")
					}
					return
				}
				// Coalesce whatever else is already queued.
				var buf bytes.Buffer
				buf.Write(b)
			more:
				for buf.Len() < 256<<10 {
					select {
					case nb, ok := <-ch:
						if !ok {
							break more
						}
						buf.Write(nb)
					default:
						break more
					}
				}
				if err := c.Write(ctx, websocket.MessageBinary, buf.Bytes()); err != nil {
					return
				}
			}
		}
	}()
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		if typ == websocket.MessageBinary {
			_ = t.Write(data)
			continue
		}
		var msg struct {
			T string `json:"t"`
			D string `json:"d"`
			C int    `json:"c"`
			R int    `json:"r"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.T {
		case "in":
			_ = t.Write([]byte(msg.D))
		case "resize":
			t.Resize(msg.C, msg.R)
		}
	}
}
