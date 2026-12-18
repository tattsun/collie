package server

import (
	"net/http"
	"strings"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
)

// Each paddock has the user's agent sign-ins of its own
// (sandbox/signins.go). The routes of codexlogin.go and agentsignin.go
// under /api/me/ are about the user's own, those of the default paddock;
// the same ones under /api/paddocks/{paddock}/ are about theirs for a
// paddock they see. Members of a group's paddock each have their own
// there: no one sees or changes another's.

// signInBases are where those routes are.
var signInBases = []string{"/api/me", "/api/paddocks/{paddock}"}

// signIns is whose sign-ins the request is about: the user's own, or theirs
// for a paddock they see (else 404).
func (s *Server) signIns(w http.ResponseWriter, r *http.Request) (sandbox.SignIns, bool) {
	uid := current(r).ID
	if !strings.Contains(r.Pattern, "{paddock}") {
		return sandbox.SignIns{User: uid}, true
	}
	pd := r.PathValue("paddock")
	if pd == "" || !s.m.PaddockSeen(uid, pd) {
		httpError(w, 404, "not found")
		return sandbox.SignIns{}, false
	}
	return sandbox.SignIns{User: uid, Paddock: pd}, true
}

// signInEntry says in an audit entry about sign-ins which paddock's they
// are (none: the user's own).
func (s *Server) signInEntry(in sandbox.SignIns, e audit.Entry) audit.Entry {
	if in.Paddock == "" {
		return e
	}
	d := map[string]any{}
	for k, v := range e.Detail {
		d[k] = v
	}
	d["paddock"] = in.Paddock
	d["paddockName"] = s.m.PaddockName(in.Paddock)
	e.Detail = d
	return e
}

// signInsStatus is how the user's agent sign-ins for a paddock stand.
type signInsStatus struct {
	Codex       *codexStatus       `json:"codex"`
	Antigravity *antigravityStatus `json:"antigravity"`
	OpenCode    *openCodeStatus    `json:"opencode"`
}

func (s *Server) signInsStatusFor(in sandbox.SignIns) signInsStatus {
	return signInsStatus{Codex: s.codexStatusFor(in), Antigravity: s.antigravityStatusFor(in), OpenCode: s.openCodeStatusFor(in)}
}

// paddockSignInsOf is how the user's sign-ins stand in each paddock they
// see (nil without containers, and in the desktop app).
func (s *Server) paddockSignInsOf(uid string) map[string]signInsStatus {
	if s.m.Sandbox() == nil || s.opt.Desktop {
		return nil
	}
	out := map[string]signInsStatus{}
	for _, pd := range s.m.ClientPaddocks(uid) {
		out[pd.ID] = s.signInsStatusFor(sandbox.SignIns{User: uid, Paddock: pd.ID})
	}
	return out
}

func (s *Server) getPaddockSignIns(w http.ResponseWriter, r *http.Request) {
	in, ok := s.signIns(w, r)
	if !ok {
		return
	}
	writeJSON(w, s.signInsStatusFor(in))
}

// pushSignIns tells the user's pages how the sign-ins stand now.
func (s *Server) pushSignIns(in sandbox.SignIns) {
	if in.Paddock == "" {
		s.pushCodex(in.User)
		s.pushAgentAccounts(in.User)
		return
	}
	s.pushPaddockSignIns(in.User, in.Paddock)
}

// pushPaddockSignIns tells the user's pages how their sign-ins for the
// paddock stand now ("": for each paddock they see).
func (s *Server) pushPaddockSignIns(uid, pd string) {
	if s.m.Sandbox() == nil || s.opt.Desktop {
		return
	}
	v := map[string]signInsStatus{}
	if pd == "" {
		v = s.paddockSignInsOf(uid)
	} else if s.m.PaddockSeen(uid, pd) {
		v[pd] = s.signInsStatusFor(sandbox.SignIns{User: uid, Paddock: pd})
	}
	if len(v) == 0 {
		return
	}
	b := mustJSON(map[string]any{"t": "paddockSignIns", "signIns": v})
	s.m.Hub().Each(func(c *session.Client) {
		if c.UserID == uid {
			c.Enqueue(b)
		}
	})
}
