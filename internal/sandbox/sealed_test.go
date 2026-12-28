package sandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/seal"
)

// A sealed session's agent writes its worktree, but not which repository
// that is a worktree of.
func TestSealedWorktreeStaysOfItsRepository(t *testing.T) {
	m := newTestManager(t)
	p := model.Project{ID: "gp", Path: t.TempDir(), OwnerGroup: "g1", Runtime: "container"}
	own := m.OwnRepoOnServer(p.ID, "alice")
	wt := filepath.Join(m.WorktreeRoot(p.ID), "s1")
	admin := filepath.Join(own, "worktrees", "s1")
	if err := os.MkdirAll(admin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(admin, "gitdir"), []byte(filepath.Join(wt, ".git")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	podman := filepath.Join(t.TempDir(), "podman")
	mounts, _ := json.Marshal([]map[string]string{{"Source": m.MemberWorktrees(p.ID, "alice"), "Destination": m.WorktreeRoot(p.ID)}})
	if err := os.WriteFile(podman, []byte("#!/bin/sh\ncat <<'E'\n"+string(mounts)+"\nE\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m.cfg.Podman, m.available = podman, true
	args, err := m.SealPrefix(p, "alice", SealArgs{Session: "s1", Agent: "claude", Worktree: wt, OwnRepo: true, Run: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	var spec seal.Spec
	if err := json.Unmarshal([]byte(args[2]), &spec); err != nil {
		t.Fatal(err)
	}
	keep := map[string]seal.Keep{}
	for _, k := range spec.Keep {
		keep[k.Path] = k
	}
	repo := m.OwnRepo(p.ID)
	for path, readOnly := range map[string]bool{
		wt: false, wt + "/.git": true,
		repo: true, repo + "/worktrees/s1": false, repo + "/worktrees/s1/commondir": true,
	} {
		if k := keep[path]; !k.Need || k.ReadOnly != readOnly {
			t.Errorf("%s is kept as %+v, want read-only: %v", path, k, readOnly)
		}
	}
}

// The worktree's own folder in the repository's worktrees is the one
// whose gitdir names it; what an agent may have planted there is passed
// over.
func TestWorktreeAdmin(t *testing.T) {
	git := filepath.Join(t.TempDir(), ".git")
	put := func(rel, text string) {
		t.Helper()
		p := filepath.Join(git, "worktrees", rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("a/gitdir", "/w/a/.git\n")
	put("b2/gitdir", "/w/b/.git\n")
	put("c/HEAD", "")
	outside := filepath.Join(t.TempDir(), "gitdir")
	if err := os.WriteFile(outside, []byte("/w/d/.git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(git, "worktrees", "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(git, "worktrees", "d", "gitdir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(git, "worktrees", "a"), filepath.Join(git, "worktrees", "e")); err != nil {
		t.Fatal(err)
	}
	for dotGit, want := range map[string]string{"/w/a/.git": "a", "/w/b/.git": "b2", "/w/c/.git": "", "/w/d/.git": ""} {
		got, err := worktreeAdmin(git, dotGit)
		if got != want || (want == "") != (err != nil) {
			t.Errorf("%s: %q, %v; want %q", dotGit, got, err, want)
		}
	}
}

// RemoveSealed deletes a sealed session's folder, read-only folders in it
// too, and nothing it may link to.
func TestRemoveSealed(t *testing.T) {
	m := &Manager{cfg: Config{DataDir: t.TempDir()}}
	home := m.HomeDir("p", "u")
	mod := filepath.Join(home, sealedDir, "s1", "home", "go", "pkg", "mod", "x@v1")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "go.mod"), nil, 0o444); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(t.TempDir(), "keep")
	if err := os.MkdirAll(keep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(keep, filepath.Join(home, sealedDir, "s1", "home", "link")); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{mod, filepath.Dir(mod)} {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.RemoveSealed("p", "u", "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(home, sealedDir, "s1")); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("what it linked to: %v", err)
	}
	// Gone already, or never there.
	if err := m.RemoveSealed("p", "u", "s1"); err != nil {
		t.Error(err)
	}
	if err := m.RemoveSealed("q", "u", "s1"); err != nil {
		t.Error(err)
	}
	if err := m.RemoveSealed("p", "u", "../x"); err == nil {
		t.Error("removed ../x")
	}
}
