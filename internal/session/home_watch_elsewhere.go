package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Watching sessions on another server (see RemoteTools): the server that
// has the session does the watching, as for its own Home conversations
// (turn ends held for background work, pacing, the cap), and passes the
// notifications on; the user's server hands them to the Home
// conversations that watch the session there. A build sets both ends:
// RemoteWatch on the server whose Home watches, NotesElsewhere on the one
// with the session.

// ---- the server with the session ----

// NotesElsewhere passes notifications about this server's sessions to a
// user's Home on another server.
type NotesElsewhere interface {
	// Reachable says whether notifications can go there now: while they
	// can't, Collie notifies the user on their devices as usual.
	Reachable() bool
	// Tell passes notifications for uid's Home on.
	Tell(uid string, notes []model.Note)
}

// SetNotesElsewhere has another server's Home watch sessions here (before
// the server serves).
func (m *Manager) SetNotesElsewhere(n NotesElsewhere) { m.notesFar = n }

// elsewherePrefix marks the notification boxes (see noteBox) of users
// whose Home elsewhere watches sessions here: no session id has it.
const elsewherePrefix = "elsewhere:"

func elsewhereUser(box string) (string, bool) { return strings.CutPrefix(box, elsewherePrefix) }

// WatchElsewhere has uid's Home on another server watch a session here (on)
// or no longer. found is false when the session isn't this server's.
func (m *Manager) WatchElsewhere(uid, sid string, on bool) (found bool, err error) {
	if _, ok := m.st.Session(sid); !ok {
		return false, nil
	}
	if m.notesFar == nil {
		return true, errors.New("this server can't tell another server's Home about its sessions")
	}
	if m.UserActive != nil && !m.UserActive(uid) {
		return true, errors.New("this user can no longer use Collie")
	}
	if on {
		// Homes elsewhere are in the default paddock.
		if _, _, err := m.workSession(m.toolActor(uid, ""), sid); err != nil {
			return true, err
		}
	}
	m.watchFar(uid, sid, on)
	return true, nil
}

// watchFar adds uid to (or removes them from) those whose Home elsewhere
// watches sid.
func (m *Manager) watchFar(uid, sid string, on bool) {
	m.updateSession(sid, func(s *model.Session) {
		has := slices.Contains(s.WatchedElsewhere, uid)
		switch {
		case on && !has:
			s.WatchedElsewhere = append(slices.Clone(s.WatchedElsewhere), uid)
		case !on && has:
			s.WatchedElsewhere = slices.DeleteFunc(slices.Clone(s.WatchedElsewhere), func(u string) bool { return u == uid })
			if len(s.WatchedElsewhere) == 0 {
				s.WatchedElsewhere = nil
			}
		}
	})
	m.noteMu.Lock()
	defer m.noteMu.Unlock()
	b := m.notes[elsewherePrefix+uid]
	if b == nil {
		return
	}
	delete(b.sent, sid)
	if !on {
		b.order = slices.DeleteFunc(b.order, func(id string) bool { return id == sid })
		delete(b.events, sid)
	}
}

// followsFar: the owner's Home elsewhere watches the session and can be
// told now (see homeFollows).
func (m *Manager) followsFar(s model.Session) bool {
	return m.notesFar != nil && slices.Contains(s.WatchedElsewhere, s.Owner) && m.notesFar.Reachable()
}

// flushFar passes on what changed in the sessions uid's Home elsewhere
// watches (flushNotes for those).
func (m *Manager) flushFar(box, uid string) {
	m.noteMu.Lock()
	b := m.notes[box]
	if b == nil {
		m.noteMu.Unlock()
		return
	}
	b.timer = nil
	order, events := b.order, b.events
	b.order, b.events = nil, map[string]string{}
	m.noteMu.Unlock()
	var notes []model.Note
	for _, sid := range order {
		if s, ok := m.st.Session(sid); !ok || !slices.Contains(s.WatchedElsewhere, uid) {
			continue
		}
		if n, ok := m.noteFor(m.toolActor(uid, ""), sid, events[sid]); ok {
			notes = append(notes, n)
		}
	}
	if len(notes) == 0 || m.notesFar == nil {
		return
	}
	var capped []model.Note
	m.noteMu.Lock()
	b.last = time.Now()
	for _, n := range notes {
		if b.sent[n.Session]++; b.sent[n.Session] >= noteCap {
			delete(b.sent, n.Session)
			capped = append(capped, model.Note{Session: n.Session, Title: n.Title, Project: n.Project, Event: "unwatched"})
		}
	}
	m.noteMu.Unlock()
	for _, n := range capped {
		m.watchFar(uid, n.Session, false)
	}
	m.notesFar.Tell(uid, append(notes, capped...))
}

