package session

import (
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

func TestNotifyOnStatusChanges(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "pa", OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "pa", Owner: "alice", Status: model.StatusStopped})
	got := make(chan string, 10)
	m.Notify = func(s model.Session, ev string) { got <- s.Status + ":" + ev }
	expect := func(want string) {
		t.Helper()
		select {
		case ev := <-got:
			if ev != want {
				t.Fatalf("event %q, want %q", ev, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no event, want %q", want)
		}
	}
	// What the session says it waits for, for the page's notifications:
	// what Web Push says.
	waits := func(want string) {
		t.Helper()
		if s, _ := m.st.Session("s1"); s.Waits != want {
			t.Fatalf("waits %q, want %q", s.Waits, want)
		}
	}
	quiet := func() {
		t.Helper()
		select {
		case ev := <-got:
			t.Fatalf("unexpected event %q", ev)
		case <-time.After(50 * time.Millisecond):
		}
	}

	m.setStatus("s1", model.StatusStarting)
	m.setStatus("s1", model.StatusRunning)
	quiet()
	m.setStatus("s1", model.StatusWaiting)
	expect("waiting:approval")
	waits(model.WaitsApproval)
	m.setStatus("s1", model.StatusWaiting)
	quiet()
	m.setStatus("s1", model.StatusRunning)
	waits("")
	m.setStatus("s1", model.StatusIdle)
	expect("idle:done")
	m.setStatus("s1", model.StatusStopped) // idle timeout: not news
	m.setStatus("s1", model.StatusIdle)
	quiet()

	// A question is told apart from an approval.
	r, _ := m.runtime("s1")
	r.mu.Lock()
	r.loaded = true
	r.items = []*model.Item{
		{ID: "a1", Kind: model.KindApproval, Ask: &model.Ask{State: "answered"}},
		{ID: "q1", Kind: model.KindQuestion, Ask: &model.Ask{State: "pending"}},
	}
	r.mu.Unlock()
	m.setStatus("s1", model.StatusRunning)
	m.setStatus("s1", model.StatusWaiting)
	expect("waiting:question")
	waits(model.WaitsQuestion)

	// Answered, and an approval asked while still waiting: that is what it
	// waits for now.
	r.mu.Lock()
	r.items[1].Ask.State = "answered"
	r.items = append(r.items, &model.Item{ID: "a2", Kind: model.KindApproval, Ask: &model.Ask{State: "pending"}})
	r.mu.Unlock()
	m.setStatus("s1", model.StatusWaiting)
	quiet()
	waits(model.WaitsApproval)

	m.setStatus("s1", model.StatusError)
	expect("error:error")
	waits("")
	m.setStatus("s1", model.StatusError)
	quiet()
}

// A quiet session's owner hears only when it waits for them: whoever
// started it tells them how its turns end.
func TestQuietSessionsNotifyOnlyWhenWaiting(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "pa", OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "q1", ProjectID: "pa", Owner: "alice", Status: model.StatusStopped, Quiet: true})
	got := make(chan string, 10)
	m.Notify = func(s model.Session, ev string) { got <- s.Status + ":" + ev }
	quiet := func(what string) {
		t.Helper()
		select {
		case ev := <-got:
			t.Fatalf("%s: event %q", what, ev)
		case <-time.After(50 * time.Millisecond):
		}
	}
	m.setStatus("q1", model.StatusRunning)
	m.setStatus("q1", model.StatusIdle)
	quiet("turn done")
	m.setStatus("q1", model.StatusRunning)
	m.setStatusOutcome("q1", model.StatusIdle, turnFail{kind: "limit"})
	quiet("usage limit")
	m.setStatus("q1", model.StatusRunning)
	m.setStatus("q1", model.StatusError)
	quiet("error")
	if s, _ := m.st.Session("q1"); !s.UnreadFor("alice") {
		t.Error("a quiet session's turn end must still be unread")
	}
	m.setStatus("q1", model.StatusRunning)
	m.setStatus("q1", model.StatusWaiting)
	select {
	case ev := <-got:
		if ev != "waiting:approval" {
			t.Fatalf("event %q, want waiting:approval", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no notification of a quiet session waiting for its owner")
	}

	// Cut off by Collie's restart: not told either.
	m.updateSession("q1", func(s *model.Session) { s.Status = model.StatusError })
	m.restarted = []string{"q1"}
	m.ReportRestart()
	quiet("restart")
}

func TestForeground(t *testing.T) {
	h := NewHub()
	c := NewClient("alice", "h1", func() {})
	h.Add(c)
	if h.Foreground("alice", "p1") {
		t.Fatal("foreground before any report")
	}
	c.SetPresence(Page{Visible: true, PushID: "p1"})
	if !h.Foreground("alice", "p1") || h.Foreground("bob", "p1") || h.Foreground("alice", "p2") || h.Foreground("alice", "") {
		t.Fatal("foreground must match the user and the browser")
	}
	c.SetPresence(Page{PushID: "p1"})
	if h.Foreground("alice", "p1") {
		t.Fatal("hidden page counted as foreground")
	}
	c.SetPresence(Page{Visible: true, PushID: "p1"})
	c.mu.Lock()
	c.visAt = time.Now().Add(-foregroundTTL - time.Second) // a page frozen in the background stops reporting
	c.mu.Unlock()
	if h.Foreground("alice", "p1") {
		t.Fatal("a stale report counted as foreground")
	}
	c.SetPresence(Page{Visible: true, PushID: "p1"})
	h.Remove(c)
	if h.Foreground("alice", "p1") {
		t.Fatal("a closed connection counted as foreground")
	}
}

// A user is using Collie while a page of theirs is visible, focused and
// touched within ActiveIdle, whether or not its browser gets Web Push.
func TestPresence(t *testing.T) {
	h := NewHub()
	c := NewClient("alice", "h1", func() {})
	h.Add(c)
	if h.Presence("alice").Active {
		t.Fatal("in use before any report")
	}
	inUse := Page{Visible: true, Focused: true, Idle: 10 * time.Second, Session: "s1"}
	c.SetPresence(inUse)
	p := h.Presence("alice")
	if !p.Active || p.Notifies || !p.Shows("s1") || p.Shows("s2") || h.Presence("bob").Active {
		t.Fatalf("presence %+v", p)
	}
	for what, pg := range map[string]Page{
		"hidden":      {Focused: true, Session: "s1"},
		"not focused": {Visible: true, Session: "s1"},
		"idle":        {Visible: true, Focused: true, Idle: ActiveIdle + time.Second, Session: "s1"},
	} {
		c.SetPresence(pg)
		if p := h.Presence("alice"); p.Active || p.Shows("s1") {
			t.Fatalf("%s page counted as in use: %+v", what, p)
		}
	}
	// A second page of theirs, in use and showing notifications.
	c2 := NewClient("alice", "h2", func() {})
	h.Add(c2)
	c.SetPresence(inUse)
	c2.SetPresence(Page{Visible: true, Focused: true, Notifies: true, PushID: "p2"})
	if p := h.Presence("alice"); !p.Active || !p.Notifies || !p.Shows("s1") {
		t.Fatalf("two pages: %+v", p)
	}
	h.Remove(c2)
	c.mu.Lock()
	c.visAt = time.Now().Add(-foregroundTTL - time.Second) // frozen in the background, without a word
	c.mu.Unlock()
	if h.Presence("alice").Active {
		t.Fatal("a stale report counted as in use")
	}
	c.SetPresence(inUse)
	h.Remove(c)
	if h.Presence("alice").Active {
		t.Fatal("a closed connection counted as in use")
	}
}
