package session

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// tidyFixture: a host-run project of alice's, cloned from a remote, with
// one worktree session per name (plus "folder", without a worktree).
// Every name but "empty" committed a file; those in merged were pushed and
// merged on the remote with a merge commit, as a pull request is, after
// the project last fetched.
func tidyFixture(t *testing.T, merged []string, names ...string) (*Manager, map[string]model.Session) {
	t.Helper()
	m, _ := newTestManager(t)
	remote := t.TempDir()
	gitIn(t, remote, "init", "-q", "-b", "main")
	gitIn(t, remote, "commit", "-q", "--allow-empty", "-m", "init")
	repo := filepath.Join(t.TempDir(), "repo")
	gitIn(t, filepath.Dir(repo), "clone", "-q", remote, repo)
	m.st.PutProject(model.Project{ID: "p", Name: "app", Path: repo, OwnerUser: "alice", Runtime: "host", Git: true})
	// Host-run projects' agents are an admin's.
	alice := Actor{ID: "alice", Name: "alice", Admin: true}
	out := map[string]model.Session{}
	for _, n := range names {
		s, err := m.createSession(alice, CreateSessionReq{ProjectID: "p", Agent: "claude", Worktree: n != "folder", Title: n}, "")
		if err != nil {
			t.Fatal(err)
		}
		out[n] = s
		if n == "empty" || n == "folder" {
			continue
		}
		if err := os.WriteFile(filepath.Join(s.Cwd, n+".txt"), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, s.Cwd, "add", ".")
		gitIn(t, s.Cwd, "commit", "-q", "-m", n)
	}
	for _, n := range merged {
		gitIn(t, out[n].Cwd, "push", "-q", "origin", out[n].Branch)
		gitIn(t, remote, "merge", "-q", "--no-ff", "-m", "Merge pull request: "+n, out[n].Branch)
	}
	return m, out
}

func statesByTitle(t *testing.T, m *Manager, rep FinishedReport) map[string]SessionState {
	t.Helper()
	out := map[string]SessionState{}
	for _, st := range rep.Sessions {
		s, _ := m.st.Session(st.ID)
		out[s.Title] = st
	}
	return out
}

