package server

import "net/http"

// toolLevels says what the server, my groups, I, and my projects and
// paddocks give the agents, for Settings → Skills, MCP and plugins and
// Settings → Environment and secrets: names, and of variables how many
// (session.ToolLevels). Everyone signed in sees the server's: it reaches
// their own agents. The groups, projects and paddocks are those they see
// anyway.
func (s *Server) toolLevels(w http.ResponseWriter, r *http.Request) {
	groups := []string{}
	for _, g := range s.groupsFor(current(r)) {
		groups = append(groups, g.ID)
	}
	v, err := s.m.ToolLevels(actor(r), groups)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	writeJSON(w, v)
}
