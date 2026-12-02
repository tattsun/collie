package server

import (
	"strings"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/ops"
)

// What package ops reports (Collie's own trouble, updates, settings, what
// admins did there) goes to the audit log too, but for the kinds the
// server records itself with more detail.
var opsRecordedElsewhere = map[string]bool{
	// (by the handlers, with the client's address and device)
	"user.deleted": true, "user.disabled": true, "user.enabled": true, "user.admin_granted": true, "user.admin_revoked": true,
}

// startupKinds are what Collie reports while starting, before the server
// (and its subscription) is there.
var startupKinds = map[string]bool{
	"state.restored": true, "auth.restored": true, "collie.crashed": true, "collie.unclean_reboot": true,
	"update.done": true, "update.failed": true, "update.rolled_back": true,
}

// recordOps subscribes the audit log to the ops events from now on, and
// to those raised while Collie was starting.
func (s *Server) recordOps() {
	if s.opt.Audit == nil {
		return
	}
	for _, e := range ops.Default.Recent() {
		if startupKinds[e.Kind] {
			s.recordOpsEvent(e)
		}
	}
	ops.Subscribe(s.recordOpsEvent)
}

func (s *Server) recordOpsEvent(e ops.Event) {
	if opsRecordedElsewhere[e.Kind] || strings.HasPrefix(e.Kind, "firewall.") {
		return // (the firewall check records its changes itself)
	}
	ae := audit.Entry{Action: e.Kind, Scope: audit.ScopeSystem, Time: e.At, Actor: e.Actor,
		Detail: map[string]any{"text": e.Text, "level": e.Level}}
	for k, v := range e.Attrs {
		ae.Detail[k] = v
	}
	if e.Actor != "" {
		if u, ok := s.users.User(e.Actor); ok {
			ae.ActorName = u.Name
		}
	}
	if strings.HasPrefix(e.Kind, "user.") {
		ae.Scope = audit.ScopeUsers
		if uid, _ := e.Attrs["user_id"].(string); uid != "" {
			ae = s.userEntry(uid, ae)
		}
	}
	if v, _ := e.Attrs["via"].(string); v == "cli" {
		ae.Via = "cli"
	}
	s.opt.Audit.Record(ae)
}
