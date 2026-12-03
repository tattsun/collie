package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// startingSession is session "s" of a Claude agent that never answers, so
// its start waits until it is stopped. log gets a line each time the agent
// is started.
func startingSession(t *testing.T) (m *Manager, r *Runtime, log string) {
	t.Helper()
	m = newHomeTestManager(t)
	m.SetAccess(allAdmins{})
	log = filepath.Join(t.TempDir(), "started")
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho started >>'"+log+"'\nexec cat >/dev/null\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m.cfg.ClaudeBin = bin
	m.st.PutProject(model.Project{ID: "p", Name: "p", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "p", Owner: "alice", Agent: "claude", Cwd: t.TempDir()})
	r, err := m.runtime("s")
	if err != nil {
		t.Fatal(err)
	}
	return m, r, log
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %s", path)
		}
	}
}

// A session stopped while its agent is starting (Collie shutting down, its
// project stopped) is not started again. The second try a failed Claude
// start gets would run an agent that nobody stops, with the conversation
// switched between resumed and new.
func TestStopWhileStartingIsNotRetried(t *testing.T) {
	m, r, log := startingSession(t)
	res := make(chan error, 1)
	go func() {
		_, err := r.ensureDriver()
		res <- err
	}()
	waitForFile(t, log)
	r.stop()
	select {
	case err := <-res:
		if err == nil {
			t.Error("the stopped start succeeded")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the start went on after the stop")
	}
	b, _ := os.ReadFile(log)
	if n := strings.Count(string(b), "started"); n != 1 {
		t.Errorf("the agent was started %d times", n)
	}
	if s, _ := m.st.Session("s"); s.Started {
		t.Error("the session was switched to resuming a conversation")
	}
}

// When Collie shuts down while an agent starts for a message, the session
// keeps its status, for the next start to report it as interrupted (see
// interruptedByRestart) rather than as an error of its own.
func TestShutdownWhileStartingKeepsTheSession(t *testing.T) {
	m, r, log := startingSession(t)
	r.enqueue(agent.Input{Text: "hello"}, nil)
	waitForFile(t, log)
	m.Shutdown()
	m.bg.close() // waits for the session's input queue to end
	if s, _ := m.st.Session("s"); s.Status != model.StatusStarting {
		t.Errorf("status = %q", s.Status)
	}
	items, _, err := m.st.LoadItems("s")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Kind == model.KindError {
			t.Errorf("error on the timeline: %q", it.Text)
		}
	}
}
