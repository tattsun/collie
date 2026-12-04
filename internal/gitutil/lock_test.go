package gitutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lockedBy(t *testing.T, repo, path string) string {
	t.Helper()
	cur := ""
	for _, line := range strings.Split(gitOut(t, repo, "worktree", "list", "--porcelain"), "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			cur = p
		} else if r, ok := strings.CutPrefix(line, "locked"); ok && cur == path {
			return strings.TrimSpace(r)
		}
	}
	return ""
}

// Worktrees from before Collie locked them get its lock, including those
// whose folders this container doesn't have; a lock someone else put on
// stays theirs.
func TestLockWorktrees(t *testing.T) {
	repo, _ := retireRepo(t)
	root := t.TempDir()
	old, gone, theirs := filepath.Join(root, "old"), filepath.Join(root, "gone"), filepath.Join(root, "theirs")
	for i, p := range []string{old, gone, theirs} {
		git(t, repo, "worktree", "add", "-q", "-b", "collie/old"+string(rune('a'+i)), p)
	}
	git(t, repo, "worktree", "lock", "--reason", "on a USB disk", theirs)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	if err := inProcess(t).LockWorktrees(repo, []string{old, gone, theirs, "relative", filepath.Join(root, "unknown")}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{old, gone} {
		if got := lockedBy(t, repo, p); got != CollieLock {
			t.Errorf("%s: locked by %q", p, got)
		}
	}
	if got := lockedBy(t, repo, theirs); got != "on a USB disk" {
		t.Errorf("their lock became %q", got)
	}
	git(t, repo, "worktree", "prune")
	if lockedBy(t, repo, gone) != CollieLock {
		t.Error("pruned a locked worktree")
	}
}

// Collie's lock comes off for a removal and is back on a worktree made
// again, and never keeps a worktree from being parked.
func TestCollieLockThroughParkAndRestore(t *testing.T) {
	repo, wt := retireRepo(t)
	p := wt["committed"]
	if lockedBy(t, repo, p) != CollieLock {
		t.Fatal("a new worktree isn't locked")
	}
	res, err := ParkWorktree(repo, p, ParkOpts{Branch: "collie/committed", Keep: KeepRef("0123456789abcdef")})
	if err != nil || !res.Removed || res.Blocked != "" {
		t.Fatalf("park: %+v %v", res, err)
	}
	if strings.Contains(gitOut(t, repo, "worktree", "list", "--porcelain"), "worktree "+p+"\n") {
		t.Fatal("git still knows the parked worktree")
	}
	if _, err := RestoreWorktree(repo, p, "collie/committed", res.Tip, KeepRef("0123456789abcdef")); err != nil {
		t.Fatal(err)
	}
	if lockedBy(t, repo, p) != CollieLock {
		t.Fatal("the worktree made again isn't locked")
	}
	if err := RemoveWorktree(repo, p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
	r, err := RetireWorktree(repo, wt["clean"], RetireOpts{Branch: "collie/clean"})
	if err != nil || !r.Removed {
		t.Fatalf("retire: %+v %v", r, err)
	}
	if strings.Contains(gitOut(t, repo, "worktree", "list", "--porcelain"), wt["clean"]) {
		t.Fatal("git still knows the retired worktree")
	}
	// Kept for its uncommitted work: still locked.
	if r, err := RetireWorktree(repo, wt["dirty"], RetireOpts{KeepWork: true}); err != nil || !r.Dirty || lockedBy(t, repo, wt["dirty"]) != CollieLock {
		t.Fatalf("kept: %+v %v, locked by %q", r, err, lockedBy(t, repo, wt["dirty"]))
	}
}
