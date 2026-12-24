package gitutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// breakFirst is a sequence editor that stops an interactive rebase before
// its first step, as `sed -i '1i break'` would with GNU sed (BSD sed, on a
// Mac, reads that differently).
const breakFirst = `f() { { echo break; cat "$1"; } > "$1.new" && mv "$1.new" "$1"; }; f`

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
	pathRemotes(t) // (its remote is a folder)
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

// A worktree is removed only when nothing in it is uncommitted; its
// branch stays, and it comes back from the branch at the same path.
func TestParkAndRestoreWorktree(t *testing.T) {
	repo, base, wt := statesRepo(t)
	if err := os.MkdirAll(filepath.Join(wt["unmerged"], "node_modules", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, wt["unmerged"], "node_modules/x/index.js", "ignored")
	write(t, wt["unmerged"], ".gitignore", "node_modules/\n")
	git(t, wt["unmerged"], "add", ".gitignore")
	git(t, wt["unmerged"], "commit", "-q", "-m", "ignore")
	tip := strings.TrimSpace(gitOut(t, wt["unmerged"], "rev-parse", "HEAD"))

	// What git ignores is listed before.
	res, err := WorktreeStates(repo, nil, StatesOpts{Ignored: true, Worktrees: refs(base, wt, "unmerged")})
	if err != nil || len(res.Worktrees[0].Ignored) != 1 || res.Worktrees[0].Ignored[0] != "node_modules/" || res.Worktrees[0].Uncommitted != 0 {
		t.Fatalf("ignored: %+v %v", res, err)
	}

	// Uncommitted changes: nothing happens.
	p, err := ParkWorktree(repo, wt["dirty"], ParkOpts{Branch: "collie/dirty", Base: base})
	if err != nil || p.Removed || p.Uncommitted != 1 {
		t.Fatalf("dirty: %+v %v", p, err)
	}
	if _, err := os.Stat(filepath.Join(wt["dirty"], "wip.txt")); err != nil {
		t.Fatal("the uncommitted file is gone")
	}

	p, err = ParkWorktree(repo, wt["unmerged"], ParkOpts{Branch: "collie/unmerged", Base: base})
	if err != nil || !p.Removed || p.Tip != tip || p.Unpushed != 2 {
		t.Fatalf("park: %+v %v", p, err)
	}
	if _, err := os.Stat(wt["unmerged"]); !os.IsNotExist(err) {
		t.Fatal("the folder is still there")
	}
	if !branchExists(t, repo, "collie/unmerged") || strings.Contains(gitOut(t, repo, "worktree", "list"), wt["unmerged"]) {
		t.Fatal("branch gone, or git still lists the worktree")
	}
	// Again: already gone.
	if p, err := ParkWorktree(repo, wt["unmerged"], ParkOpts{Branch: "collie/unmerged", Base: base}); err != nil || !p.Removed {
		t.Fatalf("again: %+v %v", p, err)
	}

	r, err := RestoreWorktree(repo, wt["unmerged"], "collie/unmerged", tip, "")
	if err != nil || r.Tip != tip || r.BranchMade || r.Already {
		t.Fatalf("restore: %+v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(wt["unmerged"], "unmerged.txt")); err != nil {
		t.Fatal("the committed file isn't back")
	}
	if _, err := os.Stat(filepath.Join(wt["unmerged"], "node_modules")); !os.IsNotExist(err) {
		t.Fatal("ignored files came back?")
	}
	if b := strings.TrimSpace(gitOut(t, wt["unmerged"], "branch", "--show-current")); b != "collie/unmerged" {
		t.Fatalf("checked out %q", b)
	}
	if r, err := RestoreWorktree(repo, wt["unmerged"], "collie/unmerged", tip, ""); err != nil || !r.Already {
		t.Fatalf("restore again: %+v %v", r, err)
	}
}

// A branch deleted meanwhile is made again at the commit the worktree
// had; with that commit gone too, it says so.
func TestRestoreWorktreeWithoutItsBranch(t *testing.T) {
	repo, base, wt := statesRepo(t)
	p, err := ParkWorktree(repo, wt["unmerged"], ParkOpts{Branch: "collie/unmerged", Base: base})
	if err != nil || !p.Removed {
		t.Fatal(p, err)
	}
	git(t, repo, "branch", "-q", "-D", "collie/unmerged")
	r, err := RestoreWorktree(repo, wt["unmerged"], "collie/unmerged", p.Tip, "")
	if err != nil || !r.BranchMade || r.Tip != p.Tip {
		t.Fatalf("%+v %v", r, err)
	}
	if !branchExists(t, repo, "collie/unmerged") {
		t.Fatal("branch not made again")
	}
	if _, err := ParkWorktree(repo, wt["unmerged"], ParkOpts{Branch: "collie/unmerged", Base: base}); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "branch", "-q", "-D", "collie/unmerged")
	if _, err := RestoreWorktree(repo, wt["unmerged"], "collie/unmerged", strings.Repeat("e", 40), ""); !errors.Is(err, ErrBranchGone) {
		t.Fatalf("gone: %v", err)
	}
	// A folder that is there and isn't the worktree is left alone.
	if err := os.MkdirAll(wt["unmerged"], 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, wt["unmerged"], "mine.txt", "keep")
	if _, err := RestoreWorktree(repo, wt["unmerged"], "collie/pushed", "", ""); err == nil || !strings.Contains(err.Error(), "there already") {
		t.Fatalf("over a folder: %v", err)
	}
	// The branch checked out elsewhere: git's refusal comes back.
	if _, err := ParkWorktree(repo, wt["pushed"], ParkOpts{Branch: "collie/pushed", Base: base}); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "checkout", "-q", "collie/pushed")
	other := filepath.Join(t.TempDir(), "pushed")
	if _, err := RestoreWorktree(repo, other, "collie/pushed", "", ""); err == nil {
		t.Fatal("checked out a branch twice")
	}
}

