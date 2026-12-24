package server

import (
	"net/http"
	"strings"

	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/session"
)

// When someone leaves (see session/offboarding.go): what deleting them
// would do, and handing their projects and schedules to someone else.

// offboardingPreview is what the Delete dialog shows: names and counts,
// never conversation content.
func (s *Server) offboardingPreview(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	u, found := s.users.User(r.PathValue("id"))
	if !found {
		httpError(w, http.StatusNotFound, "not found")
		return
	}
	sole := s.users.SoleOwnerOf(u.ID)
	if sole == nil {
		sole = []string{}
	}
	writeJSON(w, map[string]any{
		"user":        userInfo{ID: u.ID, Name: u.Name, DisplayName: u.DisplayName, Admin: u.Admin},
		"disabled":    u.Disabled,
		"soleOwnerOf": sole,
		"preview":     s.m.OffboardingPreview(u.ID),
	})
}

// transferUser hands a user's personal projects and schedules to another
// user or to a group.
func (s *Server) transferUser(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	from, found := s.users.User(r.PathValue("id"))
	if !found {
		httpError(w, http.StatusNotFound, "not found")
		return
	}
	var req session.TransferReq
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	kind, id, _ := strings.Cut(strings.TrimSpace(req.To), ":")
	target := ""
	switch kind {
	case "user":
		u, ok := s.users.User(id)
		if !ok || u.Disabled {
			httpError(w, http.StatusBadRequest, "that user is disabled or gone")
			return
		}
		target = u.Name
	case "group":
		g, ok := s.users.Group(id)
		if !ok {
			httpError(w, http.StatusBadRequest, "no such group")
			return
		}
		target = "group " + g.Name
	}
	res, err := s.m.TransferUser(from.ID, req)
	if err != nil {
		fail(w, err)
		return
	}
	text := "Moved " + from.Name + "'s projects and schedules to " + target
	if len(res.HomesShut) > 0 {
		// (A paddock's Homes on the whole internet are its owner's choice.)
		text += "; the Homes of " + strings.Join(res.HomesShut, ", ") + " are back on their allowlist"
	}
	if len(res.BringOff) > 0 {
		text += "; " + strings.Join(res.BringOff, ", ") + " no longer let members bring their own MCP servers, plugins or connectors in"
	}
	ops.Emit(ops.Event{Kind: "user.transferred", Actor: current(r).ID,
		Text: text,
		Attrs: map[string]any{"user": from.Name, "user_id": from.ID, "to": req.To, "projects": len(res.Projects),
			"schedules": res.Schedules, "shared_sessions": res.Shared, "skipped": len(res.Skipped), "paddocks": res.Paddocks, "paddock_homes_shut": res.HomesShut, "paddock_bring_off": res.BringOff}})
	writeJSON(w, res)
}
