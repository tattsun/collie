package fsutil

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// RemoveAll deletes what read-only folders hold, and changes nothing
// through a link: the folder a link leads to keeps its files and mode.
func TestRemoveAllReadOnly(t *testing.T) {
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "dir")
	deep := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "a", "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(outside, 0o700) })
	for _, d := range []string{deep, filepath.Join(dir, "a"), dir} {
		if err := os.Chmod(d, 0o500); err != nil {
			t.Fatal(err)
		}
	}
	if err := RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
	fi, err := os.Stat(outside)
	if err != nil || fi.Mode().Perm() != 0o500 {
		t.Errorf("the folder a link led to: %v %v", fi.Mode(), err)
	}
	if _, err := os.Stat(filepath.Join(outside, "keep")); err != nil {
		t.Errorf("its file: %v", err)
	}
	if err := RemoveAll(filepath.Join(base, "none")); err != nil {
		t.Errorf("nothing there: %v", err)
	}
}

// A deep tree with a read-only folder at the bottom (an agent can make
// one in a folder of its) is deleted in about the time its size takes:
// making each folder writable doesn't walk the path down from the top
// again.
func TestRemoveAllDeep(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "deep")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	depth, limit := 3000, 10*time.Second
	if runtime.GOOS != "linux" {
		// macOS takes far longer for deep folders (CI: 1m28s for 3000).
		// Paddocks need Podman on Linux: elsewhere, only see it works.
		depth, limit = 200, time.Minute
	}
	for i := 0; i < depth; i++ {
		if err := r.Mkdir("d", 0o700); err != nil {
			t.Fatal(err)
		}
		sub, err := r.OpenRoot("d")
		if err != nil {
			t.Fatal(err)
		}
		r.Close()
		r = sub
	}
	if err := r.WriteFile("f", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.Chmod(".", 0o500); err != nil {
		t.Fatal(err)
	}
	r.Close()
	start := time.Now()
	if err := RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > limit {
		t.Errorf("took %v", took)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
}