// Through the helper, as in a container; an older helper refuses plainly.
func TestParkAndRestoreThroughTheHelper(t *testing.T) {
	repo, base, wt := statesRepo(t)
	h := Helper{Run: func(_ time.Duration, c bool, req []byte) ([]byte, error) {
		if c {
			t.Error("park or restore got the user's credentials")
		}
		var out bytes.Buffer
		ServeHelper(bytes.NewReader(req), &out)
		return out.Bytes(), nil
	}}
	p, err := h.ParkWorktree(repo, wt["merged"], ParkOpts{Branch: "collie/merged", Base: base})
	if err != nil || !p.Removed || len(p.Tip) != 40 {
		t.Fatalf("%+v %v", p, err)
	}
	r, err := h.RestoreWorktree(repo, wt["merged"], "collie/merged", p.Tip, "")
	if err != nil || r.Tip != p.Tip {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := h.RestoreWorktree(repo, filepath.Join(t.TempDir(), "x"), "collie/nosuch", "", ""); !errors.Is(err, ErrBranchGone) {
		t.Errorf("branch gone through the helper: %v", err)
	}
	old := Helper{Run: func(_ time.Duration, _ bool, req []byte) ([]byte, error) {
		var r helperReq
		_ = json.Unmarshal(req, &r)
		return json.Marshal(helperResp{Error: `unknown operation "` + r.Op + `"`})
	}}
	if _, err := old.ParkWorktree(repo, wt["pushed"], ParkOpts{Branch: "collie/pushed", Base: base}); err == nil || !strings.Contains(err.Error(), "older Collie") {
		t.Errorf("old helper, park: %v", err)
	}
	if _, err := os.Stat(wt["pushed"]); err != nil {
		t.Fatal("an old helper's refusal removed the worktree")
	}
	if _, err := old.RestoreWorktree(repo, wt["pushed"], "collie/pushed", "", ""); err == nil || !strings.Contains(err.Error(), "older Collie") {
		t.Errorf("old helper, restore: %v", err)
	}
}

// worktreeListed: git lists path as one of repo's worktrees.
func worktreeListed(t *testing.T, repo, path string) bool {
	t.Helper()
	return strings.Contains(gitOut(t, repo, "worktree", "list", "--porcelain"), "worktree "+path+"\n")
}

func refThere(repo, ref string) bool {
	return exec.Command("git", "-C", repo, "rev-parse", "--verify", "-q", ref).Run() == nil
}

func beside(t *testing.T, path, prefix string) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(filepath.Dir(path), prefix+"*"))
	return m
}

