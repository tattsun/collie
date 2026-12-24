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

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/store"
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

	list, err := m.ArchivedWorktreesOf(alice, WorktreesQuery{})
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
	list, _ = m.ArchivedWorktreesOf(alice, WorktreesQuery{})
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

// A Collie worktree whose folder is gone though its session doesn't say
// it was removed (Collie stopped right after moving it aside) is made
// again before the agent starts. A host-run agent whose folder is missing
// otherwise (a worktree an older Collie made elsewhere) doesn't start in
// Collie's own folder.
func TestAgentDoesntStartWithoutItsFolder(t *testing.T) {
	m, s := tidyFixture(t, nil, "work", "old")
	m.SetAccess(allAdmins{fakeAccess{}})
	m.toolLn = map[string]net.Listener{}
	bin, log := agentLog(t, "claude", "work.txt")
	m.cfg.ClaudeBin = bin
	id := s["work"].ID
	p, _ := m.st.Project("p")
	gitIn(t, p.Path, "update-ref", gitutil.KeepRef(id), s["work"].Branch)
	if err := os.Rename(s["work"].Cwd, filepath.Join(filepath.Dir(s["work"].Cwd), gitutil.TrashPrefix+"x")); err != nil {
		t.Fatal(err)
	}
	r, err := m.runtime(id)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = r.startDriver(false)
	if run := firstRun(t, log); !slices.Contains(run, "file=yes") {
		t.Errorf("the agent ran without its worktree: %q", run)
	}
	if n := notices(t, m, id); !strings.Contains(n, "Made the worktree again") {
		t.Errorf("notices: %s", n)
	}
	if refThere(p.Path, gitutil.KeepRef(id)) {
		t.Error("the keep ref is still there")
	}

	// An older Collie's worktree, outside Collie's folder.
	old := s["old"]
	elsewhere := filepath.Join(t.TempDir(), "old")
	gitIn(t, p.Path, "worktree", "unlock", old.Cwd) // older Collies didn't lock
	gitIn(t, p.Path, "worktree", "move", old.Cwd, elsewhere)
	if err := os.RemoveAll(elsewhere); err != nil {
		t.Fatal(err)
	}
	m.st.UpdateSession(old.ID, func(x *model.Session) { x.Cwd = elsewhere })
	_ = os.Remove(log)
	r, err = m.runtime(old.ID)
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

func refThere(repo, ref string) bool {
	return exec.Command("git", "-C", repo, "rev-parse", "--verify", "-q", ref).Run() == nil
}

// trashLeft lists what removals left beside the worktrees, once
// background deletes are done.
func trashLeft(t *testing.T, dir string) []string {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; {
		ents, _ := os.ReadDir(dir)
		var left []string
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), ".collie-") {
				left = append(left, e.Name())
			}
		}
		if len(left) == 0 || time.Now().After(deadline) {
			return left
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// breakFirst is a sequence editor that stops an interactive rebase before
// its first step, as `sed -i '1i break'` would with GNU sed (BSD sed, on a
// Mac, reads that differently).
const breakFirst = `f() { { echo break; cat "$1"; } > "$1.new" && mv "$1.new" "$1"; }; f`

// What only the worktree holds keeps it: commits off its branch (a
// detached HEAD), a rebase stopped midway, a lock. Nothing is moved or
// deleted, and the list says why beforehand.
func TestRemoveWorktreeKeepsWhatOnlyItHas(t *testing.T) {
	m, s := tidyFixture(t, nil, "detached", "rebase", "locked", "plain")
	alice := Actor{ID: "alice", Name: "alice", Admin: true}
	p, _ := m.st.Project("p")
	gitIn(t, s["detached"].Cwd, "checkout", "-q", "--detach")
	_ = os.WriteFile(filepath.Join(s["detached"].Cwd, "off.txt"), []byte("off the branch"), 0o644)
	gitIn(t, s["detached"].Cwd, "add", ".")
	gitIn(t, s["detached"].Cwd, "commit", "-q", "-m", "off the branch")
	gitIn(t, s["rebase"].Cwd, "-c", "sequence.editor="+breakFirst, "rebase", "-q", "-i", "main")
	gitIn(t, p.Path, "worktree", "unlock", s["locked"].Cwd) // Collie's own lock
	gitIn(t, p.Path, "worktree", "lock", "--reason", "on a USB disk", s["locked"].Cwd)
	archiveAll(t, m, s, "detached", "rebase", "locked", "plain")
	want := map[string]string{"detached": gitutil.BlockDetached, "rebase": gitutil.BlockRebase, "locked": gitutil.BlockLocked}

	list, err := m.ArchivedWorktreesOf(alice, WorktreesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range list.Worktrees {
		x, _ := m.st.Session(w.ID)
		switch b := want[x.Title]; {
		case b == "" && w.State != WTRemovable:
			t.Errorf("%s: %+v", x.Title, w)
		case b != "" && (w.State != WTBlocked || w.Blocked != b):
			t.Errorf("%s: %+v, want blocked %s", x.Title, w, b)
		}
		if x.Title == "locked" && w.Detail != "on a USB disk" {
			t.Errorf("locked: detail %q", w.Detail)
		}
	}

	var ids []string
	for n := range want {
		ids = append(ids, s[n].ID)
	}
	res, err := m.RemoveWorktrees(alice, ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		x, _ := m.st.Session(r.ID)
		if r.Removed || r.Blocked != want[x.Title] || r.Error == "" {
			t.Errorf("%s: %+v", x.Title, r)
		}
		if x.WorktreeRemoved {
			t.Errorf("%s: marked removed", x.Title)
		}
		if _, err := os.Stat(filepath.Join(x.Cwd, ".git")); err != nil {
			t.Errorf("%s: the worktree: %v", x.Title, err)
		}
		if refThere(p.Path, gitutil.KeepRef(x.ID)) {
			t.Errorf("%s: a keep ref was made", x.Title)
		}
	}
	if _, err := os.Stat(filepath.Join(s["detached"].Cwd, "off.txt")); err != nil {
		t.Errorf("detached: the commit's file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s["locked"].Cwd, "locked.txt")); err != nil {
		t.Errorf("locked: its files: %v", err)
	}
	if out := gitOut(t, s["rebase"].Cwd, "status"); !strings.Contains(out, "rebase") {
		t.Errorf("rebase: no longer in progress:\n%s", out)
	}
	if left := trashLeft(t, filepath.Dir(s["plain"].Cwd)); len(left) > 0 {
		t.Errorf("moved aside: %v", left)
	}
}

// Removing moves the folder aside, keeps its tip under a ref until it is
// made again, deletes the folder in the background and says what it had
// in the audit log. Deleting the session drops the ref.
func TestRemoveWorktreeMovesAsideAndKeepsItsTip(t *testing.T) {
	m, s := tidyFixture(t, nil, "a", "b", "c")
	withAudit(t, m)
	alice := Actor{ID: "alice", Name: "alice", Admin: true}
	p, _ := m.st.Project("p")
	archiveAll(t, m, s, "a", "b", "c")
	res, err := m.RemoveWorktrees(alice, []string{s["a"].ID, s["b"].ID, s["c"].ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if !r.Removed {
			t.Fatalf("%+v", r)
		}
	}
	if left := trashLeft(t, filepath.Dir(s["a"].Cwd)); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	tip := strings.TrimSpace(gitOut(t, p.Path, "rev-parse", s["a"].Branch))
	for _, n := range []string{"a", "b", "c"} {
		if got := strings.TrimSpace(gitOut(t, p.Path, "rev-parse", gitutil.KeepRef(s[n].ID))); got != strings.TrimSpace(gitOut(t, p.Path, "rev-parse", s[n].Branch)) {
			t.Errorf("%s: keep ref at %s", n, got)
		}
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.SessionWorktreeRemove}})
	found := false
	for _, e := range got {
		if e.Target == "session:"+s["a"].ID {
			found = true
			if e.Detail["tip"] != tip || e.Detail["branch"] != s["a"].Branch || e.Detail["unpushed"] != float64(1) {
				t.Errorf("audit: %+v", e.Detail)
			}
		}
	}
	if !found {
		t.Errorf("no audit entry: %+v", got)
	}

	if _, err := m.RestoreWorktree(alice, s["a"].ID); err != nil {
		t.Fatal(err)
	}
	if refThere(p.Path, gitutil.KeepRef(s["a"].ID)) {
		t.Error("a: the keep ref stayed once made again")
	}
	if err := m.DeleteSession(alice, s["b"].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteSession(alice, s["c"].ID, false); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"b", "c"} {
		if refThere(p.Path, gitutil.KeepRef(s[n].ID)) {
			t.Errorf("%s: the keep ref outlived the session", n)
		}
	}
	if !hasBranch(p.Path, s["c"].Branch) {
		t.Error("c: its branch went though its worktree was to be kept")
	}
}

// Folders a removal or a making again left when Collie stopped midway
// are deleted when it starts.
func TestLeftoverWorktreesGoAtStart(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(st.WorktreesDir(), "p")
	for _, n := range []string{gitutil.TrashPrefix + "abc-1234", gitutil.NewPrefix + "def-5678", "abc"} {
		if err := os.MkdirAll(filepath.Join(dir, n, "node_modules"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := NewManager(Config{ClaudeBin: "/nonexistent/claude", CodexBin: "/nonexistent/codex", ProjectRoot: t.TempDir()}, st, NewHub(), nil)
	closeAtEnd(t, m)
	if left := trashLeft(t, dir); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
	if _, err := os.Stat(filepath.Join(dir, "abc")); err != nil {
		t.Errorf("a worktree went: %v", err)
	}
}

// A worktree isn't removed while a terminal is open in it, while one opens
// (HoldWorktree), while a message gets to its agent, or when a message
// came as its idle agent was stopped for it. Deleting the session waits
// too.
func TestRemoveWorktreeTakesTurns(t *testing.T) {
	m, s := tidyFixture(t, nil, "term", "msg", "idle", "del")
	m.SetAccess(allAdmins{fakeAccess{}})
	m.toolLn = map[string]net.Listener{}
	alice := Actor{ID: "alice", Name: "alice", Admin: true}
	archiveAll(t, m, s, "term", "msg", "idle", "del")
	m.TermOpenIn = func(sid string) bool { return sid == s["term"].ID }
	remove := func(n string) RemovedWorktree {
		t.Helper()
		res, err := m.RemoveWorktrees(alice, []string{s[n].ID})
		if err != nil {
			t.Fatal(err)
		}
		return res[0]
	}
	if r := remove("term"); r.Removed || !strings.Contains(r.Error, "terminal is open") {
		t.Errorf("term: %+v", r)
	}

	// Removal waits while a terminal opens.
	done, err := m.HoldWorktree(s["idle"].ID)
	if err != nil {
		t.Fatal(err)
	}
	removed := make(chan RemovedWorktree, 1)
	go func() {
		res, _ := m.RemoveWorktrees(alice, []string{s["idle"].ID})
		removed <- res[0]
	}()
	select {
	case r := <-removed:
		t.Fatalf("removed while held: %+v", r)
	case <-time.After(100 * time.Millisecond):
	}
	done()
	if r := <-removed; !r.Removed {
		t.Errorf("after: %+v", r)
	}
	if _, err := m.HoldWorktree(s["idle"].ID); !errors.Is(err, ErrWorktreeRemoved) {
		t.Errorf("a terminal in a removed worktree: %v", err)
	}

	// A message that came as the idle agent stopped: it needs the folder.
	d := attach(t, m, s["msg"].ID)
	d.onClose = func() {
		m.st.UpdateSession(s["msg"].ID, func(x *model.Session) { x.Archived = false })
	}
	if r := remove("msg"); r.Removed || r.Error == "" {
		t.Errorf("msg: %+v", r)
	}
	if _, err := os.Stat(s["msg"].Cwd); err != nil {
		t.Errorf("msg: %v", err)
	}

	// A message waits while the worktree is held, then gets its agent
	// started in it.
	bin, log := agentLog(t, "claude", "msg.txt")
	m.cfg.ClaudeBin = bin
	r, _ := m.runtime(s["msg"].ID)
	r.mu.Lock()
	r.drv = nil
	r.mu.Unlock()
	done, err = m.HoldWorktree(s["msg"].ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Send(alice, s["msg"].ID, "go on", nil, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(log); err == nil {
		t.Error("the agent started while the worktree was held")
	}
	done()
	for deadline := time.Now().Add(10 * time.Second); ; {
		if _, err := os.Stat(log); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the agent never ran")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Deleting waits too.
	done, _ = m.HoldWorktree(s["del"].ID)
	deleted := make(chan error, 1)
	go func() { deleted <- m.DeleteSession(alice, s["del"].ID, true) }()
	select {
	case err := <-deleted:
		t.Fatalf("deleted while held: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	done()
	if err := <-deleted; err != nil {
		t.Error(err)
	}
}
