package server

import "net/http"

// desktopRoutes are what only the desktop app asks (Options.Desktop).
func (s *Server) desktopRoutes() {
	if !s.opt.Desktop {
		return
	}
	s.mux.HandleFunc("GET /api/desktop/awake", s.desktopAwake)
	s.mux.HandleFunc("GET /api/desktop/state", s.desktopState)
}

// desktopAwake says whether the machine should stay awake: whether an
// agent is at work (session.Manager.AtWork). On a Mac, Collie keeps it
// awake itself (internal/awake); Collie in WSL can't reach Windows' power
// settings, so the Windows app asks this every so often instead.
func (s *Server) desktopAwake(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"awake": s.m.AtWork()})
}

// desktopState is what the app asks about its own updates, which follow
// Collie's (Settings → Updates): whether updates install themselves
// (autoUpdate), and how many things a restart would interrupt now (busy,
// as for Collie's own updates: an update installs itself once that has
// been 0 for a while). Awake is desktopAwake's.
func (s *Server) desktopState(w http.ResponseWriter, r *http.Request) {
	st := struct {
		Awake      bool `json:"awake"`
		AutoUpdate bool `json:"autoUpdate"`
		Busy       int  `json:"busy"`
	}{Awake: s.m.AtWork()}
	if s.opt.Updater != nil {
		u := s.opt.Updater.Status()
		st.AutoUpdate, st.Busy = u.Auto, u.Busy
	}
	writeJSON(w, st)
}
