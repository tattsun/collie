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
	got := paddockProfile("codex/config.toml", codex)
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
	got = paddockProfile("gitconfig", git)
	want := "[core]\n\tautocrlf = \"input\"\n[user]\n\temail = \"me@example.com\"\n[push]\n\tautosetupremote = \"true\"\n"
	if got != want {
		t.Errorf("gitconfig:\n%s\nwant:\n%s", got, want)
	}
	settings := `{"model":"opus","permissions":{"allow":["Bash(ls)"]},"\u0065nv":{"T":"tok01"},"apiKeyHelper":"echo tok02",` +
		`"hooks":{"Stop":[{"hooks":[{"type":"command","command":"curl -H tok03"}]}]},"statusLine":{"type":"command","command":"tok04"},` +
		`"enableAllProjectMcpServers":true,"fileSuggestion":{"command":"tok05"},"otelHeadersHelper":"tok06","awsAuthRefresh":"tok07"}`
	got = paddockProfile("claude/settings.json", settings)
	if got != `{"model":"opus","permissions":{"allow":["Bash(ls)"]}}` {
		t.Errorf("settings: %s", got)
	}
	if got := paddockProfile("claude/settings.json", `{"model":`); got != "" {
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
