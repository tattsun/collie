package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// CheckSpec is a run of a project's check command on its committed work
// (RunCheck).
type CheckSpec struct {
	Project model.Project
	Image   string // the image's tag (see WaitImage)
	// Rev is the branch to check out; "" checks out what the repository's
	// HEAD names.
	Rev string
	// OwnRepo, if set, is the member's own repository on the server that
	// Rev is in (gitutil/ownrepo.go), rather than the project's.
	OwnRepo string
	Command string
	Timeout time.Duration
	// Log gets what the command prints (stdout and stderr together).
	Log io.Writer
}

// CheckResult is how a check went: the commit it ran on, and the
// command's exit code.
type CheckResult struct {
	Commit   string
	Exit     int
	Duration time.Duration
}

// Where the check finds the repository (read-only), and what it says.
const (
	checkRepo     = "/mnt/collie-repo"
	checkCommitAt = "collie-check commit "
	checkFailedAt = "collie-check failed: "
)

// checkScript clones the repository, checks out the revision and runs the
// command there, with its output on stdout. Only what was committed is in
// the clone, and only Git's own files are mounted: uncommitted work,
// other worktrees and the project's other files are not there.
const checkScript = `set -u
fail() { echo "` + checkFailedAt + `$1" >&2; exit 1; }
dir="$HOME/$COLLIE_CHECK_NAME"
git -c safe.directory='*' clone -q --shared --no-checkout "` + checkRepo + `" "$dir" >&2 || fail "could not clone the repository"
cd "$dir" || fail "could not enter the clone"
if [ -n "$COLLIE_CHECK_REV" ]; then
	git -c advice.detachedHead=false checkout -q --detach "refs/remotes/origin/$COLLIE_CHECK_REV" -- >&2 || fail "branch $COLLIE_CHECK_REV is not there"
else
	git -c advice.detachedHead=false checkout -q --detach HEAD -- >&2 || fail "the repository has no commits"
fi
echo "` + checkCommitAt + `$(git rev-parse HEAD)" >&2
exec sh -c "$COLLIE_CHECK_CMD" 2>&1
`

var (
	errNoGitDir = errors.New("the project's repository is not a plain Git folder (.git is not a directory)")
	commitRe    = regexp.MustCompile(`^[0-9a-f]{40,64}$`)
)

// RunCheck runs a project's check command on its committed work in a new
// container: a clone of the repository at the revision, with none of the
// project's secrets or the users' accounts, the project's limits, and the
// internet only if its containers have it (an allowlisted project's check
// has no network). The error says why the command could not run; the
// command failing is CheckResult.Exit.
func (m *Manager) RunCheck(ctx context.Context, cs CheckSpec) (CheckResult, error) {
	p := cs.Project
	gitDir := filepath.Join(p.Path, ".git")
	if fi, err := os.Lstat(gitDir); err != nil || !fi.IsDir() { // not a link a member put there
		return CheckResult{}, errNoGitDir
	}
	if strings.HasPrefix(cs.Rev, "-") || strings.ContainsAny(cs.Rev, " \t\n\\~^:?*[") {
		return CheckResult{}, fmt.Errorf("bad branch name %q", cs.Rev)
	}
	mem, cpus, pids := m.cfg.Memory, m.cfg.CPUs, m.cfg.Pids
	if p.Memory != "" {
		mem = p.Memory
	}
	if p.CPUs != "" {
		cpus = p.CPUs
	}
	if p.Pids > 0 {
		pids = p.Pids
	}
	var devices []string
	if p.GPU != "" {
		if !HasGPU(p.GPU) {
			return CheckResult{}, errGPUGone(p.GPU)
		}
		devices = []string{p.GPU}
	}
	network := NetInternet
	if p.Allowlisted() {
		network = NetNone
	}
	mounts := []Mount{{Src: gitDir, Dst: checkRepo}}
	if cs.OwnRepo != "" {
		// It borrows the project repository's objects, by their path.
		if fi, err := os.Lstat(cs.OwnRepo); err != nil || !fi.IsDir() {
			return CheckResult{}, errors.New("your own repository for the project is missing")
		}
		mounts = []Mount{{Src: cs.OwnRepo, Dst: checkRepo}, {Src: gitDir, Dst: gitDir}}
	}
	name := filepath.Base(p.Path)
	if name == "." || name == "/" || name == "agent" {
		name = "project"
	}
	sp := RunSpec{
		Image:   cs.Image,
		Cmd:     []string{"/bin/sh", "-c", checkScript},
		Env:     []string{"CI=true", "COLLIE_CHECK_NAME=" + name, "COLLIE_CHECK_REV=" + cs.Rev, "COLLIE_CHECK_CMD=" + cs.Command},
		Mounts:  mounts,
		Network: network,
		Devices: devices,
		// As the server's user, like the agents (and the repository's owner).
		User:    userSpec(),
		Memory:  mem,
		CPUs:    cpus,
		Pids:    pids,
		Timeout: cs.Timeout,
		Stdout:  cs.Log,
		Name:    "collie-check-",
		Labels:  map[string]string{"collie.check-project": p.ID},
	}
	run, err := m.RunOnce(ctx, sp)
	res := CheckResult{Exit: run.Exit, Duration: run.Duration}
	var failed string
	for _, l := range strings.Split(run.Stderr, "\n") {
		if c, ok := strings.CutPrefix(l, checkCommitAt); ok && commitRe.MatchString(c) {
			res.Commit = c
			break // the command's own output goes to stdout
		}
		if f, ok := strings.CutPrefix(l, checkFailedAt); ok {
			failed = f
		}
	}
	if err != nil {
		return res, err
	}
	if res.Commit == "" {
		if failed == "" {
			failed = strings.TrimSpace(run.Stderr)
			if len(failed) > 500 {
				failed = failed[len(failed)-500:]
			}
		}
		if failed == "" {
			failed = fmt.Sprintf("exit status %d", run.Exit)
		}
		return res, errors.New(failed)
	}
	return res, nil
}
