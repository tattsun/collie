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

// Close also waits for what the sandbox does in the background for the
// Manager: starting a container in place of an old one sets off an image
// prune, whose podman would otherwise still write into the test's folders
// as they are removed.
func TestCloseWaitsForTheSandbox(t *testing.T) {
	m, p, f := isolatedWithPodman(t, "exited")
	// Its settings changed since: the next start replaces it.
	p, _ = m.st.UpdateProject(p.ID, func(x *model.Project) { x.Memory = "8g" })
	// The prune lists images (podman images) slowly, then says it did.
	f.set("hook", `case "$1" in images) sleep 0.3; echo listed >> "$d/pruned" ;; esac`)
	if err := m.ensureContainer(p, "alice", nil); err != nil {
		t.Fatal(err)
	}
	if f.count("rm") != 1 || f.count("run") != 1 {
		t.Fatalf("the old container wasn't replaced; podman:\n%s", f.get("log"))
	}
	m.Close()
	if f.get("pruned") == "" {
		t.Fatalf("Close returned before the image prune; podman:\n%s", f.get("log"))
	}
}
