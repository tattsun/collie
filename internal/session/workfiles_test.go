package session

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Who may browse a work folder and who may add files to it.
func TestWorkDirAccess(t *testing.T) {
	m, _ := newTestManager(t)
	iso, host, cloning := t.TempDir(), t.TempDir(), t.TempDir()
	m.st.PutProject(model.Project{ID: "iso", Name: "app", OwnerGroup: "team", Path: iso, Runtime: "container"})
	m.st.PutProject(model.Project{ID: "host", Name: "srv", OwnerGroup: "team", Path: host, Runtime: "host"})
	m.st.PutProject(model.Project{ID: "cl", Name: "cl", OwnerGroup: "team", Path: cloning, Runtime: "container", Status: model.ProjectCloning})
	m.st.PutSession(model.Session{ID: "shared", ProjectID: "iso", Owner: "alice", Shared: true, Cwd: iso})
	m.st.PutSession(model.Session{ID: "private", ProjectID: "iso", Owner: "alice", Cwd: iso})
	m.st.PutSession(model.Session{ID: "hs", ProjectID: "host", Owner: "alice", Shared: true, Cwd: host})
	alice := Actor{ID: "alice", Admin: true}
	bob := Actor{ID: "bob"}
	carol := Actor{ID: "carol"}

	if _, err := m.SessionWorkDir(bob, "private"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob opened a private session's folder: %v", err)
	}
	if _, err := m.ProjectWorkDir(carol, "iso"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an outsider opened the project's folder: %v", err)
	}
	open := func(a Actor, kind, id string) *WorkDir {
		t.Helper()
		var (
			d   *WorkDir
			err error
		)
		if kind == "session" {
			d, err = m.SessionWorkDir(a, id)
		} else {
			d, err = m.ProjectWorkDir(a, id)
		}
		if err != nil {
			t.Fatalf("%s opens %s %s: %v", a.ID, kind, id, err)
		}
		t.Cleanup(func() { d.Close() })
		return d
	}
	m.st.PutSession(model.Session{ID: "bobs", ProjectID: "iso", Owner: "bob", Shared: true, Cwd: iso})
	if d := open(bob, "session", "bobs"); !d.Writable || d.CheckWrite() != nil || d.Name != "app" {
		t.Errorf("a member in their own session: %+v", d)
	}
	// Someone else's session is view-only, for its group's owner and an
	// admin too (alice is both).
	if d := open(bob, "session", "shared"); d.Writable || !errors.Is(d.CheckWrite(), ErrViewOnly) {
		t.Errorf("a member adds files to someone else's session: %+v", d)
	}
	if d := open(alice, "session", "bobs"); d.Writable || !errors.Is(d.CheckWrite(), ErrViewOnly) {
		t.Errorf("an admin adds files to someone else's session: %+v", d)
	}
	if d := open(bob, "project", "iso"); !d.Writable {
		t.Errorf("a member adds files to the project's folder: %+v", d)
	}
	if d := open(bob, "session", "hs"); d.Writable || !errors.Is(d.CheckWrite(), ErrForbidden) {
		t.Errorf("a member adds files to a host-run project: %+v", d)
	}
	if d := open(bob, "project", "host"); d.Writable {
		t.Errorf("a member adds files to a host-run project's folder: %+v", d)
	}
	if d := open(alice, "session", "hs"); !d.Writable {
		t.Errorf("an admin in a host-run project: %+v", d)
	}
	if d := open(alice, "project", "cl"); d.Writable || d.CheckWrite() == nil {
		t.Errorf("files added while cloning: %+v", d)
	}
}

// An agent can replace its worktree with a link (the worktree folder is
// mounted into its container); the Files tab doesn't follow it.
func TestWorkDirOfSwappedWorktree(t *testing.T) {
	m, _ := newTestManager(t)
	proj := t.TempDir()
	m.st.PutProject(model.Project{ID: "iso", Name: "app", OwnerUser: "alice", Path: proj, Runtime: "container"})
	wts := filepath.Join(m.st.WorktreesDir(), "iso")
	for _, sid := range []string{"w1", "w2"} {
		if err := os.MkdirAll(filepath.Join(wts, sid), 0o755); err != nil {
			t.Fatal(err)
		}
		m.st.PutSession(model.Session{ID: sid, ProjectID: "iso", Owner: "alice", Cwd: filepath.Join(wts, sid), Worktree: true, Branch: "collie/" + sid})
	}
	if err := os.WriteFile(filepath.Join(wts, "w2", "mine.txt"), []byte("w2"), 0o644); err != nil {
		t.Fatal(err)
	}
	alice := Actor{ID: "alice"}
	d, err := m.SessionWorkDir(alice, "w2")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := d.Root.ReadFile("mine.txt"); err != nil || string(b) != "w2" || d.Name != "app-w2" {
		t.Errorf("worktree: %q %v %q", b, err, d.Name)
	}
	d.Close()
	for _, target := range []string{"/", "../w2", filepath.Join(wts, "w2")} {
		_ = os.RemoveAll(filepath.Join(wts, "w1"))
		if err := os.Symlink(target, filepath.Join(wts, "w1")); err != nil {
			t.Fatal(err)
		}
		if d, err := m.SessionWorkDir(alice, "w1"); err == nil {
			d.Close()
			t.Errorf("opened a worktree swapped for a link to %s", target)
		}
	}
	// A FIFO in its place fails at once, rather than hanging the request.
	_ = os.Remove(filepath.Join(wts, "w1"))
	if err := syscall.Mkfifo(filepath.Join(wts, "w1"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		d, err := m.SessionWorkDir(alice, "w1")
		if err == nil {
			d.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, errFolderGone) {
			t.Errorf("a FIFO for a worktree: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("opening a worktree swapped for a FIFO hangs")
	}
	_ = os.Remove(filepath.Join(wts, "w1"))
	if _, err := m.SessionWorkDir(alice, "w1"); !errors.Is(err, errFolderGone) {
		t.Errorf("a removed worktree: %v", err)
	}
}
