package sandbox

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// fakeTokens plays package github: the tokens of a user's connections,
// their default and their choice per project.
type fakeTokens struct {
	mu     sync.Mutex
	conns  map[string][2]string // id → login, token
	def    map[string]string    // uid → id
	choice map[string]string    // uid/project → id ("none" = none)
}

func newFakeTokens(m *Manager) *fakeTokens {
	f := &fakeTokens{conns: map[string][2]string{}, def: map[string]string{}, choice: map[string]string{}}
	m.SetGitHub(f)
	return f
}

func (f *fakeTokens) ForProject(uid, projectID string) (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.choice[uid+"/"+projectID]
	if !ok {
		id = f.def[uid]
	}
	c := f.conns[id]
	return c[0], c[1]
}

func (f *fakeTokens) Tokens(string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.conns {
		out = append(out, c[1])
	}
	return out
}

func (f *fakeTokens) set(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

const (
	testGitHubToken = "ghu_0123456789abcdefghijklmnopqrstuv"
	corpGitHubToken = "ghu_corp456789abcdefghijklmnopqrstuv"
)

// Each project's container gets the token of the connection chosen there,
// in a folder of its own for the project and user, and nothing else
// mounted there holds another connection's token. A new choice reaches the
// next process without re-creating the container.
func TestGitHubTokenPerProject(t *testing.T) {
	m := newTestManager(t)
	src := newFakeTokens(m)
	src.conns["personal"] = [2]string{"alice", testGitHubToken}
	src.conns["corp"] = [2]string{"alice-corp", corpGitHubToken}
	src.def["u1"] = "personal"
	src.choice["u1/p2"] = "corp"
	src.choice["u1/p3"] = "none"
	// Where the token was before projects could choose: every container
	// had it.
	legacy := filepath.Join(m.EffectiveDir("u1"), "github")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "token"), []byte(testGitHubToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	spec := func(id string) Spec {
		return Spec{Project: model.Project{ID: id, Path: filepath.Join(root, id), Runtime: "container"}, UserID: "u1"}
	}
	for _, id := range []string{"p1", "p2", "p3"} {
		if err := os.MkdirAll(filepath.Join(root, id), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := m.prepare(spec(id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Errorf("the token is still in the profile every container mounts: %v", err)
	}
	if got := m.gitHubToken("p1", "u1"); got != testGitHubToken {
		t.Errorf("p1 (the default): %q", got)
	}
	if got := m.gitHubToken("p2", "u1"); got != corpGitHubToken {
		t.Errorf("p2 (chosen): %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(m.GitHubDir("p2", "u1"), "hosts.yml")); !strings.Contains(string(b), "user: alice-corp\n") {
		t.Errorf("p2's hosts.yml: %s", b)
	}
	if _, err := os.Stat(filepath.Join(m.GitHubDir("p3", "u1"), "token")); !os.IsNotExist(err) {
		t.Errorf("p3 (none) has a token: %v", err)
	}
	for _, f := range []string{"token", "hosts.yml", "config.yml"} {
		if fi, err := os.Stat(filepath.Join(m.GitHubDir("p1", "u1"), f)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, fi, err)
		}
	}

	// What each container mounts.
	others := map[string][]string{"p1": {corpGitHubToken}, "p2": {testGitHubToken}, "p3": {testGitHubToken, corpGitHubToken}}
	for id, forbidden := range others {
		args := m.runArgs(spec(id), nil)
		if !slices.Contains(args, m.GitHubDir(id, "u1")+":/opt/collie/github:ro") {
			t.Errorf("%s: the project's GitHub folder isn't mounted read-only: %q", id, args)
		}
		for i, a := range args {
			if a != "-v" {
				continue
			}
			src, _, _ := strings.Cut(args[i+1], ":")
			_ = filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				b, _ := os.ReadFile(path)
				for _, tok := range forbidden {
					if strings.Contains(string(b), tok) {
						t.Errorf("%s's container mounts %s, which holds another connection's token", id, path)
					}
				}
				return nil
			})
		}
	}
	// Containers inside a project's container may not mount it.
	if !slices.Contains(NestedDenied, gitHubMount) {
		t.Errorf("NestedDenied lacks %s: %q", gitHubMount, NestedDenied)
	}

	// Every one of the user's tokens is kept out of messages, wherever.
	if v := m.EnvValues("p3", "u1"); !slices.Contains(v, testGitHubToken) || !slices.Contains(v, corpGitHubToken) {
		t.Errorf("values scrubbed from p3's messages: %q", v)
	}

	// Choosing another connection: the container stays as it is (its
	// configuration doesn't change) and the next process gets the token.
	before := configHash(m.runArgs(spec("p1"), nil))
	src.set(func() { src.choice["u1/p1"] = "corp" })
	if configHash(m.runArgs(spec("p1"), nil)) != before {
		t.Error("a new choice would re-create the container")
	}
	m.cfg.Podman = "podman"
	argv, _ := m.Exec("p1", "u1", "/work", "id1", false, nil, []string{"true"})
	if got := m.gitHubToken("p1", "u1"); got != corpGitHubToken || !slices.Contains(argv, "GH_CONFIG_DIR=/opt/collie/github") {
		t.Errorf("after choosing corp: %q %q", got, argv)
	}
	// What package github calls on a change takes it away at once.
	src.set(func() { src.choice["u1/p1"] = "none" })
	m.SyncGitHub("u1")
	if got := m.gitHubToken("p1", "u1"); got != "" {
		t.Errorf("after choosing none: %q", got)
	}
	argv, _ = m.Exec("p1", "u1", "/work", "id2", false, nil, []string{"true"})
	if slices.ContainsFunc(argv, func(a string) bool { return strings.HasPrefix(a, "GH_CONFIG_DIR=") }) {
		t.Errorf("with none: %q", argv)
	}

	// Nothing that could break out of the YAML.
	src.set(func() { src.conns["corp"] = [2]string{"alice\n  x: y", corpGitHubToken} })
	if m.syncGitHub("p2", "u1") != "" || m.gitHubToken("p2", "u1") != "" {
		t.Error("odd login accepted")
	}
	src.set(func() { src.conns["corp"] = [2]string{"alice-corp", "tok en"} })
	if m.syncGitHub("p2", "u1") != "" {
		t.Error("odd token accepted")
	}

	// A removed project's folders go.
	m.removeGitHub("p1")
	if _, err := os.Stat(m.GitHubDir("p1", "u1")); !os.IsNotExist(err) {
		t.Errorf("p1's folder kept: %v", err)
	}
	src.set(func() { src.choice["u1/../x"] = "personal" })
	if m.syncGitHub("../x", "u1") != "" {
		t.Error("synced a folder outside the user's")
	}
	if _, err := os.Stat(filepath.Join(m.UserDir("u1"), "x")); !os.IsNotExist(err) {
		t.Errorf("wrote outside the user's GitHub folders: %v", err)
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
	src := newFakeTokens(m)
	src.set(func() {
		src.conns["personal"] = [2]string{"alice", testGitHubToken}
		src.def["u1"] = "personal"
	})
	argv, _ = m.Exec("p1", "u1", "/work", "id2", false, nil, []string{"true"})
	env := envOf(argv)
	if !slices.Contains(env, "GH_CONFIG_DIR=/opt/collie/github") || !slices.Contains(env, "GIT_CONFIG_COUNT=1") ||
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
	if env := envOf(argv); !slices.Contains(env, "GH_CONFIG_DIR=/opt/collie/github") || !slices.Contains(env, "GH_TOKEN=") {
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
	if !slices.Contains(envOf(argv), "GH_CONFIG_DIR=/opt/collie/github") {
		t.Errorf("with an empty GH_TOKEN: %v", argv)
	}
}

// On the host: the same, pointing at the files on this machine, and ahead
// of a GH_TOKEN the server itself runs with. What git and gh make of it.
func TestHostEnvGitHubConnection(t *testing.T) {
	m := New(Config{DataDir: t.TempDir()})
	src := newFakeTokens(m)
	src.set(func() {
		src.conns["personal"] = [2]string{"alice", testGitHubToken}
		src.def["alice"] = "personal"
	})
	t.Setenv("GIT_CONFIG_COUNT", "")
	t.Setenv("GH_TOKEN", "server-token")
	t.Setenv("GITHUB_TOKEN", "")
	env := m.HostEnv("p1", "alice")
	if !slices.Contains(env, "GH_CONFIG_DIR="+m.GitHubDir("p1", "alice")) || !slices.Contains(env, "GH_TOKEN=") || !slices.Contains(env, "GIT_CONFIG_COUNT=1") {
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
		src.set(func() { src.conns["personal"] = [2]string{"alice", renewed} })
		m.SyncGitHub("alice") // what renewing it calls
		cmd = exec.Command("git", "credential", "fill")
		cmd.Env = append(base, env...)
		cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
		out, _ = cmd.CombinedOutput()
		if !strings.Contains(string(out), "password="+renewed+"\n") {
			t.Errorf("after renewing: %s", out)
		}
		src.set(func() { src.conns["personal"] = [2]string{"alice", testGitHubToken} })
		m.SyncGitHub("alice")
	}
	if _, err := exec.LookPath("gh"); err == nil {
		// Read-only, as in a container.
		if err := os.Chmod(m.GitHubDir("p1", "alice"), 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(m.GitHubDir("p1", "alice"), 0o700) })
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
	if i := slices.Index(env, "GH_TOKEN=github_pat_bot"); i < 0 || blank < i || !slices.Contains(env, "GH_CONFIG_DIR="+m.GitHubDir("p1", "alice")) {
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

// A walled-off container (a paddock's Home) gets no GitHub connection,
// even one chosen for it, and no token from env files either.
func TestWalledContainerGetsNoGitHub(t *testing.T) {
	m := newTestManager(t)
	m.cfg.Podman = "podman"
	m.SetWalled(func(pid string) bool { return pid == "p1" })
	src := newFakeTokens(m)
	src.set(func() {
		src.conns["personal"] = [2]string{"alice", testGitHubToken}
		src.def["u1"] = "personal"
	})
	if err := os.WriteFile(m.SharedEnvPath(), []byte("GH_TOKEN=github_pat_bot\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	argv, _ := m.Exec("p1", "u1", "/work", "id1", false, nil, []string{"true"})
	var env []string
	for i, a := range argv {
		if a == "-e" {
			env = append(env, argv[i+1])
		}
	}
	last := func(want string) int {
		for i := len(argv) - 1; i >= 0; i-- {
			if argv[i] == want {
				return i
			}
		}
		return -1
	}
	for _, want := range []string{"GH_TOKEN=", "GITHUB_TOKEN=", "GH_ENTERPRISE_TOKEN=", "ENABLE_CLAUDEAI_MCP_SERVERS=false"} {
		i := last(want)
		if i < 0 || i < slices.Index(argv, m.SharedEnvPath()) {
			t.Errorf("%s missing, or before the env files: %v", want, argv)
		}
	}
	if slices.ContainsFunc(argv, func(a string) bool { return strings.Contains(a, testGitHubToken) }) {
		t.Error("the token is on the command line")
	}
	if b, _ := os.ReadFile(filepath.Join(m.GitHubDir("p1", "u1"), "hosts.yml")); strings.Contains(string(b), testGitHubToken) {
		t.Error("the connection's token is in the walled container's GitHub folder")
	}
	// Another project of the same user still gets it.
	if got := m.syncGitHub("p2", "u1"); got != testGitHubToken {
		t.Errorf("p2's token: %q", got)
	}
}

// Every Claude Code and Codex in a walled-off container obeys the policy
// that turns their web tools and connectors off: it is mounted read-only,
// whole directories, and only there.
func TestWalledContainerGetsAgentPolicy(t *testing.T) {
	m := newTestManager(t)
	m.SetWalled(func(pid string) bool { return pid == "p1" })
	walled := Spec{Project: model.Project{ID: "p1", Path: t.TempDir()}, UserID: "u1"}
	other := Spec{Project: model.Project{ID: "p2", Path: t.TempDir()}, UserID: "u1"}
	for _, sp := range []Spec{walled, other} {
		if err := m.prepare(sp); err != nil {
			t.Fatal(err)
		}
	}
	args := m.runArgs(walled, nil)
	for _, want := range []string{
		m.walledPolicyDir("claude-code") + ":/etc/claude-code:ro",
		m.walledPolicyDir("codex") + ":/etc/codex:ro",
	} {
		if i := slices.Index(args, want); i < 1 || args[i-1] != "-v" {
			t.Errorf("no mount %s: %v", want, args)
		}
	}
	read := func(dir, name string) string {
		b, err := os.ReadFile(filepath.Join(m.walledPolicyDir(dir), name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	var claude struct {
		Permissions struct{ Deny []string }
		Env         map[string]string
	}
	if err := json.Unmarshal([]byte(read("claude-code", "managed-settings.json")), &claude); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(claude.Permissions.Deny, "WebSearch") || !slices.Contains(claude.Permissions.Deny, "WebFetch") ||
		claude.Env["ENABLE_CLAUDEAI_MCP_SERVERS"] != "false" {
		t.Errorf("Claude Code's managed settings: %+v", claude)
	}
	codex := read("codex", "requirements.toml")
	for _, want := range []string{`allowed_web_search_modes = ["disabled"]`, "[feature_requirements]\napps = false"} {
		if !strings.Contains(codex, want) {
			t.Errorf("Codex's requirements lack %q:\n%s", want, codex)
		}
	}
	// Written again over an older one, and over a leftover.
	os.WriteFile(filepath.Join(m.walledPolicyDir("codex"), "requirements.toml.new"), nil, 0o444)
	os.Chmod(filepath.Join(m.walledPolicyDir("codex"), "requirements.toml"), 0o644)
	os.WriteFile(filepath.Join(m.walledPolicyDir("codex"), "requirements.toml"), []byte("old\n"), 0o644)
	if err := m.prepare(walled); err != nil {
		t.Fatal(err)
	}
	if got := read("codex", "requirements.toml"); got != codex {
		t.Errorf("not rewritten: %q", got)
	}
	for dst := range mounts(m.runArgs(other, nil)) {
		if dst == "/etc/claude-code" || dst == "/etc/codex" {
			t.Errorf("another project's container has %s", dst)
		}
	}
}

// A walled container obeys the walled policy (no web tools) unless both
// the session says it is open (SetWalledOpen: a paddock's Home on the whole
// internet) and its network is: then the paddock's (connectors off). The
// GitHub tokens and connectors stay off either way (walledEnv).
func TestWalledOpenPolicy(t *testing.T) {
	m := newTestManager(t)
	m.SetWalled(func(pid string) bool { return pid == "h1" })
	open := false
	m.SetWalledOpen(func(pid string) bool { return open && pid == "h1" })
	internet := model.Project{ID: "h1", Path: t.TempDir()}
	shut := internet
	shut.Network = model.NetAllowlist
	for _, c := range []struct {
		open bool
		p    model.Project
		want string
	}{{false, internet, "walled"}, {false, shut, "walled"}, {true, shut, "walled"}, {true, internet, "paddock"}} {
		open = c.open
		if got := m.policyFor(c.p, "u1"); got != c.want {
			t.Errorf("open %v, network %q: %s, want %s", c.open, c.p.Network, got, c.want)
		}
	}
	open = true
	sp := Spec{Project: internet, UserID: "u1"}
	if err := m.prepare(sp); err != nil {
		t.Fatal(err)
	}
	args := m.runArgs(sp, nil)
	if !slices.Contains(args, m.walledPolicyDir("paddock-claude-code")+":/etc/claude-code:ro") || slices.Contains(args, m.walledPolicyDir("claude-code")+":/etc/claude-code:ro") {
		t.Errorf("an open walled container's policy: %v", args)
	}
	argv, _ := m.Exec("h1", "u1", internet.Path, "x", false, nil, []string{"true"})
	for _, want := range walledEnv {
		if !slices.Contains(argv, want) {
			t.Errorf("an open walled container's process lacks %s", want)
		}
	}
}
