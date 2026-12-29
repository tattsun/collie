package server

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/audit"
)

// The audit log, as people read it: everyone their own entries (Settings →
// Activity, and the recent security changes under Devices and sign-in),
// admins the server's, users' and groups' entries of everyone (Activity,
// too), never anyone's personal ones.

func (s *Server) auditRoutes() {
	s.mux.HandleFunc("GET /api/me/audit", s.myAudit)
	s.mux.HandleFunc("GET /api/admin/audit", s.adminAudit)
}

// auditFilter reads the query: before (paging), limit, type (an action or
// a prefix such as "passkey."), and recent=1 for the security changes of
// the last 7 days.
func auditFilter(r *http.Request) audit.Filter {
	q := r.URL.Query()
	f := audit.Filter{}
	f.Before, _ = strconv.ParseInt(q.Get("before"), 10, 64)
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	if t := strings.TrimSpace(q.Get("type")); t != "" {
		f.Actions = strings.Split(t, ",")
	}
	if q.Get("recent") == "1" {
		f.Actions = audit.SecurityActions
		f.Since = time.Now().Add(-7 * 24 * time.Hour).UnixMilli()
	}
	return f
}

func (s *Server) myAudit(w http.ResponseWriter, r *http.Request) {
	me := current(r)
	f := auditFilter(r)
	f.About = me.ID
	list, more := s.opt.Audit.Query(f)
	out := list[:0]
	for _, e := range list {
		if f.Since != 0 && e.User != "" && e.User != me.ID {
			continue // the recent changes to their account: not an admin's to someone else's
		}
		if e.Actor != me.ID {
			// Someone else's doing (an admin's): who, not from where.
			e.IP, e.Device, e.Agent = "", "", ""
		}
		out = append(out, e)
	}
	writeJSON(w, map[string]any{"entries": out, "more": more})
}

func (s *Server) adminAudit(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	f := auditFilter(r)
	f.Scopes = audit.AdminScopes
	if u := r.URL.Query().Get("user"); u != "" {
		f.About = u
	}
	list, more := s.opt.Audit.Query(f)
	writeJSON(w, map[string]any{"entries": list, "more": more})
}