// startedFar: start_session from another server's Home watches what it
// starts for that Home (before its first message), when it can.
func (m *Manager) startedFar(uid string) func(model.Session) {
	if m.notesFar == nil {
		return nil
	}
	return func(s model.Session) { m.watchFar(uid, s.ID, true) }
}

// ---- the server whose Home watches ----

// RemoteWatch is a Remote whose sessions Home conversations here can
// watch: the server that has one watches it for the user (WatchElsewhere
// there) and sends the notifications back (NotesFromElsewhere here).
type RemoteWatch interface {
	// WatchRemote has the server with session sid watch it for a's Home
	// here (on) or no longer; found is false when no server has it.
	WatchRemote(a Actor, sid string, on bool) (found bool, err error)
}

func (m *Manager) remoteWatch() RemoteWatch {
	rw, _ := m.remote.(RemoteWatch)
	return rw
}

// NotesFromElsewhere hands notifications about sessions on another server
// to uid's Home conversations here that watch them, as for this server's
// sessions (paced the same way). Others are dropped, and so are Homes in a
// paddock other than the default one: another server's projects are in the
// default paddock.
func (m *Manager) NotesFromElsewhere(uid string, notes []model.Note) {
	m.noteMu.Lock()
	defer m.noteMu.Unlock()
	for _, n := range notes {
		if _, here := m.st.Session(n.Session); here || n.Session == "" {
			continue
		}
		for _, h := range m.st.Sessions() {
			if h.Owner != uid || !slices.Contains(h.Watching, n.Session) {
				continue
			}
			if p, ok := m.st.Project(h.ProjectID); !ok || !p.Home || p.Paddock != "" {
				continue
			}
			b := m.box(h.ID)
			if b.far == nil {
				b.far = map[string]model.Note{}
			}
			if _, ok := b.events[n.Session]; !ok {
				b.order = append(b.order, n.Session)
			}
			b.events[n.Session] = n.Event
			b.far[n.Session] = n
			if b.timer == nil {
				m.scheduleNote(h.ID, b)
			}
		}
	}
}

// watchRemote watches a session on another server from a Home
// conversation here.
func (m *Manager) watchRemote(a Actor, home, sid string, rw RemoteWatch) (found bool, err error) {
	found, err = rw.WatchRemote(a, sid, true)
	if !found || err != nil {
		return found, err
	}
	if err := m.watch(home, sid); err != nil {
		m.unwatchFar(a.ID, []string{sid})
		return true, err
	}
	return true, nil
}

// unwatchFar has the servers with these sessions stop watching them for
// uid, unless another of uid's Home conversations here still does.
func (m *Manager) unwatchFar(uid string, ids []string) {
	rw := m.remoteWatch()
	if rw == nil {
		return
	}
	for _, id := range ids {
		if _, here := m.st.Session(id); here || m.homeWatches(uid, id) {
			continue
		}
		m.goBg(func() {
			if _, err := rw.WatchRemote(m.toolActor(uid, ""), id, false); err != nil {
				log.Printf("home: no longer watching %s elsewhere: %v", id, err)
			}
		})
	}
}

// homeWatches: one of uid's Home conversations watches sid.
func (m *Manager) homeWatches(uid, sid string) bool {
	for _, h := range m.st.Sessions() {
		if h.Owner == uid && slices.Contains(h.Watching, sid) {
			return true
		}
	}
	return false
}

// watchStarted makes a session another server started for Home (and
// watches for it: start_session's "watched") watched by the conversation
// that asked; text is start_session's answer from there.
func (m *Manager) watchStarted(a Actor, home, text string) string {
	var out struct {
		ID      string `json:"id"`
		Watched bool   `json:"watched"`
	}
	if json.Unmarshal([]byte(text), &out) != nil || !out.Watched || out.ID == "" {
		return text
	}
	err := m.watch(home, out.ID)
	if err == nil {
		return text
	}
	m.unwatchFar(a.ID, []string{out.ID})
	why, _ := json.Marshal(err.Error())
	return string(bytes.Replace([]byte(text), []byte(`"watched": true`), []byte(`"watched": false,
  "watchError": `+string(why)), 1))
}

// farWatchLine lists a watched session elsewhere in watch_session's list.
func farWatchLine(sid string) string {
	return fmt.Sprintf("- %s, on another server (read_session tells how it is)\n", sid)
}
