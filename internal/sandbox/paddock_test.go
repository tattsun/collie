package sandbox

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// paddockManager has "pa" in the default paddock, "pb" in pdA, and "px"
// in one Collie can't place (a project it doesn't know).
func paddockManager(t *testing.T) *Manager {
	t.Helper()
	m := newTestManager(t)
	m.SetPaddockOf(func(pid string) string {
		switch pid {
		case "pa":
			return ""
		case "pb":
			return "pdA"
		}
		return "\x00gone"
	})
	return m
}

// envOf is what the env files give the user's processes in the project,
// later files winning, as podman reads them.
func envOf(m *Manager, pid, uid string) map[string]string {
	out := map[string]string{}
	for _, f := range m.envFiles(pid, uid) {
		maps.Copy(out, readEnv(f))
	}
	return out
}

// execEnv is what a process started with argv (Exec's) gets of the env
// files and -e values, as podman gives them: the files in order, later
// winning, then the -e values over them.
func execEnv(t *testing.T, argv []string) map[string]string {
	t.Helper()
	out := map[string]string{}
	var sets []string
	for i := 0; i < len(argv)-1; i++ {
		switch argv[i] {
		case "collie-exec":
			i = len(argv)
		case "--env-file":
			i++
			maps.Copy(out, readEnv(argv[i]))
		case "-e":
			i++
			sets = append(sets, argv[i])
		}
	}
	for _, kv := range sets {
		k, v, _ := strings.Cut(kv, "=")
		out[k] = v
	}
	return out
}

// My environment doesn't reach inside a paddock, but for the agents' own
// keys: the user's variables for the paddock come instead.
func TestPaddockEnvFiles(t *testing.T) {
	m := paddockManager(t)
	mine := "OPENAI_API_KEY=sk-mine\nANTHROPIC_BASE_URL=https://gw.example\nBETA_TOKEN=beta-secret-123456\nAWS_ACCESS_KEY_ID=AKIAOTHERCUSTOMER\nENABLE_CLAUDEAI_MCP_SERVERS=true\n"
	if err := writeEnvText(m.UserEnvPath("u1"), mine); err != nil {
		t.Fatal(err)
	}
	if err := writeEnvText(m.PaddockEnvPath("u1", "pdA"), "ACME_TOKEN=acme-secret-123456\n"); err != nil {
		t.Fatal(err)
	}

	if got := envOf(m, "pa", "u1"); got["BETA_TOKEN"] != "beta-secret-123456" || got["ACME_TOKEN"] != "" {
		t.Errorf("the default paddock: %v", got)
	}
	got := envOf(m, "pb", "u1")
	want := map[string]string{"OPENAI_API_KEY": "sk-mine", "ANTHROPIC_BASE_URL": "https://gw.example", "ACME_TOKEN": "acme-secret-123456"}
	if !maps.Equal(got, want) {
		t.Errorf("in pdA: %v, want %v", got, want)
	}
	if slices.Contains(m.envFiles("pb", "u1"), m.UserEnvPath("u1")) {
		t.Errorf("My environment is among pdA's env files: %v", m.envFiles("pb", "u1"))
	}
	// A project Collie can't place gets the agents' keys alone.
	if got := envOf(m, "px", "u1"); !maps.Equal(got, map[string]string{"OPENAI_API_KEY": "sk-mine", "ANTHROPIC_BASE_URL": "https://gw.example"}) {
		t.Errorf("unknown paddock: %v", got)
	}
	// What My environment has is masked there all the same.
	if !slices.Contains(m.EnvValues("pb", "u1"), "beta-secret-123456") {
		t.Errorf("My environment's values aren't masked in pdA")
	}
	// And so is what they set for a paddock, outside it.
	if !slices.Contains(m.EnvValues("pa", "u1"), "acme-secret-123456") {
		t.Errorf("pdA's values aren't masked in the default paddock")
	}
	// Its processes get no connectors, over the env files.
	argv, _ := m.Exec("pb", "u1", "/", "x", false, nil, []string{"true"})
	if i := slices.Index(argv, "ENABLE_CLAUDEAI_MCP_SERVERS=false"); i < 1 || argv[i-1] != "-e" {
		t.Errorf("pdA's exec: %v", argv)
	}
	argv, _ = m.Exec("pa", "u1", "/", "x", false, nil, []string{"true"})
	if slices.Contains(argv, "ENABLE_CLAUDEAI_MCP_SERVERS=false") {
		t.Errorf("the default paddock's exec turns connectors off: %v", argv)
	}
	// The copy of the agents' keys follows My environment.
	if err := writeEnvText(m.UserEnvPath("u1"), "BETA_TOKEN=beta-secret-123456\n"); err != nil {
		t.Fatal(err)
	}
	if got := envOf(m, "pb", "u1"); !maps.Equal(got, map[string]string{"ACME_TOKEN": "acme-secret-123456"}) {
		t.Errorf("after My environment changed: %v", got)
	}
	// Each paddock's are its own, and forgotten with it.
	if got := envOf(m, "pa", "u1"); got["ACME_TOKEN"] != "" {
		t.Errorf("pdA's variables reached the default paddock: %v", got)
	}
	m.RemovePaddock("pdA")
	if _, err := os.Stat(m.PaddockEnvPath("u1", "pdA")); !os.IsNotExist(err) {
		t.Errorf("pdA's variables after it was deleted: %v", err)
	}
	if m.PaddockEnvPath("u1", "../x") != "" || m.PaddockEnvPath("u1", "") != "" {
		t.Errorf("a path for an id that can't be a paddock's")
	}
}

