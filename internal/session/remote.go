package session

import (
	"github.com/tattsun/collie/internal/model"
)

// Remote lists projects and sessions that live elsewhere (for instance on
// another server) and streams their timelines. A build of Collie sets it
// (SetRemote); Collie then shows them to users next to its own and leaves
// everything else about them to it. IDs never clash with Collie's own:
// what isn't in this server's store is asked of the Remote.
type Remote interface {
	// Projects and Sessions are the remote ones uid may see, as uid sees
	// them (own read state and so on).
	Projects(uid string) []model.Project
	Sessions(uid string) []model.Session
	// Connected is told of each page that connects; c.Done() closes when
	// it goes.
	Connected(c *Client)
	// Subscribe starts sending c a remote session's timeline, in the same
	// messages as Collie's own sessions (snap, item, delta…). It reports
	// false if sid isn't one of its sessions.
	Subscribe(c *Client, sid string) (bool, error)
	Unsubscribe(c *Client, sid string)
	// Seen and CommentsSeen record that a reads the session (or its
	// comments).
	Seen(a Actor, sid string)
	CommentsSeen(a Actor, sid string)
}

// SetRemote sets the Remote, before the server serves.
func (m *Manager) SetRemote(r Remote) {
	m.remote = r
	if r != nil {
		m.hub.onAdd = r.Connected
	} else {
		m.hub.onAdd = nil
	}
}

// remoteID says whether sid isn't one of this server's sessions but a
// Remote is set to ask instead.
func (m *Manager) remoteID(sid string) bool {
	if m.remote == nil {
		return false
	}
	_, local := m.st.Session(sid)
	return !local
}

// ClientProjects and ClientSessions are what a user's pages show: the
// visible projects and sessions, and the remote ones.
func (m *Manager) ClientProjects(uid string) []model.Project {
	out := m.VisibleProjects(uid)
	if m.remote != nil {
		out = append(out, m.remote.Projects(uid)...)
	}
	return out
}

func (m *Manager) ClientSessions(uid string) []model.Session {
	out := m.VisibleSessions(uid)
	if m.remote != nil {
		out = append(out, m.remote.Sessions(uid)...)
	}
	return out
}

// PushRemoteSession tells uid's pages that a remote session changed (s
// nil: it is gone, or uid may no longer see it).
func (m *Manager) PushRemoteSession(uid, id string, s *model.Session) {
	var b []byte
	if s != nil {
		b = mustJSON(map[string]any{"t": "session", "session": s})
	}
	del := mustJSON(map[string]any{"t": "session_del", "id": id})
	m.hub.each(func(c *Client) {
		if c.UserID != uid {
			return
		}
		if s != nil {
			c.know("s:" + id)
			c.enqueue(b)
		} else if c.forget("s:" + id) {
			c.enqueue(del)
		}
	})
}

// PushRemoteProject is PushRemoteSession for a remote project.
func (m *Manager) PushRemoteProject(uid, id string, p *model.Project) {
	var b []byte
	if p != nil {
		b = mustJSON(map[string]any{"t": "project", "project": p})
	}
	del := mustJSON(map[string]any{"t": "project_del", "id": id})
	m.hub.each(func(c *Client) {
		if c.UserID != uid {
			return
		}
		if p != nil {
			c.know("p:" + id)
			c.enqueue(b)
		} else if c.forget("p:" + id) {
			c.enqueue(del)
		}
	})
}
