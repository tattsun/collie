package session

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// repoGit is container git that notes which repository each operation on
// a worktree is asked of.
type repoGit struct {
	fakeContainerGit
	repos *[]string
}

func (f repoGit) at(op, repo string) {
	f.mu.Lock()
	*f.repos = append(*f.repos, op+" in "+filepath.Base(repo))
	f.mu.Unlock()
}

func (f repoGit) RetireWorktree(repo, path string, o gitutil.RetireOpts) (gitutil.Retired, error) {
	f.at("retire", repo)
	return f.fakeContainerGit.RetireWorktree(repo, path, o)
}
func (f repoGit) ParkWorktree(repo, path string, o gitutil.ParkOpts) (gitutil.Parked, error) {
	f.at("park", repo)
	return f.fakeContainerGit.ParkWorktree(repo, path, o)
}
func (f repoGit) RestoreWorktree(repo, path, branch, tip, keep string) (gitutil.Restored, error) {
	f.at("restore", repo)
	return f.fakeContainerGit.RestoreWorktree(repo, path, branch, tip, keep)
}
func (f repoGit) OwnWorktree(shared, own, path, branch string, o gitutil.OwnOpts) (string, error) {
	f.at("own-worktree of "+filepath.Base(shared), own)
	return f.fakeContainerGit.OwnWorktree(shared, own, path, branch, o)
}
func (f repoGit) WorktreeStates(repo string, o gitutil.StatesOpts) (gitutil.States, error) {
	f.at("states", repo)
	res := gitutil.States{Default: "origin/main"}
	for _, w := range o.Worktrees {
		res.Worktrees = append(res.Worktrees, gitutil.WorktreeState{Path: w.Path, Exists: true, Commits: len(filepath.Base(repo))})
	}
	return res, nil
}

// In a group project, a member's new worktrees come from their own
// repository, and everything git does with them afterwards goes there; a
// session that continues theirs gets their branch copied over first.
// Sessions from before, and other projects, keep the project's.
func TestOwnRepoSessions(t *testing.T) {
	m, _ := newTestManager(t)
	m.sb = sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: m.st.Dir()})
	m.toolLn = map[string]net.Listener{}
	var mu sync.Mutex
	var logs, repos []string
	m.gitHelper = func(_ model.Project, uid string) gitutil.Ops {
		return repoGit{fakeContainerGit{uid, &mu, &logs}, &repos}
	}
	m.fetchHelper = func(_ model.Project, owner, uid string) gitutil.Ops {
		return fakeContainerGit{"its own container from " + owner + " to " + uid, &mu, &logs}
	}
	m.ownWorktrees = func(model.Project, string) bool { return true }
	repo := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	team := model.Project{ID: "000000000000cccc", Name: "team", Path: repo, OwnerGroup: "team", Runtime: "container", Git: true}
	solo := model.Project{ID: "000000000000dddd", Name: "solo", Path: repo, OwnerUser: "alice", Runtime: "container", Git: true}
	m.st.PutProject(team)
	m.st.PutProject(solo)
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	take := func() (l, r []string) {
		mu.Lock()
		defer mu.Unlock()
		l, r, logs, repos = logs, repos, nil, nil
		return l, r
	}

	s, err := m.CreateSession(alice, CreateSessionReq{ProjectID: team.ID, Agent: "claude", Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	if !s.OwnRepo || s.Base != strings.Repeat("d", 40) || s.Cwd != filepath.Join(m.sb.WorktreeRoot(team.ID), s.ID) {
		t.Fatalf("session = %+v", s)
	}
	if _, r := take(); !slices.Equal(r, []string{"own-worktree of project in " + sandbox.OwnRepoName}) {
		t.Errorf("made in %q", r)
	}
	if o, err := m.CreateSession(alice, CreateSessionReq{ProjectID: solo.ID, Agent: "claude", Worktree: true}); err != nil || o.OwnRepo {
		t.Errorf("a project of one person's: %+v %v", o, err)
	}
	if l, _ := take(); !slices.Equal(l, []string{"new-worktree by alice as alice"}) {
		t.Errorf("a project of one person's: %q", l)
	}

	// Parked, made again, retired: all in the own repository.
	m.st.UpdateSession(s.ID, func(x *model.Session) { x.Archived = true })
	if _, err := m.removeWorktreeOf(alice, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.restoreWorktreeLocked(s.ID, alice, nil); err != nil {
		t.Fatal(err)
	}
	if _, r := take(); !slices.Equal(r, []string{"park in .repo", "restore in .repo"}) {
		t.Errorf("park and restore in %q", r)
	}

	// The states of a session from before and an own one: each from its
	// repository, in order.
	old := model.Session{ID: "00000000000000a9", ProjectID: team.ID, Owner: "alice", Worktree: true, Cwd: filepath.Join(m.sb.WorktreeRoot(team.ID), "00000000000000a9")}
	cur, _ := m.st.Session(s.ID)
	st, err := m.worktreeStates(m.git(team, "alice", false), team, []model.Session{cur, old, cur},
		gitutil.StatesOpts{Worktrees: []gitutil.WorktreeRef{{Path: cur.Cwd}, {Path: old.Cwd}, {Path: cur.Cwd}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := []int{st.Worktrees[0].Commits, st.Worktrees[1].Commits, st.Worktrees[2].Commits}; !slices.Equal(got, []int{5, 7, 5}) {
		t.Errorf("states per worktree %v, want .repo's, project's, .repo's", got)
	}
	if _, r := take(); !slices.Equal(r, []string{"states in .repo", "states in project"}) {
		t.Errorf("states asked of %q", r)
	}

	// bob continues alice's session: her branch, from her own repository
	// in a container of its own, into his.
	m.st.UpdateSession(s.ID, func(x *model.Session) { x.Shared = true })
	c, err := m.ContinueSession(bob, s.ID, ContinueReq{})
	if err != nil && c.ID == "" {
		t.Fatal(err)
	}
	if !c.OwnRepo || c.Owner != "bob" {
		t.Errorf("the new session: %+v", c)
	}
	ref := gitutil.FromRef(c.ID)
	l, _ := take()
	want := []string{
		"own-repo as bob",
		"fetch " + s.Branch + " from /mnt/collie-from/.repo into " + ref + " as its own container from alice to bob",
		`own-worktree from "` + ref + `" (shared false, drop true) as bob`,
	}
	if len(l) < len(want) || !slices.Equal(l[:len(want)], want) {
		t.Errorf("continuing:\n got %q\nwant %q", l, want)
	}

	// A session from before: its branch is in the project's repository.
	m.st.PutSession(model.Session{ID: "00000000000000a8", ProjectID: team.ID, Owner: "alice", Agent: "claude", Shared: true, Worktree: true, Branch: "collie/00000000", Cwd: filepath.Join(m.sb.WorktreeRoot(team.ID), "00000000000000a8")})
	if c, err := m.ContinueSession(bob, "00000000000000a8", ContinueReq{}); err != nil && c.ID == "" {
		t.Fatal(err)
	}
	if l, _ := take(); len(l) == 0 || l[0] != `own-worktree from "collie/00000000" (shared true, drop false) as bob` {
		t.Errorf("continuing one from before: %q", l)
	}

	if err := m.DeleteSession(alice, s.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, r := take(); !slices.Equal(r, []string{"retire in .repo"}) {
		t.Errorf("deleted in %q", r)
	}
}
