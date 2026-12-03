package gitutil

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// statesRepo is a clone of a remote, with session worktrees made from
// main: "merged" was pushed and merged on the remote with a merge commit
// (as a pull request is) after the clone last fetched; "unmerged" has a
// commit of its own; "pushed" is pushed but not merged; "dirty" is merged
// but has an untracked file; "empty" has no commits.
func statesRepo(t *testing.T) (repo, base string, wt map[string]string) {
	t.Helper()
	remote := t.TempDir()
	git(t, remote, "init", "-q", "-b", "main")
	commitFile(t, remote, "a.txt")
	repo = filepath.Join(t.TempDir(), "repo")
	git(t, filepath.Dir(repo), "clone", "-q", remote, repo)
	base = strings.TrimSpace(gitOut(t, repo, "rev-parse", "HEAD"))
	wt = map[string]string{}
	root := t.TempDir()
	for _, name := range []string{"merged", "unmerged", "pushed", "dirty", "empty"} {
		p := filepath.Join(root, name)
		if err := AddWorktree(repo, p, "collie/"+name, base); err != nil {
			t.Fatal(err)
		}
		wt[name] = p
	}
	for _, name := range []string{"merged", "unmerged", "pushed", "dirty"} {
		commitFile(t, wt[name], name+".txt")
	}
	write(t, wt["dirty"], "wip.txt", "not committed")
	for _, name := range []string{"merged", "pushed", "dirty"} {
		git(t, repo, "push", "-q", "origin", "collie/"+name)
	}
	for _, name := range []string{"merged", "dirty"} {
		git(t, remote, "merge", "-q", "--no-ff", "-m", "Merge pull request: "+name, "collie/"+name)
	}
	return repo, base, wt
}

func refs(base string, wt map[string]string, names ...string) []WorktreeRef {
	var out []WorktreeRef
	for _, n := range names {
		out = append(out, WorktreeRef{Path: wt[n], Branch: "collie/" + n, Base: base})
	}
	return out
}

func TestWorktreeStates(t *testing.T) {
	repo, base, wt := statesRepo(t)
	names := []string{"merged", "unmerged", "pushed", "dirty", "empty"}

	// Without a fetch, the clone hasn't seen the merges yet.
	res, err := WorktreeStates(repo, nil, StatesOpts{Worktrees: refs(base, wt, names...)})
	if err != nil {
		t.Fatal(err)
	}
	if res.Default != "origin/main" || res.Fetched {
		t.Fatalf("default %q, fetched %v", res.Default, res.Fetched)
	}
	if st := res.Worktrees[0]; st.Merged || st.Ahead != 1 {
		t.Fatalf("merged before the fetch: %+v", st)
	}

	res, err = WorktreeStates(repo, nil, StatesOpts{Fetch: true, Worktrees: refs(base, wt, names...)})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fetched || res.FetchError != "" {
		t.Fatalf("fetched %v: %s", res.Fetched, res.FetchError)
	}
	got := map[string]WorktreeState{}
	for i, st := range res.Worktrees {
		if st.Path != wt[names[i]] {
			t.Fatalf("answer %d is for %s", i, st.Path)
		}
		if !st.Exists || st.Error != "" || len(st.Tip) != 40 {
			t.Fatalf("%s: %+v", names[i], st)
		}
		got[names[i]] = st
	}
	want := map[string]WorktreeState{
		"merged":   {Commits: 1, Merged: true},
		"unmerged": {Commits: 1, Ahead: 1, Unpushed: 1},
		"pushed":   {Commits: 1, Ahead: 1},
		"dirty":    {Commits: 1, Merged: true, Uncommitted: 1},
		"empty":    {Commits: 0, Merged: true},
	}
	for name, w := range want {
		st := got[name]
		if st.Commits != w.Commits || st.Merged != w.Merged || st.Ahead != w.Ahead || st.Unpushed != w.Unpushed || st.Uncommitted != w.Uncommitted {
			t.Errorf("%s: got %+v, want %+v", name, st, w)
		}
	}

	// A worktree folder that is gone: its branch is looked at.
	if err := RemoveWorktree(repo, wt["merged"]); err != nil {
		t.Fatal(err)
	}
	res, err = WorktreeStates(repo, nil, StatesOpts{Worktrees: append(refs(base, wt, "merged"),
		WorktreeRef{Path: filepath.Join(t.TempDir(), "gone"), Branch: "collie/nosuch", Base: base})})
	if err != nil {
		t.Fatal(err)
	}
	if st := res.Worktrees[0]; st.Exists || !st.Merged || st.Tip != got["merged"].Tip || st.Error != "" {
		t.Errorf("without its folder: %+v", st)
	}
	if st := res.Worktrees[1]; st.Error == "" || st.Merged {
		t.Errorf("neither folder nor branch: %+v", st)
	}
}

