package main

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCollect(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "next/b-storage.md"), "- **Storage**: b\n\n## For admins\n\n- b for admins\n")
	write(t, filepath.Join(dir, "next/b-storage.ja.md"), "- **ストレージ**：b\n\n## 管理者向け\n\n- 管理者に b\n")
	write(t, filepath.Join(dir, "next/a-notes.md"), "- **Notes**: a\n  - more of a\n")
	write(t, filepath.Join(dir, "next/a-notes.ja.md"), "- **ノート**：a\n  - a の続き\n")
	if _, err := collect(dir, "v0.7.68"); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, filepath.Join(dir, "v0.7.68.md")), "- **Notes**: a\n  - more of a\n- **Storage**: b\n\n## For admins\n\n- b for admins\n"; got != want {
		t.Errorf("v0.7.68.md =\n%s\nwant\n%s", got, want)
	}
	if got, want := read(t, filepath.Join(dir, "v0.7.68.ja.md")), "- **ノート**：a\n  - a の続き\n- **ストレージ**：b\n\n## 管理者向け\n\n- 管理者に b\n"; got != want {
		t.Errorf("v0.7.68.ja.md =\n%s\nwant\n%s", got, want)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "next")); len(left) != 0 {
		t.Errorf("left in next/: %v", left)
	}

	// Again, for a change that came after: added below.
	write(t, filepath.Join(dir, "next/c.md"), "- c\n")
	write(t, filepath.Join(dir, "next/c.ja.md"), "- シー\n")
	if _, err := collect(dir, "v0.7.68"); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, filepath.Join(dir, "v0.7.68.md")), "- **Notes**: a\n  - more of a\n- **Storage**: b\n- c\n\n## For admins\n\n- b for admins\n"; got != want {
		t.Errorf("v0.7.68.md after another =\n%s\nwant\n%s", got, want)
	}
}

func TestCollectRefuses(t *testing.T) {
	dir := t.TempDir()
	if _, err := collect(dir, "v0.7.68"); err == nil {
		t.Error("collected nothing without an error")
	}
	write(t, filepath.Join(dir, "next/a.md"), "- a\n")
	if _, err := collect(dir, "0.7.68"); err == nil {
		t.Error("collected into a name that isn't a tag")
	}
	if _, err := collect(dir, "v0.7.68"); err == nil {
		t.Error("collected a change without its Japanese notes")
	}
	if _, err := os.Stat(filepath.Join(dir, "next/a.md")); err != nil {
		t.Error("removed a change it didn't collect")
	}
	if _, err := os.Stat(filepath.Join(dir, "v0.7.68.md")); err == nil {
		t.Error("wrote notes of a version whose changes it couldn't all read")
	}
}
