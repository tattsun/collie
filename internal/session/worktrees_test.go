package session

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// archiveAll archives the fixture's sessions with these names.
func archiveAll(t *testing.T, m *Manager, s map[string]model.Session, names ...string) {
	t.Helper()
	for _, n := range names {
		m.st.UpdateSession(s[n].ID, func(x *model.Session) { x.Archived = true })
	}
}

func hasBranch(repo, branch string) bool {
	return exec.Command("git", "-C", repo, "rev-parse", "--verify", "-q", "refs/heads/"+branch).Run() == nil
}

func TestRemoveArchivedWorktrees(t *testing.T) {
	m, s := tidyFixture(t, []string{"merged", "dirty"}, "merged", "unpushed", "dirty", "live", "working", "folder")
	alice := Actor{ID: "alice", Name: "alice", Admin: true}
	p, _ := m.st.Project("p")
	repo := p.Path
	if err := os.WriteFile(filepath.Join(s["dirty"].Cwd, "wip.txt"), []byte("wip"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Ignored files go with the folder: the dialog lists them.
	_ = os.WriteFile(filepath.Join(s["unpushed"].Cwd, ".gitignore"), []byte("node_modules/\n"), 0o644)
	gitIn(t, s["unpushed"].Cwd, "add", ".gitignore")
	gitIn(t, s["unpushed"].Cwd, "commit", "-q", "-m", "ignore")
	_ = os.MkdirAll(filepath.Join(s["unpushed"].Cwd, "node_modules", "x"), 0o755)
	_ = os.WriteFile(filepath.Join(s["unpushed"].Cwd, "node_modules", "x", "big.js"), make([]byte, 64<<10), 0o644)
	archiveAll(t, m, s, "merged", "unpushed", "dirty", "working", "folder")
	m.st.UpdateSession(s["working"].ID, func(x *model.Session) { x.Status = model.StatusRunning })
	// Someone else's archived worktree session in a project alice can see.
	m.st.PutProject(model.Project{ID: "pt", Name: "team", Path: t.TempDir(), OwnerGroup: "team", Runtime: "host"})
	m.st.PutSession(model.Session{ID: "bob1", ProjectID: "pt", Owner: "bob", Shared: true, Archived: true, Worktree: true,
		Cwd: filepath.Join(m.st.WorktreesDir(), "pt", "x"), Branch: "collie/x"})

	list, err := m.ArchivedWorktreesOf(alice, "", "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]ArchivedWorktree{}
	for _, w := range list.Worktrees {
		ss, _ := m.st.Session(w.ID)
		got[ss.Title] = w
	}
	if len(got) != 4 {
		t.Errorf("listed %v, want merged, unpushed, dirty and working", got)
	}
	if w := got["merged"]; w.State != WTRemovable || w.Size == 0 || w.Unpushed != 0 || len(w.Ignored) != 0 {
		t.Errorf("merged: %+v", w)
	}
	if w := got["unpushed"]; w.State != WTRemovable || w.Unpushed != 2 || w.Commits != 2 || w.Size < 64<<10 || !slices.Contains(w.Ignored, "node_modules/") {
		t.Errorf("unpushed: %+v", w)
	}
	if w := got["dirty"]; w.State != WTDirty || w.Uncommitted != 1 {
		t.Errorf("dirty: %+v", w)
	}
	if w := got["working"]; w.State != WTWorking {
		t.Errorf("working: %+v", w)
	}

	tip := strings.TrimSpace(gitOut(t, repo, "rev-parse", "refs/heads/"+s["merged"].Branch))
	ids := []string{s["merged"].ID, s["unpushed"].ID, s["dirty"].ID, s["live"].ID, s["working"].ID, s["folder"].ID, "bob1"}
	res, err := m.RemoveWorktrees(alice, ids)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]RemovedWorktree{}
	for _, r := range res {
		by[r.ID] = r
	}
	for _, n := range []string{"merged", "unpushed"} {
		r := by[s[n].ID]
		if !r.Removed || r.Error != "" {
			t.Errorf("%s: %+v", n, r)
		}
		if _, err := os.Stat(s[n].Cwd); !os.IsNotExist(err) {
			t.Errorf("%s: the folder is still there: %v", n, err)
		}
		if !hasBranch(repo, s[n].Branch) {
			t.Errorf("%s: its branch is gone", n)
		}
		after, _ := m.st.Session(s[n].ID)
		if !after.WorktreeRemoved || !isCommitIDish(after.WorktreeTip) || !after.Archived {
			t.Errorf("%s: session %+v", n, after)
		}
	}
	if after, _ := m.st.Session(s["merged"].ID); after.WorktreeTip != tip {
		t.Errorf("tip %q, want %q", after.WorktreeTip, tip)
	}
	if r := by[s["unpushed"].ID]; r.Unpushed != 2 {
		t.Errorf("unpushed: %+v", r)
	}
	if r := by[s["dirty"].ID]; r.Removed || r.Uncommitted != 1 {
		t.Errorf("dirty: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(s["dirty"].Cwd, "wip.txt")); err != nil {
		t.Errorf("dirty: its uncommitted file: %v", err)
	}
	for n, want := range map[string]string{"live": "only archived", "working": "at work", "folder": "no worktree"} {
		if r := by[s[n].ID]; r.Removed || !strings.Contains(r.Error, want) {
			t.Errorf("%s: %+v, want %q", n, r, want)
		}
	}
	if r := by["bob1"]; r.Removed || r.Error == "" {
		t.Errorf("bob's: %+v", r)
	}
	// Removing again is no harm.
	if res, _ := m.RemoveWorktrees(alice, []string{s["merged"].ID}); !res[0].Removed || res[0].Error != "" {
		t.Errorf("again: %+v", res)
	}

	// No longer listed; what needs the files says why.
	list, _ = m.ArchivedWorktreesOf(alice, "", "")
	for _, w := range list.Worktrees {
		if w.ID == s["merged"].ID || w.ID == s["unpushed"].ID {
			t.Errorf("still listed: %+v", w)
		}
	}
	id := s["merged"].ID
	if _, err := m.Changes(alice, id); !errors.Is(err, ErrWorktreeRemoved) {
		t.Errorf("Changes: %v", err)
	}
	if _, err := m.SessionWorkDir(alice, id); !errors.Is(err, ErrWorktreeRemoved) {
		t.Errorf("Files: %v", err)
	}
	if st, err := m.WorktreeStatus(alice, id); err != nil || !st.Removed {
		t.Errorf("WorktreeStatus: %+v %v", st, err)
	}

	// Home sees it in list_sessions, and read_diff says why it can't.
	tc := homeConn("alice", "")
	text, isErr := callOn(t, m, tc, "list_sessions", map[string]any{"include_archived": true})
	if isErr {
		t.Fatal(text)
	}
	var out []struct {
		ID              string `json:"id"`
		WorktreeRemoved bool   `json:"worktreeRemoved"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%v:\n%s", err, text)
	}
	marked := map[string]bool{}
	for _, x := range out {
		marked[x.ID] = x.WorktreeRemoved
	}
	if !marked[id] || marked[s["dirty"].ID] {
		t.Errorf("list_sessions marks %v", marked)
	}
	if text, isErr := callOn(t, m, tc, "read_diff", map[string]any{"session": id}); !isErr || !strings.Contains(text, "removed to free disk") {
		t.Errorf("read_diff: %v %s", isErr, text)
	}

	// Brought back from the archive without a message, it is judged by its
	// branch: merged, so finished.
	m.st.UpdateSession(id, func(x *model.Session) { x.Archived = false })
	rep, err := m.FinishedSessions(alice, "p")
	if err != nil {
		t.Fatal(err)
	}
	if st := statesByTitle(t, m, rep)["merged"]; st.State != StateFinished {
		t.Errorf("finished check of a removed worktree: %+v", st)
	}

	// Deleting the session is as before: its unpushed branch stays.
	if err := m.DeleteSession(alice, s["unpushed"].ID, true); err != nil {
		t.Fatal(err)
	}
	if !hasBranch(repo, s["unpushed"].Branch) {
		t.Error("deleting the session took its unpushed branch")
	}
}

// The storage scan counts what archived sessions' worktrees take, and
// skips removed ones.
func TestStorageCountsArchivedWorktrees(t *testing.T) {
	m, s := tidyFixture(t, nil, "kept", "removed", "live")
	alice := Actor{ID: "alice", Name: "alice", Admin: true}
	_ = os.WriteFile(filepath.Join(s["kept"].Cwd, "big"), make([]byte, 128<<10), 0o644)
	gitIn(t, s["kept"].Cwd, "add", ".")
	gitIn(t, s["kept"].Cwd, "commit", "-q", "-m", "big")
	archiveAll(t, m, s, "kept", "removed")
	if res, err := m.RemoveWorktrees(alice, []string{s["removed"].ID}); err != nil || !res[0].Removed {
		t.Fatal(res, err)
	}
	rep := m.scanStorage(context.Background())
	if rep.ArchivedCount != 1 || rep.ArchivedWorktrees < 128<<10 {
		t.Errorf("archived worktrees: %d in %d", rep.ArchivedWorktrees, rep.ArchivedCount)
	}
	var u *UserStorage
	for i := range rep.Users {
		if rep.Users[i].ID == "alice" {
			u = &rep.Users[i]
		}
	}
	if u == nil || u.Archived != rep.ArchivedWorktrees {
		t.Errorf("alice: %+v", u)
	}
	for _, ss := range rep.Sessions {
		if ss.ID == s["removed"].ID && (!ss.WorktreeRemoved || ss.Worktree != 0) {
			t.Errorf("removed: %+v", ss)
		}
	}
}

// agentLog is a fake agent that notes where it ran, whether the file the
// session committed is there, and how it was started; then it fails.
func agentLog(t *testing.T, kind, file string) (bin, log string) {
	t.Helper()
	log = filepath.Join(t.TempDir(), "log")
	note := "{ echo \"cwd=$(pwd -P)\"; [ -f '" + file + "' ] && echo file=yes; "
	script := "#!/bin/sh\n" + note + "for a in \"$@\"; do printf 'arg=%s\\n' \"$a\"; done; echo ---; } >> '" + log + "'\nexit 1\n"
	if kind == "codex" {
		// initialize, initialized, then thread/resume or thread/start.
		script = "#!/bin/sh\nread -r line\nprintf '%s\\n' '{\"id\":1,\"result\":{}}'\nread -r line\nread -r line\n" +
			note + "printf 'req=%s\\n' \"$line\"; echo ---; } >> '" + log + "'\nexit 1\n"
	}
	bin = filepath.Join(t.TempDir(), kind)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, log
}

// firstRun is what the fake agent noted the first time it ran.
func firstRun(t *testing.T, log string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("the agent did not run: %v", err)
	}
	run, _, _ := strings.Cut(string(b), "---\n")
	return strings.Split(strings.TrimSpace(run), "\n")
}

// removedSession is a session of alice's whose agent ran once (its
// conversation is ref), archived and with its worktree removed.
func removedSession(t *testing.T, agentKind, ref string) (*Manager, model.Session, string) {
	t.Helper()
	m, s := tidyFixture(t, nil, "work")
	m.SetAccess(allAdmins{fakeAccess{}})
	m.toolLn = map[string]net.Listener{}
	ss := s["work"]
	m.st.UpdateSession(ss.ID, func(x *model.Session) {
		x.Agent, x.AgentRef, x.Started, x.Archived, x.Status = agentKind, ref, true, true, model.StatusStopped
	})
	if res, err := m.RemoveWorktrees(Actor{ID: "alice"}, []string{ss.ID}); err != nil || !res[0].Removed {
		t.Fatal(res, err)
	}
	cwd, err := filepath.EvalSymlinks(filepath.Dir(ss.Cwd))
	if err != nil {
		t.Fatal(err)
	}
	return m, ss, filepath.Join(cwd, filepath.Base(ss.Cwd))
}

func notices(t *testing.T, m *Manager, sid string) string {
	t.Helper()
	items, _, err := m.Items(Actor{ID: "alice", Admin: true}, sid, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, it := range items {
		if it.Kind == model.KindNotice {
			b.WriteString(it.Text + "\n")
		}
	}
	return b.String()
}

// A message to a session whose worktree was removed brings it back from
// the archive and makes the worktree again at the same path, from its
// branch, before Claude Code starts; Claude Code resumes its conversation
// there (by session id, in the same folder).
func TestRecreatedWorktreeResumesClaude(t *testing.T) {
	const ref = "0b6a2f1c-5f43-4c3e-9d1e-2f8a6c1b7e90"
	m, s, cwd := removedSession(t, "claude", ref)
	var log string
	m.cfg.ClaudeBin, log = agentLog(t, "claude", "work.txt")

	if err := m.Send(Actor{ID: "alice", Admin: true}, s.ID, "go on", nil, nil); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; {
		if _, err := os.Stat(log); err == nil {
			if x, _ := m.st.Session(s.ID); x.Status == model.StatusError || x.Status == model.StatusStopped {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the agent never ran")
		}
		time.Sleep(10 * time.Millisecond)
	}
	run := firstRun(t, log)
	if !slices.Contains(run, "cwd="+cwd) || !slices.Contains(run, "file=yes") {
		t.Errorf("Claude Code ran in %q, want %s with the branch's files", run, cwd)
	}
	i := slices.Index(run, "arg=--resume")
	if i < 0 || i+1 >= len(run) || run[i+1] != "arg="+ref || slices.Contains(run, "arg=--session-id") {
		t.Errorf("Claude Code was not resumed: %q", run)
	}
	x, _ := m.st.Session(s.ID)
	if x.WorktreeRemoved || x.WorktreeTip != "" || x.Archived {
		t.Errorf("session after: %+v", x)
	}
	n := notices(t, m, s.ID)
	if !strings.Contains(n, "Made the worktree again from the branch "+s.Branch) || !strings.Contains(n, "Files git ignores") {
		t.Errorf("notices:\n%s", n)
	}
}

// Codex resumes its thread with the same folder too.
func TestRecreatedWorktreeResumesCodex(t *testing.T) {
	const thread = "thr_7f3e"
	m, s, cwd := removedSession(t, "codex", thread)
	var log string
	m.cfg.CodexBin, log = agentLog(t, "codex", "work.txt")
	r, err := m.runtime(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.startDriver(false); err == nil {
		t.Fatal("the fake agent started")
	}
	run := firstRun(t, log)
	if !slices.Contains(run, "cwd="+cwd) || !slices.Contains(run, "file=yes") {
		t.Errorf("Codex ran in %q, want %s with the branch's files", run, cwd)
	}
	var req struct {
		Method string `json:"method"`
		Params struct {
			ThreadID string `json:"threadId"`
			Cwd      string `json:"cwd"`
		} `json:"params"`
	}
	if len(run) == 0 || json.Unmarshal([]byte(strings.TrimPrefix(run[len(run)-1], "req=")), &req) != nil {
		t.Fatalf("no request: %q", run)
	}
	if req.Method != "thread/resume" || req.Params.ThreadID != thread || req.Params.Cwd != s.Cwd {
		t.Errorf("Codex was asked %+v, want thread/resume of %s in %s", req, thread, s.Cwd)
	}
}

// Recreate worktree: from the commit the worktree had if its branch is
// gone; a branch that moved meanwhile is said.
func TestRestoreWorktree(t *testing.T) {
	m, s := tidyFixture(t, nil, "gone", "moved")
	alice := Actor{ID: "alice", Name: "alice", Admin: true}
	p, _ := m.st.Project("p")
	archiveAll(t, m, s, "gone", "moved")
	if _, err := m.RemoveWorktrees(alice, []string{s["gone"].ID, s["moved"].ID}); err != nil {
		t.Fatal(err)
	}
	gitIn(t, p.Path, "branch", "-D", "-q", s["gone"].Branch)
	gitIn(t, p.Path, "branch", "-f", s["moved"].Branch, "main")

	if _, err := m.RestoreWorktree(Actor{ID: "bob"}, s["gone"].ID); err == nil {
		t.Error("bob made alice's worktree again")
	}
	for _, n := range []string{"gone", "moved"} {
		x, err := m.RestoreWorktree(alice, s[n].ID)
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if x.WorktreeRemoved || x.WorktreeTip != "" {
			t.Errorf("%s: %+v", n, x)
		}
		if _, err := os.Stat(filepath.Join(s[n].Cwd, ".git")); err != nil {
			t.Errorf("%s: no worktree: %v", n, err)
		}
	}
	if _, err := os.Stat(filepath.Join(s["gone"].Cwd, "gone.txt")); err != nil {
		t.Errorf("gone: the commit's file: %v", err)
	}
	if !hasBranch(p.Path, s["gone"].Branch) {
		t.Error("gone: its branch wasn't made again")
	}
	if n := notices(t, m, s["gone"].ID); !strings.Contains(n, "was gone, so it was made again") {
		t.Errorf("gone: %s", n)
	}
	if n := notices(t, m, s["moved"].ID); !strings.Contains(n, "The branch moved while the worktree was gone") {
		t.Errorf("moved: %s", n)
	}
	// Once there, again is no harm.
	if _, err := m.RestoreWorktree(alice, s["gone"].ID); err != nil {
		t.Error(err)
	}
}

// A host-run agent whose worktree folder is missing (and not removed by
// Collie) doesn't start in Collie's own folder.
func TestAgentDoesntStartWithoutItsFolder(t *testing.T) {
	m, s := tidyFixture(t, nil, "work")
	m.SetAccess(allAdmins{fakeAccess{}})
	m.toolLn = map[string]net.Listener{}
	bin, log := agentLog(t, "claude", "work.txt")
	m.cfg.ClaudeBin = bin
	if err := os.RemoveAll(s["work"].Cwd); err != nil {
		t.Fatal(err)
	}
	r, err := m.runtime(s["work"].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.startDriver(false); err == nil || !strings.Contains(err.Error(), "isn't there") {
		t.Errorf("start: %v", err)
	}
	if _, err := os.Stat(log); err == nil {
		t.Error("the agent ran")
	}
}
