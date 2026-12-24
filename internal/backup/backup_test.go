package backup

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestBackupCopiesTheStateFiles(t *testing.T) {
	data := t.TempDir()
	files := map[string]string{
		"state.json":                    `{"projects":[]}`,
		"state.json.1":                  `{"projects":[]}`,
		"auth.json":                     `{"users":[]}`,
		"auth.json.lock":                ``,
		"token":                         "abc",
		"sessions/s1.jsonl":             `{"id":"a"}`,
		"uploads/x.png":                 "png",
		"users/u1/env":                  "GH_TOKEN=x",
		"users/u1/claude/accounts.json": "{}",
		"users/u1/home/notes.md":        "home folder",
		"homes/p1.env":                  "A=1",
		"homes/p1/u1/.claude/x":         "transcript",
		"worktrees/p1/s1/main.go":       "work",
		"nested/p1/u1/storage":          "layers",
		"update/settings.json":          "{}",
		"update/staged/collie-9":        "binary",
		"plugin-catalog.json":           "[]",
		".state.json.tmp-123":           "partial",
	}
	for name, body := range files {
		p := filepath.Join(data, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dest := t.TempDir()
	out, n, err := Run(data, dest, time.Date(2026, 12, 2, 15, 4, 5, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(out) != "collie-backup-20261202-150405" || n == 0 {
		t.Fatalf("out %s, %d bytes", out, n)
	}
	var got []string
	_ = filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(out, p)
			got = append(got, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(got)
	want := "auth.json homes/p1.env sessions/s1.jsonl state.json state.json.1 token update/settings.json uploads/x.png users/u1/claude/accounts.json users/u1/env"
	if strings.Join(got, " ") != want {
		t.Fatalf("copied:\n %s\nwant\n %s", strings.Join(got, " "), want)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "users/u1/env")); string(b) != "GH_TOKEN=x" {
		t.Fatalf("env: %q", b)
	}
	// Never into the data directory itself, nor from something else.
	if _, _, err := Run(data, filepath.Join(data, "bk"), time.Now()); err == nil {
		t.Fatal("backed up into the data directory")
	}
	if _, _, err := Run(t.TempDir(), dest, time.Now()); err == nil {
		t.Fatal("backed up a folder without state.json")
	}
	// A broken state.json is refused (the backup would be no good).
	_ = os.WriteFile(filepath.Join(data, "state.json"), []byte("{"), 0o600)
	if _, _, err := Run(data, t.TempDir(), time.Now()); err == nil {
		t.Fatal("backed up a broken state.json")
	}
}
