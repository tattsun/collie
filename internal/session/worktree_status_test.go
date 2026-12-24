package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
)

// Before a session is deleted, Collie says what its worktree holds: the
// uncommitted files that go with it, and its commits (pushed or not), which
// stay on its branch. Answered by git in the container (the helper).
func TestWorktreeStatus(t *testing.T) {
	m, _ := newTestManager(t)
	gitInProcess(m)
	origin := t.TempDir()
	gitIn(t, origin, "init", "-q", "--bare", "-b", "main")
	repo := filepath.Join(t.TempDir(), "repo")
	gitIn(t, filepath.Dir(repo), "clone", "-q", origin, repo)
	write := func(dir, name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(repo, "a.txt")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-qm", "init")
	gitIn(t, repo, "push", "-q", "origin", "HEAD:main")
	base := gitutil.HeadCommit(repo)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "collie/s1", wt, base)

	write(wt, "pushed.txt")
	gitIn(t, wt, "add", ".")
	gitIn(t, wt, "commit", "-qm", "pushed")
	gitIn(t, wt, "push", "-q", "origin", "collie/s1")
	write(wt, "local.txt")
	gitIn(t, wt, "add", ".")
	gitIn(t, wt, "commit", "-qm", "not pushed")
	if err := os.WriteFile(filepath.Join(wt, "a.txt"), []byte("changed\n"), 0o644); err != nil { // not committed
		t.Fatal(err)
	}
	write(wt, "draft.txt") // untracked

	m.st.PutProject(model.Project{ID: "pa", OwnerUser: "alice", Path: repo, Runtime: "container"})
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "pa", Owner: "alice", Cwd: wt, Base: base, Worktree: true, Branch: "collie/s1"})
	m.st.PutSession(model.Session{ID: "s2", ProjectID: "pa", Owner: "alice", Cwd: repo})

	st, err := m.WorktreeStatus(Actor{ID: "alice"}, "s1")
	if err != nil {
		t.Fatal(err)
	}
	want := WorktreeStatus{Worktree: true, Branch: "collie/s1", Uncommitted: 2, Commits: 2, Unpushed: 1}
	if st != want {
		t.Fatalf("status = %+v, want %+v", st, want)
	}
	if st, err := m.WorktreeStatus(Actor{ID: "alice"}, "s2"); err != nil || st.Worktree {
		t.Fatalf("without a worktree: %+v %v", st, err)
	}
	if _, err := m.WorktreeStatus(Actor{ID: "carol"}, "s1"); err == nil {
		t.Fatal("someone who can't see the session asked")
	}
}
