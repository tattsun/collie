package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// A member's container has their own worktrees, at the paths they have,
// and no one else's.
func TestContainerHasOnlyItsUsersWorktrees(t *testing.T) {
	m := newTestManager(t)
	p := model.Project{ID: "gp", Path: t.TempDir(), OwnerGroup: "g1", Runtime: "container"}
	mv := mounts(m.runArgs(Spec{Project: p, UserID: "alice"}, nil))
	if got := mv[m.WorktreeRoot(p.ID)]; got != m.MemberWorktrees(p.ID, "alice") {
		t.Fatalf("worktrees mounted from %q", got)
	}
	for dst, src := range mv {
		if src == m.WorktreeRoot(p.ID) {
			t.Fatalf("the project's whole worktree folder is mounted at %s", dst)
		}
	}
	if err := m.prepare(Spec{Project: p, UserID: "alice"}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(m.MemberWorktrees(p.ID, "alice")); err != nil || !fi.IsDir() {
		t.Fatalf("alice's folder of worktrees: %v", err)
	}
}

// Worktrees from before move into their owner's folder, a link taking
// their place; a new one only gets its link; anything else at a path is
// put right or left alone.
func TestAdoptWorktrees(t *testing.T) {
	m := newTestManager(t)
	root := m.WorktreeRoot("gp")
	mk := func(rel string) string {
		t.Helper()
		d := filepath.Join(root, rel)
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "f.txt"), []byte(rel), 0o600); err != nil {
			t.Fatal(err)
		}
		return d
	}
	old := mk("0000000000000001")                               // from before
	parked := filepath.Join(root, "0000000000000002")           // removed to free disk
	planted := filepath.Join(root, "0000000000000003")          // an agent's link
	both := mk("0000000000000004")                              // and already in the folder
	mk(filepath.Join(MembersDir, "alice", "0000000000000004"))  //
	fresh := filepath.Join(root, "0000000000000005")            // just made in the new container
	mk(filepath.Join(MembersDir, "alice", "0000000000000005"))  //
	elsewhere := filepath.Join(t.TempDir(), "0000000000000006") // an older Collie's
	if err := os.Symlink("/etc", planted); err != nil {
		t.Fatal(err)
	}
	m.adoptWorktrees(Spec{Project: model.Project{ID: "gp"}, UserID: "alice", SessionDirs: []string{old, parked, planted, both, elsewhere, root, filepath.Join(root, MembersDir)}})
	if err := m.LinkWorktree("gp", "alice", fresh); err != nil {
		t.Fatal(err)
	}

	link := func(path string) string {
		t.Helper()
		got, err := os.Readlink(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return got
	}
	for _, path := range []string{old, parked, planted, fresh} {
		want := filepath.Join(MembersDir, "alice", filepath.Base(path))
		if got := link(path); got != want {
			t.Errorf("%s links to %q, want %q", path, got, want)
		}
		if got := m.RealWorktree("gp", "alice", path); got != filepath.Join(root, want) {
			t.Errorf("RealWorktree(%s) = %s", path, got)
		}
	}
	if b, err := os.ReadFile(filepath.Join(old, "f.txt")); err != nil || string(b) != "0000000000000001" {
		t.Errorf("the moved worktree through its link: %q %v", b, err)
	}
	if fi, err := os.Lstat(both); err != nil || !fi.IsDir() {
		t.Errorf("a folder whose place is taken was touched: %v", err)
	}
	if got := m.RealWorktree("gp", "alice", both); got != both {
		t.Errorf("RealWorktree of a folder from before = %s", got)
	}
	if got := m.RealWorktree("gp", "alice", elsewhere); got != elsewhere {
		t.Errorf("RealWorktree elsewhere = %s", got)
	}
	if _, err := os.Lstat(filepath.Join(root, MembersDir, "alice", MembersDir)); err == nil {
		t.Error("adopted the members' folder")
	}
	// Again: nothing changes.
	m.adoptWorktrees(Spec{Project: model.Project{ID: "gp"}, UserID: "alice", SessionDirs: []string{old, parked, planted}})
	if got := link(old); got != filepath.Join(MembersDir, "alice", filepath.Base(old)) {
		t.Errorf("again: %s", got)
	}
	// Owners that aren't a plain name are no one's.
	if got := m.RealWorktree("gp", "../bob", parked); got != parked {
		t.Errorf("RealWorktree for ../bob = %s", got)
	}
}

// Stdin reaches the command, with podman's -i.
func TestRunOnceStdin(t *testing.T) {
	m, mode, log := onceFake(t)
	_ = os.WriteFile(mode, []byte("stdin"), 0o644)
	r, err := m.RunOnce(context.Background(), RunSpec{Cmd: []string{"x"}, Stdin: strings.NewReader(`{"op":"diff"}`)})
	if err != nil || r.Stdout != `{"op":"diff"}` {
		t.Fatalf("%+v %v", r, err)
	}
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), " -i ") {
		t.Errorf("no -i: %s", b)
	}
}
