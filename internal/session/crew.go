package session

import (
	"cmp"
	"slices"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// The room (web/src/room) draws each session's agent as one of its owner's
// crew: characters with a name and a look of their own, numbered from 1. A
// session keeps its crew member (Session.Crew) while it is in the room, so
// every device shows the same one, and the same few come back session after
// session.

// crewRest is how long after its last news a session is still in the room
// (the web app's RESTING): its crew member is not free for another before.
const crewRest = 30 * time.Minute

// onDuty reports whether s holds its crew member: it is in its owner's
// room, at work, with news they haven't seen or news not long ago.
func onDuty(s model.Session, now int64) bool {
	if s.Archived || s.Crew == 0 {
		return false
	}
	return inTurn(s.Status) || len(s.Tasks) > 0 || s.UnreadFor(s.Owner) || now-s.UpdatedAt < crewRest.Milliseconds()
}

// crewFor is the crew member s gets as it starts work: its own if no other
// session of its owner holds that one, else the first free one. Sessions
// of projects elsewhere (Remote) that the room shows hold theirs too. Home
// conversations get none (the room draws Home as its dog).
func (m *Manager) crewFor(s model.Session) int {
	if p, ok := m.st.Project(s.ProjectID); !ok || p.Home {
		return 0
	}
	now := model.NowMs()
	held := map[int]bool{}
	others := m.st.Sessions()
	if m.remote != nil {
		others = append(others, m.remote.Sessions(s.Owner)...)
	}
	for _, o := range others {
		if o.ID != s.ID && o.Owner == s.Owner && onDuty(o, now) {
			held[o.Crew] = true
		}
	}
	if s.Crew > 0 && !held[s.Crew] {
		return s.Crew
	}
	n := 1
	for held[n] {
		n++
	}
	return n
}

// startCrew is the crew member for sid as a turn starts on it, and whether
// that is another than it has: it had none yet, or another session took
// its own while it rested. Called with crewMu held.
func (m *Manager) startCrew(sid string) (int, bool) {
	cur, ok := m.st.Session(sid)
	if !ok || inTurn(cur.Status) && cur.Crew > 0 {
		return 0, false
	}
	n := m.crewFor(cur)
	return n, n != cur.Crew
}

// backfillCrew gives the sessions made before crews were (Crew 0, Home
// conversations aside) theirs, as if they had always had one: oldest first,
// each the first member free when it was made, a session holding its member
// until crewRest after its last news. So a crew starts out with the work it
// has already done.
func (m *Manager) backfillCrew() {
	home := map[string]bool{}
	for _, p := range m.st.Projects() {
		home[p.ID] = p.Home
	}
	byOwner := map[string][]model.Session{}
	todo := false
	for _, s := range m.st.Sessions() {
		h, ok := home[s.ProjectID]
		if !ok || h {
			continue
		}
		todo = todo || s.Crew == 0
		byOwner[s.Owner] = append(byOwner[s.Owner], s)
	}
	if !todo {
		return
	}
	rest := crewRest.Milliseconds()
	for _, list := range byOwner {
		slices.SortFunc(list, func(a, b model.Session) int { return cmp.Compare(a.CreatedAt, b.CreatedAt) })
		until := map[int]int64{} // member → when the session it is on leaves
		for _, s := range list {
			n := s.Crew
			if n == 0 {
				for n = 1; until[n] > s.CreatedAt; n++ {
				}
				m.st.UpdateSession(s.ID, func(x *model.Session) { x.Crew = n })
			}
			until[n] = max(until[n], s.UpdatedAt+rest)
		}
	}
}