func TestFinishedSessions(t *testing.T) {
	names := []string{"merged", "unmerged", "dirty", "empty", "folder", "working", "background", "waiting", "failed", "archived"}
	m, s := tidyFixture(t, []string{"merged", "dirty", "working", "background", "waiting", "failed", "archived"}, names...)
	if err := os.WriteFile(filepath.Join(s["dirty"].Cwd, "wip.txt"), []byte("wip"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.st.UpdateSession(s["working"].ID, func(x *model.Session) { x.Status = model.StatusRunning })
	m.st.UpdateSession(s["background"].ID, func(x *model.Session) {
		x.Status, x.Tasks = model.StatusIdle, []model.Task{{ID: "t1", Kind: "bash", Title: "npm run dev"}}
	})
	m.st.UpdateSession(s["waiting"].ID, func(x *model.Session) { x.Status = model.StatusWaiting })
	m.st.UpdateSession(s["failed"].ID, func(x *model.Session) { x.Status = model.StatusError })
	m.st.UpdateSession(s["archived"].ID, func(x *model.Session) { x.Archived = true })
	// Someone else's session, and a Home conversation: never listed.
	m.st.PutProject(model.Project{ID: "pt", Name: "team", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container"})
	m.st.PutSession(model.Session{ID: "bob1", ProjectID: "pt", Owner: "bob", Shared: true, Title: "bob's", Status: model.StatusStopped})
	m.st.PutProject(model.Project{ID: "h", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container"})
	m.st.PutSession(model.Session{ID: "home1", ProjectID: "h", Owner: "alice", Title: "chat", Status: model.StatusStopped})

	rep, err := m.FinishedSessions(Actor{ID: "alice"}, "")
	if err != nil {
		t.Fatal(err)
	}
	got := statesByTitle(t, m, rep)
	want := map[string]string{
		"merged": StateFinished, "unmerged": StateUnmerged, "dirty": StateUncommitted, "empty": StateEmpty,
		"folder": StateFolder, "working": StateWorking, "background": StateWorking, "waiting": StateWaiting, "failed": StateFailed,
	}
	if len(got) != len(want) {
		t.Errorf("listed %v", slices.Sorted(maps.Keys(got)))
	}
	for title, state := range want {
		if got[title].State != state {
			t.Errorf("%s: %+v, want %s", title, got[title], state)
		}
	}
	if st := got["merged"]; st.Commits != 1 || st.Ahead != 0 {
		t.Errorf("merged: %+v", st)
	}
	if st := got["unmerged"]; st.Ahead != 1 {
		t.Errorf("unmerged: %+v", st)
	}
	if st := got["dirty"]; st.Uncommitted != 1 {
		t.Errorf("dirty: %+v", st)
	}
	if len(rep.Projects) != 1 || rep.Projects[0].ID != "p" || !rep.Projects[0].Fetched || rep.Projects[0].Default != "origin/main" {
		t.Errorf("projects %+v", rep.Projects)
	}

	// In one project only; someone else sees none of alice's.
	if rep, err := m.FinishedSessions(Actor{ID: "alice"}, "h"); err != nil || len(rep.Sessions) != 0 {
		t.Errorf("in Home: %+v, %v", rep, err)
	}
	if _, err := m.FinishedSessions(Actor{ID: "bob"}, "p"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob asked about alice's project: %v", err)
	}
	if rep, err := m.FinishedSessions(Actor{ID: "bob"}, ""); err != nil || len(rep.Sessions) != 1 || rep.Sessions[0].ID != "bob1" {
		t.Errorf("bob's: %+v, %v", rep, err)
	}
}

// An isolated project's container isn't started just to check: its
// sessions come back unchecked. A running one is asked, with the fetch.
func TestFinishedSessionsDontStartContainers(t *testing.T) {
	m, p, f := isolatedWithPodman(t, "exited")
	m.st.PutSession(model.Session{ID: "w1", ProjectID: p.ID, Owner: "alice", Worktree: true, Branch: "collie/w1",
		Cwd: filepath.Join(m.sb.WorktreeRoot(p.ID), "w1"), Status: model.StatusStopped})
	m.st.PutSession(model.Session{ID: "f1", ProjectID: p.ID, Owner: "alice", Cwd: p.Path, Status: model.StatusStopped})
	rep, err := m.FinishedSessions(Actor{ID: "alice"}, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, st := range rep.Sessions {
		got[st.ID] = st.State
	}
	if got["w1"] != StateUnchecked || got["f1"] != StateFolder || len(rep.Projects) != 1 || !rep.Projects[0].NotRunning {
		t.Errorf("states %v, projects %+v", got, rep.Projects)
	}
	if f.count("start") != 0 || f.count("exec") != 0 || f.get("state") != "exited" {
		t.Errorf("the container was touched:\n%s", f.get("log"))
	}

	f.set("state", "running")
	answer, _ := json.Marshal(map[string]any{"states": map[string]any{"default": "origin/main", "fetched": true,
		"worktrees": []map[string]any{{"path": "x", "exists": true, "tip": strings.Repeat("a", 40), "commits": 2, "merged": true}}}})
	f.set("inside", "echo '"+string(answer)+"'; exit 0")
	rep, err = m.FinishedSessions(Actor{ID: "alice"}, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range rep.Sessions {
		if st.ID == "w1" && st.State != StateFinished {
			t.Errorf("w1 in a running container: %+v (%+v)", st, rep.Projects)
		}
	}
	if f.count("exec") != 1 || f.count("start") != 0 {
		t.Errorf("podman:\n%s", f.get("log"))
	}
}

func TestArchiveSessions(t *testing.T) {
	m := homeFixture(t)
	alice := Actor{ID: "alice", Name: "alice"}
	res, err := m.ArchiveSessions(alice, []string{"a1", "a2", " a1 ", "", "t-bob", "nosuch", "h2"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Done, []string{"a1", "a2", "h2"}) || len(res.Failed) != 2 {
		t.Fatalf("%+v", res)
	}
	if !errors.Is(ErrViewOnly, ErrForbidden) || !strings.Contains(res.Failed[0].Error, "view-only") || res.Failed[1].ID != "nosuch" {
		t.Errorf("failures %+v", res.Failed)
	}
	for _, id := range []string{"a1", "a2", "h2"} {
		if s, _ := m.st.Session(id); !s.Archived {
			t.Errorf("%s not archived", id)
		}
	}
	if s, _ := m.st.Session("t-bob"); s.Archived {
		t.Error("bob's session was archived")
	}
	// Archived already: done all the same. Then back.
	if res, _ := m.ArchiveSessions(alice, []string{"a1"}, true); !slices.Equal(res.Done, []string{"a1"}) {
		t.Errorf("again: %+v", res)
	}
	if res, _ := m.ArchiveSessions(alice, []string{"a1", "a2"}, false); len(res.Done) != 2 {
		t.Errorf("unarchive: %+v", res)
	}
	if s, _ := m.st.Session("a2"); s.Archived {
		t.Error("a2 still archived")
	}
	if _, err := m.ArchiveSessions(alice, []string{" "}, true); err == nil {
		t.Error("no ids: no error")
	}
	if _, err := m.ArchiveSessions(alice, make([]string, maxArchiveAtOnce+1), true); err == nil {
		t.Error("blank ids: no error")
	}
	many := make([]string, maxArchiveAtOnce+1)
	for i := range many {
		many[i] = model.NewID()
	}
	if _, err := m.ArchiveSessions(alice, many, true); err == nil {
		t.Error("too many: no error")
	}
}

// Home archives several sessions in one call, with the rules of one: the
// user's own, never the Home conversation it runs in.
func TestHomeArchivesSeveralSessions(t *testing.T) {
	m := homeFixture(t)
	alice := homeConn("alice", "h1")
	m.setStatus("a2", model.StatusRunning)
	if err := m.watch("h1", "a1"); err != nil {
		t.Fatal(err)
	}
	text, isErr := callOn(t, m, alice, "archive_session", map[string]any{"sessions": []string{"a1", "a2", "t-bob", "h1", "h2", "a1"}})
	if isErr {
		t.Fatal(text)
	}
	for _, want := range []string{"Archived 3 of 5", `a1 "fix login" (alpha)`, `a2 "add tests" (alpha): still working`, `h2 "other chat" (Home)`,
		"Not archived:", "t-bob: that session was started by someone else", "h1: that is this Home conversation", "stop_session stops them"} {
		if !strings.Contains(text, want) {
			t.Errorf("answer lacks %q:\n%s", want, text)
		}
	}
	for id, want := range map[string]bool{"a1": true, "a2": true, "h2": true, "t-bob": false, "h1": false} {
		if s, _ := m.st.Session(id); s.Archived != want {
			t.Errorf("%s archived = %v", id, s.Archived)
		}
	}
	if h, _ := m.st.Session("h1"); slices.Contains(h.Watching, "a1") {
		t.Error("archived a1 still watched")
	}

	// All refused: an error. Back again, in one call.
	if text, isErr := callOn(t, m, alice, "archive_session", map[string]any{"sessions": []string{"t-bob", "h1"}}); !isErr || !strings.Contains(text, "Not archived") {
		t.Errorf("all refused: %v %s", isErr, text)
	}
	if text, isErr := callOn(t, m, alice, "archive_session", map[string]any{"sessions": []string{"a1", "a2"}, "archived": false}); isErr || !strings.Contains(text, "Brought back 2 of 2") {
		t.Errorf("unarchive: %s", text)
	}
	// The single form answers as before, also given in `sessions`.
	if text, isErr := callOn(t, m, alice, "archive_session", map[string]any{"sessions": "a1"}); isErr || !strings.Contains(text, `Archived "fix login" in alpha`) {
		t.Errorf("one in sessions: %s", text)
	}
	if text, isErr := callOn(t, m, alice, "archive_session", map[string]any{}); !isErr {
		t.Errorf("nothing given: %s", text)
	}
}

// list_sessions with finished=true: the same check as Collie's dialog.
func TestHomeListsFinishedSessions(t *testing.T) {
	m, s := tidyFixture(t, []string{"merged", "merged2"}, "merged", "merged2", "unmerged", "empty")
	tc := homeConn("alice", "")
	text, isErr := callOn(t, m, tc, "list_sessions", map[string]any{"finished": true})
	if isErr {
		t.Fatal(text)
	}
	var out struct {
		Finished []struct {
			ID       string `json:"id"`
			Finished string `json:"finished"`
		} `json:"finished"`
		Notes []string `json:"notes"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%v:\n%s", err, text)
	}
	var ids []string
	for _, f := range out.Finished {
		ids = append(ids, f.ID)
		if !strings.Contains(f.Finished, "origin/main has all 1 commits of collie/") {
			t.Errorf("why: %q", f.Finished)
		}
	}
	slices.Sort(ids)
	want := []string{s["merged"].ID, s["merged2"].ID}
	slices.Sort(want)
	if !slices.Equal(ids, want) || len(out.Notes) != 0 {
		t.Errorf("finished %v, want %v; notes %v", ids, want, out.Notes)
	}
	// limit: the rest is noted.
	text, _ = callOn(t, m, tc, "list_sessions", map[string]any{"finished": true, "project": "app", "limit": 1})
	if !strings.Contains(text, "1 more finished sessions are not listed") {
		t.Errorf("limited:\n%s", text)
	}
}
