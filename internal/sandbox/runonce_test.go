package sandbox

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/mountcheck"
)

// onceFake is a podman whose `run` does what the file mode says, and whose
// `rm` stops a run in progress, as `podman rm -f` does.
func onceFake(t *testing.T) (m *Manager, mode, log string) {
	t.Helper()
	dir := t.TempDir()
	mode, log = filepath.Join(dir, "mode"), filepath.Join(dir, "log")
	pid := filepath.Join(dir, "pid")
	script := `#!/bin/sh
echo "$*" >> ` + log + `
case "$1" in
rm) kill "$(cat ` + pid + `)" 2>/dev/null; exit 0 ;;
ps) cat ` + filepath.Join(dir, "ps") + `; exit 0 ;;
run) ;;
*) exit 0 ;;
esac
case "$(cat ` + mode + `)" in
ok) echo out; echo err >&2; exit 0 ;;
fail) echo half; exit 3 ;;
podman) echo "Error: image not known" >&2; exit 125 ;;
cdi) echo "Error: setting up CDI devices: unresolvable CDI devices x.com/gpu=all" >&2; exit 126 ;;
notfound) echo "sh: 1: nosuch: not found" >&2; exit 127 ;;
big) head -c 3000 /dev/zero | tr '\0' a; exit 0 ;;
hang) echo started; echo $$ > ` + pid + `; exec sleep 30 ;;
stdin) cat ;;
esac
`
	p := filepath.Join(dir, "podman")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m = newTestManager(t)
	m.cfg.Podman, m.available, m.tag = p, true, "collie-agent:test"
	return m, mode, log
}

func TestRunOnce(t *testing.T) {
	m, mode, log := onceFake(t)
	set := func(s string) { _ = os.WriteFile(mode, []byte(s), 0o644) }
	ctx := context.Background()

	set("ok")
	r, err := m.RunOnce(ctx, RunSpec{Cmd: []string{"go", "test", "./..."}})
	if err != nil || r.Exit != 0 || r.Stdout != "out\n" || r.Stderr != "err\n" || r.Truncated {
		t.Errorf("ok: %+v %v", r, err)
	}

	var w strings.Builder
	r, err = m.RunOnce(ctx, RunSpec{Cmd: []string{"go", "test", "./..."}, Stdout: &w})
	if err != nil || w.String() != "out\n" || r.Stdout != "" || r.Stderr != "err\n" {
		t.Errorf("stdout to a writer: %q %+v %v", w.String(), r, err)
	}

	set("fail")
	r, err = m.RunOnce(ctx, RunSpec{Cmd: []string{"false"}})
	if err != nil || r.Exit != 3 || r.Stdout != "half\n" {
		t.Errorf("a failing command is a result, not an error: %+v %v", r, err)
	}

	set("podman")
	if _, err = m.RunOnce(ctx, RunSpec{Cmd: []string{"true"}}); err == nil || !strings.Contains(err.Error(), "image not known") {
		t.Errorf("podman's own failure: %v", err)
	}

	set("cdi")
	if _, err = m.RunOnce(ctx, RunSpec{Cmd: []string{"true"}}); err == nil || !strings.Contains(err.Error(), "CDI devices") {
		t.Errorf("a device podman couldn't set up: %v", err)
	}
	set("notfound")
	if r, err = m.RunOnce(ctx, RunSpec{Cmd: []string{"nosuch"}}); err != nil || r.Exit != 127 {
		t.Errorf("the command's own 127: %+v %v", r, err)
	}

	set("big")
	r, err = m.RunOnce(ctx, RunSpec{Cmd: []string{"yes"}, MaxOutput: 1000})
	if err != nil || len(r.Stdout) != 1000 || !r.Truncated {
		t.Errorf("output cap: %d bytes, truncated %v, %v", len(r.Stdout), r.Truncated, err)
	}

	set("hang")
	_ = os.Remove(log)
	start := time.Now()
	r, err = m.RunOnce(ctx, RunSpec{Cmd: []string{"sleep", "inf"}, Timeout: 300 * time.Millisecond, Name: "collie-x-"})
	if !errors.Is(err, context.DeadlineExceeded) || r.Exit != -1 || r.Stdout != "started\n" {
		t.Errorf("timeout: %+v %v", r, err)
	}
	if time.Since(start) > 10*time.Second {
		t.Errorf("the timed-out run took %v", time.Since(start))
	}
	b, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[1], "rm -f -t 0 collie-x-") || !strings.Contains(lines[0], "--name "+strings.Fields(lines[1])[4]) {
		t.Errorf("the container wasn't removed by its name:\n%s", b)
	}

	if _, err := m.RunOnce(ctx, RunSpec{}); err == nil {
		t.Error("ran nothing")
	}
	m.available = false
	if _, err := m.RunOnce(ctx, RunSpec{Cmd: []string{"true"}}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("without podman: %v", err)
	}
}

