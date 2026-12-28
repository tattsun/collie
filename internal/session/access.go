package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// Who can see and do what:
//
//   - A personal project (OwnerUser) is visible only to its owner.
//   - A group project (OwnerGroup) is visible to the group's members; group
//     owners manage it (rename, secrets, delete).
//   - A session is visible to the user who started it and — if it belongs
//     to a group project and is Shared — to every member of the group. Its
//     agent always runs with the starter's agent accounts and environment,
//     so only the starter acts on it (sends, answers, interrupts, stops,
//     changes, archives, deletes, writes into its folder): for everyone
//     else it is view-only, group owners and admins included (ownSession).
//     Others continue its committed work in a session of their own
//     (ContinueSession).
//   - Stopping or restarting every member's containers of a project is
//     for whoever manages it, and admins; a member stops their own.
//   - Admins manage users, groups and the server (containers, global
//     profile) but do not see other people's projects or conversations.
//
// Invisible things are reported as "not found", not "forbidden", so their
// existence does not leak.

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("you are not allowed to do that")
)

// Actor is the signed-in user performing an operation.
type Actor struct {
	ID    string
	Name  string // login name (also their project folder)
	Admin bool
	// Where the request came from, for the audit log: the client address,
	// the sign-in (its short id and kind of device), or "home" when the
	// user's Home agent acts with its tools.
	IP, Device, Agent, Via string
	// Paddock: with Via "home", the paddock of the Home agent acting ("" the
	// default one). It reaches that paddock's projects only (paddocks.go).
	Paddock string
}

// Access answers questions about users and groups (implemented by the
// auth store).
type Access interface {
	Role(groupID, userID string) string // "owner", "member" or ""
	GroupName(groupID string) string
	IsAdmin(userID string) bool
	UserName(userID string) string            // login name, which names their folder ("" if unknown)
	GroupsOf(userID string) map[string]string // group id -> role
}

func (m *Manager) isAdmin(uid string) bool { return m.acc != nil && m.acc.IsAdmin(uid) }

// IsAdmin says whether uid is an admin, by the Access set (SetAccess):
// the same as what the agents and containers go by.
func (m *Manager) IsAdmin(uid string) bool { return m.isAdmin(uid) }

// errHostOnly: agents of non-isolated projects run directly on the server
// as Collie's user, which only admins may command.
var errHostOnly = errors.New("this project runs directly on the server; only admins can run or instruct its agents")

// toolActor is who the agents' tools socket acts for. Home's agent runs in
// a container and reads what other agents wrote, which could steer it, so
// it never gets an admin's say over host-run projects: their agents run on
// the server itself. (A host-run Home, on a server without Podman, runs
// there anyway.)
//
// It acts as the user's Home in paddock: it reaches only that paddock's
// projects (see paddocks.go).
func (m *Manager) toolActor(uid, paddock string) Actor {
	a := Actor{ID: uid, Admin: m.isAdmin(uid), Via: "home", Paddock: paddock}
	if m.acc != nil {
		a.Name = m.acc.UserName(uid)
	}
	if h, ok := m.homeOf(uid, paddock); !ok || h.Isolated() || paddock != "" {
		a.Admin = false
	}
	return a
}

// scopeActor is who a Home's tools socket acts for.
func (m *Manager) scopeActor(sc toolScope) Actor { return m.toolActor(sc.uid, sc.paddock) }

var errHomeHostRun = errors.New("this project runs directly on the server and Home runs in a container, so Home can't start or instruct its agents; the user can, in Collie")

// unattendedMode reports whether a permission mode lets an agent act
// without asking, which Home may not pick.
func unattendedMode(mode string) bool {
	switch strings.TrimSpace(mode) {
	case "bypassPermissions", "dontAsk", "full":
		return true
	}
	return false
}

func (m *Manager) SetAccess(a Access) { m.acc = a }

func (m *Manager) role(groupID, userID string) string {
	if m.acc == nil || groupID == "" || userID == "" {
		return ""
	}
	return m.acc.Role(groupID, userID)
}

