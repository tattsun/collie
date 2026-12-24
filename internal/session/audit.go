package session

import (
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
)

// record writes an entry to the audit log for what a did.
func (m *Manager) record(a Actor, e audit.Entry) {
	if m.Audit == nil {
		return
	}
	e.Actor, e.IP, e.Device, e.Agent, e.Via = a.ID, a.IP, a.Device, a.Agent, a.Via
	if e.ActorName = a.Name; e.ActorName == "" && m.acc != nil {
		e.ActorName = m.acc.UserName(a.ID)
	}
	m.Audit.Record(e)
}

// projectEntry fills in an entry about a project: a group's projects are
// the group's business (admins see those entries); a personal project's
// are only its owner's, and say nothing about it but its id.
func (m *Manager) projectEntry(p model.Project, e audit.Entry) audit.Entry {
	e.Target = "project:" + p.ID
	if p.OwnerGroup != "" {
		e.Scope = audit.ScopeGroups
		e.Group = p.OwnerGroup
		if m.acc != nil {
			e.GroupName = m.acc.GroupName(p.OwnerGroup)
		}
		e.TargetName = p.Name
	} else {
		e.Scope = audit.ScopePersonal
		e.User = p.OwnerUser
	}
	return e
}

// sessionEntry fills in an entry about a session: never its title, and
// only read by those it is about (its owner, the actor).
func (m *Manager) sessionEntry(s model.Session, e audit.Entry) audit.Entry {
	e.Scope = audit.ScopePersonal
	e.Target = "session:" + s.ID
	e.User = s.Owner
	if e.Detail == nil {
		e.Detail = map[string]any{}
	}
	e.Detail["project"] = s.ProjectID
	return e
}