// Nothing only the worktree holds is removed with it: commits on a
// detached HEAD or another branch, a rebase or merge in progress, checked
// out submodules. A locked worktree is left alone too. The check before
// (WorktreeStates) says the same.
func TestParkKeepsWhatOnlyTheWorktreeHas(t *testing.T) {
	repo, base, wt := statesRepo(t)
	keep := KeepRef("0123456789abcdef")
	kept := func(name, branch, want, detail string) {
		t.Helper()
		p, err := ParkWorktree(repo, wt[name], ParkOpts{Branch: branch, Base: base, Keep: keep})
		if err != nil || p.Removed || p.Blocked != want || (detail != "" && p.Detail != detail) {
			t.Fatalf("%s: %+v %v, want kept for %s", name, p, err, want)
		}
		if _, err := os.Stat(filepath.Join(wt[name], ".git")); err != nil {
			t.Fatalf("%s: the worktree went: %v", name, err)
		}
		if !worktreeListed(t, repo, wt[name]) || len(beside(t, wt[name], TrashPrefix)) > 0 || refThere(repo, keep) {
			t.Fatalf("%s: git forgot it, or it was moved, or a ref was left", name)
		}
		res, err := WorktreeStates(repo, nil, StatesOpts{Ignored: true, Worktrees: []WorktreeRef{{Path: wt[name], Branch: branch, Base: base}}})
		if err != nil || res.Worktrees[0].Blocked != want {
			t.Fatalf("%s: the check before says %+v %v", name, res.Worktrees, err)
		}
	}

	// A detached HEAD with a commit of its own.
	git(t, wt["unmerged"], "checkout", "-q", "--detach")
	commitFile(t, wt["unmerged"], "detached.txt")
	kept("unmerged", "collie/unmerged", BlockDetached, "")
	// Another branch.
	git(t, wt["unmerged"], "checkout", "-q", "-b", "side")
	kept("unmerged", "collie/unmerged", BlockOtherBranch, "side")

	// A rebase stopped on its way (nothing uncommitted).
	commitFile(t, wt["pushed"], "second.txt")
	git(t, wt["pushed"], "-c", "sequence.editor="+breakFirst, "rebase", "-q", "-i", base)
	kept("pushed", "collie/pushed", BlockRebase, "")

	// A merge not committed yet.
	git(t, wt["merged"], "merge", "-q", "-s", "ours", "--no-ff", "--no-commit", "collie/unmerged")
	kept("merged", "collie/merged", BlockMerge, "")

	// A checked out submodule: its repository is in the worktree's git
	// folder.
	sub := t.TempDir()
	git(t, sub, "init", "-q", "-b", "main")
	commitFile(t, sub, "s.txt")
	git(t, wt["empty"], "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "lib")
	git(t, wt["empty"], "commit", "-q", "-m", "lib")
	kept("empty", "collie/empty", BlockSubmodules, "lib")

	// Locked.
	other := filepath.Join(filepath.Dir(wt["merged"]), "locked")
	if err := AddWorktree(repo, other, "collie/locked", base); err != nil {
		t.Fatal(err)
	}
	wt["locked"] = other
	git(t, repo, "worktree", "unlock", other) // Collie's own lock
	git(t, repo, "worktree", "lock", "--reason", "on a USB disk", other)
	kept("locked", "collie/locked", BlockLocked, "on a USB disk")
}

// The folder is moved aside whole, and a ref keeps its commit until the
// worktree is made again; that is made beside the path and moved there
// once whole. What a cut-off restore left is cleared, and a half-made
// worktree at the path isn't taken as made again.
func TestParkMovesAsideAndRestoreIsWhole(t *testing.T) {
	repo, base, wt := statesRepo(t)
	path := wt["unmerged"]
	keep := KeepRef("0123456789abcdef")
	p, err := ParkWorktree(repo, path, ParkOpts{Branch: "collie/unmerged", Base: base, Keep: keep})
	if err != nil || !p.Removed {
		t.Fatal(p, err)
	}
	if filepath.Dir(p.Trash) != filepath.Dir(path) || !strings.HasPrefix(filepath.Base(p.Trash), TrashPrefix+"unmerged-") {
		t.Fatalf("trash %q", p.Trash)
	}
	if _, err := os.Stat(filepath.Join(p.Trash, "unmerged.txt")); err != nil {
		t.Fatalf("the moved folder: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) || worktreeListed(t, repo, path) {
		t.Fatal("still there, or git still lists it")
	}
	if got := strings.TrimSpace(gitOut(t, repo, "rev-parse", keep)); got != p.Tip {
		t.Fatalf("kept %q, want %q", got, p.Tip)
	}

	// The branch deleted meanwhile, and no tip given: the kept ref has it.
	git(t, repo, "branch", "-q", "-D", "collie/unmerged")
	left := filepath.Join(filepath.Dir(path), NewPrefix+"unmerged-dead")
	if err := os.MkdirAll(left, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, left, "half.txt", "x")
	r, err := RestoreWorktree(repo, path, "collie/unmerged", "", keep)
	if err != nil || !r.BranchMade || r.Tip != p.Tip {
		t.Fatalf("restore: %+v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(path, "unmerged.txt")); err != nil || !worktreeListed(t, repo, path) {
		t.Fatalf("not made again: %v", err)
	}
	if n := beside(t, path, NewPrefix); len(n) > 0 {
		t.Fatalf("left beside it: %v", n)
	}
	if refThere(repo, keep) {
		t.Fatal("the kept ref stayed")
	}

	// Half a checkout at the path: not taken, not touched.
	if err := os.Remove(filepath.Join(path, "unmerged.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreWorktree(repo, path, "collie/unmerged", "", ""); err == nil || !strings.Contains(err.Error(), "isn't a clean worktree") {
		t.Fatalf("half made: %v", err)
	}
	if _, err := os.Stat(filepath.Join(path, "unmerged.txt")); !os.IsNotExist(err) {
		t.Fatal("it was changed")
	}
	// Nor one on a detached HEAD.
	git(t, path, "checkout", "-q", "--", ".")
	git(t, path, "checkout", "-q", "--detach")
	if _, err := RestoreWorktree(repo, path, "collie/unmerged", "", ""); err == nil {
		t.Fatal("took a detached worktree as made again")
	}
	git(t, path, "checkout", "-q", "collie/unmerged")
	if r, err := RestoreWorktree(repo, path, "collie/unmerged", "", ""); err != nil || !r.Already {
		t.Fatalf("whole: %+v %v", r, err)
	}

	// Deleting the session drops the kept ref.
	if _, err := ParkWorktree(repo, path, ParkOpts{Branch: "collie/unmerged", Base: base, Keep: keep}); err != nil {
		t.Fatal(err)
	}
	if _, err := RetireWorktree(repo, path, RetireOpts{Branch: "collie/unmerged", DropRef: keep}); err != nil || refThere(repo, keep) {
		t.Fatalf("retire: %v, ref there %v", err, refThere(repo, keep))
	}
	// Only Collie's refs are taken.
	if _, err := ParkWorktree(repo, wt["pushed"], ParkOpts{Branch: "collie/pushed", Keep: "refs/heads/main"}); err == nil {
		t.Fatal("kept with any ref")
	}
}
