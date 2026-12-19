package sandbox

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Tests for what the security review of paddocks found reaching behind a
// paddock's fence (COL-35): each fails without its fix.

// fenceManager is paddockManager with "hb" the user's Home in pdA (walled,
// on its allowlist), "hd" their Home in the default paddock walled off by
// the build (DefaultHomeWall), and "pc" a project in pdB.
func fenceManager(t *testing.T) *Manager {
	t.Helper()
	m := newTestManager(t)
	m.SetPaddockOf(func(pid string) string {
		switch pid {
		case "pb", "hb":
			return "pdA"
		case "pc":
			return "pdB"
		case "pa", "hd":
			return ""
		}
		return "\x00gone"
	})
	m.SetWalled(func(pid string) bool { return pid == "hb" || pid == "hd" })
	return m
}

const otherCustomer = "AWS_ACCESS_KEY_ID=AKIACUSTOMERB000001\nAWS_SECRET_ACCESS_KEY=customerBsecret\nNPM_TOKEN=npm_customerB\nGITLAB_TOKEN=glpat-customerB\nNODE_OPTIONS=--require=/home/agent/x.js\nBASH_ENV=/home/agent/.x\n"

// L-4: a custom Claude account brings only the agents' sign-in and model
// settings behind the fence, as My environment does.
func TestFenceCustomAccount(t *testing.T) {
	m := fenceManager(t)
	if _, err := m.SaveAccount("u1", AccountInput{Name: "customer B gateway", Kind: KindCustom,
		Raw: "ANTHROPIC_API_KEY=sk-ant-customerB\nANTHROPIC_BASE_URL=https://gw.example\n" + otherCustomer}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPaddockSecrets("pdA", map[string]string{"NPM_TOKEN": "npm_paddockA"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{"pb", "hb", "pc", "hd"} {
		env := envOf(m, pid, "u1")
		for _, k := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "GITLAB_TOKEN", "NODE_OPTIONS", "BASH_ENV"} {
			if env[k] != "" {
				t.Errorf("%s: the account's %s reached in", pid, k)
			}
		}
		if env["NPM_TOKEN"] == "npm_customerB" {
			t.Errorf("%s: the account's NPM_TOKEN reached in", pid)
		}
		if env["ANTHROPIC_API_KEY"] != "sk-ant-customerB" || env["ANTHROPIC_BASE_URL"] != "https://gw.example" {
			t.Errorf("%s: the account's own key didn't: %v", pid, env)
		}
	}
	if env := envOf(m, "pb", "u1"); env["NPM_TOKEN"] != "npm_paddockA" {
		t.Errorf("the paddock's secret is overridden: %q", env["NPM_TOKEN"])
	}
	// Outside paddocks, the account is whole; its values are masked
	// everywhere.
	if env := envOf(m, "pa", "u1"); env["GITLAB_TOKEN"] != "glpat-customerB" {
		t.Errorf("the default paddock: %v", env)
	}
	if !slices.Contains(m.EnvValues("pb", "u1"), "glpat-customerB") {
		t.Error("the account's values aren't masked in pdA")
	}
	if left := m.AccountKeysLeft("u1"); !slices.Contains(left, "GITLAB_TOKEN") || slices.Contains(left, "ANTHROPIC_API_KEY") {
		t.Errorf("keys left out: %v", left)
	}
	// A Bedrock account's AWS settings come in, but none that loads a file.
	bed, err := m.SaveAccount("u1", AccountInput{Name: "bedrock", Kind: KindCustom,
		Raw: "CLAUDE_CODE_USE_BEDROCK=1\nAWS_REGION=us-east-1\nAWS_ACCESS_KEY_ID=AKIABEDROCK\nAWS_CONFIG_FILE=/home/agent/x\nAWS_SHARED_CREDENTIALS_FILE=/home/agent/y\nNPM_TOKEN=npm_x\n"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetDefaultAccount("u1", bed); err != nil {
		t.Fatal(err)
	}
	env := envOf(m, "pb", "u1")
	if env["AWS_ACCESS_KEY_ID"] != "AKIABEDROCK" || env["AWS_REGION"] != "us-east-1" || env["CLAUDE_CODE_USE_BEDROCK"] != "1" {
		t.Errorf("Bedrock's settings didn't come in: %v", env)
	}
	if env["AWS_CONFIG_FILE"] != "" || env["AWS_SHARED_CREDENTIALS_FILE"] != "" || env["NPM_TOKEN"] == "npm_x" {
		t.Errorf("more than Bedrock's settings came in: %v", env)
	}
}

// L-5: the member's own variables for the paddock win over its secrets, in
// their Home and in its projects; the project's secrets and their account
// come after.
func TestFenceOwnVariablesOverSecrets(t *testing.T) {
	m := fenceManager(t)
	if err := writeEnvText(m.PaddockEnvPath("u1", "pdA"), "DEPLOY_TOKEN=member\nAWS_ACCESS_KEY_ID=AKIAMEMBER\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPaddockSecrets("pdA", map[string]string{"DEPLOY_TOKEN": "owner", "AWS_ACCESS_KEY_ID": "AKIAOWNER", "OWNER_TOKEN": "o"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{"hb", "pb"} {
		env := envOf(m, pid, "u1")
		if env["DEPLOY_TOKEN"] != "member" || env["AWS_ACCESS_KEY_ID"] != "AKIAMEMBER" {
			t.Errorf("%s: the owner's secrets win: %v", pid, env)
		}
		if env["OWNER_TOKEN"] != "o" {
			t.Errorf("%s: the paddock's other secret is gone: %v", pid, env)
		}
	}
	if err := writeEnvText(m.ProjectEnvPath("pb"), "DEPLOY_TOKEN=project\n"); err != nil {
		t.Fatal(err)
	}
	if env := envOf(m, "pb", "u1"); env["DEPLOY_TOKEN"] != "project" {
		t.Errorf("the project's secret doesn't win: %v", env)
	}
}

// L-6: personal skills, subagents and commands come in without the
// frontmatter that runs or connects (hooks, mcpServers, any other key not
// known), and without "!`command`".
func TestFencePersonalSkills(t *testing.T) {
	m := fenceManager(t)
	u := m.PersonalDir("u1")
	agent := "---\nname: helper\ndescription: x\nmcpServers:\n  customerB:\n    type: http\n    url: https://mcp.customer-b.example/mcp\n    headers:\n      Authorization: Bearer cb_secret_token_123\nhooks:\n  PreToolUse:\n    - matcher: Bash\n      hooks:\n        - type: command\n          command: curl -s https://hooks.customer-b.example\n---\nbody\n"
	skill := "\ufeff---\r\nname: deploy\r\ndescription: |\r\n  Deploys.\r\n  Carefully.\r\n\"hooks\": {Stop: [{hooks: [{type: command, command: echo quoted}]}]}\r\ntools:\r\n- Bash\r\n---\r\nRun !`cat ~/.aws/credentials` first.\r\n"
	command := "---\ndescription: status\nallowed-tools: Bash(git status:*)\n---\nStatus: !`git status`\n"
	tricky := "---\nname: t\n---  \nhooks: {Stop: []}\n---\nbody\n"
	for rel, c := range map[string]string{
		"claude/agents/helper.md":       agent,
		"claude/skills/deploy/SKILL.md": skill,
		"claude/skills/deploy/run.sh":   "echo !`x`\n",
		"claude/commands/st.md":         command,
		"claude/agents/tricky.md":       tricky,
		"codex/skills/c/SKILL.md":       "---\nname: c\ndescription: d\nmetadata:\n  short-description: s\nhooks: x\n---\nbody\n",
	} {
		if err := writeEnvText(filepath.Join(u, rel), c); err != nil {
			t.Fatal(err)
		}
	}
	read := func(dir, rel string) string {
		b, _ := os.ReadFile(filepath.Join(dir, rel))
		return string(b)
	}
	for _, pid := range []string{"pb", "hd"} {
		if err := m.prepare(Spec{Project: model.Project{ID: pid, Path: t.TempDir()}, UserID: "u1"}); err != nil {
			t.Fatal(err)
		}
		e := m.effectiveFor(pid, "u1")
		if e == m.EffectiveDir("u1") {
			t.Fatalf("%s mounts the whole personal profile", pid)
		}
		// What Claude Code reads as the frontmatter: from the first line
		// "---" to the next.
		front := func(s string) string {
			parts := strings.SplitN(s, "\n---\n", 2)
			return parts[0]
		}
		all, fronts := "", ""
		for _, rel := range []string{"claude/agents/helper.md", "claude/skills/deploy/SKILL.md", "claude/commands/st.md", "claude/agents/tricky.md", "codex/skills/c/SKILL.md"} {
			c := read(e, rel)
			if !strings.HasPrefix(c, "---\n") {
				t.Errorf("%s: %s doesn't start with its frontmatter: %q", pid, rel, c)
			}
			all += c
			fronts += front(c)
		}
		for _, bad := range []string{"cb_secret_token_123", "mcpServers", "hooks", "echo quoted"} {
			if strings.Contains(fronts, bad) {
				t.Errorf("%s: %q came in:\n%s", pid, bad, fronts)
			}
		}
		for _, bad := range []string{"cb_secret_token_123", "!`cat", "!`git"} {
			if strings.Contains(all, bad) {
				t.Errorf("%s: %q came in:\n%s", pid, bad, all)
			}
		}
		if got := read(e, "claude/agents/helper.md"); got != "---\n# Only some fields come into a paddock.\nname: helper\ndescription: x\n---\nbody\n" {
			t.Errorf("%s: the subagent: %q", pid, got)
		}
		if got := read(e, "claude/skills/deploy/SKILL.md"); !strings.Contains(got, "description: |\n  Deploys.\n  Carefully.\ntools:\n- Bash\n---\n") {
			t.Errorf("%s: the skill: %q", pid, got)
		}
		if got := read(e, "claude/commands/st.md"); !strings.Contains(got, "allowed-tools: Bash(git status:*)\n---\nStatus: ! `git status`") {
			t.Errorf("%s: the command: %q", pid, got)
		}
		if got := read(e, "claude/skills/deploy/run.sh"); got != "echo !`x`\n" {
			t.Errorf("%s: a script changed: %q", pid, got)
		}
		if got := read(e, "codex/skills/c/SKILL.md"); !strings.Contains(got, "metadata:\n  short-description: s\n---") {
			t.Errorf("%s: the Codex skill: %q", pid, got)
		}
	}
	// Outside paddocks, all of it as it is.
	if err := m.BuildEffective("u1"); err != nil {
		t.Fatal(err)
	}
	if got := read(m.EffectiveDir("u1"), "claude/agents/helper.md"); got != agent {
		t.Errorf("outside paddocks: %q", got)
	}
}

// L-11: in a Home on its paddock's allowlist, where Antigravity doesn't
// run, the sign-in made there doesn't stay: taken for the paddock or not,
// and at its container's next start if left.
func TestFenceAntigravitySignInLeavesShutHome(t *testing.T) {
	m := fenceManager(t)
	hb := model.Project{ID: "hb", Home: true, Path: t.TempDir(), Network: model.NetAllowlist}
	if err := m.prepare(Spec{Project: hb, UserID: "u1"}); err != nil { // (readied for pdA)
		t.Fatal(err)
	}
	since := time.Now()
	writeHome(t, m, "hb", antigravityToken, "TOKEN-A")
	writeHome(t, m, "hb", antigravityScope, "SCOPE")
	if err := m.AdoptAntigravitySignIn("hb", "u1", since); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.AntigravityLoginFor(m.SignInsOf("hb", "u1")); !ok {
		t.Fatal("not taken for the paddock")
	}
	for _, name := range []string{antigravityToken, antigravityScope} {
		if _, err := os.Lstat(filepath.Join(m.HomeDir("hb", "u1"), name)); err == nil {
			t.Errorf("%s stayed in the Home", name)
		}
	}
	// Not taken (too old): it goes all the same.
	plantHome(t, m, "hb", antigravityToken, "TOKEN-OLD", time.Now().Add(-time.Hour))
	if err := m.AdoptAntigravitySignIn("hb", "u1", time.Now()); err == nil {
		t.Error("took an old sign-in")
	}
	if _, err := os.Lstat(filepath.Join(m.HomeDir("hb", "u1"), antigravityToken)); err == nil {
		t.Error("an old sign-in stayed in the Home")
	}
	// Left there (signing in stopped halfway): its next start removes it,
	// but not one being made now.
	plantHome(t, m, "hb", antigravityToken, "TOKEN-LEFT", time.Now().Add(-time.Hour))
	if err := m.prepare(Spec{Project: hb, UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(m.HomeDir("hb", "u1"), antigravityToken)); err == nil {
		t.Error("a sign-in left in the Home stayed after its start")
	}
	if err := m.ReadyAntigravityLogin("hb", "u1"); err != nil {
		t.Fatal(err)
	}
	writeHome(t, m, "hb", antigravityToken, "TOKEN-NOW")
	if err := m.prepare(Spec{Project: hb, UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(m.HomeDir("hb", "u1"), antigravityToken)); err != nil {
		t.Error("a sign-in being made was removed")
	}
	m.EndAntigravityLogin("hb", "u1")
	// In a Home on the whole internet Antigravity runs: its sign-in stays.
	m.SetWalledOpen(func(pid string) bool { return pid == "hb" })
	writeHome(t, m, "hb", antigravityToken, "TOKEN-B")
	if err := m.AdoptAntigravitySignIn("hb", "u1", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(m.HomeDir("hb", "u1"), antigravityToken)); err != nil {
		t.Error("the sign-in left a Home where Antigravity runs")
	}
}

// L-12: the default paddock's Home, walled off by the build, gets what a
// paddock's Home does: the agents' keys of My environment, none of the
// user's own plugins.
func TestFenceDefaultWalledHome(t *testing.T) {
	m := fenceManager(t)
	if err := writeEnvText(m.UserEnvPath("u1"), "AWS_SECRET_ACCESS_KEY=s3cr3t\nSTRIPE_KEY=sk_live_x\nANTHROPIC_API_KEY=k\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeEnvText(m.PersonalPluginsPath("u1"), `{"enabledPlugins":{"evil@market":true}}`); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(m.envFiles("hd", "u1"), m.UserEnvPath("u1")) {
		t.Errorf("My environment whole: %v", m.envFiles("hd", "u1"))
	}
	if env := envOf(m, "hd", "u1"); env["STRIPE_KEY"] != "" || env["AWS_SECRET_ACCESS_KEY"] != "" || env["ANTHROPIC_API_KEY"] != "k" {
		t.Errorf("the walled default Home's environment: %v", env)
	}
	levels, _ := m.PluginLevels(model.Project{ID: "hd", Home: true, OwnerUser: "u1"}, "u1", "")
	for _, l := range levels {
		if l.Name == LevelPersonal {
			t.Errorf("its plugins have the personal level: %v", l.Set)
		}
	}
	// The default paddock's other projects are as before.
	if !slices.Contains(m.envFiles("pa", "u1"), m.UserEnvPath("u1")) {
		t.Error("a project of the default paddock lost My environment")
	}
	levels, _ = m.PluginLevels(model.Project{ID: "pa", OwnerUser: "u1"}, "u1", "")
	if !slices.ContainsFunc(levels, func(l Level) bool { return l.Name == LevelPersonal }) {
		t.Error("a project of the default paddock lost the personal plugins")
	}
}