func (m *Manager) ProjectVisible(uid string, p model.Project) bool {
	if p.OwnerUser != "" {
		// A Home in a paddock is there while the user sees the paddock,
		// and never again once they left its group (Collie holds it for
		// the admins: paddock_leave.go).
		return p.OwnerUser == uid && (!p.Home || p.Left == nil && m.paddockSeen(uid, p.Paddock))
	}
	return m.role(p.OwnerGroup, uid) != ""
}

// ProjectManageable: rename, secrets, delete.
func (m *Manager) ProjectManageable(uid string, p model.Project) bool {
	if p.OwnerUser != "" {
		return p.OwnerUser == uid
	}
	return m.role(p.OwnerGroup, uid) == "owner"
}

func (m *Manager) SessionVisible(uid string, s model.Session) bool {
	p, ok := m.st.Project(s.ProjectID)
	if !ok || !m.ProjectVisible(uid, p) {
		return false
	}
	return s.Owner == uid || (p.OwnerGroup != "" && s.Shared)
}

// ErrViewOnly: someone acted on a session they didn't start. Its agent
// runs with its starter's accounts and tokens, which nobody else may use.
var ErrViewOnly = fmt.Errorf("%w: this session was started by someone else, so it is view-only for you: its agent runs with their accounts and tokens. To work on it, continue it as your own session", ErrForbidden)

// ownSession returns the session uid acts on: one they see (else
// ErrNotFound) and started (else ErrViewOnly).
func (m *Manager) ownSession(uid, sid string) (model.Session, error) {
	s, err := m.visibleSession(uid, sid)
	if err != nil {
		return s, err
	}
	if s.Owner != uid {
		return s, ErrViewOnly
	}
	return s, nil
}

// sessionDrivable: the session's agent identity is still valid — its
// starter still has access to the project, and their account is not
// disabled (the agent runs with their accounts and tokens).
func (m *Manager) sessionDrivable(s model.Session) bool {
	p, ok := m.st.Project(s.ProjectID)
	return ok && m.ProjectVisible(s.Owner, p) && m.userActive(s.Owner)
}

func (m *Manager) userActive(uid string) bool { return m.UserActive == nil || m.UserActive(uid) }

func (m *Manager) visibleSession(uid, sid string) (model.Session, error) {
	s, ok := m.st.Session(sid)
	if !ok || !m.SessionVisible(uid, s) {
		return model.Session{}, ErrNotFound
	}
	return s, nil
}

func (m *Manager) visibleProject(uid, pid string) (model.Project, error) {
	p, ok := m.st.Project(pid)
	if !ok || !m.ProjectVisible(uid, p) {
		return model.Project{}, ErrNotFound
	}
	return p, nil
}

// VisibleProjects / VisibleSessions build a user's view of the state.
func (m *Manager) VisibleProjects(uid string) []model.Project {
	out := []model.Project{}
	for _, p := range m.st.Projects() {
		if m.ProjectVisible(uid, p) {
			out = append(out, p)
		}
	}
	return out
}

func (m *Manager) VisibleSessions(uid string) []model.Session {
	out := []model.Session{}
	for _, s := range m.st.Sessions() {
		if m.SessionVisible(uid, s) {
			out = append(out, m.ForUser(s, uid))
		}
	}
	return out
}

// ---- per-client fan-out ----

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// pushSession sends a session update to the clients who may see it, and a
// removal to clients who could see it before but no longer can.
func (m *Manager) pushSession(s model.Session) {
	// Each user gets their own read state.
	upd := map[string][]byte{}
	del := mustJSON(map[string]any{"t": "session_del", "id": s.ID})
	m.hub.each(func(c *Client) {
		if m.SessionVisible(c.UserID, s) {
			b, ok := upd[c.UserID]
			if !ok {
				b = mustJSON(map[string]any{"t": "session", "session": m.ForUser(s, c.UserID)})
				upd[c.UserID] = b
			}
			c.know("s:" + s.ID)
			c.enqueue(b)
		} else if c.forget("s:" + s.ID) {
			c.unsubscribe(s.ID)
			c.enqueue(del)
		}
	})
}

