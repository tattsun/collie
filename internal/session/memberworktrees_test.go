package session

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/workfs"
)

// Worktrees in their owners' folders (sandbox/worktrees.go): a container
// is told only of its user's own sessions, and Collie's own reading (the
// Files tab, sizes, leftovers) follows each path's link to its folder.
func TestWorktreesInTheirOwnersFolders(t *testing.T) {
	m, _ := newTestManager(t)
	m.sb = sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: m.st.Dir()})
	m.toolLn = map[string]net.Listener{}
	p := model.Project{ID: "000000000000aaaa", Name: "app", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container"}
	m.st.PutProject(p)
	root := m.sb.WorktreeRoot(p.ID)
	wt := func(sid, owner string, shared bool) model.Session {
		t.Helper()
		s := model.Session{ID: sid, ProjectID: p.ID, Owner: owner, Agent: "claude", Shared: shared, Worktree: true, Cwd: filepath.Join(root, sid)}
		dir := filepath.Join(m.sb.MemberWorktrees(p.ID, owner), sid)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "work.txt"), make([]byte, 50<<10), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := m.sb.LinkWorktree(p.ID, owner, s.Cwd); err != nil {
			t.Fatal(err)
		}
		m.st.PutSession(s)
		return s
	}
	mine := wt("00000000000000a1", "alice", false)
	theirs := wt("00000000000000b1", "bob", true)
	private := wt("00000000000000b2", "bob", false)
	m.st.PutSession(model.Session{ID: "00000000000000a2", ProjectID: p.ID, Owner: "alice", Agent: "claude", Cwd: p.Path})

	sp, err := m.specFor(p, "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(sp.SessionDirs)
	if want := []string{mine.Cwd, p.Path}; !slices.Equal(sp.SessionDirs, sortedCopy(want)) {
		t.Errorf("alice's container is told of %q, want %q", sp.SessionDirs, want)
	}

	alice := Actor{ID: "alice", Name: "alice"}
	for _, s := range []model.Session{mine, theirs} {
		d, err := m.SessionWorkDir(alice, s.ID)
		if err != nil {
			t.Fatalf("%s: %v", s.ID, err)
		}
		l, err := workfs.List(context.Background(), d.Root, ".")
		d.Root.Close()
		if err != nil || len(l.Entries) != 1 || l.Entries[0].Name != "work.txt" {
			t.Errorf("%s: %+v %v", s.ID, l, err)
		}
		if d.Writable != (s.Owner == "alice") {
			t.Errorf("%s: writable %v", s.ID, d.Writable)
		}
	}
	if _, err := m.SessionWorkDir(alice, private.ID); err == nil {
		t.Error("alice opened bob's private session")
	}

	// A folder no session has any more is a leftover; the others aren't.
	orphan := filepath.Join(m.sb.MemberWorktrees(p.ID, "bob"), "00000000000000b9")
	if err := os.MkdirAll(orphan, 0o700); err != nil {
		t.Fatal(err)
	}
	rep := m.scanStorage(context.Background())
	var left []string
	for _, l := range rep.Leftovers {
		left = append(left, l.Path)
	}
	if !slices.Equal(left, []string{orphan}) {
		t.Errorf("leftovers %q, want only %s", left, orphan)
	}
	for _, ss := range rep.Sessions {
		if ss.ID == mine.ID && ss.Worktree < 50<<10 {
			t.Errorf("alice's worktree counts %d bytes", ss.Worktree)
		}
	}
}

func sortedCopy(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}

// Every member's worktrees get Collie's lock from whoever's container
// starts next, each once; a failure (an older Collie in the container)
// leaves them to the next start.
func TestLockOldWorktrees(t *testing.T) {
	m, _ := newTestManager(t)
	var mu sync.Mutex
	var logs []string
	fail := false
	m.gitHelper = func(_ model.Project, uid string) gitutil.Ops {
		if fail {
			return failingLock{fakeContainerGit{uid, &mu, &logs}}
		}
		return fakeContainerGit{uid, &mu, &logs}
	}
	p := model.Project{ID: "000000000000dddd", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container", Git: true}
	m.st.PutProject(p)
	add := func(sid, owner string) {
		m.st.PutSession(model.Session{ID: sid, ProjectID: p.ID, Owner: owner, Worktree: true, Cwd: filepath.Join(m.st.WorktreesDir(), p.ID, sid)})
	}
	add("00000000000000a1", "alice")
	add("00000000000000b1", "bob")
	m.st.PutSession(model.Session{ID: "00000000000000b2", ProjectID: p.ID, Owner: "bob", Worktree: true, WorktreeRemoved: true, Cwd: filepath.Join(m.st.WorktreesDir(), p.ID, "00000000000000b2")})

	fail = true
	m.lockOldWorktrees(p, "alice")
	fail = false
	m.lockOldWorktrees(p, "alice")
	m.lockOldWorktrees(p, "bob")
	add("00000000000000b3", "bob")
	m.lockOldWorktrees(p, "alice")
	// Made again (a restore), maybe by an older Collie: locked again.
	m.lockAgain(p.ID, filepath.Join(m.st.WorktreesDir(), p.ID, "00000000000000a1"))
	m.lockOldWorktrees(p, "bob")
	if want := []string{"lock 2 as alice", "lock 1 as alice", "lock 1 as bob"}; !slices.Equal(logs, want) {
		t.Errorf("got %q, want %q", logs, want)
	}
}

type failingLock struct{ fakeContainerGit }

func (failingLock) LockWorktrees(string, []string) error {
	return errors.New(`unknown operation "lock-worktrees"`)
}
