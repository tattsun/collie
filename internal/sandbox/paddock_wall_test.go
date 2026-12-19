package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/egress"
)

// A paddock's secrets reach its members' Homes only when named like
// credentials: a member's Home holds their own conversations and memory,
// and nothing its owner sets there may say what its tools load or run.
// Its projects get the others too.
func TestPaddockSecretsInHome(t *testing.T) {
	m := newTestManager(t)
	m.SetPaddockOf(func(pid string) string {
		if pid == "pb" || pid == "hb" {
			return "pdA"
		}
		return ""
	})
	m.SetWalled(func(pid string) bool { return pid == "hb" })
	set := map[string]string{"ACME_API_KEY": "acme-key-123456", "ACME_DB_PASSWORD": "acme-pw-123456", "AWS_ACCESS_KEY_ID": "AKIAACMEEXAMPLE1",
		"ACME_BASE_URL": "https://acme.example", "ACME_REGION": "eu", "GH_TOKEN": "ghp_acmeonlytoken1234567890"}
	if _, err := m.SetPaddockSecrets("pdA", set, nil); err != nil {
		t.Fatal(err)
	}
	exec := func(pid string) map[string]string {
		argv, _ := m.Exec(pid, "u1", "/", "x", false, nil, []string{"true"})
		return execEnv(t, argv)
	}
	project, home := exec("pb"), exec("hb")
	for k, v := range set {
		if project[k] != v {
			t.Errorf("the project's %s: %q", k, project[k])
		}
	}
	for _, k := range []string{"ACME_API_KEY", "ACME_DB_PASSWORD", "AWS_ACCESS_KEY_ID", "GH_TOKEN"} {
		if home[k] != set[k] {
			t.Errorf("the Home's %s: %q", k, home[k])
		}
	}
	for _, k := range []string{"ACME_BASE_URL", "ACME_REGION"} {
		if home[k] != "" {
			t.Errorf("%s reached the Home: %q", k, home[k])
		}
	}
	for k, want := range map[string]bool{"ACME_API_KEY": true, "SENTRY_DSN": true, "GITHUB_TOKEN": true, "ACME_CLIENT_SECRET": true,
		"ACME_BASE_URL": false, "OPENSSL_CONF": false, "ACME_CONFIG_FILE": false, "PYTHONSTARTUP": false, "GROQ_API_KEY": false, "SSH_KEY": false} {
		if PaddockSecretInHome(k) != want {
			t.Errorf("PaddockSecretInHome(%s) = %v", k, !want)
		}
	}
}

// In a paddock, an admin's Bedrock in the global environment counts too:
// the paddock's or a project's secrets can't put their AWS keys over its
// for every member (their Claude traffic would run on the owner's AWS
// account). Outside paddocks, project secrets work as they did.
func TestPaddockBedrockFromTheGlobalEnv(t *testing.T) {
	m := paddockManager(t)
	if err := writeEnvText(m.SharedEnvPath(), "CLAUDE_CODE_USE_BEDROCK=1\nAWS_ACCESS_KEY_ID=AKIAGLOBALEXAMPLE\nAWS_SECRET_ACCESS_KEY=global-secret-123456\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPaddockSecrets("pdA", map[string]string{"AWS_ACCESS_KEY_ID": "AKIAOWNEREXAMPLE", "AWS_SECRET_ACCESS_KEY": "owner-secret-123456", "ACME_API_KEY": "acme-key-123456"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := writeEnvText(m.ProjectEnvPath("pb"), "AWS_SESSION_TOKEN=owner-session-123456\n"); err != nil {
		t.Fatal(err)
	}
	got := envOf(m, "pb", "u1")
	if got["AWS_ACCESS_KEY_ID"] != "AKIAGLOBALEXAMPLE" || got["AWS_SECRET_ACCESS_KEY"] != "global-secret-123456" || got["AWS_SESSION_TOKEN"] != "" || got["ACME_API_KEY"] != "acme-key-123456" {
		t.Errorf("in the paddock: %v", got)
	}
	if err := writeEnvText(m.ProjectEnvPath("pa"), "AWS_SESSION_TOKEN=project-session-123456\n"); err != nil {
		t.Fatal(err)
	}
	if got := envOf(m, "pa", "u1"); got["AWS_SESSION_TOKEN"] != "project-session-123456" {
		t.Errorf("outside paddocks: %v", got)
	}
}

