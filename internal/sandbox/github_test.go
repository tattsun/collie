package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testGitHubToken = "ghu_0123456789abcdefghijklmnopqrstuv"

// The token reaches the user's processes as files that gh and git read at
// every call, rewritten whole when it changes, and goes away on
// disconnecting.
func TestPublishGitHub(t *testing.T) {
	m := New(Config{DataDir: t.TempDir()})
	if err := m.PublishGitHub("alice", "alice", testGitHubToken); err != nil {
		t.Fatal(err)
	}
	dir := m.GitHubDir("alice")
	if !strings.HasPrefix(dir, m.EffectiveDir("alice")) {
		t.Errorf("%s is outside the mounted profile", dir)
	}
	for _, f := range []string{"token", "hosts.yml", "config.yml"} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, fi, err)
		}
	}
	if got := m.gitHubToken("alice"); got != testGitHubToken {
		t.Errorf("token %q", got)
	}
	if !slices.Contains(m.EnvValues("p1", "alice"), testGitHubToken) {
		t.Error("the token isn't among the values scrubbed from messages")
	}
	// Nothing that could break out of the YAML.
	if err := m.PublishGitHub("alice", "alice\n  x: y", testGitHubToken); err == nil {
		t.Error("odd login accepted")
	}
	if err := m.PublishGitHub("alice", "alice", "tok en"); err == nil {
		t.Error("odd token accepted")
	}
	if err := m.PublishGitHub("alice", "", ""); err != nil {
		t.Fatal(err)
	}
	if m.gitHubToken("alice") != "" || m.gitHubEnv("alice", nil, nil, dir, "") != nil {
		t.Error("still published")
	}
	if _, err := os.Stat(filepath.Join(dir, "hosts.yml")); !os.IsNotExist(err) {
		t.Errorf("hosts.yml kept: %v", err)
	}
}

