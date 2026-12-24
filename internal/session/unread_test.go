package session

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/store"
)

// Read state is per user: one member opening a shared session leaves it
// unread for the others, and it is never sent along.
func TestUnreadPerUser(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "pt", OwnerGroup: "team"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "pt", Owner: "alice", Shared: true, Status: model.StatusRunning})
	unread := func(uid string) bool {
		for _, s := range m.VisibleSessions(uid) {
			if s.ID == "s" {
				return s.Unread
			}
		}
		t.Fatalf("%s doesn't see the session", uid)
		return false
	}
	if unread("alice") || unread("bob") {
		t.Fatal("unread before anything happened")
	}

	m.setStatus("s", model.StatusIdle) // the turn ended
	if !unread("alice") || !unread("bob") {
		t.Fatal("a finished turn should be unread for both")
	}
	m.Seen(Actor{ID: "alice"}, "s")
	if unread("alice") || !unread("bob") {
		t.Fatalf("after alice saw it: alice %v, bob %v", unread("alice"), unread("bob"))
	}
	m.Seen(Actor{ID: "carol"}, "s") // can't see it: nothing changes
	if s, _ := m.st.Session("s"); len(s.SeenBy) != 1 {
		t.Fatalf("seen by %v", s.SeenBy)
	}

	// Who read it when goes nowhere: not in the session's JSON, not in
	// what clients get.
	s, _ := m.st.Session("s")
	b, _ := json.Marshal(s.ForUser("bob"))
	if strings.Contains(string(b), "alice") && strings.Contains(string(b), "seen") {
		t.Fatalf("read state leaked: %s", b)
	}
	bobC, aliceC := NewClient("bob", "", func() {}), NewClient("alice", "", func() {})
	m.hub.Add(bobC)
	m.hub.Add(aliceC)
	defer m.hub.Remove(bobC)
	defer m.hub.Remove(aliceC)
	m.Seen(Actor{ID: "bob"}, "s")
	// Each gets their own read state.
	last := func(c *Client) model.Session {
		t.Helper()
		var msg struct {
			Session model.Session `json:"session"`
		}
		for {
			select {
			case b := <-c.Send:
				if strings.Contains(string(b), "seen") {
					t.Fatalf("read state sent: %s", b)
				}
				_ = json.Unmarshal(b, &msg)
			default:
				return msg.Session
			}
		}
	}
	if a, b := last(aliceC), last(bobC); a.Unread || b.Unread {
		t.Fatalf("after bob saw it: alice got %v, bob got %v", a.Unread, b.Unread)
	}
	m.setStatus("s", model.StatusRunning)
	m.setStatus("s", model.StatusIdle) // the next turn: unread for both again
	if !unread("alice") || !unread("bob") {
		t.Fatal("a new turn should be unread for both again")
	}
	if a, b := last(aliceC), last(bobC); !a.Unread || !b.Unread {
		t.Fatalf("after the next turn: alice got %v, bob got %v", a.Unread, b.Unread)
	}

	// It is kept across restarts.
	m.Seen(Actor{ID: "bob"}, "s")
	if err := m.st.Flush(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(m.st.Dir())
	if err != nil {
		t.Fatal(err)
	}
	s, _ = st.Session("s")
	if s.UnreadFor("bob") || !s.UnreadFor("alice") {
		t.Fatalf("after a restart: %+v", s)
	}
}

// Sessions that were unread before read state was per user are unread for
// everyone.
func TestUnreadMigrated(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutSession(model.Session{ID: "old", ProjectID: "p", Owner: "alice", Unread: true, UpdatedAt: 1000})
	m.st.PutSession(model.Session{ID: "read", ProjectID: "p", Owner: "alice", UpdatedAt: 1000})
	m.migrateUnread()
	s, _ := m.st.Session("old")
	if s.Unread || !s.UnreadFor("alice") || !s.UnreadFor("bob") {
		t.Fatalf("migrated: %+v", s)
	}
	if s, _ := m.st.Session("read"); s.UnreadFor("alice") {
		t.Fatalf("a read session became unread: %+v", s)
	}
}

// A turn that ends with an error says so on the session, and its owner is
// told it failed, not that it finished.
func TestFailedTurn(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "pa", OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "pa", Owner: "alice", Status: model.StatusIdle})
	var mu sync.Mutex
	events := make(chan string, 8)
	m.Notify = func(_ model.Session, ev string) {
		mu.Lock()
		defer mu.Unlock()
		events <- ev
	}
	running(t, m, "s")
	r, _ := m.runtime("s")
	sk := r.cur
	turn := func(res *model.Result) {
		t.Helper()
		sk.Status(model.StatusRunning)
		r.sinkPut(&model.Item{ID: "u-" + model.NewID(), Kind: model.KindUser, Text: "go"}) // as Send does
		if res != nil {
			sk.Put(&model.Item{ID: "res-" + model.NewID(), Kind: model.KindResult, Done: true, Result: res})
		}
		sk.Status(model.StatusIdle)
	}
	next := func() string {
		t.Helper()
		for {
			ev := <-events
			if ev == "done" || ev == "error" {
				return ev
			}
		}
	}
	got := func() model.Session { s, _ := m.st.Session("s"); return s }

	turn(&model.Result{IsError: true, Limit: true, ResetsAt: 1764658800000})
	if s := got(); s.Status != model.StatusIdle || s.Failed != "limit" || s.ResetsAt != 1764658800000 {
		t.Fatalf("after the limit: %+v", s)
	}
	if ev := next(); ev != "error" {
		t.Fatalf("notified %q", ev)
	}
	turn(&model.Result{Status: "error_max_turns", IsError: true})
	if s := got(); s.Failed != "error" || s.ResetsAt != 0 {
		t.Fatalf("after max turns: %+v", s)
	}
	if ev := next(); ev != "error" {
		t.Fatalf("notified %q", ev)
	}
	// Starting the next turn clears it; an interrupted turn didn't fail.
	sk.Status(model.StatusRunning)
	if s := got(); s.Failed != "" {
		t.Fatalf("still failed while running: %+v", s)
	}
	turn(&model.Result{Status: "error_during_execution", IsError: true})
	if s := got(); s.Failed != "" {
		t.Fatalf("an interrupted turn failed: %+v", s)
	}
	if ev := next(); ev != "done" {
		t.Fatalf("notified %q", ev)
	}
	turn(&model.Result{Status: "success"})
	if s := got(); s.Failed != "" {
		t.Fatalf("a good turn failed: %+v", s)
	}
	if ev := next(); ev != "done" {
		t.Fatalf("notified %q", ev)
	}
}