// mountingPodman is a podman whose `run` does what matters of one with
// mounts: it runs what "before" holds, mounts them (on folders that are
// there already), then runs the command, Collie's binary where it mounted
// that.
func mountingPodman(t *testing.T) (m *Manager, before string) {
	t.Helper()
	if err := exec.Command("unshare", "-Urm", "true").Run(); err != nil {
		t.Skipf("no unprivileged user namespaces here: %v", err)
	}
	dir := t.TempDir()
	before = filepath.Join(dir, "before")
	script := `#!/bin/bash
[ "$1" = run ] || exit 0
sh "` + before + `" || exit 125
exec unshare -Urm bash -c '
while [ $# -gt 0 ]; do
	case "$1" in
	-v)
		IFS=: read -r src dst opts <<<"$2"
		if [ "$dst" = "` + CollieBinPath + `" ]; then
			bin=$src
		else
			mount --bind "$src" "$dst" || exit 125
			[ -z "$opts" ] || mount -o remount,bind,"$opts" "$dst" || exit 125
		fi
		shift 2 ;;
	--entrypoint) shift 3; break ;;
	*) shift ;;
	esac
done
[ "$1" != "` + CollieBinPath + `" ] || { shift; set -- "$bin" "$@"; }
exec "$@"' podman "$@"
`
	p := filepath.Join(dir, "podman")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m = newTestManager(t)
	m.cfg.Podman, m.available, m.tag = p, true, "collie-agent:test"
	return m, before
}

