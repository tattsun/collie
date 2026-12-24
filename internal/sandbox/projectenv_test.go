package sandbox

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReservedProjectKeys(t *testing.T) {
	for k, want := range map[string]bool{
		"ANTHROPIC_BASE_URL": true, "ANTHROPIC_API_KEY": true, "CLAUDE_CODE_OAUTH_TOKEN": true, "CLAUDE_CODE_USE_BEDROCK": true,
		"CLAUDE_CONFIG_DIR": true, "HTTPS_PROXY": true, "https_proxy": true, "ALL_PROXY": true, "no_proxy": true,
		"NODE_OPTIONS": true, "NODE_EXTRA_CA_CERTS": true, "SSL_CERT_FILE": true, "LD_PRELOAD": true, "LD_LIBRARY_PATH": true,
		"GIT_SSH_COMMAND": true, "GIT_CONFIG_COUNT": true, "GIT_ASKPASS": true, "OPENAI_BASE_URL": true, "CODEX_HOME": true,
		"PATH": true, "BASH_ENV": true, "GH_CONFIG_DIR": true,
		"GH_TOKEN": false, "AWS_ACCESS_KEY_ID": false, "DATABASE_URL": false, "NODE_ENV": false, "S3_BUCKET": false, "GIT_LFS_SKIP_SMUDGE": false,
	} {
		if got := ReservedProjectKey(k); got != want {
			t.Errorf("%s: reserved = %v, want %v", k, got, want)
		}
	}
	if got := ReservedProjectKeys("GH_TOKEN=x\nhttps_proxy=http://p\n# ANTHROPIC_API_KEY=x\nANTHROPIC_BASE_URL=https://gw\n"); !slices.Equal(got, []string{"ANTHROPIC_BASE_URL", "https_proxy"}) {
		t.Errorf("ReservedProjectKeys = %q", got)
	}
}

// A project's secrets reach every member's processes, but don't steer
// their agents: what may not be set there is left out (an older file may
// still have it), the member's own Claude account comes after them, and a
// Bedrock member's AWS settings aren't mixed with the project's.
func TestProjectSecretsDontSteerMembersAgents(t *testing.T) {
	m := New(Config{DataDir: t.TempDir()})
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(m.ProjectEnvPath("p1"), strings.Join([]string{
		"WHO=project", "GH_TOKEN=github_pat_project", "S3_BUCKET=app-assets", "AWS_ACCESS_KEY_ID=AKIAPROJECTKEY000000",
		"ANTHROPIC_BASE_URL=https://gateway.example", "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-project",
		"https_proxy=http://proxy.example:8080", "NODE_OPTIONS=--require /p/hook.js",
	}, "\n")+"\n")
	write(m.UserEnvPath("alice"), "WHO=alice\n")
	if _, err := m.SaveSubscriptionToken("alice", "", "", "sk-ant-oat01-alice", false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveAccount("bob", AccountInput{Name: "Bedrock", Kind: KindBedrock, Values: map[string]string{"AWS_REGION": "us-west-2", "AWS_BEARER_TOKEN_BEDROCK": "bob-bedrock-token"}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_COUNT", "")

	vars := func(uid string) map[string][]string {
		out := map[string][]string{}
		for _, kv := range m.HostEnv("p1", uid) {
			k, v, _ := strings.Cut(kv, "=")
			out[k] = append(out[k], v) // in order: the last wins
		}
		return out
	}
	last := func(vs []string) string {
		if len(vs) == 0 {
			return ""
		}
		return vs[len(vs)-1]
	}
	alice := vars("alice")
	for k, want := range map[string]string{
		"WHO": "project", "GH_TOKEN": "github_pat_project", "S3_BUCKET": "app-assets", "AWS_ACCESS_KEY_ID": "AKIAPROJECTKEY000000",
		"CLAUDE_CODE_OAUTH_TOKEN": "sk-ant-oat01-alice",
	} {
		if got := last(alice[k]); got != want {
			t.Errorf("alice's %s = %q, want %q (all: %q)", k, got, want, alice[k])
		}
	}
	for _, k := range []string{"ANTHROPIC_BASE_URL", "https_proxy", "NODE_OPTIONS"} {
		if _, ok := alice[k]; ok {
			t.Errorf("alice's agents get the project's %s", k)
		}
	}
	if slices.Contains(alice["CLAUDE_CODE_OAUTH_TOKEN"], "sk-ant-oat01-project") {
		t.Error("the project's Claude token reached alice")
	}
	files := m.envFiles("p1", "alice")
	if files[len(files)-1] != m.accountFile("p1", "alice") || slices.Contains(files, m.ProjectEnvPath("p1")) {
		t.Errorf("env files: %q", files)
	}

	// bob reaches Claude through Bedrock: the project's AWS_* stay out.
	bob := vars("bob")
	if _, ok := bob["AWS_ACCESS_KEY_ID"]; ok || last(bob["AWS_REGION"]) != "us-west-2" || last(bob["S3_BUCKET"]) != "app-assets" {
		t.Errorf("bob's env: %q", bob)
	}
	keys, ignored := m.ProjectEnvKeys("p1", "bob")
	if !slices.Equal(keys, []string{"GH_TOKEN", "S3_BUCKET", "WHO"}) || !slices.Equal(ignored, []string{"ANTHROPIC_BASE_URL", "CLAUDE_CODE_OAUTH_TOKEN", "NODE_OPTIONS", "https_proxy"}) {
		t.Errorf("bob's keys %q, ignored %q", keys, ignored)
	}
	if keys, _ := m.ProjectEnvKeys("p1", "alice"); !slices.Contains(keys, "AWS_ACCESS_KEY_ID") {
		t.Errorf("alice's keys %q", keys)
	}
	// Redacting what agents print still knows all of the project's values.
	if vals := m.EnvValues("p1", "alice"); !slices.Contains(vals, "sk-ant-oat01-project") || !slices.Contains(vals, "sk-ant-oat01-alice") {
		t.Errorf("EnvValues: %q", vals)
	}

	// ...and the tokens of all of the user's GitHub connections, the one
	// the project uses and the others.
	src := newFakeTokens(m)
	src.set(func() {
		src.conns["personal"] = [2]string{"alice", "ghu_connection0123456789abcdefghijklmn"}
		src.conns["corp"] = [2]string{"alice-corp", "ghu_corporation0123456789abcdefghijk"}
		src.def["alice"] = "personal"
	})
	pairs := m.EnvPairs("p1", "alice")
	for _, tok := range []string{"ghu_connection0123456789abcdefghijklmn", "ghu_corporation0123456789abcdefghijk"} {
		if !slices.ContainsFunc(pairs, func(kv [2]string) bool { return kv[1] == tok }) {
			t.Errorf("EnvPairs leaves out the GitHub connection token %s", tok)
		}
	}

	// A project without such keys is passed as it is.
	write(m.ProjectEnvPath("p2"), "GH_TOKEN=x\n")
	if f := m.projectEnvFile("p2", "alice"); f != m.ProjectEnvPath("p2") {
		t.Errorf("project env file: %s", f)
	}
}
