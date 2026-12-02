package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileKeep(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "state.json")
	if err := WriteFileKeep(p, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(PrevPath(p)); !os.IsNotExist(err) {
		t.Fatalf("a first write kept something: %v", err)
	}
	if err := WriteFileKeep(p, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileKeep(p, []byte("three"), 0o600); err != nil {
		t.Fatal(err)
	}
	cur, _ := os.ReadFile(p)
	prev, _ := os.ReadFile(PrevPath(p))
	if string(cur) != "three" || string(prev) != "two" {
		t.Fatalf("cur %q prev %q", cur, prev)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 2 {
		t.Fatalf("left behind: %v", ents)
	}
}

func TestWriteFileFailsWithoutTouchingTheOld(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.json")
	if err := WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if os.Geteuid() == 0 {
		t.Skip("root writes anyway")
	}
	if err := WriteFile(p, []byte("new"), 0o644); err == nil {
		t.Fatal("wrote into a read-only directory")
	}
	if b, _ := os.ReadFile(p); string(b) != "old" {
		t.Fatalf("old content gone: %q", b)
	}
}
