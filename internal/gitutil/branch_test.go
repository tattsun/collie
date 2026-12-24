package gitutil

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The branch a session's worktree is on, from what the repository keeps
// of it.
func TestWorktreeBranch(t *testing.T) {
	repo, _, wt := statesRepo(t)
	if got := WorktreeBranch(repo, wt["merged"]); got != "collie/merged" {
		t.Errorf("a worktree's branch: %q", got)
	}
	git(t, wt["merged"], "switch", "-q", "-c", "fix/login")
	if got := WorktreeBranch(repo, wt["merged"]); got != "fix/login" {
		t.Errorf("after a switch: %q", got)
	}
	git(t, wt["merged"], "switch", "-q", "--detach")
	if got := WorktreeBranch(repo, wt["merged"]); got != "HEAD" {
		t.Errorf("detached: %q", got)
	}
	if got := WorktreeBranch(repo, filepath.Join(repo, "nosuch")); got != "" {
		t.Errorf("no such worktree: %q", got)
	}
	// The worktree's own .git file, which its agent can write, isn't asked.
	other, _, owt := statesRepo(t)
	b, err := os.ReadFile(filepath.Join(owt["pushed"], ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt["pushed"], ".git"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, owt["pushed"], "switch", "-q", "-c", "elsewhere")
	if got := WorktreeBranch(repo, wt["pushed"]); got != "collie/pushed" {
		t.Errorf("a .git file pointing at %s: %q", other, got)
	}
	// Nor is a link followed.
	head := filepath.Join(repo, ".git", "worktrees", "dirty", "HEAD")
	if err := os.Remove(head); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, ".git", "HEAD"), head); err != nil {
		t.Fatal(err)
	}
	if got := WorktreeBranch(repo, wt["dirty"]); got != "" {
		t.Errorf("a linked HEAD was read: %q", got)
	}

	// A member's own repository is a bare one.
	bare := filepath.Join(t.TempDir(), "own.git")
	git(t, filepath.Dir(bare), "clone", "-q", "--bare", other, bare)
	p := filepath.Join(t.TempDir(), "s1")
	git(t, bare, "worktree", "add", "-q", "-b", "collie/s1", p, "main")
	if got := WorktreeBranch(bare, p); got != "collie/s1" {
		t.Errorf("a bare repository's worktree: %q", got)
	}
}

func TestOriginURL(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	if got := OriginURL(dir); got != "" {
		t.Errorf("no remote: %q", got)
	}
	git(t, dir, "remote", "add", "upstream", "https://github.com/up/stream.git")
	git(t, dir, "remote", "add", "origin", "https://github.com/acme/api.git")
	git(t, dir, "remote", "set-url", "--add", "origin", "https://github.com/acme/mirror.git")
	if got := OriginURL(dir); got != "https://github.com/acme/api.git" {
		t.Errorf("origin: %q", got)
	}
}

// Which commits a branch has that the default branch doesn't: a pull
// request merged by squashing is told by them.
func TestWorktreeStatesUnmerged(t *testing.T) {
	repo, base, wt := statesRepo(t)
	res, err := WorktreeStates(repo, nil, StatesOpts{Fetch: true, Worktrees: refs(base, wt, "merged", "unmerged")})
	if err != nil {
		t.Fatal(err)
	}
	if u := res.Worktrees[0].Unmerged; len(u) != 0 {
		t.Errorf("a merged branch: %q", u)
	}
	tip := strings.TrimSpace(gitOut(t, wt["unmerged"], "rev-parse", "HEAD"))
	if u := res.Worktrees[1].Unmerged; !slices.Equal(u, []string{tip}) {
		t.Errorf("a branch with one commit: %q, want %s", u, tip)
	}
	// Its worktree went on to another commit, on another branch: both.
	git(t, wt["unmerged"], "switch", "-q", "-c", "more")
	commitFile(t, wt["unmerged"], "more.txt")
	res, err = WorktreeStates(repo, nil, StatesOpts{Worktrees: refs(base, wt, "unmerged")})
	if err != nil {
		t.Fatal(err)
	}
	if u := res.Worktrees[0].Unmerged; len(u) != 2 || !slices.Contains(u, tip) {
		t.Errorf("a worktree that moved on: %q", u)
	}
}
