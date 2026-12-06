package session

import (
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// Each of an owner's sessions in the room gets a crew member of its own,
// the first free one; a session keeps its member from turn to turn, and
// gets another only if someone took its own while it rested.
func TestCrew(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "p", Name: "p", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutProject(model.Project{ID: "home", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true})
	now := model.NowMs()
	old := now - 2*crewRest.Milliseconds()
	put := func(id, owner string, updated int64) {
		m.st.PutSession(model.Session{ID: id, ProjectID: "p", Owner: owner, Agent: "claude", Status: model.StatusStopped, UpdatedAt: updated})
	}
	crew := func(id string) int {
		s, _ := m.st.Session(id)
		return s.Crew
	}
	start := func(id string) {
		m.setStatus(id, model.StatusRunning)
	}
	end := func(id string) {
		m.setStatus(id, model.StatusIdle)
	}

	put("a", "alice", now)
	put("b", "alice", now)
	put("c", "bob", now) // others' crews are their own
	start("a")
	start("b")
	start("c")
	if crew("a") != 1 || crew("b") != 2 || crew("c") != 1 {
		t.Fatalf("crew a=%d b=%d c=%d, want 1 2 1", crew("a"), crew("b"), crew("c"))
	}
	end("a")
	start("a") // the next turn: the same one
	if crew("a") != 1 {
		t.Errorf("a's next turn got %d, want its own 1", crew("a"))
	}
	start("a") // already at work: nothing changes
	if crew("a") != 1 {
		t.Errorf("a got %d while at work", crew("a"))
	}

	// a rests long enough to leave the room, read; its member goes to a new
	// session
	end("a")
	m.st.UpdateSession("a", func(s *model.Session) { s.UpdatedAt = old; s.SeenBy = map[string]int64{"alice": s.UnreadAt} })
	put("d", "alice", now)
	start("d")
	if crew("d") != 1 {
		t.Errorf("d got %d, want a's free 1", crew("d"))
	}
	// a comes back: its own is taken, so it gets the first free one
	start("a")
	if crew("a") != 3 {
		t.Errorf("a back got %d, want 3", crew("a"))
	}

	// unread news keeps a session in its owner's room, and its member
	m.st.UpdateSession("b", func(s *model.Session) { s.Status = model.StatusIdle; s.UpdatedAt = old; s.UnreadAt = now })
	put("e", "alice", now)
	start("e")
	if crew("e") == 2 {
		t.Errorf("e took 2, held by b's unread news")
	}

	// archived sessions free theirs
	m.st.UpdateSession("d", func(s *model.Session) { s.Archived = true })
	put("f", "alice", now)
	start("f")
	if crew("f") != 1 {
		t.Errorf("f got %d, want archived d's 1", crew("f"))
	}

	// Home conversations get none
	m.st.PutSession(model.Session{ID: "h", ProjectID: "home", Owner: "alice", Agent: "claude", Status: model.StatusStopped, UpdatedAt: now})
	start("h")
	if crew("h") != 0 {
		t.Errorf("Home conversation got crew %d", crew("h"))
	}
}

// Sessions from before crews get theirs as if they had always had one.
func TestBackfillCrew(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "p", Name: "p", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutProject(model.Project{ID: "home", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true})
	minute := int64(60_000)
	put := func(id, project string, created, updated int64) {
		m.st.PutSession(model.Session{ID: id, ProjectID: project, Owner: "alice", Agent: "claude", Status: model.StatusStopped, CreatedAt: created, UpdatedAt: updated})
	}
	put("a", "p", 0, 10*minute)          // holds 1 until 40 min
	put("b", "p", 5*minute, 6*minute)    // 2, until 36 min
	put("c", "p", 38*minute, 39*minute)  // 1 is still a's: b's 2 is free again
	put("d", "p", 41*minute, 41*minute)  // a's 1 is free
	put("h", "home", 1*minute, 2*minute) // Home: none
	put("x", "gone", 1*minute, 2*minute) // its project is gone: none
	m.backfillCrew()
	want := map[string]int{"a": 1, "b": 2, "c": 2, "d": 1, "h": 0, "x": 0}
	for id, n := range want {
		if s, _ := m.st.Session(id); s.Crew != n {
			t.Errorf("%s: crew %d, want %d", id, s.Crew, n)
		}
	}
}

// crewRemote has sessions of alice's on another server.
type crewRemote struct {
	fakeRemote
	far []model.Session
}

func (r *crewRemote) Sessions(uid string) []model.Session {
	if uid != "alice" {
		return nil
	}
	return r.far
}

// A session elsewhere that the room shows holds its crew member too: a new
// one here doesn't get it.
func TestCrewHeldElsewhere(t *testing.T) {
	m, _ := newTestManager(t)
	now := model.NowMs()
	m.SetRemote(&crewRemote{far: []model.Session{
		{ID: "far1", ProjectID: "rp", Owner: "alice", Status: model.StatusRunning, Crew: 1, UpdatedAt: now},
		{ID: "far2", ProjectID: "rp", Owner: "alice", Status: model.StatusIdle, Crew: 2, UpdatedAt: now - 2*crewRest.Milliseconds()}, // out of the room
	}})
	m.st.PutProject(model.Project{ID: "p", Name: "p", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "a", ProjectID: "p", Owner: "alice", Agent: "claude", Status: model.StatusStopped, UpdatedAt: now})
	m.setStatus("a", model.StatusRunning)
	if s, _ := m.st.Session("a"); s.Crew != 2 {
		t.Fatalf("a got crew %d, want 2 (1 is at work elsewhere, 2 left the room)", s.Crew)
	}
}
