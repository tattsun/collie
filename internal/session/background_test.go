package session

import (
	"testing"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// Close waits for the work going on in the background and ends the
// sessions' input queues, then starts nothing more: tests remove their
// temporary folders right after it (see closeAtEnd).
func TestCloseWaitsForBackgroundWork(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "pa", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "pa", Owner: "alice", Status: model.StatusIdle})
	d := attach(t, m, "s1")
	r, _ := m.runtime("s1")
	r.enqueue(agent.Input{Text: "hi"}, nil) // starts the session's worker
	received(t, d, 2*time.Second)

	release, done := make(chan struct{}), make(chan struct{})
	m.goBg(func() {
		<-release
		close(done)
	})
	closed := make(chan struct{})
	go func() {
		m.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("Close did not wait for the work under way")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return (the worker still running?)")
	}
	select {
	case <-done:
	default:
		t.Fatal("Close returned before the work it waited for ended")
	}

	ran := make(chan struct{})
	m.goBg(func() { close(ran) })
	select {
	case <-ran:
		t.Error("background work started after Close")
	case <-time.After(50 * time.Millisecond):
	}
	m.Close() // again: nothing to do
}
