package session

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// Own repositories in real containers: alice's session's commits are only
// in hers, bob reads its Changes in a container of its own, and continues
// it from her branch, copied into his own repository:
// COLLIE_INTEGRATION=1 go test ./internal/session -run IntegrationOwnRepo
func TestIntegrationOwnRepo(t *testing.T) {
	if os.Getenv("COLLIE_INTEGRATION") == "" {
		t.Skip("set COLLIE_INTEGRATION=1 (needs podman and the agent image)")
	}
	m, _ := newTestManager(t)
	sb := sandbox.New(sandbox.Config{Podman: "podman", DataDir: m.st.Dir()})
	if !sb.Available() || !sb.Status().Ready {
		t.Skip("podman or the agent image is not available")
	}
	m.sb = sb
	m.toolLn = map[string]net.Listener{}
	repo := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "a.txt")
	gitIn(t, repo, "commit", "-q", "-m", "a")
	p := model.Project{ID: "000000000000eeee", Name: "app", Path: repo, OwnerGroup: "team", Runtime: "container", Git: true}
	m.st.PutProject(p)

	// Each member's container, as far as git goes: the project's folder,
	// and their folder of worktrees where their containers have it.
	layout := func(uid string) []sandbox.Mount {
		dir := sb.MemberWorktrees(p.ID, uid)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return []sandbox.Mount{{Src: repo, Dst: repo, Write: true}, {Src: dir, Dst: sb.WorktreeRoot(p.ID), Write: true}}
	}
	m.gitHelper = func(p model.Project, uid string) gitutil.Ops {
		mounts := layout(uid)
		return gitutil.Helper{Run: func(timeout time.Duration, _ bool, req []byte) ([]byte, error) {
			return m.runOnceGit(p, mounts, timeout, req)
		}}
	}
	m.ownWorktrees = func(model.Project, string) bool { return true }
	shell := func(uid, dir, script string) string {
		t.Helper()
		r, err := sb.RunOnce(context.Background(), sandbox.RunSpec{
			Cmd: []string{"/bin/sh", "-c", script}, User: sandbox.ServerUser(), Dir: dir, Mounts: layout(uid), Name: "collie-it-",
			Env: []string{"HOME=/tmp", "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@e", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@e"},
		})
		if err != nil || r.Exit != 0 {
			t.Fatalf("%s in %s's container: %v %s %s", script, uid, err, r.Stdout, r.Stderr)
		}
		return strings.TrimSpace(r.Stdout)
	}

	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	s, err := m.CreateSession(alice, CreateSessionReq{ProjectID: p.ID, Agent: "claude", Worktree: true, Shared: ptr(true)})
	if err != nil {
		t.Fatal(err)
	}
	if !s.OwnRepo {
		t.Fatalf("session = %+v", s)
	}
	tip := shell("alice", s.Cwd, "echo two > b.txt && git add b.txt && git commit -qm b && git rev-parse HEAD")
	if exec.Command("git", "-C", repo, "cat-file", "-e", tip).Run() == nil {
		t.Error("alice's commit is in the project's repository")
	}
	if out := gitOutIn(t, repo, "for-each-ref", "refs/heads/collie/"); out != "" {
		t.Errorf("the project's repository has session branches: %s", out)
	}
	if out := shell("bob", "/", "git -C "+repo+" cat-file -e "+tip+" 2>&1 || echo missing"); out != "missing" {
		t.Errorf("bob's container has alice's commit: %q", out)
	}

	ch, err := m.Changes(bob, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Files) != 1 || ch.Files[0].Path != "b.txt" {
		t.Errorf("bob's view of alice's changes: %+v", ch.Files)
	}

	// What ContinueSession has createSession do (without the agent that
	// its first message would start).
	sid := "00000000000000b1"
	wt := filepath.Join(sb.WorktreeRoot(p.ID), sid)
	base, own, err := m.newWorktree(p, bob, sid, wt, "collie/"+sid[:8], CreateSessionReq{FromRev: s.Branch, fromOwner: "alice"})
	if err != nil || !own || base != tip {
		t.Fatalf("bob's worktree: base %s (want %s), own %v, %v", base, tip, own, err)
	}
	if got := shell("bob", wt, "git rev-parse HEAD && cat b.txt"); got != tip+"\ntwo" {
		t.Errorf("bob's worktree: %q", got)
	}
	if out := shell("bob", "/", "git -C "+sb.OwnRepo(p.ID)+" for-each-ref --format='%(refname)' refs/collie/"); out != "" {
		t.Errorf("left in bob's repository: %q", out)
	}
	if exec.Command("git", "-C", repo, "cat-file", "-e", tip).Run() == nil {
		t.Error("alice's commit reached the project's repository")
	}
	// alice's clean check, on her branch in her own repository.
	image, err := sb.WaitImage("", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	res, err := sb.RunCheck(context.Background(), sandbox.CheckSpec{Project: p, Image: image, Rev: s.Branch, OwnRepo: sb.OwnRepoOnServer(p.ID, "alice"),
		Command: "cat b.txt", Timeout: 2 * time.Minute, Log: &log})
	if err != nil || res.Exit != 0 || res.Commit != tip || strings.TrimSpace(log.String()) != "two" {
		t.Errorf("the check: %+v %v %q", res, err, log.String())
	}

	out, _ := exec.Command("podman", "ps", "-a", "--filter", "name=collie-git-", "--filter", "name=collie-it-", "--format", "{{.Names}}").Output()
	if strings.TrimSpace(string(out)) != "" {
		t.Errorf("left behind: %s", out)
	}
}
