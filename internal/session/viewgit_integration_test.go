package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

func init() {
	// RunOnce puts this test binary in the container as Collie's own
	// (os.Executable): there it answers as `collie git-helper`.
	if len(os.Args) > 1 && os.Args[1] == "git-helper" {
		os.Exit(gitutil.ServeHelper(os.Stdin, os.Stdout))
	}
}

// Git reads another member's worktree in a real container of its own,
// with the repository and that worktree read-only:
// COLLIE_INTEGRATION=1 go test ./internal/session -run IntegrationViewGit
func TestIntegrationViewGit(t *testing.T) {
	if os.Getenv("COLLIE_INTEGRATION") == "" {
		t.Skip("set COLLIE_INTEGRATION=1 (needs podman and the agent image)")
	}
	m, _ := newTestManager(t)
	sb := sandbox.New(sandbox.Config{Podman: "podman", DataDir: m.st.Dir()})
	if !sb.Available() || !sb.Status().Ready {
		t.Skip("podman or the agent image is not available")
	}
	m.sb = sb
	repo, sprung := trapRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "a.txt")
	gitIn(t, repo, "commit", "-q", "-m", "a")
	base := strings.TrimSpace(gitOutIn(t, repo, "rev-parse", "HEAD"))
	_ = os.Remove(sprung)
	p := model.Project{ID: "000000000000bbbb", Name: "app", Path: repo, OwnerGroup: "team", Runtime: "container", Git: true}
	m.st.PutProject(p)

	// bob's worktree, as his container made it: git knows it by its path,
	// its folder is in his folder of worktrees, and the path links there.
	s := model.Session{ID: "00000000000000b1", ProjectID: p.ID, Owner: "bob", Agent: "claude", Shared: true, Worktree: true,
		Cwd: filepath.Join(sb.WorktreeRoot(p.ID), "00000000000000b1"), Branch: "collie/00000000", Base: base}
	if err := gitutil.AddWorktree(repo, s.Cwd, s.Branch, base); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(sb.MemberWorktrees(p.ID, "bob"), filepath.Base(s.Cwd))
	if err := os.MkdirAll(filepath.Dir(real), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(s.Cwd, real); err != nil {
		t.Fatal(err)
	}
	if err := sb.LinkWorktree(p.ID, "bob", s.Cwd); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "b.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, real, "add", "b.txt")
	gitIn(t, real, "commit", "-q", "-m", "b")
	_ = os.WriteFile(filepath.Join(real, "a.txt"), []byte("one, changed\n"), 0o644)
	_ = os.WriteFile(filepath.Join(real, "new.txt"), []byte("not committed\n"), 0o644)
	m.st.PutSession(s)
	_ = os.Remove(sprung)
	index := filepath.Join(repo, ".git", "worktrees", filepath.Base(s.Cwd), "index")
	before, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}

	alice := Actor{ID: "alice", Name: "alice"}
	ch, err := m.Changes(alice, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, f := range ch.Files {
		files = append(files, f.Path)
	}
	if got := strings.Join(files, ","); !strings.Contains(got, "a.txt") || !strings.Contains(got, "b.txt") || !strings.Contains(got, "new.txt") {
		t.Errorf("changes since the branch began: %q", got)
	}
	st, err := m.WorktreeStatus(alice, s.ID)
	if err != nil || st.Uncommitted != 2 || st.Commits != 1 {
		t.Errorf("status: %+v %v", st, err)
	}
	if after, err := os.Stat(index); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("the worktree's index was written: %v", err)
	}
	if b, err := os.ReadFile(sprung); err == nil {
		t.Errorf("the repository's hooks or fsmonitor ran: %s", b)
	}
}

func gitOutIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}
