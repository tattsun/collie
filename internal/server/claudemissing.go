package server

import (
	"time"

	"github.com/tattsun/collie/internal/session"
)

// claudeMissing lists the user's projects (Home included) whose agents run
// in a container and would find no way to reach Claude there, or wouldn't be
// started (see sandbox.ClaudeReady): the UI asks for an agent account before
// sending a Claude session's message there, rather than letting it fail.
// Projects on the host are left out: the server user's own login may serve
// them.
// Projects shown from another server are as that server tells (see
// Options.ClaudeMissingElsewhere).
func (s *Server) claudeMissing(uid string) []string {
	out := []string{}
	if sb := s.m.Sandbox(); sb != nil {
		for _, p := range s.m.VisibleProjects(uid) {
			if p.Isolated() && !sb.ClaudeReady(p.ID, uid) {
				out = append(out, p.ID)
			}
		}
	}
	if s.opt.ClaudeMissingElsewhere != nil && uid != "" {
		out = append(out, s.opt.ClaudeMissingElsewhere(uid)...)
	}
	return out
}

// claudeLost lists those of the user's projects here whose Claude agents
// don't start because the account chosen there was deleted (see
// sandbox.AccountLost): the UI asks to choose again, not to add one. They
// are among claudeMissing's.
func (s *Server) claudeLost(uid string) []string {
	out := []string{}
	if sb := s.m.Sandbox(); sb != nil {
		for _, p := range s.m.VisibleProjects(uid) {
			if p.Isolated() && sb.AccountLost(p.ID, uid) {
				out = append(out, p.ID)
			}
		}
	}
	return out
}

// claudeChecked: whether some projects' agents may lack a way to reach
// Claude (this server has containers, or projects elsewhere may).
func (s *Server) claudeChecked() bool {
	return s.m.Sandbox() != nil || s.opt.ClaudeMissingElsewhere != nil
}

// claudeMissingSoon sends everyone's claudeMissing again shortly, once for
// a burst of changes (a project made or cloned, a profile edited, a
// terminal closed after claude's /login).
func (s *Server) claudeMissingSoon() {
	s.cmMu.Lock()
	defer s.cmMu.Unlock()
	if s.cmTimer != nil || !s.claudeChecked() {
		return
	}
	s.cmTimer = time.AfterFunc(500*time.Millisecond, func() {
		s.cmMu.Lock()
		s.cmTimer = nil
		s.cmMu.Unlock()
		s.pushClaudeMissing()
	})
}

// PushClaudeMissing tells the users' pages (everyone's, without uids)
// again which of their projects' agents would find no way to reach
// Claude: what a build changed may have given or taken them one (their
// account files, or how it is elsewhere: see
// Options.ClaudeMissingElsewhere).
func (s *Server) PushClaudeMissing(uids ...string) { s.pushClaudeMissing(uids...) }

// pushClaudeMissing sends claudeMissing again to the connected browsers of
// the users (of everyone connected, without uids), after a change that may
// have given or taken their agents a way to reach Claude.
func (s *Server) pushClaudeMissing(uids ...string) {
	// What may change that (environment files, the profile, a login made
	// in a terminal) may change how Codex stands too; a change of their
	// Claude accounts, which plans their usage is shown for, and by what
	// names (sent last).
	s.pushCodex(uids...)
	defer func() {
		for _, uid := range uids {
			s.m.PushUsage(uid)
		}
	}()
	if !s.claudeChecked() {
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
			b = mustJSON(map[string]any{"t": "claudeMissing", "projects": s.claudeMissing(c.UserID), "lost": s.claudeLost(c.UserID)})
			msgs[c.UserID] = b
		}
		c.Enqueue(b)
	})
}
