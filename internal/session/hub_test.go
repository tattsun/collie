package session

import (
	"slices"
	"testing"
	"time"
)

// What is broadcast while a new page's state is put together comes after
// that state (the page drops what comes before it), in order.
func TestHeldMessagesComeAfterTheFirst(t *testing.T) {
	h := NewHub()
	c := NewClient("u1", "", func() {})
	c.Hold()
	h.Add(c)
	defer h.Remove(c)
	h.BroadcastWhere(map[string]any{"t": "usage", "n": 1}, func(string) bool { return true })
	h.BroadcastWhere(map[string]any{"t": "usage", "n": 2}, func(string) bool { return true })
	if len(c.Send) != 0 {
		t.Fatalf("sent before the state: %d", len(c.Send))
	}
	c.Start([]byte(`{"t":"init"}`))
	h.BroadcastWhere(map[string]any{"t": "usage", "n": 3}, func(string) bool { return true })
	var got []string
	for len(c.Send) > 0 {
		got = append(got, string(<-c.Send))
	}
	want := []string{`{"t":"init"}`, `{"n":1,"t":"usage"}`, `{"n":2,"t":"usage"}`, `{"n":3,"t":"usage"}`}
	if len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

// A page that never starts (its state couldn't be made) doesn't hold an
// unbounded backlog: past what it could have queued, it is disconnected.
func TestHoldingTooMuchDisconnects(t *testing.T) {
	killed := make(chan struct{})
	c := NewClient("u1", "", func() { close(killed) })
	c.Hold()
	for range cap(c.Send) + 1 {
		c.Enqueue([]byte(`{}`))
	}
	<-killed
	c.Start([]byte(`{"t":"init"}`))
	if len(c.Send) != 0 {
		t.Fatalf("a disconnected client got %d messages", len(c.Send))
	}
}

// Who has Collie in front of them, and the sessions their pages show: not
// those with only a hidden page, or one nobody touched for long.
func TestHubWatching(t *testing.T) {
	h := NewHub()
	page := func(uid string, p Page) {
		c := NewClient(uid, "", func() {})
		c.since = time.Now().Add(-time.Hour)
		h.Add(c)
		c.SetPresence(p)
	}
	page("alice", Page{Visible: true, Session: "s1"})
	page("alice", Page{Visible: true, Session: "s2", Idle: 10 * time.Minute})
	page("alice", Page{Session: "s3"})
	page("bob", Page{Visible: true})
	page("carol", Page{Session: "s4"})
	page("dave", Page{Visible: true, Session: "s5", Idle: time.Hour})
	// Just opened, not touched yet.
	c := NewClient("erin", "", func() {})
	h.Add(c)
	c.SetPresence(Page{Visible: true, Session: "s6", Idle: 24 * time.Hour})
	got := h.Watching(30 * time.Minute)
	slices.Sort(got["alice"])
	if _, ok := got["bob"]; len(got) != 3 || !slices.Equal(got["alice"], []string{"s1", "s2"}) || !ok || !slices.Equal(got["erin"], []string{"s6"}) {
		t.Errorf("watching: %v", got)
	}
}