// A worktree whose checkout moved off its branch counts as merged only if
// both are.
func TestWorktreeStatesLooksAtBranchAndCheckout(t *testing.T) {
	repo, base, wt := statesRepo(t)
	git(t, wt["empty"], "checkout", "-q", "--detach", "collie/unmerged")
	res, err := WorktreeStates(repo, nil, StatesOpts{Fetch: true, Worktrees: refs(base, wt, "empty")})
	if err != nil {
		t.Fatal(err)
	}
	if st := res.Worktrees[0]; st.Merged || st.Ahead != 1 || st.Commits != 1 {
		t.Errorf("%+v", st)
	}
}

// Without a remote, the local main branch is the default one; a fetch
// has nothing to do.
func TestWorktreeStatesWithoutRemote(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	commitFile(t, repo, "a.txt")
	base := strings.TrimSpace(gitOut(t, repo, "rev-parse", "HEAD"))
	p := filepath.Join(t.TempDir(), "s")
	if err := AddWorktree(repo, p, "collie/s", base); err != nil {
		t.Fatal(err)
	}
	commitFile(t, p, "b.txt")
	git(t, repo, "merge", "-q", "--no-ff", "-m", "merge", "collie/s")
	res, err := WorktreeStates(repo, nil, StatesOpts{Fetch: true, Worktrees: []WorktreeRef{{Path: p, Branch: "collie/s", Base: base}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Default != "main" || res.Fetched || res.FetchError != "" {
		t.Fatalf("%+v", res)
	}
	if st := res.Worktrees[0]; !st.Merged || st.Commits != 1 || st.Unpushed != 1 {
		t.Errorf("%+v", st)
	}
}

// A remote that can't be reached: the refs already there are used, and
// the answer says why nothing was fetched.
func TestWorktreeStatesFetchFails(t *testing.T) {
	repo, base, wt := statesRepo(t)
	git(t, repo, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone"))
	res, err := WorktreeStates(repo, nil, StatesOpts{Fetch: true, Worktrees: refs(base, wt, "merged")})
	if err != nil {
		t.Fatal(err)
	}
	if res.Fetched || res.FetchError == "" || res.Worktrees[0].Merged {
		t.Errorf("%+v", res)
	}
}

// Through the helper: the fetch gets the user's credentials, a plain look
// doesn't; a helper from before the operation says so plainly.
func TestWorktreeStatesThroughTheHelper(t *testing.T) {
	repo, base, wt := statesRepo(t)
	var creds []bool
	h := Helper{Run: func(_ time.Duration, c bool, req []byte) ([]byte, error) {
		creds = append(creds, c)
		var out bytes.Buffer
		ServeHelper(bytes.NewReader(req), &out)
		return out.Bytes(), nil
	}}
	if _, err := h.WorktreeStates(repo, StatesOpts{Worktrees: refs(base, wt, "merged")}); err != nil {
		t.Fatal(err)
	}
	res, err := h.WorktreeStates(repo, StatesOpts{Fetch: true, Worktrees: refs(base, wt, "merged")})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Worktrees[0].Merged || len(creds) != 2 || creds[0] || !creds[1] {
		t.Errorf("states %+v, credentials %v", res, creds)
	}

	old := Helper{Run: func(time.Duration, bool, []byte) ([]byte, error) {
		return json.Marshal(helperResp{Error: `unknown operation "worktree-states"`})
	}}
	if _, err := old.WorktreeStates(repo, StatesOpts{}); err == nil || !strings.Contains(err.Error(), "older Collie") {
		t.Errorf("old helper: %v", err)
	}
	if _, err := os.Stat(wt["merged"]); err != nil {
		t.Fatal(err)
	}
}