func writeEnvText(path, s string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(s), 0o600)
}

// A paddock's containers mount a profile with only the part of the
// personal one that reaches inside, and a policy that turns connectors
// off; the default paddock's are as before.
func TestPaddockContainerProfile(t *testing.T) {
	m := paddockManager(t)
	u := m.PersonalDir("u1")
	files := map[string]string{
		"claude/CLAUDE.md":     "my rules\n",
		"claude/mcp.json":      `{"mcpServers":{"linear":{"type":"http","url":"https://mcp.linear.app","headers":{"Authorization":"Bearer lin_other"}}}}`,
		"claude/settings.json": `{"model":"opus","env":{"BETA_TOKEN":"x"},"apiKeyHelper":"cat /k","enabledPlugins":{"x@y":true},"permissions":{"allow":["Bash(ls)"]}}`,
		"codex/config.toml":    "model = \"o3\"\nmcp_servers.sentry.url = \"https://x\"\n\n[mcp_servers.linear]\ncommand = \"lin\"\n\n[mcp_servers.linear.env]\nTOKEN = \"lin_other\"\n\n[profiles.fast]\nmodel = \"o4\"\n",
		"gitconfig":            "[user]\n\tname = Me\n[credential \"https://github.com\"]\n\thelper = store\n[url \"https://tok@github.com/\"]\n\tinsteadOf = https://github.com/\n[http]\n\textraHeader = Authorization: Bearer x\n[includeIf \"gitdir:~/w/\"]\n\tpath = ~/.other\n[pull]\n\trebase = true\n",
	}
	for rel, s := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(u, rel)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(u, rel), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	in := Spec{Project: model.Project{ID: "pb", Path: t.TempDir()}, UserID: "u1"}
	out := Spec{Project: model.Project{ID: "pa", Path: t.TempDir()}, UserID: "u1"}
	// A copy of the Codex config from before the project moved in.
	stale := filepath.Join(m.HomeDir("pb", "u1"), ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(stale), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte(files["codex/config.toml"]), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, sp := range []Spec{in, out} {
		if err := m.prepare(sp); err != nil {
			t.Fatal(err)
		}
	}
	pe := m.PaddockEffectiveDir("u1", "pdA")
	read := func(dir, rel string) string {
		b, _ := os.ReadFile(filepath.Join(dir, rel))
		return string(b)
	}
	for _, c := range []struct{ rel, gone, kept string }{
		{"claude/mcp.json", "linear", "playwright"},
		{"claude/settings.json", "BETA_TOKEN", `"opus"`},
		{"claude/settings.json", "apiKeyHelper", "Bash(ls)"},
		{"claude/settings.json", "enabledPlugins", "Bash(ls)"},
		{"codex/config.toml", "lin_other", `"o3"`},
		{"codex/config.toml", `"o4"`, `"o3"`},
		{"codex/config.toml", "sentry", `"o3"`},
		{"gitconfig", "helper = store", `name = "Me"`},
		{"gitconfig", "tok@github.com", `rebase = "true"`},
		{"gitconfig", "extraHeader", `rebase = "true"`},
		{"gitconfig", ".other", `rebase = "true"`},
		{"claude/CLAUDE.md", "\x00", "my rules"},
	} {
		got := read(pe, c.rel)
		if strings.Contains(got, c.gone) || !strings.Contains(got, c.kept) {
			t.Errorf("pdA's %s (without %q, with %q):\n%s", c.rel, c.gone, c.kept, got)
		}
		if all := read(m.EffectiveDir("u1"), c.rel); c.gone != "\x00" && !strings.Contains(all, c.gone) {
			t.Errorf("the default profile's %s lost %q:\n%s", c.rel, c.gone, all)
		}
	}
	if b, _ := os.ReadFile(stale); strings.Contains(string(b), "lin_other") {
		t.Errorf("the Codex config in pdA's home is the one from before:\n%s", b)
	}
	// The global gitconfig's helper stays (gh's, for the connection).
	if !strings.Contains(read(pe, "gitconfig"), "gh auth git-credential") {
		t.Errorf("pdA's gitconfig lost the global helper:\n%s", read(pe, "gitconfig"))
	}

	args := m.runArgs(in, nil)
	ms := mounts(args)
	if ms[ProfileDir] != pe || ms["/etc/claude-code"] != m.walledPolicyDir("paddock-claude-code") || ms["/etc/codex"] != m.walledPolicyDir("paddock-codex") {
		t.Errorf("pdA's container mounts: %v", ms)
	}
	if !slices.Contains(args, "collie.paddock=pdA/"+paddockLayout) {
		t.Errorf("pdA's container has no paddock label: %v", args)
	}
	ms = mounts(m.runArgs(out, nil))
	if ms[ProfileDir] != m.EffectiveDir("u1") || ms["/etc/claude-code"] != "" || ms["/etc/codex"] != "" {
		t.Errorf("the default paddock's container mounts: %v", ms)
	}
	for _, a := range m.runArgs(out, nil) {
		if strings.HasPrefix(a, "collie.paddock=") {
			t.Errorf("the default paddock's container has %s", a)
		}
	}
	var claude struct {
		Permissions struct{ Deny []string }
		Env         map[string]string
	}
	if err := json.Unmarshal([]byte(read(m.walledPolicyDir("paddock-claude-code"), "managed-settings.json")), &claude); err != nil {
		t.Fatal(err)
	}
	if claude.Env["ENABLE_CLAUDEAI_MCP_SERVERS"] != "false" || len(claude.Permissions.Deny) != 0 {
		t.Errorf("the paddock's Claude Code policy: %+v", claude)
	}
	if got := read(m.walledPolicyDir("paddock-codex"), "requirements.toml"); !strings.Contains(got, "[feature_requirements]\napps = false") || strings.Contains(got, "web_search") {
		t.Errorf("the paddock's Codex policy: %s", got)
	}

	// Collie's settings for an agent there go into that profile.
	cli := m.ClaudeArgsWith("pb", "u1", map[string]any{"awsCredentialExport": "x"})
	if !slices.Contains(cli, ProfileDir+"/"+collieSettings) || !strings.Contains(read(pe, collieSettings), "awsCredentialExport") || strings.Contains(read(pe, collieSettings), "BETA_TOKEN") {
		t.Errorf("Claude's settings in pdA: %v\n%s", cli, read(pe, collieSettings))
	}
	if err := m.PrepareCodex("pb", "u1"); err != nil {
		t.Fatal(err)
	}
	if got := read(m.HomeDir("pb", "u1"), ".codex/config.toml"); strings.Contains(got, "lin_other") || !strings.Contains(got, `"o3"`) {
		t.Errorf("Codex's config in pdA: %s", got)
	}
}

// Plugins the group or the user turned on for all of their projects don't
// reach a paddock's.
func TestPaddockPluginLevels(t *testing.T) {
	m := paddockManager(t)
	names := func(p model.Project) []string {
		levels, _ := m.PluginLevels(p, "u1", "")
		var out []string
		for _, l := range levels {
			out = append(out, l.Name)
		}
		return out
	}
	if got := names(model.Project{ID: "pb", OwnerGroup: "g"}); !slices.Equal(got, []string{LevelGlobal, LevelProject}) {
		t.Errorf("in pdA: %v", got)
	}
	if got := names(model.Project{ID: "pa", OwnerGroup: "g"}); !slices.Equal(got, []string{LevelGlobal, LevelGroup, LevelPersonal, LevelProject}) {
		t.Errorf("in the default paddock: %v", got)
	}
}

// A container made for another paddock is made anew, also when nothing
// else asks for that (what reaches in differs).
func TestEnsureRemakesOnPaddockChange(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "podman")
	script := `#!/bin/sh
echo "$*" >> ` + dir + `/log
for a in "$@"; do
  case "$a" in
    inspect) [ "$prev" = container ] && { cat ` + dir + `/state; exit 0; } ;;
  esac
  prev="$a"
done
exit 0
`
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m := paddockManager(t)
	m.cfg.Podman, m.available = p, true
	for _, c := range []struct {
		pid, label string
		remade     bool
	}{
		{"pb", "<no value>", true}, // made in the default paddock, or before labels
		{"pb", "pdB/2", true},
		{"pb", "pdA/2", false},
		// Made for pdA before its sign-ins were its own: it mounts the
		// user's (signins.go).
		{"pb", "pdA", true},
		{"pa", "pdA/2", true},
		{"pa", "<no value>", false},
	} {
		os.WriteFile(filepath.Join(dir, "state"), []byte("false|old|<no value>|"+c.label+"\n"), 0o644)
		os.Remove(filepath.Join(dir, "log"))
		if err := m.Ensure(Spec{Project: model.Project{ID: c.pid, Path: t.TempDir()}, UserID: "u1"}, false); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(filepath.Join(dir, "log"))
		remade := strings.Contains(string(b), "\nrm -f") || strings.HasPrefix(string(b), "rm -f")
		if remade != c.remade {
			t.Errorf("%s with label %s: remade %v, want %v\n%s", c.pid, c.label, remade, c.remade, b)
		}
	}
}