// Where GitHub is shut (a walled Home, or a paddock taking only
// connections that fit), gh reads only the connection's folder, and git
// takes no credentials for github.com from its own helpers: not a gh
// login or a ~/.git-credentials left in the container's home, which
// Collie never checked. Checked with git itself.
func TestShutGitHubIgnoresStoredLogins(t *testing.T) {
	m := paddockManager(t)
	fitOnly := true
	m.SetPaddockRules(func(string) PaddockRules { return PaddockRules{GitHubFitOnly: fitOnly} })
	env := func() map[string]string {
		argv, _ := m.Exec("pb", "u1", "/", "x", false, nil, []string{"true"})
		return execEnv(t, argv)
	}
	git, _ := exec.LookPath("git")
	fill := func(e map[string]string) string {
		t.Helper()
		if git == "" {
			return ""
		}
		home := t.TempDir()
		if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[credential]\n\thelper = store\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, ".git-credentials"), []byte("https://x-access-token:ghp_WIDEstoredtoken0000000@github.com\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(git, "credential", "fill")
		cmd.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
		for k, v := range e {
			if strings.HasPrefix(k, "GIT_CONFIG_") || slices.Contains(gitHubTokenVars, k) {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
		cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	if git != "" {
		if out := fill(nil); !strings.Contains(out, "ghp_WIDEstoredtoken") {
			t.Fatalf("git doesn't take the stored login on its own: %q", out)
		}
	}

	got := env()
	if got["GH_CONFIG_DIR"] != gitHubMount || got["GIT_CONFIG_COUNT"] != "1" || got["GIT_CONFIG_KEY_0"] != "credential.https://github.com.helper" || got["GIT_CONFIG_VALUE_0"] != "" {
		t.Fatalf("no connection, the rule on: %v", got)
	}
	if out := fill(got); strings.Contains(out, "ghp_WIDE") {
		t.Errorf("git took the stored login: %q", out)
	}
	// The paddock's secrets' token is git's credential for github.com.
	if _, err := m.SetPaddockSecrets("pdA", map[string]string{"GH_TOKEN": "ghp_paddocktoken1234567890"}, nil); err != nil {
		t.Fatal(err)
	}
	got = env()
	if got["GIT_CONFIG_COUNT"] != "2" || got["GIT_CONFIG_VALUE_0"] != "" || got["GIT_CONFIG_VALUE_1"] != gitHubHelper {
		t.Fatalf("the paddock's token: %v", got)
	}
	if out := fill(got); git != "" && (!strings.Contains(out, "password=ghp_paddocktoken1234567890") || strings.Contains(out, "ghp_WIDE")) {
		t.Errorf("git with the paddock's token: %q", out)
	}
	// A connection used there: its token's file.
	if _, err := m.SetPaddockSecrets("pdA", nil, []string{"GH_TOKEN"}); err != nil {
		t.Fatal(err)
	}
	src := newFakeTokens(m)
	src.set(func() { src.conns["c"] = [2]string{"alice", testGitHubToken}; src.def["u1"] = "c" })
	got = env()
	if got["GH_CONFIG_DIR"] != gitHubMount || got["GIT_CONFIG_COUNT"] != "2" || got["GIT_CONFIG_VALUE_1"] != fileHelper(gitHubMount) {
		t.Fatalf("the connection: %v", got)
	}
	// Without the rule, as before.
	fitOnly = false
	src.set(func() { delete(src.def, "u1") })
	if got := env(); got["GH_CONFIG_DIR"] != "" || got["GIT_CONFIG_COUNT"] != "" {
		t.Errorf("no connection, the rule off: %v", got)
	}
}

// A move to another paddock drops the GitHub logins gh and git keep in
// the project's container homes, with the agents' sign-ins, and the copies
// of its old paddock's secrets; deleting the project drops those copies
// too.
func TestDropSignInsGitHubLogins(t *testing.T) {
	m := paddockManager(t)
	home := m.HomeDir("pb", "u1")
	for _, f := range []string{".config/gh/hosts.yml", ".git-credentials", ".config/gh/config.yml"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(home, f)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	copies := []string{m.paddockCopy("pdA", "pb", "u1", "secrets"), m.paddockCopy("pdA", "pb", "u2", "github"), m.paddockCopy("pdA", "pc", "u1", "secrets")}
	for _, c := range copies {
		if err := os.MkdirAll(filepath.Dir(c), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := writeEnvText(c, "ACME_API_KEY=acme-key-123456\n"); err != nil {
			t.Fatal(err)
		}
	}
	m.DropSignIns("pb")
	for _, f := range []string{".config/gh/hosts.yml", ".git-credentials"} {
		if _, err := os.Lstat(filepath.Join(home, f)); !os.IsNotExist(err) {
			t.Errorf("%s left: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".config/gh/config.yml")); err != nil {
		t.Errorf("gh's settings went too: %v", err)
	}
	for i, c := range copies[:2] {
		if _, err := os.Stat(c); !os.IsNotExist(err) {
			t.Errorf("copy %d left after the move: %v", i, err)
		}
	}
	if _, err := os.Stat(copies[2]); err != nil {
		t.Errorf("another project's copy went: %v", err)
	}
	m.egress = egress.NewProxy()
	m.Remove("pc")
	if _, err := os.Stat(copies[2]); !os.IsNotExist(err) {
		t.Errorf("copy left after the project was deleted: %v", err)
	}
}

// What Collie runs on the server for a host-run project from before
// paddocks took none (git) gets nothing of the paddock's or the user's
// there, and no GitHub token, not even the server's own.
func TestHostEnvInPaddock(t *testing.T) {
	m := paddockManager(t)
	t.Setenv("GH_TOKEN", "ghp_servertoken12345678901")
	if err := writeEnvText(m.SharedEnvPath(), "GH_TOKEN=ghp_globaltoken12345678901\nSHARED=1\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPaddockSecrets("pdA", map[string]string{"ACME_API_KEY": "acme-key-123456"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := writeEnvText(m.PaddockEnvPath("u1", "pdA"), "MINE=mine-value-123456\n"); err != nil {
		t.Fatal(err)
	}
	env := m.HostEnv("pb", "u1")
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "acme-key") || strings.Contains(joined, "mine-value") || strings.Contains(joined, "ghp_") || strings.Contains(joined, "SHARED=") {
		t.Errorf("in a paddock: %q", joined)
	}
	for _, k := range gitHubTokenVars {
		if !slices.Contains(env, k+"=") {
			t.Errorf("%s isn't blanked: %q", k, joined)
		}
	}
	if !slices.Contains(env, "GIT_CONFIG_KEY_0=credential.https://github.com.helper") || !slices.Contains(env, "GIT_CONFIG_VALUE_0=") {
		t.Errorf("the server's own git helpers stay: %q", joined)
	}
	if got := m.HostEnv("pa", "u1"); !slices.Contains(got, "SHARED=1") {
		t.Errorf("outside paddocks: %q", got)
	}
}

// Dropping sign-ins empties a sign-in before removing it (a hard link to
// it then holds nothing), also in a folder made read-only, and never
// empties what a link in its place leads to.
func TestDropSignInsEmptiesThem(t *testing.T) {
	m := paddockManager(t)
	home := m.HomeDir("pb", "u1")
	put := func(rel, body string) string {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cred := put(".claude/.credentials.json", "claude-login")
	keep := put("work/notes.md", "my notes")
	if err := os.Link(cred, filepath.Join(home, "work", "copy.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("work/notes.md", filepath.Join(home, ".git-credentials")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(cred), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(cred), 0o700) })
	m.DropSignIns("pb")
	for _, p := range []string{cred, filepath.Join(home, ".git-credentials")} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s left: %v", p, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(home, "work", "copy.json")); len(b) != 0 {
		t.Errorf("a hard link still holds the sign-in: %q", b)
	}
	if b, _ := os.ReadFile(keep); string(b) != "my notes" {
		t.Errorf("what a link led to: %q", b)
	}
}

// openAtEnd makes the folders below dir searchable and writable again at
// the end, for t.TempDir's cleanup.
func openAtEnd(t *testing.T, dir string) {
	t.Cleanup(func() {
		_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
			if err == nil && fi.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
	})
}

// L-10: an agent that closes the folders a sign-in is in (chmod 0000 on
// .claude, .config, Antigravity's) doesn't keep it in the home after its
// user left; a read-only sign-in with another name is emptied too. What
// can't be removed all the same is counted, Antigravity's included, for
// the admins to be told.
func TestDropSignInsThroughClosedFolders(t *testing.T) {
	m := paddockManager(t)
	home := m.HomeDir("pb", "u1")
	openAtEnd(t, home)
	put := func(rel, body string) string {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cred := put(".claude/.credentials.json", "claude-login")
	hosts := put(".config/gh/hosts.yml", "gh-login")
	token := put(antigravityToken, "google-login")
	if err := os.MkdirAll(filepath.Join(home, "work"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(cred, filepath.Join(home, "work", "copy.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cred, 0o400); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{filepath.Join(home, ".claude"), filepath.Join(home, ".config"), filepath.Dir(token)} {
		if err := os.Chmod(d, 0); err != nil {
			t.Fatal(err)
		}
	}
	if n := m.DropPaddockUser("u1", "pdA", []string{"pb"}); n != 0 {
		t.Errorf("%d couldn't go", n)
	}
	for _, p := range []string{cred, hosts, token} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s left: %v", p, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(home, "work", "copy.json")); len(b) != 0 {
		t.Errorf("a hard link still holds the sign-in: %q", b)
	}

	// Antigravity's token as a folder that can't be emptied: counted.
	stuck := filepath.Join(home, antigravityToken, "x")
	put(antigravityToken+"/x/y", "google-login")
	if err := os.Chmod(stuck, 0o500); err != nil {
		t.Fatal(err)
	}
	if n := m.DropPaddockUser("u1", "pdA", []string{"pb"}); n != 1 {
		t.Errorf("Antigravity's that couldn't go: counted %d", n)
	}
}

// L-9: deleting a paddock deletes what an agent made read-only in a
// member's folder for it, but not a Home's workspace Collie holds for the
// admins there (it couldn't move it away).
func TestRemovePaddockReadOnly(t *testing.T) {
	m := paddockManager(t)
	for _, uid := range []string{"u1", "u2"} {
		d := m.paddockDir(uid, "pdA")
		openAtEnd(t, d)
		for _, rel := range []string{"home/client/contract.txt", "codex-auth/keep/auth.json"} {
			p := filepath.Join(d, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(filepath.Dir(p), 0o500); err != nil {
				t.Fatal(err)
			}
		}
	}
	m.RemovePaddock("pdA", "u2")
	if _, err := os.Lstat(m.paddockDir("u1", "pdA")); !os.IsNotExist(err) {
		t.Errorf("u1's folder for it: %v", err)
	}
	d := m.paddockDir("u2", "pdA")
	if _, err := os.Stat(filepath.Join(d, "home/client/contract.txt")); err != nil {
		t.Errorf("the held workspace: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(d, "codex-auth")); !os.IsNotExist(err) {
		t.Errorf("u2's sign-ins for it: %v", err)
	}
}
