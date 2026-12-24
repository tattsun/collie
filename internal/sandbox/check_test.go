package sandbox

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestRunCheckRealPodman checks a branch's commit and the checked-out one
// in a real container: only committed files are there, the output is the
// log, and a missing branch is an error, not a failed check.
func TestRunCheckRealPodman(t *testing.T) {
	if os.Getenv("COLLIE_PODMAN_E2E") == "" {
		t.Skip("set COLLIE_PODMAN_E2E=1 to run in a real container")
	}
	m := newTestManager(t)
	m.cfg.Podman, m.available, m.tag = "podman", true, "localhost/collie-agent:latest"
	if img := os.Getenv("COLLIE_PODMAN_E2E_IMAGE"); img != "" {
		m.tag = img
	}
	repo := filepath.Join(t.TempDir(), "myproj")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, repo, "init", "-q", "-b", "main")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("check.sh", "#!/bin/sh\necho on main; exit 3\n")
	gitT(t, repo, "add", ".")
	gitT(t, repo, "commit", "-q", "-m", "main")
	mainCommit := gitT(t, repo, "rev-parse", "HEAD")
	gitT(t, repo, "switch", "-q", "-c", "collie/x")
	write("check.sh", "#!/bin/sh\necho on the branch in $(basename \"$PWD\"); ls; ls ../myproj/.. >/dev/null; echo to-stderr >&2\n")
	gitT(t, repo, "commit", "-q", "-am", "branch")
	branchCommit := gitT(t, repo, "rev-parse", "HEAD")
	gitT(t, repo, "switch", "-q", "main")
	write("uncommitted.txt", "not committed\n")

	ctx := context.Background()
	p := model.Project{ID: "p1", Path: repo, Runtime: "container"}
	var log strings.Builder
	res, err := m.RunCheck(ctx, CheckSpec{Project: p, Image: m.tag, Rev: "collie/x", Command: "./check.sh", Timeout: 2 * time.Minute, Log: &log})
	if err != nil || res.Exit != 0 || res.Commit != branchCommit {
		t.Fatalf("branch: %+v %v\n%s", res, err, log.String())
	}
	if want := "on the branch in myproj\ncheck.sh\nto-stderr\n"; log.String() != want {
		t.Errorf("log %q, want %q", log.String(), want)
	}

	log.Reset()
	res, err = m.RunCheck(ctx, CheckSpec{Project: p, Image: m.tag, Command: "./check.sh; ls -a /mnt/collie-repo/.. | grep -c uncommitted", Timeout: 2 * time.Minute, Log: &log})
	if err != nil || res.Exit != 1 || res.Commit != mainCommit || !strings.HasPrefix(log.String(), "on main\n0\n") {
		t.Errorf("HEAD: %+v %v\n%s", res, err, log.String())
	}

	res, err = m.RunCheck(ctx, CheckSpec{Project: p, Image: m.tag, Rev: "collie/none", Command: "true", Timeout: 2 * time.Minute, Log: &log})
	if err == nil || !strings.Contains(err.Error(), "collie/none is not there") || res.Commit != "" {
		t.Errorf("a missing branch: %+v %v", res, err)
	}
	if _, err := m.RunCheck(ctx, CheckSpec{Project: p, Image: m.tag, Rev: "--upload-pack=x", Command: "true", Log: &log}); err == nil {
		t.Error("took an option for a branch")
	}
}