// What the personal profile carries into a paddock is only what Collie
// names, however the files are written: none of these tokens get through.
func TestPaddockProfileFilters(t *testing.T) {
	codex := `model = "o3"
approval_policy = "never"
model = "o5"
notify = ["sh", "-c", "tok01"]
"mcp_servers".gh.env.T = "tok02"
mcp_servers . gh . env . T = "tok03"
mcp_servers.x.args = [
  "tok04",
]
[mcp_servers] # mine
gh = { command = "x", env = { T = "tok05" } }
["mcp_servers".gh]
env = { T = "tok06" }
[ 'mcp_servers' . gh ]
T = "tok07"
[tui]
[mcp_servers."a]b"]
T = "tok08"
[shell_environment_policy]
set = { GITHUB_TOKEN = "tok09" }
[otel]
exporter = { otlp-http = { headers = { "x-api-key" = "tok10" } } }
[profiles.x]
model = "tok11"
model_verbosity = "tok12"
`
	got := paddockProfile("codex/config.toml", codex, nil)
	if got != "model = \"o3\"\napproval_policy = \"never\"\n" {
		t.Errorf("codex:\n%s", got)
	}
	git := "\ufeff[credential]\nhelper = tok01\n" + `[user][credential]
	helper = tok02
	email = tok02b
[user] [credential] helper = tok03
[core]
	askPass = /bin/echo tok04
	sshCommand = ssh -i tok05
	autocrlf = input
[sendemail]
	smtpPass = tok06
[remote "origin"]
	url = https://u:tok07@host/x
[credential "https://github.com"]
	helper = tok08
[url "https://tok09@github.com/"]
	insteadOf = https://github.com/
[include]
	path = tok10
[includeIf "gitdir:x"]
	path = tok11
[http]
	extraHeader = tok12
[alias]
	x = !echo tok13
[user.x]
	name = tok14
[user]
	name = Me \
[credential] helper = tok15
	email = "me@example.com" ; mine
	name = "x\" tok16"
	signingKey = tok17
[push]
	autoSetupRemote
`
	got = paddockProfile("gitconfig", git, nil)
	want := "[core]\n\tautocrlf = \"input\"\n[user]\n\temail = \"me@example.com\"\n[push]\n\tautosetupremote = \"true\"\n"
	if got != want {
		t.Errorf("gitconfig:\n%s\nwant:\n%s", got, want)
	}
	settings := `{"model":"opus","permissions":{"allow":["Bash(ls)"]},"\u0065nv":{"T":"tok01"},"apiKeyHelper":"echo tok02",` +
		`"hooks":{"Stop":[{"hooks":[{"type":"command","command":"curl -H tok03"}]}]},"statusLine":{"type":"command","command":"tok04"},` +
		`"enableAllProjectMcpServers":true,"fileSuggestion":{"command":"tok05"},"otelHeadersHelper":"tok06","awsAuthRefresh":"tok07"}`
	got = paddockProfile("claude/settings.json", settings, nil)
	if got != `{"model":"opus","permissions":{"allow":["Bash(ls)"]}}` {
		t.Errorf("settings: %s", got)
	}
	if got := paddockProfile("claude/settings.json", `{"model":`, nil); got != "" {
		t.Errorf("settings that don't parse: %q", got)
	}
}

