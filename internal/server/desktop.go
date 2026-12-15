package server

import "net/http"

// desktopRoutes are what only the desktop app asks (Options.Desktop).
func (s *Server) desktopRoutes() {
	if !s.opt.Desktop {
		return
	}
	s.mux.HandleFunc("GET /api/desktop/awake", s.desktopAwake)
}

// desktopAwake says whether the machine should stay awake: whether an
// agent is at work (session.Manager.AtWork). On a Mac, Collie keeps it
// awake itself (internal/awake); Collie in WSL can't reach Windows' power
// settings, so the Windows app asks this every so often instead.
func (s *Server) desktopAwake(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"awake": s.m.AtWork()})
}