// The command runs only with the folders that were there when RunOnce was
// called, and never with a link's target.
func TestRunOnceMounts(t *testing.T) {
	m, before := mountingPodman(t)
	ctx := context.Background()
	root := t.TempDir()
	dir := func(path string) string {
		t.Helper()
		p := filepath.Join(root, path)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "name"), []byte(path), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	src, other, at, more := dir("src"), dir("other"), dir("at"), dir("more")
	set := func(s string) {
		t.Helper()
		if err := os.WriteFile(before, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(mounts ...Mount) (RunResult, error) {
		return m.RunOnce(ctx, RunSpec{Mounts: mounts, Stdin: strings.NewReader("in"),
			Cmd: []string{"sh", "-c", `cat "$1/name" -; echo; touch "$1/new" 2>/dev/null && echo writable; exit 7`, "sh", at}})
	}

	set("true")
	if r, err := run(Mount{Src: src, Dst: at}); err != nil || r.Exit != 7 || r.Stdout != "srcin\n" || r.Stderr != "" {
		t.Errorf("read-only: %+v %v", r, err)
	}
	if r, err := run(Mount{Src: src, Dst: at, Write: true}, Mount{Src: other, Dst: more}); err != nil || r.Exit != 7 || r.Stdout != "srcin\nwritable\n" {
		t.Errorf("writable: %+v %v", r, err)
	}

	keep := src + ".before"
	back := func() {
		t.Helper()
		_ = os.RemoveAll(src)
		if err := os.Rename(keep, src); err != nil {
			t.Fatal(err)
		}
	}
	for name, by := range map[string]string{
		"a link":         "ln -s '" + other + "' '" + src + "'",
		"another folder": "cp -r '" + other + "' '" + src + "'",
	} {
		set("mv '" + src + "' '" + keep + "' && " + by)
		for _, write := range []bool{false, true} {
			r, err := run(Mount{Src: other, Dst: more}, Mount{Src: src, Dst: at, Write: write})
			if err == nil || !strings.Contains(err.Error(), "changed while the container started") || r.Stdout != "" {
				t.Errorf("replaced by %s (write %v) while the container starts: %+v %v", name, write, r, err)
			}
			back()
		}
	}

	set("true")
	l := filepath.Join(root, "link")
	if err := os.Symlink(other, l); err != nil {
		t.Fatal(err)
	}
	if r, err := run(Mount{Src: l, Dst: at}); !errors.Is(err, mountcheck.ErrLink) || r.Stdout != "" {
		t.Errorf("a link: %+v %v", r, err)
	}
	// In Collie's data folder, on the way there too.
	m.cfg.DataDir = root
	inner := dir("other/inner")
	if err := os.MkdirAll(filepath.Join(root, "homes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(root, "homes", "p")); err != nil {
		t.Fatal(err)
	}
	if r, err := run(Mount{Src: filepath.Join(root, "homes", "p", "inner"), Dst: at}); !errors.Is(err, mountcheck.ErrLink) || r.Stdout != "" {
		t.Errorf("through a link in the data folder: %+v %v", r, err)
	}
	if r, err := run(Mount{Src: inner, Dst: at}); err != nil || r.Stdout != "other/innerin\n" {
		t.Errorf("in the data folder: %+v %v", r, err)
	}
	if r, err := run(Mount{Src: filepath.Join(l, "inner"), Dst: at}); err != nil || r.Stdout != "other/innerin\n" {
		t.Errorf("in an entry of the data folder that is a link: %+v %v", r, err)
	}
}

// While the firewall check finds agents can get out, nothing else runs on
// their network either; runs without a network, and the check's own, do.
func TestRunOnceFirewallBlock(t *testing.T) {
	m, mode, _ := onceFake(t)
	_ = os.WriteFile(mode, []byte("ok"), 0o644)
	ctx := context.Background()
	block := errors.New("the firewall isn't working")
	m.BlockStarts(block)
	if _, err := m.RunOnce(ctx, RunSpec{Cmd: []string{"make", "check"}, Network: NetInternet}); !errors.Is(err, block) {
		t.Errorf("ran on the agents' network while blocked: %v", err)
	}
	for _, net := range []string{"", NetNone} {
		if r, err := m.RunOnce(ctx, RunSpec{Cmd: []string{"true"}, Network: net}); err != nil || r.Exit != 0 {
			t.Errorf("network %q: %+v %v", net, r, err)
		}
	}
	if r, err := m.runOnce(ctx, RunSpec{Cmd: []string{"probe"}, Network: NetInternet}, true); err != nil || r.Exit != 0 {
		t.Errorf("the firewall check's own run: %+v %v", r, err)
	}
	m.BlockStarts(nil)
	if r, err := m.RunOnce(ctx, RunSpec{Cmd: []string{"make", "check"}, Network: NetInternet}); err != nil || r.Exit != 0 {
		t.Errorf("after the block: %+v %v", r, err)
	}
}

func TestRemoveLeftoverRuns(t *testing.T) {
	m, _, log := onceFake(t)
	ps := filepath.Join(filepath.Dir(log), "ps")
	_ = os.WriteFile(ps, []byte("collie-check-a oldrun\ncollie-once-b "+onceRun+"\ncollie-once-c \n"), 0o644)
	m.RemoveLeftoverRuns()
	b, _ := os.ReadFile(log)
	var removed []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if f := strings.Fields(l); len(f) == 5 && f[0] == "rm" {
			removed = append(removed, f[4])
		}
	}
	if !slices.Equal(removed, []string{"collie-check-a", "collie-once-c"}) {
		t.Errorf("removed %v, want the runs of earlier Collies only:\n%s", removed, b)
	}
}

func TestRunOnceArgs(t *testing.T) {
	withFirewallConfig(t, "")
	m := newTestManager(t)
	m.tag = "collie-agent:test"
	args, err := m.runOnceArgs(RunSpec{
		Cmd:      []string{"sh", "-c", "make test"},
		Dir:      "/work",
		Env:      []string{"CI=1"},
		EnvFiles: []string{"/tmp/a.env", "/tmp/b.env"},
		Mounts:   []Mount{{Src: "/tmp/src", Dst: "/work", Write: true}, {Src: "/tmp/cache", Dst: "/cache"}},
		Memory:   "2g", CPUs: "2", Pids: 512,
		Labels: map[string]string{"b": "2", "a": "1"},
	}, "collie-once-x", "")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(args, " ")
	for _, want := range []string{
		"run --rm --name collie-once-x --label collie.once=" + onceRun + " --userns=keep-id --cap-drop all --security-opt no-new-privileges --no-hosts --oom-score-adj 500",
		"--label a=1 --label b=2",
		"--network none",
		"--memory 2g --memory-swap 2g --cpus 2 --pids-limit 512",
		"-v /tmp/src:/work -v /tmp/cache:/cache:ro",
		"--env-file /tmp/a.env --env-file /tmp/b.env -e CI=1 -w /work --entrypoint  collie-agent:test sh -c make test",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if slices.Contains(args, "--user") {
		t.Errorf("--user without asking: %s", got)
	}

	args, _ = m.runOnceArgs(RunSpec{Cmd: []string{"x"}, Network: NetInternet, User: "1000:1000", Image: "other:1"}, "n", "/usr/bin/collie")
	got = strings.Join(args, " ")
	for _, want := range []string{"--network pasta:", "--user 1000:1000", "-v /usr/bin/collie:" + CollieBinPath + ":ro", "--entrypoint  other:1 x"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	for _, bad := range []RunSpec{
		{Cmd: []string{"x"}, Network: "host"},
		{Cmd: []string{"x"}, Mounts: []Mount{{Src: "/a:/b", Dst: "/c"}}},
		{Cmd: []string{"x"}, Mounts: []Mount{{Src: "/a", Dst: ""}}},
	} {
		if _, err := m.runOnceArgs(bad, "n", ""); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

// With the real podman and Collie's agent image (COLLIE_PODMAN_E2E=1, and
// COLLIE_PODMAN_E2E_IMAGE if it isn't localhost/collie-agent:latest).
func TestRunOnceRealPodman(t *testing.T) {
	if os.Getenv("COLLIE_PODMAN_E2E") == "" {
		t.Skip("set COLLIE_PODMAN_E2E=1 to run in a real container")
	}
	m := newTestManager(t)
	m.cfg.Podman, m.available, m.tag = "podman", true, "localhost/collie-agent:latest"
	if img := os.Getenv("COLLIE_PODMAN_E2E_IMAGE"); img != "" {
		m.tag = img
	}
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "in.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	script := `cat /w/in.txt; echo; id -u; touch /w/new 2>/dev/null && echo writable || echo read-only; ` +
		`grep CapEff /proc/self/status; grep NoNewPrivs /proc/self/status; tail -n +3 /proc/net/dev | cut -d: -f1 | tr -d " "; echo to-stderr >&2; exit 7`
	r, err := m.RunOnce(ctx, RunSpec{Cmd: []string{"/bin/sh", "-c", script}, Mounts: []Mount{{Src: src, Dst: "/w"}}, Name: "collie-e2e-"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"hello", strconv.Itoa(os.Getuid()), "read-only", "CapEff:\t0000000000000000", "NoNewPrivs:\t1", "lo"}
	if got := strings.Split(strings.TrimSpace(r.Stdout), "\n"); !slices.Equal(got, want) || r.Stderr != "to-stderr\n" || r.Exit != 7 {
		t.Errorf("got %q / %q / exit %d, want %q", got, r.Stderr, r.Exit, want)
	}

	// The agents' network, Collie's binary (here: this test's), and the
	// custom image check, which all run through RunOnce.
	r, err = m.RunOnce(ctx, RunSpec{Cmd: []string{"/bin/sh", "-c", "tail -n +3 /proc/net/dev | cut -d: -f1 | tr -d ' ' | grep -vx lo | head -1; " +
		CollieBinPath + " -test.run='^$' >/dev/null && echo ran"}, Network: NetInternet, CollieBin: true, Name: "collie-e2e-net-"})
	if lines := strings.Fields(r.Stdout); err != nil || len(lines) != 2 || lines[1] != "ran" {
		t.Errorf("internet + Collie's binary: %q %q %v", r.Stdout, r.Stderr, err)
	}
	if err := m.checkImage(ctx, m.tag); err != nil {
		t.Errorf("the agent image fails the check: %v", err)
	}

	r, err = m.RunOnce(ctx, RunSpec{Cmd: []string{"/bin/sh", "-c", "echo up; exec sleep 60"}, Timeout: 3 * time.Second, Name: "collie-e2e-hang-"})
	if !errors.Is(err, context.DeadlineExceeded) || r.Stdout != "up\n" {
		t.Errorf("timeout: %+v %v", r, err)
	}
	out, _ := m.podman(ctx, "ps", "-a", "--filter", "name=collie-e2e-", "--format", "{{.Names}}")
	if strings.TrimSpace(out) != "" {
		t.Errorf("left behind: %s", out)
	}
}