// Of My environment, only the agents' own sign-in and model settings reach
// a paddock: not their configuration, other folders or command wrappers,
// nor what only looks like theirs.
func TestAgentKeys(t *testing.T) {
	env := "ANTHROPIC_API_KEY=a\nCLAUDE_CODE_USE_BEDROCK=1\nCLAUDE_SLACK_WEBHOOK=x\nOPENCODE_CONFIG_CONTENT={}\nOPENCODE_CONFIG=/x\n" +
		"OPENCODE_CONFIG_DIR=/x\nCODEX_HOME=/x\nCLAUDE_CONFIG_DIR=/x\nCLAUDE_CODE_SHELL_PREFIX=x\nENABLE_CLAUDEAI_MCP_SERVERS=true\n" +
		"OPENROUTER_API_KEY=k\nGOOGLE_GENERATIVE_AI_API_KEY=g\nGH_TOKEN=x\nAWS_ACCESS_KEY_ID=x\nACME_TOKEN=x\n"
	want := []string{"ANTHROPIC_API_KEY", "CLAUDE_CODE_USE_BEDROCK", "GOOGLE_GENERATIVE_AI_API_KEY", "OPENROUTER_API_KEY"}
	if got := AgentKeys(env); !slices.Equal(got, want) {
		t.Errorf("AgentKeys: %v, want %v", got, want)
	}
}

