package gitutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

// RemoteURLs reads only what was written into the repository's own
// .git/config: not files it includes, links, or a .git file pointing at
// another repository (an agent can write all of those).
func TestRemoteURLs(t *testing.T) {
	git := func(dir string, args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	root := t.TempDir()
	other := filepath.Join(root, "other")
	git(root, "init", "-q", other)
	git(other, "remote", "add", "origin", "https://github.com/beta-corp/secret.git")

	a := filepath.Join(root, "a")
	git(root, "init", "-q", a)
	git(a, "remote", "add", "origin", "https://github.com/acme/api.git")
	git(a, "remote", "set-url", "--push", "origin", "git@github.com:acme/api-push.git")
	git(a, "config", "include.path", filepath.Join(other, ".git", "config"))
	if got, want := RemoteURLs(a), []string{"https://github.com/acme/api.git", "git@github.com:acme/api-push.git"}; !slices.Equal(got, want) {
		t.Errorf("RemoteURLs = %q, want %q (without the included file's)", got, want)
	}

	// .git/config a link to another repository's.
	l := filepath.Join(root, "linked")
	git(root, "init", "-q", l)
	if err := os.Remove(filepath.Join(l, ".git", "config")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, ".git", "config"), filepath.Join(l, ".git", "config")); err != nil {
		t.Fatal(err)
	}
	if got := RemoteURLs(l); len(got) != 0 {
		t.Errorf("a linked .git/config was read: %q", got)
	}

	// .git a link, or a file pointing at another repository.
	sl := filepath.Join(root, "symlinked")
	if err := os.MkdirAll(sl, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, ".git"), filepath.Join(sl, ".git")); err != nil {
		t.Fatal(err)
	}
	if got := RemoteURLs(sl); len(got) != 0 {
		t.Errorf("a linked .git was read: %q", got)
	}
	gf := filepath.Join(root, "gitfile")
	if err := os.MkdirAll(gf, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gf, ".git"), []byte("gitdir: "+filepath.Join(other, ".git")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := RemoteURLs(gf); len(got) != 0 {
		t.Errorf("a .git file's repository was read: %q", got)
	}

	// A FIFO for .git/config: nothing, at once.
	ff := filepath.Join(root, "fifo")
	git(root, "init", "-q", ff)
	_ = os.Remove(filepath.Join(ff, ".git", "config"))
	if err := syscall.Mkfifo(filepath.Join(ff, ".git", "config"), 0o644); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if got := RemoteURLs(ff); len(got) != 0 || time.Since(start) > 2*time.Second {
		t.Errorf("a FIFO: %q after %s", got, time.Since(start))
	}

	// No .git at all: not the folders above's.
	inner := filepath.Join(other, "sub")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := RemoteURLs(inner); len(got) != 0 {
		t.Errorf("a parent folder's repository was read: %q", got)
	}
}
