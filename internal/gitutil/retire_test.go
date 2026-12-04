package gitutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// retireRepo is a clone of a remote with a main branch, and three session
// worktrees made from main: one untouched, one with a commit, one with an
// uncommitted file.
func retireRepo(t *testing.T) (repo string, wt map[string]string) {
	t.Helper()
	remote := t.TempDir()
	git(t, remote, "init", "-q", "-b", "main")
	commitFile(t, remote, "a.txt")
	repo = filepath.Join(t.TempDir(), "repo")
	git(t, filepath.Dir(repo), "clone", "-q", remote, repo)
	wt = map[string]string{}
	root := t.TempDir()
	for _, name := range []string{"clean", "committed", "dirty", "merged"} {
		p := filepath.Join(root, name)
		if err := AddWorktree(repo, p, "collie/"+name, ""); err != nil {
			t.Fatal(err)
		}
		wt[name] = p
	}
	commitFile(t, wt["committed"], "b.txt")
	write(t, wt["dirty"], "c.txt", "not committed")
	commitFile(t, wt["merged"], "d.txt")
	git(t, repo, "merge", "-q", "--ff-only", "collie/merged")
	return repo, wt
}

func branchExists(t *testing.T, repo, b string) bool {
	t.Helper()
	return strings.TrimSpace(gitOut(t, repo, "branch", "--list", b)) != ""
}

func TestRetireWorktree(t *testing.T) {
	repo, wt := retireRepo(t)

	// Uncommitted work is kept when asked to.
	res, err := RetireWorktree(repo, wt["dirty"], RetireOpts{KeepWork: true, Branch: "collie/dirty"})
	if err != nil || !res.Dirty || res.Removed {
		t.Fatalf("dirty: %+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(wt["dirty"], "c.txt")); err != nil {
		t.Fatal("the uncommitted file is gone")
	}

	// A worktree with nothing of its own goes with its branch.
	res, err = RetireWorktree(repo, wt["clean"], RetireOpts{KeepWork: true, Branch: "collie/clean"})
	if err != nil || !res.Removed || !res.BranchDeleted || res.Unpushed {
		t.Fatalf("clean: %+v %v", res, err)
	}
	if _, err := os.Stat(wt["clean"]); !os.IsNotExist(err) || branchExists(t, repo, "collie/clean") {
		t.Fatal("clean worktree or branch left")
	}

	// Commits only the branch has keep the branch.
	res, err = RetireWorktree(repo, wt["committed"], RetireOpts{KeepWork: true, Branch: "collie/committed"})
	if err != nil || !res.Removed || res.BranchDeleted || !res.Unpushed {
		t.Fatalf("committed: %+v %v", res, err)
	}
	if !branchExists(t, repo, "collie/committed") {
		t.Fatal("a branch with unmerged commits was deleted")
	}

	// Merged into the (local) default branch: deleted, though never pushed.
	res, err = RetireWorktree(repo, wt["merged"], RetireOpts{Branch: "collie/merged"})
	if err != nil || !res.BranchDeleted || !res.Unpushed {
		t.Fatalf("merged: %+v %v", res, err)
	}

	// Without KeepWork, uncommitted work goes (a person asked for it).
	res, err = RetireWorktree(repo, wt["dirty"], RetireOpts{Branch: "collie/dirty"})
	if err != nil || !res.Removed || !res.BranchDeleted {
		t.Fatalf("dirty, forced: %+v %v", res, err)
	}
	if list := gitOut(t, repo, "worktree", "list", "--porcelain"); strings.Contains(list, "prunable") || strings.Count(list, "worktree ") != 1 {
		t.Fatalf("worktrees left:\n%s", list)
	}

	// Branches not Collie's are never deleted.
	git(t, repo, "branch", "feature")
	if res, _ := RetireWorktree(repo, filepath.Join(t.TempDir(), "gone"), RetireOpts{Branch: "feature"}); res.BranchDeleted || !branchExists(t, repo, "feature") {
		t.Fatal("deleted a branch that isn't Collie's")
	}
}

// Collie's worktrees carry its lock, so a prune where their folders
// aren't (another member's container) keeps them; Collie prunes those whose
// folders it deleted by naming them.
func TestPruneWorktrees(t *testing.T) {
	repo, wt := retireRepo(t)
	if err := os.RemoveAll(wt["clean"]); err != nil {
		t.Fatal(err)
	}
	list := func() string { return gitOut(t, repo, "worktree", "list", "--porcelain") }
	if !strings.Contains(list(), "locked "+CollieLock) {
		t.Fatalf("Collie's worktrees aren't locked:\n%s", list())
	}
	git(t, repo, "worktree", "prune")
	if !strings.Contains(list(), wt["clean"]) {
		t.Fatal("git pruned a locked worktree")
	}
	if err := PruneWorktrees(repo, wt["committed"]); err != nil { // still there: stays locked
		t.Fatal(err)
	}
	if !strings.Contains(list(), wt["clean"]) || strings.Count(list(), "locked "+CollieLock) != strings.Count(list(), "worktree ")-1 {
		t.Fatalf("pruned or unlocked what it wasn't told to:\n%s", list())
	}
	if err := PruneWorktrees(repo, wt["clean"]); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(list(), wt["clean"]) {
		t.Fatal("still known")
	}
	// Someone else's lock stays.
	_ = os.RemoveAll(wt["merged"])
	git(t, repo, "worktree", "unlock", wt["merged"])
	git(t, repo, "worktree", "lock", "--reason", "on a USB disk", wt["merged"])
	if err := PruneWorktrees(repo, wt["merged"]); err != nil || !strings.Contains(list(), wt["merged"]) {
		t.Fatalf("pruned a worktree someone locked: %v", err)
	}
	// Through the helper too.
	_ = os.RemoveAll(wt["committed"])
	h := inProcess(t)
	if err := h.PruneWorktrees(repo, wt["committed"]); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(list(), wt["committed"]) {
		t.Fatal("the helper didn't prune it")
	}
	res, err := h.RetireWorktree(repo, wt["dirty"], RetireOpts{KeepWork: true, Branch: "collie/dirty"})
	if err != nil || !res.Dirty {
		t.Fatalf("helper retire: %+v %v", res, err)
	}
}