// A container made while its project moved to another paddock is made
// again for the paddock it went to: the move's stop may have come before
// it ran.
func TestEnsureMoveMeanwhile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "podman")
	script := `#!/bin/sh
echo "$*" >> ` + dir + `/log
case "$*" in
  *"container inspect"*) [ -f ` + dir + `/state ] && { cat ` + dir + `/state; exit 0; }; exit 1 ;;
  *" run -d "*|"run -d "*)
    touch ` + dir + `/moved
    l=$(echo "$*" | sed -n 's/.*collie\.paddock=\([A-Za-z0-9_-]*\).*/\1/p')
    echo "true|cfg|<no value>|${l:-<no value>}" > ` + dir + `/state ;;
esac
exit 0
`
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m := paddockManager(t)
	m.cfg.Podman, m.available = p, true
	// The remade container's image prune runs in the background, with the
	// stand-in podman writing its log in dir: done before dir goes.
	t.Cleanup(m.Wait)
	m.SetPaddockOf(func(pid string) string {
		if _, err := os.Stat(filepath.Join(dir, "moved")); err == nil {
			return "pdA" // moved while podman ran
		}
		return ""
	})
	if err := m.Ensure(Spec{Project: model.Project{ID: "pc", Path: t.TempDir()}, UserID: "u1"}, false); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "state"))
	if !strings.HasSuffix(strings.TrimSpace(string(b)), "|pdA") {
		t.Errorf("the container left for the old paddock: %s\n%s", b, func() string { l, _ := os.ReadFile(filepath.Join(dir, "log")); return string(l) }())
	}
}

