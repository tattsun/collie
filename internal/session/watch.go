package session

import "github.com/tattsun/collie/internal/model"

type watcher struct {
	id int
	f  func(before, after model.Session)
}

// OnChange calls f after each change to a session, with the session before
// and after the change, in the order the changes are made. A new session
// comes with a zero before, a deleted one with a zero after. f runs while
// the change is being made: it must return quickly and must not call into
// the Manager (start a goroutine for that). stop ends the calls.
func (m *Manager) OnChange(f func(before, after model.Session)) (stop func()) {
	m.watchMu.Lock()
	defer m.watchMu.Unlock()
	m.watchSeq++
	id := m.watchSeq
	m.watchers = append(m.watchers, watcher{id, f})
	return func() {
		m.watchMu.Lock()
		defer m.watchMu.Unlock()
		for i, w := range m.watchers {
			if w.id == id {
				m.watchers = append(m.watchers[:i:i], m.watchers[i+1:]...)
				return
			}
		}
	}
}

// tellWatchers hands a change to OnChange's callers; with m.bmu held, so
// they hear of changes in the order they are made.
func (m *Manager) tellWatchers(before, after model.Session) {
	m.watchMu.Lock()
	ws := m.watchers
	m.watchMu.Unlock()
	for _, w := range ws {
		w.f(before, after)
	}
}
