package server

import (
	"time"

	"github.com/tattsun/collie/internal/session"
)

// claudeMissing lists the user's projects (Home included) whose agents run
// in a container and would find no way to reach Claude there (see
// sandbox.ClaudeReady): the UI asks for an agent account before sending a
// Claude session's message there, rather than letting it fail. Projects on
// the host are left out: the server user's own login may serve them.
func (s *Server) claudeMissing(uid string) []string {
	out := []string{}
	sb := s.m.Sandbox()
	if sb == nil {
		return out
	}
	for _, p := range s.m.VisibleProjects(uid) {
		if p.Isolated() && !sb.ClaudeReady(p.ID, uid) {
			out = append(out, p.ID)
		}
	}
	return out
}

// claudeMissingSoon sends everyone's claudeMissing again shortly, once for
// a burst of changes (a project made or cloned, a profile edited, a
// terminal closed after claude's /login).
func (s *Server) claudeMissingSoon() {
	s.cmMu.Lock()
	defer s.cmMu.Unlock()
	if s.cmTimer != nil || s.m.Sandbox() == nil {
		return
	}
	s.cmTimer = time.AfterFunc(500*time.Millisecond, func() {
		s.cmMu.Lock()
		s.cmTimer = nil
		s.cmMu.Unlock()
		s.pushClaudeMissing()
	})
}

// pushClaudeMissing sends claudeMissing again to the connected browsers of
// the users (of everyone connected, without uids), after a change that may
// have given or taken their agents a way to reach Claude.
func (s *Server) pushClaudeMissing(uids ...string) {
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
			b = mustJSON(map[string]any{"t": "claudeMissing", "projects": s.claudeMissing(c.UserID)})
			msgs[c.UserID] = b
		}
		c.Enqueue(b)
	})
}