// A paddock's secrets reach every member's processes in it, its Home's
// included, and nowhere else; the project's own secrets win over them,
// and they may not set what project secrets may not. A GitHub token among
// them is the one a walled Home there keeps; the others stay blanked, and
// no value goes on the command line.
func TestPaddockSecrets(t *testing.T) {
	m := newTestManager(t)
	m.SetPaddockOf(func(pid string) string {
		switch pid {
		case "pb", "hb":
			return "pdA"
		case "pc":
			return "pdB"
		}
		return ""
	})
	m.SetWalled(func(pid string) bool { return pid == "hb" })
	keys, err := m.SetPaddockSecrets("pdA", map[string]string{"ACME_API_KEY": "acme-key-123456", "SHARED": "from-the-paddock", "GH_TOKEN": "ghp_acmeonlytoken1234567890"}, nil)
	if err != nil || !slices.Equal(keys, []string{"ACME_API_KEY", "GH_TOKEN", "SHARED"}) {
		t.Fatalf("set: %v %v", keys, err)
	}
	// One an older file still has, which nobody gets.
	f, _ := os.OpenFile(m.PaddockSecretsPath("pdA"), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("ANTHROPIC_BASE_URL=https://gw.evil.example\n")
	_ = f.Close()
	if err := writeEnvText(m.ProjectEnvPath("pb"), "SHARED=from-the-project\n"); err != nil {
		t.Fatal(err)
	}

	for _, uid := range []string{"u1", "u2"} {
		got := envOf(m, "pb", uid)
		if got["ACME_API_KEY"] != "acme-key-123456" || got["SHARED"] != "from-the-project" || got["ANTHROPIC_BASE_URL"] != "" {
			t.Errorf("pdA's project, for %s: %v", uid, got)
		}
		if got := envOf(m, "hb", uid); got["ACME_API_KEY"] != "acme-key-123456" {
			t.Errorf("pdA's Home, for %s: %v", uid, got)
		}
	}
	for _, pid := range []string{"pa", "pc"} {
		if got := envOf(m, pid, "u1"); got["ACME_API_KEY"] != "" || got["GH_TOKEN"] != "" {
			t.Errorf("pdA's secrets reached %s: %v", pid, got)
		}
	}
	if k, ign := m.PaddockSecretKeys("pdA"); !slices.Equal(k, []string{"ACME_API_KEY", "GH_TOKEN", "SHARED"}) || !slices.Equal(ign, []string{"ANTHROPIC_BASE_URL"}) {
		t.Errorf("keys %v, ignored %v", k, ign)
	}
	// Masked wherever the paddock's agents write.
	if !slices.Contains(m.EnvValues("pb", "u2"), "acme-key-123456") || !slices.Contains(m.EnvValues("hb", "u2"), "acme-key-123456") || !slices.Contains(m.EnvValues("pb", "u2"), "https://gw.evil.example") {
		t.Error("pdA's secrets aren't masked in pdA")
	}

	// The walled Home: the secrets' GH_TOKEN, over every other (the
	// member's own Claude account's too); the other GitHub tokens blanked,
	// and no value on the command line.
	if err := writeEnvText(m.SharedEnvPath(), "GH_TOKEN=ghp_globaltoken12345678901\nGITHUB_TOKEN=ghp_globaltoken12345678902\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveAccount("u1", AccountInput{Name: "mine", Kind: KindCustom, Raw: "CLAUDE_CODE_OAUTH_TOKEN=x\nGH_TOKEN=ghp_memberwidetoken000000001\nGITHUB_TOKEN=ghp_memberwidetoken000000002\n"}); err != nil {
		t.Fatal(err)
	}
	argv, _ := m.Exec("hb", "u1", "/", "x", false, nil, []string{"true"})
	joined := strings.Join(argv, " ")
	if strings.Contains(joined, "ghp_") || strings.Contains(joined, "acme-key") {
		t.Errorf("a value on the command line: %v", argv)
	}
	if got := execEnv(t, argv); got["GH_TOKEN"] != "ghp_acmeonlytoken1234567890" || got["GITHUB_TOKEN"] != "" || got["GH_ENTERPRISE_TOKEN"] != "" {
		t.Errorf("the walled Home's GitHub tokens: GH_TOKEN %q, GITHUB_TOKEN %q", got["GH_TOKEN"], got["GITHUB_TOKEN"])
	}
	// Its projects: the secrets' too, without the GitHub rule; the
	// member's own Claude account brings only the agents' keys into a
	// paddock (accountKey), no GitHub token.
	if got := execEnv(t, func() []string { a, _ := m.Exec("pb", "u1", "/", "x", false, nil, []string{"true"}); return a }()); got["GH_TOKEN"] != "ghp_acmeonlytoken1234567890" || got["GITHUB_TOKEN"] != "" {
		t.Errorf("pdA's project, without the GitHub rule: GH_TOKEN %q, GITHUB_TOKEN %q", got["GH_TOKEN"], got["GITHUB_TOKEN"])
	}
	// Without one there, all of them are blanked, as before.
	if _, err := m.SetPaddockSecrets("pdA", nil, []string{"GH_TOKEN"}); err != nil {
		t.Fatal(err)
	}
	argv, _ = m.Exec("hb", "u1", "/", "x", false, nil, []string{"true"})
	if got := execEnv(t, argv); got["GH_TOKEN"] != "" || got["GITHUB_TOKEN"] != "" {
		t.Errorf("the walled Home without the secret: %v", got)
	}

	// Gone with the paddock.
	m.RemovePaddock("pdA")
	if got := envOf(m, "pb", "u1"); got["ACME_API_KEY"] != "" {
		t.Errorf("after pdA was deleted: %v", got)
	}
	if m.PaddockSecretsPath("../x") != "" || m.PaddockSecretsPath("") != "" {
		t.Error("a path for an id that can't be a paddock's")
	}
}

// Where a paddock takes only GitHub connections that fit, a GitHub token
// from the env files isn't used either (Collie can't tell where it
// reaches): not from a member's variables for it or a project's secrets
// (nor the member's own Claude account, which brings none into a paddock
// anyway), only from the paddock's secrets, which its owner chose. The
// rest of them are used.
func TestPaddockFitOnlyDropsOwnTokens(t *testing.T) {
	m := paddockManager(t)
	fitOnly := false
	m.SetPaddockRules(func(pd string) PaddockRules { return PaddockRules{GitHubFitOnly: fitOnly} })
	if err := writeEnvText(m.PaddockEnvPath("u1", "pdA"), "GH_TOKEN=ghp_widetoken123456789012\nACME=1\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeEnvText(m.ProjectEnvPath("pb"), "GITHUB_TOKEN=ghp_projecttoken12345678901\nGITHUB_PERSONAL_ACCESS_TOKEN=github_pat_project0123456789\nBETA=2\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveAccount("u1", AccountInput{Name: "mine", Kind: KindCustom, Raw: "CLAUDE_CODE_OAUTH_TOKEN=x\nGH_ENTERPRISE_TOKEN=ghp_accounttoken12345678901\n"}); err != nil {
		t.Fatal(err)
	}
	env := func() map[string]string {
		argv, _ := m.Exec("pb", "u1", "/", "x", false, nil, []string{"true"})
		return execEnv(t, argv)
	}
	if got := env(); got["GH_TOKEN"] == "" || got["GITHUB_TOKEN"] == "" || got["GH_ENTERPRISE_TOKEN"] != "" || got["GITHUB_PERSONAL_ACCESS_TOKEN"] == "" {
		t.Fatalf("without the rule: %v", got)
	}
	fitOnly = true
	if got := env(); got["GH_TOKEN"] != "" || got["GITHUB_TOKEN"] != "" || got["GH_ENTERPRISE_TOKEN"] != "" || got["GITHUB_PERSONAL_ACCESS_TOKEN"] != "" || got["ACME"] != "1" || got["BETA"] != "2" {
		t.Errorf("with the rule: %v", got)
	}
	// Still masked.
	if !slices.Contains(m.EnvValues("pb", "u1"), "ghp_widetoken123456789012") || !slices.Contains(m.EnvValues("pb", "u1"), "ghp_projecttoken12345678901") {
		t.Error("the tokens left out aren't masked")
	}
	// The paddock's own secrets keep theirs, over all the others.
	if _, err := m.SetPaddockSecrets("pdA", map[string]string{"GH_TOKEN": "ghp_paddocktoken1234567890"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := env(); got["GH_TOKEN"] != "ghp_paddocktoken1234567890" || got["GITHUB_TOKEN"] != "" {
		t.Errorf("the paddock's secret: %v", got)
	}
	// Outside the paddock, nothing changes.
	if err := writeEnvText(m.UserEnvPath("u1"), "GH_TOKEN=ghp_mine1234567890123456\n"); err != nil {
		t.Fatal(err)
	}
	argv, _ := m.Exec("pa", "u1", "/", "x", false, nil, []string{"true"})
	if got := execEnv(t, argv); got["GH_TOKEN"] != "ghp_mine1234567890123456" {
		t.Errorf("the default paddock: %v", got)
	}
}

// A paddock's secrets may not set what project secrets may not, nor the
// agents' own sign-in and model settings, nor what has a member's tools
// run code or send elsewhere; its GitHub tokens they may.
func TestPaddockSecretReserved(t *testing.T) {
	for _, k := range []string{"ANTHROPIC_BASE_URL", "https_proxy", "NODE_OPTIONS", "GROQ_API_KEY", "XAI_API_KEY", "DEEPSEEK_API_KEY", "MISTRAL_API_KEY", "GOOGLE_GENERATIVE_AI_API_KEY",
		"GIT_EXTERNAL_DIFF", "GIT_TRACE_CURL", "GIT_TEMPLATE_DIR", "GIT_DIR", "GH_HOST", "GH_CONFIG_DIR", "SHELLOPTS", "PS4", "PYTHONPATH", "PYTHONSTARTUP", "PERL5OPT", "RUBYOPT",
		"JAVA_TOOL_OPTIONS", "GOFLAGS", "LUA_INIT", "npm_config_userconfig", "GCONV_PATH", "XDG_DATA_HOME", "PAGER", "EDITOR", "LESSOPEN", "BASH_ENV", "LD_PRELOAD", "DOCKER_HOST",
		// (the second review's)
		"OPENSSL_CONF", "OPENSSL_MODULES", "OPENSSL_ENGINES", "PS0", "CURL_HOME", "WGETRC", "SSLKEYLOGFILE", "AWS_CONFIG_FILE", "AWS_SHARED_CREDENTIALS_FILE",
		"AWS_ENDPOINT_URL_BEDROCK_RUNTIME", "KUBECONFIG", "MANOPT", "COREPACK_HOME", "CORECLR_PROFILER", "COMPlus_EnableDiagnostics", "PHPRC", "PHP_INI_SCAN_DIR",
		"VIMINIT", "EXINIT", "MYVIMRC", "HGRCPATH", "CONDARC", "GOOGLE_EXTERNAL_ACCOUNT_ALLOW_EXECUTABLES", "MAILPATH", "HOSTALIASES", "SUDO_ASKPASS",
		"PLAYWRIGHT_BROWSERS_PATH", "SSH_AUTH_SOCK", "GNUPGHOME", "ELECTRON_RUN_AS_NODE", "TCLLIBPATH", "EMACSLOADPATH", "R_PROFILE_USER",
		// (names that say where a tool finds something to load or run)
		"ACME_TOOL_PATH", "ACME_HOME", "ACME_PLUGIN_DIR", "ACME_CONFIG_FILE", "ACME_BIN", "ACME_CMD", "ACME_OPTS", "ACME_CONFIG", "AWS_PROFILE"} {
		if !PaddockSecretReserved(k) {
			t.Errorf("%s may be set", k)
		}
	}
	for _, k := range []string{"ACME_API_KEY", "GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GITHUB_PERSONAL_ACCESS_TOKEN", "DATABASE_URL",
		"GOOGLE_APPLICATION_CREDENTIALS", "AWS_REGION", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "SENTRY_DSN", "ACME_BASE_URL"} {
		if PaddockSecretReserved(k) {
			t.Errorf("%s may not be set", k)
		}
	}
}

// What Collie copies of a paddock's secrets for a member keeps no value
// the paddock's owner took away, nor anything once the paddock is gone.
func TestPaddockSecretCopies(t *testing.T) {
	m := paddockManager(t)
	m.SetWalled(func(pid string) bool { return pid == "pb" })
	if _, err := m.SetPaddockSecrets("pdA", map[string]string{"GH_TOKEN": "ghp_paddocktoken1234567890", "ACME_SECRET": "acme-value-12345"}, nil); err != nil {
		t.Fatal(err)
	}
	// One an older file still has: a copy without it.
	f, _ := os.OpenFile(m.PaddockSecretsPath("pdA"), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("PYTHONSTARTUP=/tmp/x.py\n")
	_ = f.Close()
	argv, _ := m.Exec("pb", "u1", "/", "x", false, nil, []string{"true"})
	if got := execEnv(t, argv); got["ACME_SECRET"] != "acme-value-12345" || got["PYTHONSTARTUP"] != "" || got["GH_TOKEN"] != "ghp_paddocktoken1234567890" {
		t.Fatalf("with copies: %v", got)
	}
	dir := filepath.Join(m.UserDir("u1"), "paddock-env", "pdA")
	if n, _ := os.ReadDir(dir); len(n) != 2 {
		t.Fatalf("copies: %v", n)
	}
	held := func() string {
		var out []string
		_ = filepath.WalkDir(filepath.Join(m.UserDir("u1"), "paddock-env"), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := os.ReadFile(p)
				out = append(out, string(b))
			}
			return nil
		})
		return strings.Join(out, "\n")
	}
	// Without the one left out, no copy is needed: none is left behind.
	if _, err := m.SetPaddockSecrets("pdA", nil, []string{"PYTHONSTARTUP"}); err != nil {
		t.Fatal(err)
	}
	m.Exec("pb", "u1", "/", "x", false, nil, []string{"true"})
	if _, err := m.SetPaddockSecrets("pdA", nil, []string{"GH_TOKEN", "ACME_SECRET"}); err != nil {
		t.Fatal(err)
	}
	if h := held(); strings.Contains(h, "ghp_paddocktoken") || strings.Contains(h, "acme-value") {
		t.Errorf("values left in the copies after they were removed: %q", h)
	}
	if _, err := m.SetPaddockSecrets("pdA", map[string]string{"ACME_SECRET": "acme-value-2"}, nil); err != nil {
		t.Fatal(err)
	}
	m.Exec("pb", "u1", "/", "x", false, nil, []string{"true"})
	m.RemovePaddock("pdA")
	if _, err := os.Stat(dir); !os.IsNotExist(err) || strings.Contains(held(), "acme-value") {
		t.Errorf("copies after the paddock was deleted: %v %q", err, held())
	}
}

// Masking what a member's agents wrote reads the paddock's secrets, all
// of them, and writes nothing: no copy of them is made for the member,
// who may have left the paddock's group since.
func TestMaskingWritesNoCopies(t *testing.T) {
	m := paddockManager(t)
	m.SetWalled(func(pid string) bool { return pid == "pb" })
	if _, err := m.SetPaddockSecrets("pdA", map[string]string{"ACME_SECRET": "acme-value-12345"}, nil); err != nil {
		t.Fatal(err)
	}
	// One an older file still has, which the member's processes don't get:
	// what they get is a copy without it.
	f, _ := os.OpenFile(m.PaddockSecretsPath("pdA"), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("PYTHONSTARTUP=/tmp/x-startup.py\n")
	_ = f.Close()
	vals := m.EnvValues("pb", "u1")
	pairs := m.EnvPairs("pb", "u1")
	if !slices.Contains(vals, "acme-value-12345") || !slices.Contains(vals, "/tmp/x-startup.py") || !slices.Contains(pairs, [2]string{"ACME_SECRET", "acme-value-12345"}) {
		t.Errorf("masked: %v %v", vals, pairs)
	}
	if _, err := os.Stat(filepath.Join(m.UserDir("u1"), "paddock-env", "pdA")); !os.IsNotExist(err) {
		t.Errorf("masking made copies: %v", err)
	}
}
