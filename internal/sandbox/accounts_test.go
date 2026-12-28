package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLegacyTokenMigratesToAccount(t *testing.T) {
	m := newTestManager(t)
	_ = os.MkdirAll(m.UserDir("u1"), 0o700)
	_ = os.WriteFile(m.UserEnvPath("u1"), []byte("GH_TOKEN=gh\nCLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-abc\n"), 0o600)
	v, err := m.Accounts("u1")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Accounts) != 1 || v.Accounts[0].Kind != KindSubscription || v.Default != v.Accounts[0].ID {
		t.Fatalf("migration: %+v", v)
	}
	if !v.Accounts[0].Secrets[EnvOAuthToken] {
		t.Fatal("token should be reported as set")
	}
	env, _ := os.ReadFile(m.UserEnvPath("u1"))
	if strings.Contains(string(env), "OAUTH") || !strings.Contains(string(env), "GH_TOKEN=gh") {
		t.Fatalf("user env after migration: %q", env)
	}
	// Idempotent.
	if v2, _ := m.Accounts("u1"); len(v2.Accounts) != 1 {
		t.Fatalf("second load: %+v", v2)
	}
}

func TestBedrockAccountAndProjectChoice(t *testing.T) {
	m := newTestManager(t)
	sub, err := m.SaveSubscriptionToken("u1", "", "", "sk-ant-oat01-aaa\nbbb", false)
	if err != nil {
		t.Fatal(err)
	}
	bed, err := m.SaveAccount("u1", AccountInput{Name: "Work Bedrock", Kind: KindBedrock, Values: map[string]string{
		"AWS_REGION": "us-east-1", "AWS_BEARER_TOKEN_BEDROCK": "tok", "ANTHROPIC_MODEL": "",
	}})
	if err != nil {
		t.Fatal(err)
	}
	env := readEnv(m.AccountEnvPath("u1", bed))
	if env[EnvUseBedrock] != "1" || env["AWS_REGION"] != "us-east-1" || env["AWS_BEARER_TOKEN_BEDROCK"] != "tok" {
		t.Fatalf("bedrock env: %v", env)
	}
	if got := readEnv(m.AccountEnvPath("u1", sub))[EnvOAuthToken]; got != "sk-ant-oat01-aaabbb" {
		t.Fatalf("token whitespace should be dropped, got %q", got)
	}

	// Default is the first account; a project can pick another.
	if got := m.accountFile("p1", "u1"); got != m.AccountEnvPath("u1", sub) {
		t.Fatalf("default: %s", got)
	}
	if err := m.SetProjectAccount("u1", "p1", bed); err != nil {
		t.Fatal(err)
	}
	if got := m.accountFile("p1", "u1"); got != m.AccountEnvPath("u1", bed) {
		t.Fatalf("project choice: %s", got)
	}
	if got := m.accountFile("p2", "u1"); got != m.AccountEnvPath("u1", sub) {
		t.Fatalf("other project: %s", got)
	}
	files := m.envFiles("p1", "u1")
	if len(files) == 0 || files[len(files)-1] != m.AccountEnvPath("u1", bed) {
		t.Fatalf("envFiles: %v", files)
	}

	// Editing: an empty secret keeps the stored one, clearing drops it.
	if _, err := m.SaveAccount("u1", AccountInput{ID: bed, Name: "Work Bedrock", Values: map[string]string{"AWS_REGION": "ap-northeast-1", "AWS_BEARER_TOKEN_BEDROCK": ""}}); err != nil {
		t.Fatal(err)
	}
	env = readEnv(m.AccountEnvPath("u1", bed))
	if env["AWS_REGION"] != "ap-northeast-1" || env["AWS_BEARER_TOKEN_BEDROCK"] != "tok" {
		t.Fatalf("after edit: %v", env)
	}
	if _, err := m.SaveAccount("u1", AccountInput{ID: bed, Name: "Work Bedrock", Clear: []string{"AWS_BEARER_TOKEN_BEDROCK"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := readEnv(m.AccountEnvPath("u1", bed))["AWS_BEARER_TOKEN_BEDROCK"]; ok {
		t.Fatal("secret should be cleared")
	}
	if _, err := m.SaveAccount("u1", AccountInput{ID: bed, Name: "x", Values: map[string]string{"PATH": "/evil"}}); err == nil {
		t.Fatal("variables outside the kind must be rejected")
	}
	if _, err := m.SaveAccount("u1", AccountInput{Name: "work bedrock", Kind: KindBedrock}); err == nil {
		t.Fatal("duplicate names must be rejected")
	}

	// Deleting the chosen account falls back to the default.
	if err := m.DeleteAccount("u1", bed); err != nil {
		t.Fatal(err)
	}
	if got := m.accountFile("p1", "u1"); got != m.AccountEnvPath("u1", sub) {
		t.Fatalf("after delete: %s", got)
	}
	if _, err := os.Stat(filepath.Join(m.claudeDir("u1"), bed+".env")); !os.IsNotExist(err) {
		t.Fatal("env file should be gone")
	}
}

// A second plan is a new account beside the first, not a new token for
// it; a token saved without saying where still goes to the first.
func TestSecondSubscriptionAccount(t *testing.T) {
	m := newTestManager(t)
	first, err := m.SaveSubscriptionToken("u1", "", "", "sk-ant-oat01-first", true)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.SaveSubscriptionToken("u1", "", "", "sk-ant-oat01-second", true)
	if err != nil {
		t.Fatal(err)
	}
	work, err := m.SaveSubscriptionToken("u1", "", " Work ", "sk-ant-oat01-work", true)
	if err != nil {
		t.Fatal(err)
	}
	if first == second || second == work {
		t.Fatalf("new accounts reused an id: %s %s %s", first, second, work)
	}
	v, _ := m.Accounts("u1")
	var names []string
	for _, a := range v.Accounts {
		names = append(names, a.Name)
	}
	if !slices.Equal(names, []string{"Claude subscription", "Claude subscription 2", "Work"}) || v.Default != first {
		t.Fatalf("accounts: %v, default %s", names, v.Default)
	}
	for id, want := range map[string]string{first: "sk-ant-oat01-first", second: "sk-ant-oat01-second", work: "sk-ant-oat01-work"} {
		if got := readEnv(m.AccountEnvPath("u1", id))[EnvOAuthToken]; got != want {
			t.Fatalf("token of %s: %q, want %q", id, got, want)
		}
	}
	if _, err := m.SaveSubscriptionToken("u1", "", "work", "sk-ant-oat01-x", true); err == nil {
		t.Fatal("a new account must not take another's name")
	}
	if _, err := m.NewAccountName("u1", "WORK", "Claude subscription"); err == nil {
		t.Fatal("names are compared without case")
	}
	if n, err := m.NewAccountName("u1", "", "Claude subscription"); err != nil || n != "Claude subscription 3" {
		t.Fatalf("free default name: %q %v", n, err)
	}

	// Without an account or add: the first subscription account.
	id, err := m.SaveSubscriptionToken("u1", "", "", "sk-ant-oat01-again", false)
	if err != nil || id != first {
		t.Fatalf("plain save went to %s (%v), want %s", id, err, first)
	}
	// Into a given account, keeping the others.
	if id, err := m.SaveSubscriptionToken("u1", work, "Work", "sk-ant-oat01-work2", false); err != nil || id != work {
		t.Fatalf("save into account: %s %v", id, err)
	}
	if got := readEnv(m.AccountEnvPath("u1", second))[EnvOAuthToken]; got != "sk-ant-oat01-second" {
		t.Fatalf("second account's token changed: %q", got)
	}
	if v, _ := m.Accounts("u1"); len(v.Accounts) != 3 {
		t.Fatalf("accounts after updates: %+v", v.Accounts)
	}
}

// A rename changes the name and nothing else: the token file stays as it
// was, and when it was signed in, and only an account of the kind asked
// for, under a free name, is renamed.
func TestRenameAccountKeepsToken(t *testing.T) {
	m := newTestManager(t)
	sub, err := m.SaveSubscriptionToken("u1", "", "Personal", "sk-ant-oat01-keep", true)
	if err != nil {
		t.Fatal(err)
	}
	bed, err := m.SaveAccount("u1", AccountInput{Name: "Work Bedrock", Kind: KindBedrock, Values: map[string]string{"AWS_REGION": "us-east-1", "AWS_BEARER_TOKEN_BEDROCK": "tok"}})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(m.AccountEnvPath("u1", sub))
	signedIn := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(m.AccountEnvPath("u1", sub), signedIn, signedIn); err != nil {
		t.Fatal(err)
	}
	from, err := m.RenameAccount("u1", sub, KindSubscription, "  Home plan ")
	if err != nil || from != "Personal" {
		t.Fatalf("rename: from %q, %v", from, err)
	}
	if after, _ := os.ReadFile(m.AccountEnvPath("u1", sub)); string(after) != string(before) {
		t.Fatalf("env file changed: %q, was %q", after, before)
	}
	v, _ := m.Accounts("u1")
	if v.Accounts[0].ID != sub || v.Accounts[0].Name != "Home plan" || !v.Accounts[0].Secrets[EnvOAuthToken] || v.Default != sub {
		t.Fatalf("after rename: %+v (default %s)", v.Accounts[0], v.Default)
	}
	if v.Accounts[0].SignedInAt != signedIn.UnixMilli() || v.Accounts[1].SignedInAt != 0 {
		t.Fatalf("signed in at %d and %d, want %d and none", v.Accounts[0].SignedInAt, v.Accounts[1].SignedInAt, signedIn.UnixMilli())
	}
	// Its own name in another case is fine.
	if _, err := m.RenameAccount("u1", sub, KindSubscription, "HOME PLAN"); err != nil {
		t.Fatalf("case-only rename: %v", err)
	}
	for _, c := range []struct{ id, kind, name, want string }{
		{sub, KindSubscription, "work bedrock", "already exists"},
		{sub, KindSubscription, "  ", "give the account a name"},
		{sub, KindSubscription, strings.Repeat("x", 61), "give the account a name"},
		{bed, KindSubscription, "Renamed", "not found"},
		{"nope", KindSubscription, "Renamed", "not found"},
		{"", KindSubscription, "Renamed", "not found"},
	} {
		if _, err := m.RenameAccount("u1", c.id, c.kind, c.name); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("rename %s (%s) to %q: %v, want %q", c.id, c.kind, c.name, err, c.want)
		}
	}
	v, _ = m.Accounts("u1")
	if v.Accounts[0].Name != "HOME PLAN" || v.Accounts[1].Name != "Work Bedrock" {
		t.Fatalf("a refused rename changed a name: %+v", v.Accounts)
	}
	if env := readEnv(m.AccountEnvPath("u1", bed)); env["AWS_BEARER_TOKEN_BEDROCK"] != "tok" {
		t.Fatalf("bedrock env: %v", env)
	}
	// Signed in again, which a page waiting for that tells by the time.
	if _, err := m.SaveSubscriptionToken("u1", sub, "HOME PLAN", "sk-ant-oat01-again", false); err != nil {
		t.Fatal(err)
	}
	if v, _ = m.Accounts("u1"); v.Accounts[0].SignedInAt <= signedIn.UnixMilli() {
		t.Fatalf("signed in again, and still signed in at %d", v.Accounts[0].SignedInAt)
	}
}

func TestCustomAccountRaw(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.SaveAccount("u1", AccountInput{Name: "gw", Kind: KindCustom, Raw: "not env"}); err == nil {
		t.Fatal("invalid raw env must be rejected")
	}
	id, err := m.SaveAccount("u1", AccountInput{Name: "gw", Kind: KindCustom, Raw: "ANTHROPIC_BASE_URL=https://gw\nANTHROPIC_AUTH_TOKEN=x\n"})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := m.Accounts("u1")
	if v.Accounts[0].ID != id || !strings.Contains(v.Accounts[0].Raw, "ANTHROPIC_AUTH_TOKEN=x") {
		t.Fatalf("%+v", v)
	}
}

// A host-run project's agents get the same env files as a container, in
// the same order, and git there takes a GH_TOKEN among them as its GitHub
// credential.
func TestHostEnv(t *testing.T) {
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
	write(m.SharedEnvPath(), "# global\nWHO=global\nSHARED=1\n")
	write(m.UserEnvPath("alice"), "WHO=alice\nGH_TOKEN=github_pat_alice\n")
	write(m.ProjectEnvPath("p1"), "WHO=project\n")
	if _, err := m.SaveSubscriptionToken("alice", "", "", "sk-ant-oat01-alice", false); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_COUNT", "")
	env := m.HostEnv("p1", "alice")
	pos := func(kv string) int {
		t.Helper()
		i := slices.Index(env, kv)
		if i < 0 {
			t.Fatalf("%s missing from %q", kv, env)
		}
		return i
	}
	if !(pos("WHO=global") < pos("WHO=alice") && pos("WHO=alice") < pos("WHO=project")) {
		t.Errorf("env files out of order (the last value wins): %q", env)
	}
	pos("SHARED=1")
	pos("CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-alice")
	pos("GIT_CONFIG_COUNT=1")
	pos("GIT_CONFIG_KEY_0=credential.https://github.com.helper")

	// What git makes of it: the token, as GitHub's credential.
	if _, err := exec.LookPath("git"); err == nil {
		home := t.TempDir()
		cmd := exec.Command("git", "credential", "fill")
		cmd.Env = append(append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+home, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"), env...)
		cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "password=github_pat_alice\n") {
			t.Errorf("git credential fill: %v\n%s", err, out)
		}
	}

	// No token: git is left alone. Someone else's env doesn't leak in.
	if env := m.HostEnv("p2", "bob"); slices.ContainsFunc(env, func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_CONFIG_") || strings.Contains(kv, "alice")
	}) {
		t.Errorf("bob's env: %q", env)
	}
}

func TestGitHubCredential(t *testing.T) {
	tok := []string{"GH_TOKEN=x"}
	if got := gitHubCredential(tok, "2"); len(got) != 3 || got[0] != "GIT_CONFIG_COUNT=3" || got[1] != "GIT_CONFIG_KEY_2=credential.https://github.com.helper" {
		t.Errorf("after the server's own entries: %q", got)
	}
	for _, c := range []struct {
		env   []string
		count string
	}{
		{[]string{"GH_TOKEN="}, ""},                        // empty token
		{[]string{"OTHER=1"}, ""},                          // no token
		{[]string{"GH_TOKEN=x", "GIT_CONFIG_COUNT=1"}, ""}, // the user configures git themselves
		{tok, "nonsense"},                                  // a server value git would reject anyway
	} {
		if got := gitHubCredential(c.env, c.count); got != nil {
			t.Errorf("gitHubCredential(%q, %q) = %q, want nothing", c.env, c.count, got)
		}
	}
	if got := gitHubCredential([]string{"GITHUB_TOKEN=y"}, ""); len(got) != 3 {
		t.Errorf("GITHUB_TOKEN: %q", got)
	}
}

// Sessions pick a model by alias (--model opus): a Bedrock account pins what
// the aliases resolve to, or the inference profile prefix Claude Code uses.
func TestModelAliasesAndInferenceProfile(t *testing.T) {
	m := newTestManager(t)
	id, err := m.SaveAccount("u1", AccountInput{Name: "Bedrock", Kind: KindBedrock, Values: map[string]string{
		"AWS_REGION": "ap-northeast-1", "AWS_BEARER_TOKEN_BEDROCK": "tok", EnvBedrockPrefix: "jp",
		"ANTHROPIC_DEFAULT_OPUS_MODEL": "global.anthropic.claude-opus-5-5", "ANTHROPIC_DEFAULT_FABLE_MODEL": "global.anthropic.claude-fable-5-2",
	}})
	if err != nil {
		t.Fatal(err)
	}
	env := readEnv(m.AccountEnvPath("u1", id))
	if env[EnvBedrockPrefix] != "jp" || env["ANTHROPIC_DEFAULT_OPUS_MODEL"] != "global.anthropic.claude-opus-5-5" || env["ANTHROPIC_DEFAULT_FABLE_MODEL"] == "" {
		t.Fatalf("env: %v", env)
	}
	if _, err := m.SaveAccount("u1", AccountInput{ID: id, Name: "Bedrock", Values: map[string]string{EnvBedrockPrefix: "asia"}}); err == nil {
		t.Error("a prefix Claude Code doesn't take was saved")
	}
	// Back to Claude Code's default: the prefix goes.
	if _, err := m.SaveAccount("u1", AccountInput{ID: id, Name: "Bedrock", Values: map[string]string{EnvBedrockPrefix: ""}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := readEnv(m.AccountEnvPath("u1", id))[EnvBedrockPrefix]; ok {
		t.Error("the prefix stayed")
	}
	// API keys (through a gateway, say) can pin aliases too, not the prefix.
	if _, err := m.SaveAccount("u1", AccountInput{Name: "Gateway", Kind: KindAPIKey, Values: map[string]string{
		"ANTHROPIC_API_KEY": "sk", "ANTHROPIC_BASE_URL": "https://gw.example", "ANTHROPIC_DEFAULT_SONNET_MODEL": "gw-sonnet"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveAccount("u1", AccountInput{Name: "Gateway 2", Kind: KindAPIKey, Values: map[string]string{EnvBedrockPrefix: "us"}}); err == nil {
		t.Error("an API key account took a Bedrock setting")
	}
}