// In a container: gh's configuration and the credential helper, unless
// the env files (or the caller) bring a GH_TOKEN of their own.
func TestExecPassesGitHubConnection(t *testing.T) {
	m := newTestManager(t)
	m.cfg.Podman = "podman"
	envOf := func(argv []string) []string {
		var out []string
		for i, a := range argv {
			if a == "-e" {
				out = append(out, argv[i+1])
			}
		}
		return out
	}
	argv, _ := m.Exec("p1", "u1", "/work", "id1", false, nil, []string{"true"})
	if slices.ContainsFunc(envOf(argv), func(e string) bool { return strings.HasPrefix(e, "GH_CONFIG_DIR=") }) {
		t.Fatalf("not connected, yet: %v", argv)
	}
	if err := m.PublishGitHub("u1", "alice", testGitHubToken); err != nil {
		t.Fatal(err)
	}
	argv, _ = m.Exec("p1", "u1", "/work", "id2", false, nil, []string{"true"})
	env := envOf(argv)
	if !slices.Contains(env, "GH_CONFIG_DIR=/opt/collie/profile/github") || !slices.Contains(env, "GIT_CONFIG_COUNT=1") ||
		!slices.Contains(env, "GIT_CONFIG_KEY_0=credential.https://github.com.helper") {
		t.Fatalf("env: %q", env)
	}
	if slices.ContainsFunc(argv, func(a string) bool { return strings.Contains(a, testGitHubToken) }) {
		t.Error("the token itself is on the command line")
	}
	// Collie's own work there still gets nothing.
	bare, _ := m.ExecBare("p1", "u1", "/work", "id3", []string{"true"})
	if slices.ContainsFunc(bare, func(a string) bool { return strings.Contains(a, "GH_CONFIG_DIR") }) {
		t.Errorf("ExecBare: %v", bare)
	}
	// A global GH_TOKEN doesn't: the connection is the user's own, and gh
	// must not take the global one over it.
	if err := os.WriteFile(m.SharedEnvPath(), []byte("GH_TOKEN=github_pat_bot\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	argv, _ = m.Exec("p1", "u1", "/work", "id3b", false, nil, []string{"true"})
	if env := envOf(argv); !slices.Contains(env, "GH_CONFIG_DIR=/opt/collie/profile/github") || !slices.Contains(env, "GH_TOKEN=") {
		t.Errorf("with a global GH_TOKEN: %q", env)
	}
	if i, j := slices.Index(argv, m.SharedEnvPath()), slices.Index(argv, "GH_TOKEN="); i < 0 || j < i {
		t.Errorf("the blank GH_TOKEN must come after the env files: %v", argv)
	}
	// A project secret GH_TOKEN wins, as before.
	if err := os.MkdirAll(filepath.Dir(m.ProjectEnvPath("p1")), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ProjectEnvPath("p1"), []byte("GH_TOKEN=github_pat_project\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	argv, _ = m.Exec("p1", "u1", "/work", "id4", false, nil, []string{"true"})
	if slices.ContainsFunc(envOf(argv), func(e string) bool {
		return strings.HasPrefix(e, "GH_CONFIG_DIR=") || strings.HasPrefix(e, "GIT_CONFIG_")
	}) {
		t.Errorf("with a project GH_TOKEN: %v", argv)
	}
	// ...but an emptied one doesn't count.
	if err := os.WriteFile(m.ProjectEnvPath("p1"), []byte("GH_TOKEN=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	argv, _ = m.Exec("p1", "u1", "/work", "id5", false, nil, []string{"true"})
	if !slices.Contains(envOf(argv), "GH_CONFIG_DIR=/opt/collie/profile/github") {
		t.Errorf("with an empty GH_TOKEN: %v", argv)
	}
}

// On the host: the same, pointing at the files on this machine, and ahead
// of a GH_TOKEN the server itself runs with. What git and gh make of it.
func TestHostEnvGitHubConnection(t *testing.T) {
	m := New(Config{DataDir: t.TempDir()})
	if err := m.PublishGitHub("alice", "alice", testGitHubToken); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_COUNT", "")
	t.Setenv("GH_TOKEN", "server-token")
	t.Setenv("GITHUB_TOKEN", "")
	env := m.HostEnv("p1", "alice")
	if !slices.Contains(env, "GH_CONFIG_DIR="+m.GitHubDir("alice")) || !slices.Contains(env, "GH_TOKEN=") || !slices.Contains(env, "GIT_CONFIG_COUNT=1") {
		t.Fatalf("env: %q", env)
	}
	home := t.TempDir()
	base := append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+home, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	if _, err := exec.LookPath("git"); err == nil {
		cmd := exec.Command("git", "credential", "fill")
		cmd.Env = append(base, env...)
		cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "password="+testGitHubToken+"\n") {
			t.Errorf("git credential fill: %v\n%s", err, out)
		}
		// A renewed token is what the next call gets.
		renewed := "ghu_renewed0123456789abcdefghijklmn"
		if err := m.PublishGitHub("alice", "alice", renewed); err != nil {
			t.Fatal(err)
		}
		cmd = exec.Command("git", "credential", "fill")
		cmd.Env = append(base, env...)
		cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
		out, _ = cmd.CombinedOutput()
		if !strings.Contains(string(out), "password="+renewed+"\n") {
			t.Errorf("after renewing: %s", out)
		}
		_ = m.PublishGitHub("alice", "alice", testGitHubToken)
	}
	if _, err := exec.LookPath("gh"); err == nil {
		// Read-only, as in a container.
		if err := os.Chmod(m.GitHubDir("alice"), 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(m.GitHubDir("alice"), 0o700) })
		cmd := exec.Command("gh", "auth", "token")
		cmd.Env = append(base, env...)
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != testGitHubToken {
			t.Errorf("gh auth token: %v\n%s", err, out)
		}
	}
	// So does a global one, which is blanked too.
	if err := os.MkdirAll(filepath.Dir(m.SharedEnvPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.SharedEnvPath(), []byte("GH_TOKEN=github_pat_bot\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env = m.HostEnv("p1", "alice")
	blank := -1
	for i, kv := range env {
		if kv == "GH_TOKEN=" {
			blank = i
		}
	}
	if i := slices.Index(env, "GH_TOKEN=github_pat_bot"); i < 0 || blank < i || !slices.Contains(env, "GH_CONFIG_DIR="+m.GitHubDir("alice")) {
		t.Errorf("with a global GH_TOKEN: %q", env)
	}
	// A GH_TOKEN of the user's own wins.
	if err := os.WriteFile(m.UserEnvPath("alice"), []byte("GH_TOKEN=github_pat_alice\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if env := m.HostEnv("p1", "alice"); slices.ContainsFunc(env, func(e string) bool { return strings.HasPrefix(e, "GH_CONFIG_DIR=") }) {
		t.Errorf("with the user's GH_TOKEN: %q", env)
	}
}
