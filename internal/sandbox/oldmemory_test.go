package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// In a group project, each member's Claude memory is in their own home:
// the old shared folder is mounted nowhere, and nothing creates it.
func TestGroupProjectMemoryIsEachMembers(t *testing.T) {
	m := newTestManager(t)
	p := model.Project{ID: "gp", Path: t.TempDir(), OwnerGroup: "g1", Runtime: "container"}
	for _, uid := range []string{"u1", "u2"} {
		mv := mounts(m.runArgs(Spec{Project: p, UserID: uid}, nil))
		if got := mv[Home]; got != m.HomeDir(p.ID, uid) {
			t.Fatalf("%s: home mounted from %q", uid, got)
		}
		for dst, src := range mv {
			if strings.HasPrefix(dst, Home+"/.claude/projects") || src == m.MemoryDir(p.ID) {
				t.Fatalf("%s: %s is mounted at %s", uid, src, dst)
			}
		}
		if err := m.prepare(Spec{Project: p, UserID: uid}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(m.MemoryDir(p.ID)); !os.IsNotExist(err) {
		t.Fatalf("the shared memory folder was made: %v", err)
	}
}

// The old shared folder is read through an os.Root, regular files only,
// within limits; emptying it deletes what is in it and nothing it links to.
func TestOldMemory(t *testing.T) {
	m := newTestManager(t)
	if got, err := m.OldMemory("gp"); err != nil || len(got.Files) != 0 || got.Other != 0 {
		t.Fatalf("no folder: %+v %v", got, err)
	}
	if err := m.EmptyOldMemory("gp"); err != nil {
		t.Fatalf("emptying no folder: %v", err)
	}

	dir := m.MemoryDir("gp")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.md")
	write := func(p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(outside, "the server's secret")
	write(filepath.Join(dir, "MEMORY.md"), "- [AWS](aws.md) — the IAM user is bedrock-user-a\n")
	write(filepath.Join(dir, "aws.md"), "bedrock-user-a")
	write(filepath.Join(dir, "big.md"), strings.Repeat("x", 100))
	write(filepath.Join(dir, "sub", "deep.md"), "deep")
	if err := os.Symlink(outside, filepath.Join(dir, "link.md")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "fifo.md"), 0o600); err != nil {
		t.Fatal(err)
	}

	old := oldMemoryMaxFile
	oldMemoryMaxFile = 32
	t.Cleanup(func() { oldMemoryMaxFile = old })
	got, err := m.OldMemory("gp")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range got.Files {
		names = append(names, f.Name)
		if strings.Contains(f.Text, "secret") {
			t.Fatalf("read through a link: %+v", f)
		}
	}
	if strings.Join(names, ",") != "MEMORY.md,aws.md,big.md" {
		t.Fatalf("files %v", names)
	}
	if big := got.Files[2]; big.Size != 100 || len(big.Text) != 32 || !big.Truncated {
		t.Fatalf("big.md: %+v", big)
	}
	if got.Files[1].Truncated || got.Files[1].Text != "bedrock-user-a" {
		t.Fatalf("aws.md: %+v", got.Files[1])
	}
	if got.Other != 3 { // sub, link.md, fifo.md
		t.Fatalf("other: %d", got.Other)
	}

	if err := m.EmptyOldMemory("gp"); err != nil {
		t.Fatal(err)
	}
	if ents, err := os.ReadDir(dir); err != nil || len(ents) != 0 {
		t.Fatalf("after emptying: %v %v", ents, err)
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "the server's secret" {
		t.Fatalf("the linked file: %q %v", b, err)
	}
	if got, err := m.OldMemory("gp"); err != nil || len(got.Files) != 0 || got.Other != 0 {
		t.Fatalf("emptied: %+v %v", got, err)
	}
}