func (m *Manager) pushSessionDeleted(sid string) {
	del := mustJSON(map[string]any{"t": "session_del", "id": sid})
	m.hub.each(func(c *Client) {
		if c.forget("s:" + sid) {
			c.unsubscribe(sid)
			c.enqueue(del)
		}
	})
}

func (m *Manager) pushProject(p model.Project) {
	upd := mustJSON(map[string]any{"t": "project", "project": p})
	del := mustJSON(map[string]any{"t": "project_del", "id": p.ID})
	m.hub.each(func(c *Client) {
		if m.ProjectVisible(c.UserID, p) {
			c.know("p:" + p.ID)
			c.enqueue(upd)
		} else if c.forget("p:" + p.ID) {
			c.enqueue(del)
		}
	})
	m.projectsChanged()
}

func (m *Manager) pushProjectDeleted(pid string) {
	del := mustJSON(map[string]any{"t": "project_del", "id": pid})
	m.hub.each(func(c *Client) {
		if c.forget("p:" + pid) {
			c.enqueue(del)
		}
	})
	m.projectsChanged()
}

func (m *Manager) projectsChanged() {
	if m.ProjectsChanged != nil {
		m.ProjectsChanged()
	}
}

// Revalidate re-checks every client's view after users or groups changed:
// it drops subscriptions the user lost access to and sends a fresh state
// built by stateFor (with the issues in brief for a page that has them so).
func (m *Manager) Revalidate(stateFor func(uid string, briefIssues bool) any) {
	m.hub.each(func(c *Client) {
		c.mu.Lock()
		subs := make([]string, 0, len(c.subs))
		for sid := range c.subs {
			subs = append(subs, sid)
		}
		c.mu.Unlock()
		for _, sid := range subs {
			if s, ok := m.st.Session(sid); !ok || !m.SessionVisible(c.UserID, s) {
				c.unsubscribe(sid)
			}
		}
		st := stateFor(c.UserID, c.BriefIssues)
		if st == nil { // the user is gone
			go c.kill()
			return
		}
		c.resetKnown(m.ClientProjects(c.UserID), m.ClientSessions(c.UserID))
		c.enqueue(mustJSON(st))
	})
}

// PreviewSession returns a session whose servers the user may open in
// their browser (package preview): only their own sessions, even in a
// shared group session, and for host-run projects only if they're an admin.
func (m *Manager) PreviewSession(uid, sid string) (model.Session, model.Project, error) {
	s, err := m.visibleSession(uid, sid)
	if err != nil {
		return model.Session{}, model.Project{}, err
	}
	if s.Owner != uid {
		return model.Session{}, model.Project{}, errNotOwner
	}
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return model.Session{}, model.Project{}, ErrNotFound
	}
	if !p.Isolated() && !m.isAdmin(uid) {
		return model.Session{}, model.Project{}, fmt.Errorf("%w: %v", ErrForbidden, errHostOnly)
	}
	if p.Isolated() && (m.sb == nil || !m.sb.Available()) {
		return model.Session{}, model.Project{}, sandbox.ErrUnavailable
	}
	return s, p, nil
}

var errNotOwner = fmt.Errorf("%w: only the session's owner can open its servers", ErrForbidden)

// TouchContainer counts a use of the user's container for the project
// (a preview in use), so it isn't stopped as idle.
func (m *Manager) TouchContainer(projectID, uid string) {
	k := projectID + "/" + uid
	now := time.Now()
	m.ctrMu.Lock()
	if _, ok := m.ctrActive[k]; ok {
		m.ctrActive[k] = now
	}
	if m.previewUsed == nil {
		m.previewUsed = map[string]time.Time{}
	}
	for key, at := range m.previewUsed {
		if now.Sub(at) > time.Hour {
			delete(m.previewUsed, key)
		}
	}
	m.previewUsed[k] = now
	m.ctrMu.Unlock()
}
