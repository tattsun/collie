package gitutil

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sharedRepo is a project repository cloned from a remote with one commit
// on main, and the remote.
func sharedRepo(t *testing.T) (shared, remote string) {
	t.Helper()
	remote = t.TempDir()
	git(t, remote, "init", "-q", "-b", "main")
	commitFile(t, remote, "a.txt")
	shared = filepath.Join(t.TempDir(), "project")
	git(t, filepath.Dir(shared), "clone", "-q", remote, shared)
	return shared, remote
}

func hasObject(dir, id string) bool {
	return refThere(dir, id+"^{object}")
}

// A worktree from a member's own repository: its branch and commits are
// in that repository only, which borrows the project repository's
// objects and has its remotes, but none of its hooks.
func TestOwnWorktree(t *testing.T) {
	pathRemotes(t) // (its remote is a folder)
	shared, remote := sharedRepo(t)
	// Another member's hook in the project repository.
	hook := filepath.Join(t.TempDir(), "hook-ran")
	for _, h := range []string{"post-checkout", "pre-commit"} {
		write(t, filepath.Join(shared, ".git", "hooks"), h, "#!/bin/sh\ntouch "+hook+"\n")
		if err := os.Chmod(filepath.Join(shared, ".git", "hooks", h), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	commitFile(t, remote, "b.txt") // newer than the clone: fetched first
	tip := strings.TrimSpace(gitOut(t, remote, "rev-parse", "HEAD"))
	root := t.TempDir()
	own, wt := filepath.Join(root, ".repo"), filepath.Join(root, "s1")

	h := inProcess(t)
	base, err := h.OwnWorktree(shared, own, wt, "collie/s1", OwnOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if base != tip {
		t.Errorf("based on %s, want the remote's newest %s", base, tip)
	}
	if !isBare(own) || !isWorktreeDir(wt) {
		t.Fatalf("own repository bare %v, worktree there %v", isBare(own), isWorktreeDir(wt))
	}
	if refThere(shared, "refs/heads/collie/s1") || !refThere(own, "refs/heads/collie/s1") {
		t.Error("the branch is in the project repository, or not in the own one")
	}
	if got := strings.TrimSpace(gitOut(t, own, "config", "remote.origin.url")); got != remote {
		t.Errorf("origin is %q, want %q", got, remote)
	}
	if got := strings.TrimSpace(gitOut(t, own, "symbolic-ref", "refs/remotes/origin/HEAD")); got != "refs/remotes/origin/main" {
		t.Errorf("origin/HEAD is %q", got)
	}
	if lockedBy(t, own, wt) != CollieLock {
		t.Error("the worktree has no lock of Collie's")
	}

	commitFile(t, wt, "c.txt")
	mine := strings.TrimSpace(gitOut(t, wt, "rev-parse", "HEAD"))
	if hasObject(shared, mine) || !hasObject(own, mine) {
		t.Error("the session's commit is in the project repository's objects")
	}
	if _, err := os.Stat(hook); err == nil {
		t.Error("the project repository's hook ran in the member's worktree")
	}

	st, err := h.WorktreeStates(own, StatesOpts{Worktrees: []WorktreeRef{{Path: wt, Branch: "collie/s1", Base: base}}})
	if err != nil || st.Default != "origin/main" || len(st.Worktrees) != 1 || st.Worktrees[0].Commits != 1 || st.Worktrees[0].Merged {
		t.Errorf("states in the own repository: %+v %v", st, err)
	}

	// Parked and made again, all in the own repository.
	if _, err := h.ParkWorktree(own, wt, ParkOpts{Branch: "collie/s1", Base: base, Keep: KeepRef("00000000000000a1")}); err != nil {
		t.Fatal(err)
	}
	if isWorktreeDir(wt) {
		t.Fatal("still there after parking")
	}
	r, err := h.RestoreWorktree(own, wt, "collie/s1", mine, KeepRef("00000000000000a1"))
	if err != nil || r.Tip != mine {
		t.Fatalf("restore: %+v %v", r, err)
	}

	// A second worktree reuses the repository.
	wt2 := filepath.Join(root, "s2")
	if _, err := h.OwnWorktree(shared, own, wt2, "collie/s2", OwnOpts{From: "HEAD", FromShared: true}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(gitOut(t, wt2, "rev-parse", "HEAD")); got != HeadCommit(shared) {
		t.Errorf("from the project folder's commit: at %s, want %s", got, HeadCommit(shared))
	}
	res, err := h.RetireWorktree(own, wt2, RetireOpts{Branch: "collie/s2"})
	if err != nil || !res.Removed {
		t.Errorf("retire: %+v %v", res, err)
	}

	// The project's remote moved: so does the own repository's.
	git(t, shared, "remote", "set-url", "origin", remote+"/")
	if err := h.EnsureOwnRepo(shared, own); err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(strings.TrimSpace(gitOut(t, own, "config", "--get-all", "remote.origin.url")), "\n"); len(got) != 1 || got[0] != remote+"/" {
		t.Errorf("origin is now %q", got)
	}
}

// Without a remote, the project repository is the own repository's
// origin: a session's branch reaches it only by a push.
func TestOwnWorktreeWithoutRemote(t *testing.T) {
	shared := t.TempDir()
	git(t, shared, "init", "-q", "-b", "main")
	commitFile(t, shared, "a.txt")
	root := t.TempDir()
	own, wt := filepath.Join(root, ".repo"), filepath.Join(root, "s1")
	if _, err := inProcess(t).OwnWorktree(shared, own, wt, "collie/s1", OwnOpts{}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(gitOut(t, own, "config", "remote.origin.url")); got != shared {
		t.Errorf("origin is %q, want the project repository", got)
	}
	if got := strings.TrimSpace(gitOut(t, own, "rev-parse", "refs/remotes/origin/main")); got != HeadCommit(shared) {
		t.Errorf("origin/main is %q", got)
	}
	commitFile(t, wt, "b.txt")
	git(t, wt, "push", "-q", "origin", "collie/s1")
	if !refThere(shared, "refs/heads/collie/s1") {
		t.Error("the push didn't reach the project repository")
	}
}

// An empty project repository gets its initial commit first.
func TestOwnWorktreeEmptyRepo(t *testing.T) {
	shared := t.TempDir()
	git(t, shared, "init", "-q", "-b", "main")
	root := t.TempDir()
	base, err := inProcess(t).OwnWorktree(shared, filepath.Join(root, ".repo"), filepath.Join(root, "s1"), "collie/s1", OwnOpts{Author: Author{Name: "A", Email: "a@e"}})
	if err != nil || base != HeadCommit(shared) {
		t.Fatalf("base %q, %v", base, err)
	}
}

// Continuing another member's session: their branch, from their own
// repository, lands at a FromRef in this member's, and the new worktree
// starts there.
func TestFetchBranch(t *testing.T) {
	shared, _ := sharedRepo(t)
	alice, bob := t.TempDir(), t.TempDir()
	aOwn, bOwn := filepath.Join(alice, ".repo"), filepath.Join(bob, ".repo")
	h := inProcess(t)
	aWt := filepath.Join(alice, "s1")
	if _, err := h.OwnWorktree(shared, aOwn, aWt, "collie/s1", OwnOpts{}); err != nil {
		t.Fatal(err)
	}
	commitFile(t, aWt, "alice.txt")
	tip := strings.TrimSpace(gitOut(t, aWt, "rev-parse", "HEAD"))

	if err := h.EnsureOwnRepo(shared, bOwn); err != nil {
		t.Fatal(err)
	}
	ref := FromRef("00000000000000b1")
	if err := h.FetchBranch(bOwn, aOwn, "collie/s1", ref); err != nil {
		t.Fatal(err)
	}
	bWt := filepath.Join(bob, "s2")
	base, err := h.OwnWorktree(shared, bOwn, bWt, "collie/s2", OwnOpts{From: ref, DropFrom: true})
	if err != nil || base != tip {
		t.Fatalf("base %s (%v), want alice's %s", base, err, tip)
	}
	if refThere(bOwn, ref) {
		t.Error("the FromRef stayed")
	}
	if hasObject(shared, tip) {
		t.Error("alice's commit reached the project repository")
	}

	if err := h.FetchBranch(bOwn, aOwn, "collie/nope", ref); !errors.Is(err, ErrUnknownCommit) {
		t.Errorf("a branch that isn't there: %v", err)
	}
	for _, bad := range [][2]string{{"-x", ref}, {"collie/s1", "refs/heads/main"}, {"collie/s1", "refs/collie/from/zz"}} {
		if err := h.FetchBranch(bOwn, aOwn, bad[0], bad[1]); err == nil {
			t.Errorf("fetched %q into %q", bad[0], bad[1])
		}
	}
}
