package session

import (
	"encoding/json"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// watchRemote is a Remote whose sessions Home conversations here can
// watch, as a build would relay it.
type watchRemote struct {
	toolsRemote
}

func (r *watchRemote) WatchRemote(a Actor, sid string, on bool) (bool, error) {
	return r.other.WatchElsewhere(a.ID, sid, on)
}

// farNotes passes the other server's notifications to this one.
type farNotes struct {
	to *Manager
	up *atomic.Bool
}

func (f farNotes) Reachable() bool                     { return f.up.Load() }
func (f farNotes) Tell(uid string, notes []model.Note) { f.to.NotesFromElsewhere(uid, notes) }

// Home watches sessions on another server: that server watches them for
// it and passes the notifications on.
func TestHomeWatchesSessionsElsewhere(t *testing.T) {
	fastNotes(t, 20*time.Millisecond, 0, 30)
	m := homeFixture(t)
	home := attach(t, m, "h1")
	far, _ := newTestManager(t)
	far.toolLn = map[string]net.Listener{}
	far.st.PutProject(model.Project{ID: "fp", Name: "beta", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	far.st.PutSession(model.Session{ID: "f1", ProjectID: "fp", Owner: "alice", Title: "far work", Status: model.StatusIdle})
	m.SetRemote(&watchRemote{toolsRemote{other: far}})
	var up atomic.Bool
	up.Store(true)
	far.SetNotesElsewhere(farNotes{to: m, up: &up})
	tc := homeConn("alice", "h1")

	if text, isErr := callOn(t, m, tc, "watch_session", map[string]any{"session": "f1"}); isErr || !strings.Contains(text, "on another server") {
		t.Fatalf("watch_session: %s", text)
	}
	if h, _ := m.st.Session("h1"); !slices.Contains(h.Watching, "f1") {
		t.Fatalf("h1 watches %v", h.Watching)
	}
	s, _ := far.st.Session("f1")
	if !slices.Equal(s.WatchedElsewhere, []string{"alice"}) || s.ForUser("alice").WatchedElsewhere != nil {
		t.Fatalf("there: %v", s.WatchedElsewhere)
	}
	if text, _ := callOn(t, m, tc, "watch_session", nil); !strings.Contains(text, "f1, on another server") {
		t.Errorf("watch list: %s", text)
	}

	// Its turn ends there: Home here hears of it, and the user isn't
	// notified there besides while Home can be told.
	r, _ := far.runtime("f1")
	far.setStatus("f1", model.StatusRunning)
	r.sinkPut(&model.Item{ID: "x1", Kind: model.KindText, Text: "Done there.", Done: true})
	r.sinkPut(&model.Item{ID: "r1", Kind: model.KindResult, Done: true, Result: &model.Result{Status: "success"}})
	far.setStatus("f1", model.StatusIdle)
	in := received(t, home, 2*time.Second)
	if !strings.Contains(in.Text, `"far work" (session f1, project beta) finished its turn`) || !strings.Contains(in.Text, "Done there.") {
		t.Errorf("notification:\n%s", in.Text)
	}
	s, _ = far.st.Session("f1")
	if !far.homeFollows(s) {
		t.Error("Home elsewhere doesn't count as following it")
	}
	up.Store(false)
	if far.homeFollows(s) {
		t.Error("counted while it can't be told")
	}
	up.Store(true)

	// Unwatched here: there too, and nothing more is told.
	if text, isErr := callOn(t, m, tc, "unwatch_session", map[string]any{"session": "f1"}); isErr {
		t.Fatalf("unwatch: %s", text)
	}
	waitUntil(t, "unwatched there", func() bool { s, _ := far.st.Session("f1"); return len(s.WatchedElsewhere) == 0 })
	far.setStatus("f1", model.StatusRunning)
	far.setStatus("f1", model.StatusIdle)
	nothing(t, home, 200*time.Millisecond)

	// Someone who can't see it there can't watch it; nor a session nowhere.
	if text, isErr := callOn(t, m, homeConn("bob", "hb1"), "watch_session", map[string]any{"session": "f1"}); !isErr || !strings.Contains(text, "no session") {
		t.Errorf("bob: %s", text)
	}
	if text, isErr := callOn(t, m, tc, "watch_session", map[string]any{"session": "nope"}); !isErr || !strings.Contains(text, "no session") {
		t.Errorf("nowhere: %s", text)
	}

	// A session Home starts there is watched from the start: its agent
	// can't start (no podman), and Home hears of it.
	text, isErr := callOn(t, m, tc, "start_session", map[string]any{"project": "beta", "prompt": "build it there"})
	var out struct {
		ID      string `json:"id"`
		Watched bool   `json:"watched"`
	}
	if isErr || json.Unmarshal([]byte(text), &out) != nil || !out.Watched {
		t.Fatalf("start_session: %s", text)
	}
	if h, _ := m.st.Session("h1"); !slices.Contains(h.Watching, out.ID) {
		t.Errorf("not watching what it started: %v", h.Watching)
	}
	in = received(t, home, 5*time.Second)
	if !strings.Contains(in.Text, "build it there") || !strings.Contains(in.Text, "stopped with an error") {
		t.Errorf("notification:\n%s", in.Text)
	}
	// Without a conversation to tell, nothing is watched.
	text, _ = callOn(t, m, homeConn("alice", ""), "start_session", map[string]any{"project": "beta", "prompt": "unwatched"})
	out.Watched = false
	if json.Unmarshal([]byte(text), &out) != nil || out.Watched {
		t.Fatalf("start_session without a conversation: %s", text)
	}
	if s, _ := far.st.Session(out.ID); len(s.WatchedElsewhere) > 0 {
		t.Errorf("watched there: %v", s.WatchedElsewhere)
	}
	waitUntil(t, "its agent failed", func() bool { s, _ := far.st.Session(out.ID); return s.Status == model.StatusError })
}

// After many notifications about one session, the server with it stops
// watching, and Home here hears that it did.
func TestHomeWatchElsewhereIsCapped(t *testing.T) {
	fastNotes(t, 10*time.Millisecond, 0, 2)
	m := homeFixture(t)
	home := attach(t, m, "h1")
	far, _ := newTestManager(t)
	far.st.PutProject(model.Project{ID: "fp", Name: "beta", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	far.st.PutSession(model.Session{ID: "f1", ProjectID: "fp", Owner: "alice", Title: "far work", Status: model.StatusIdle})
	m.SetRemote(&watchRemote{toolsRemote{other: far}})
	var up atomic.Bool
	up.Store(true)
	far.SetNotesElsewhere(farNotes{to: m, up: &up})
	if _, err := m.toolWatch(Actor{ID: "alice"}, "h1", "f1"); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		far.setStatus("f1", model.StatusRunning)
		far.setStatus("f1", model.StatusIdle)
		in := received(t, home, 2*time.Second)
		if i == 1 && !strings.Contains(in.Text, "is no longer watched") {
			t.Errorf("second notification:\n%s", in.Text)
		}
	}
	if s, _ := far.st.Session("f1"); len(s.WatchedElsewhere) > 0 {
		t.Errorf("still watched there: %v", s.WatchedElsewhere)
	}
	if h, _ := m.st.Session("h1"); slices.Contains(h.Watching, "f1") {
		t.Errorf("still in the watch list: %v", h.Watching)
	}
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
	}
}

func TestWatchStartedSaysWhyNot(t *testing.T) {
	m := homeFixture(t)
	text := "{\n  \"id\": \"f9\",\n  \"title\": \"x\",\n  \"watched\": true\n}"
	// A conversation that is gone can't watch it.
	got := m.watchStarted(Actor{ID: "alice"}, "gone", text)
	var out map[string]any
	if err := json.Unmarshal([]byte(got), &out); err != nil || out["watched"] != false || out["watchError"] == nil {
		t.Fatalf("%s (%v)", got, err)
	}
	if got := m.watchStarted(Actor{ID: "alice"}, "h1", text); got != text {
		t.Errorf("watched: %s", got)
	}
	if h, _ := m.st.Session("h1"); !slices.Contains(h.Watching, "f9") {
		t.Errorf("h1 watches %v", h.Watching)
	}
}
