//go:build linux

package seal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// childEnv marks the processes the tests start from the test binary.
const childEnv = "COLLIE_SEAL_TEST_CHILD"

// The test binary is also the command, both parts of it: the tests run
// it as `seal`, and outer runs /proc/self/exe as `seal-inner`. Any other
// run of it as a child is a mistake that would run the tests again, and
// again in their children: it stops at once.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && IsCommand(os.Args[1]) {
		os.Exit(Main(os.Args[1:], os.Stderr))
	}
	if os.Getenv(childEnv) != "" {
		fmt.Fprintf(os.Stderr, "seal test child run as %q, not as a seal subcommand\n", os.Args[1:])
		os.Exit(3)
	}
	os.Exit(m.Run())
}

// sealCmd runs the test binary as `collie seal`.
func sealCmd(spec []byte, argv ...string) *exec.Cmd {
	cmd := exec.Command("/proc/self/exe", append([]string{Command, string(spec), "--"}, argv...)...)
	cmd.Env = append(os.Environ(), childEnv+"=1")
	return cmd
}

// canSeal skips the test where the kernel or the sandbox the tests run in
// doesn't let an unprivileged process make a user namespace, or has no
// Landlock.
func canSeal(t *testing.T) int {
	t.Helper()
	if err := exec.Command("unshare", "-Urm", "true").Run(); err != nil {
		t.Skipf("no unprivileged user namespaces here: %v", err)
	}
	abi, _, e := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if e != 0 {
		t.Skipf("no Landlock here: %v", e)
	}
	return int(abi)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSealedView(t *testing.T) {
	abi := canSeal(t)
	root := t.TempDir()
	home := filepath.Join(root, "home")
	proj := filepath.Join(root, "proj")
	wts := filepath.Join(root, "worktrees")
	sealed := filepath.Join(home, ".collie-sealed", "k", "home")
	write(t, filepath.Join(home, "secret.txt"), "home secret")
	write(t, filepath.Join(home, ".claude", "projects", "x", "a.jsonl"), "transcript")
	write(t, filepath.Join(home, ".gitconfig"), "[user]\n")
	write(t, filepath.Join(sealed, "mine.txt"), "mine")
	write(t, filepath.Join(proj, "secret.txt"), "project secret")
	write(t, filepath.Join(proj, ".git", "config"), "[core]\n")
	write(t, filepath.Join(proj, ".git", "objects", "pack", "p"), "")
	write(t, filepath.Join(proj, ".git", "worktrees", "own", "HEAD"), "ref: refs/heads/own\n")
	write(t, filepath.Join(proj, ".git", "worktrees", "own", "commondir"), "../..\n")
	write(t, filepath.Join(proj, ".git", "worktrees", "other", "HEAD"), "ref: refs/heads/other\n")
	write(t, filepath.Join(wts, "own", ".git"), "gitdir: x\n")
	write(t, filepath.Join(wts, "own", "file.txt"), "own")
	write(t, filepath.Join(wts, "other", "secret.txt"), "other secret")
	run := filepath.Join(root, "run")
	write(t, filepath.Join(run, "shared.sock"), "")
	write(t, filepath.Join(run, "own", "own.sock"), "")
	spec := Spec{
		Home: sealed, HomeAt: home,
		Hide: []string{proj, wts},
		Show: []Show{{From: filepath.Join(run, "own"), At: run}},
		Keep: []Keep{
			// The repository as Collie keeps it: only what the agent's
			// own commits need is writable.
			{Path: filepath.Join(proj, ".git"), ReadOnly: true, Need: true},
			{Path: filepath.Join(proj, ".git", "objects"), Need: true},
			{Path: filepath.Join(proj, ".git", "logs"), MakeDir: true},
			{Path: filepath.Join(proj, ".git", "worktrees", "own"), Need: true},
			{Path: filepath.Join(proj, ".git", "worktrees", "own", "commondir"), ReadOnly: true, Need: true},
			{Path: filepath.Join(wts, "own"), Need: true},
			{Path: filepath.Join(wts, "own", ".git"), ReadOnly: true, Need: true},
			{Path: filepath.Join(home, ".gitconfig"), ReadOnly: true},
			{Path: filepath.Join(home, ".missing")},
		},
		Dir:       filepath.Join(wts, "own"),
		GitConfig: []string{"gc.auto=0", "maintenance.auto=false"},
	}
	b, _ := json.Marshal(spec)
	script := `
try() { if sh -c "$2" >/dev/null 2>&1; then echo "$1: yes"; else echo "$1: no"; fi; }
try "home secret" 'cat "$H/secret.txt"'
try "transcript" 'cat "$H/.claude/projects/x/a.jsonl"'
try "own home" 'test "$(cat "$H/mine.txt")" = mine'
try "write home" 'echo hi > "$H/new.txt"'
try "gitconfig" 'test -f "$H/.gitconfig"'
try "write gitconfig" 'echo x >> "$H/.gitconfig"'
try "project secret" 'cat "$P/secret.txt"'
try "write project" 'touch "$P/new"'
try "git config" 'test -f "$P/.git/config"'
try "write git config" 'echo x >> "$P/.git/config"'
try "write hooks" 'mkdir -p "$P/.git/hooks" && touch "$P/.git/hooks/post-checkout"'
try "write commondir" 'echo /x > "$P/.git/commondir"'
try "write objects" 'touch "$P/.git/objects/pack/q"'
try "write logs" 'mkdir -p "$P/.git/logs/refs" && touch "$P/.git/logs/HEAD"'
try "write own admin" 'echo x > "$P/.git/worktrees/own/ORIG_HEAD"'
try "write other admin" 'echo /x > "$P/.git/worktrees/other/commondir"'
try "new admin" 'mkdir "$P/.git/worktrees/new"'
try "other worktree" 'cat "$W/other/secret.txt"'
try "shared socket" 'test -e "$R/shared.sock"'
try "own socket" 'test -e "$R/own.sock"'
try "own worktree" 'test "$(cat file.txt)" = own'
try "write worktree" 'echo y > new.txt'
try "write its .git file" 'echo x > .git'
try "replace its .git file" 'rm -f .git || mv .git moved'
try "write its commondir" 'echo x > "$P/.git/worktrees/own/commondir"'
try "replace its commondir" 'rm -f "$P/.git/worktrees/own/commondir"'
try "parent's root" 'ls /proc/$PARENT/root/'
try "parent's environ" 'cat /proc/$PARENT/environ'
try "parent's cwd" 'ls /proc/$PARENT/cwd/'
try "signal parent" 'kill -0 $PARENT'
try "unmount" 'umount "$P"'
try "remount" 'unshare -Urm umount "$P"'
try "abstract socket" "$CONNECT"
try "git settings" 'test "$GIT_CONFIG_COUNT" = 3 && test "$GIT_CONFIG_KEY_0" = credential.helper && test "$GIT_CONFIG_KEY_1" = gc.auto && test "$GIT_CONFIG_VALUE_2" = false'
pwd
`
	cmd := sealCmd(b, "sh", "-c", script)
	// An abstract UNIX socket out here (a server of another session's),
	// which python3 reaches from outside the view.
	ln, err := net.Listen("unix", fmt.Sprintf("@collie-seal-test-%d", os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	connect := fmt.Sprintf(`python3 -c 'import socket; socket.socket(socket.AF_UNIX).connect("\0%s")'`, ln.Addr().String()[1:])
	_, noPython := exec.LookPath("python3")
	if noPython == nil {
		if out, err := exec.Command("sh", "-c", connect).CombinedOutput(); err != nil {
			t.Fatalf("connect outside the view: %v: %s", err, out)
		}
	}
	cmd.Env = append(cmd.Env, "H="+home, "P="+proj, "W="+wts, "R="+run, fmt.Sprintf("PARENT=%d", os.Getpid()), "CONNECT="+connect,
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_VALUE_0=x")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("%v: %s", err, errb.String())
	}
	want := map[string]string{
		"home secret": "no", "transcript": "no", "own home": "yes", "write home": "yes",
		"gitconfig": "yes", "write gitconfig": "no",
		"project secret": "no", "write project": "no", "git config": "yes", "write git config": "no",
		"write hooks": "no", "write commondir": "no", "write objects": "yes", "write logs": "yes",
		"write own admin": "yes", "write other admin": "no", "new admin": "no",
		"other worktree": "no", "own worktree": "yes", "write worktree": "yes",
		"write its .git file": "no", "replace its .git file": "no", "write its commondir": "no", "replace its commondir": "no",
		"shared socket": "no", "own socket": "yes",
		"parent's root": "no", "parent's environ": "no", "parent's cwd": "no",
		"unmount": "no", "remount": "no", "git settings": "yes",
	}
	if abi >= 6 {
		want["signal parent"] = "no"
		if noPython == nil {
			want["abstract socket"] = "no"
		}
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	got := map[string]string{}
	for _, l := range lines[:len(lines)-1] {
		k, v, _ := strings.Cut(l, ": ")
		got[k] = v
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
	if pwd := lines[len(lines)-1]; pwd != filepath.Join(wts, "own") {
		t.Errorf("started in %s", pwd)
	}
	// What it wrote is where it belongs outside.
	if b, err := os.ReadFile(filepath.Join(sealed, "new.txt")); err != nil || string(b) != "hi\n" {
		t.Errorf("its home: %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(home, "new.txt")); err == nil {
		t.Error("it wrote into the container's home")
	}
	if b, err := os.ReadFile(filepath.Join(wts, "own", "new.txt")); err != nil || string(b) != "y\n" {
		t.Errorf("its worktree: %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(proj, ".git", "logs")); err != nil {
		t.Errorf("logs not made: %v", err)
	}
}

func TestSealedExitCode(t *testing.T) {
	canSeal(t)
	root := t.TempDir()
	sealed := filepath.Join(root, "home", "s")
	if err := os.MkdirAll(sealed, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(Spec{Home: sealed, HomeAt: filepath.Join(root, "home"), Dir: "/"})
	err := sealCmd(b, "sh", "-c", "exit 7").Run()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 7 {
		t.Fatalf("exit: %v", err)
	}
}

// A kept folder reached through a symbolic link is refused, or left out
// if the command can do without it: what an agent can change mustn't send
// the view elsewhere.
func TestSealedRefusesLinks(t *testing.T) {
	canSeal(t)
	root := t.TempDir()
	home := filepath.Join(root, "home")
	proj := filepath.Join(root, "proj")
	write(t, filepath.Join(home, "secret.txt"), "secret")
	write(t, filepath.Join(proj, "real", "file.txt"), "")
	if err := os.MkdirAll(filepath.Join(home, "s"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, filepath.Join(proj, "link")); err != nil {
		t.Fatal(err)
	}
	run := func(k Keep) (string, error) {
		b, _ := json.Marshal(Spec{Home: filepath.Join(home, "s"), HomeAt: home, Hide: []string{proj},
			Keep: []Keep{{Path: filepath.Join(proj, "real"), Need: true}, k}, Dir: "/"})
		var out, errb bytes.Buffer
		cmd := sealCmd(b, "sh", "-c", `ls "$0"`, filepath.Join(proj, "link"))
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		return out.String() + errb.String(), err
	}
	if out, err := run(Keep{Path: filepath.Join(proj, "link"), Need: true}); err == nil || !strings.Contains(out, "symbolic link") {
		t.Errorf("needed: %v: %s", err, out)
	}
	if out, err := run(Keep{Path: filepath.Join(proj, "link")}); err == nil || strings.Contains(out, "secret") {
		t.Errorf("not needed: %v: %s", err, out)
	}
}
