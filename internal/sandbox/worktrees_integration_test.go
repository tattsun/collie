package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// In a real container, a member finds their own worktrees at their paths
// (one from before moved into their folder) and no one else's:
// COLLIE_INTEGRATION=1 go test ./internal/sandbox -run IntegrationOwnWorktrees
func TestIntegrationOwnWorktrees(t *testing.T) {
	if os.Getenv("COLLIE_INTEGRATION") == "" {
		t.Skip("set COLLIE_INTEGRATION=1 (needs podman and the agent image)")
	}
	sb := New(Config{Podman: "podman", DataDir: t.TempDir()})
	if !sb.Available() || !sb.Status().Ready {
		t.Skip("podman or the agent image is not available")
	}
	if err := SeedShared(sb.SharedPath()); err != nil {
		t.Fatal(err)
	}
	p := model.Project{ID: "000000000000cccc", Name: "wt-test", Path: t.TempDir(), OwnerGroup: "g", Runtime: "container"}
	t.Cleanup(func() { sb.Remove(p.ID) })
	root := sb.WorktreeRoot(p.ID)
	mk := func(dir string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(filepath.Base(dir)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	alices := filepath.Join(root, "00000000000000a1") // from before
	bobs := filepath.Join(root, "00000000000000b1")   // in bob's folder
	bobsOld := filepath.Join(root, "00000000000000b2")
	mk(alices)
	mk(filepath.Join(sb.MemberWorktrees(p.ID, "bob"), filepath.Base(bobs)))
	if err := sb.LinkWorktree(p.ID, "bob", bobs); err != nil {
		t.Fatal(err)
	}
	mk(bobsOld)

	if err := sb.Ensure(Spec{Project: p, UserID: "alice", SessionDirs: []string{alices, p.Path}}, true); err != nil {
		t.Fatal(err)
	}
	in := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("podman", append([]string{"exec", Name(p.ID, "alice")}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if got := in("ls", "-A", root); got != filepath.Base(alices) {
		t.Errorf("alice's container sees %q in the worktree folder", got)
	}
	if got := in("cat", filepath.Join(alices, "f.txt")); got != filepath.Base(alices) {
		t.Errorf("her worktree: %q", got)
	}
	in("sh", "-c", "touch "+alices+"/new && mkdir "+root+"/00000000000000a2")
	for _, f := range []string{filepath.Join(filepath.Base(alices), "new"), "00000000000000a2"} {
		if _, err := os.Stat(filepath.Join(sb.MemberWorktrees(p.ID, "alice"), f)); err != nil {
			t.Errorf("%s isn't in her folder on the server: %v", f, err)
		}
	}
	if got, _ := os.Readlink(alices); got != filepath.Join(MembersDir, "alice", filepath.Base(alices)) {
		t.Errorf("her worktree from before links to %q", got)
	}
	if fi, err := os.Lstat(bobsOld); err != nil || !fi.IsDir() {
		t.Errorf("bob's worktree from before was moved: %v", err)
	}
}
