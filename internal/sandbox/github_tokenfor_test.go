package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

// What Collie itself reads on GitHub for a project's sessions, it reads
// with the token their agents use there: whichever that is, and none when
// they have none.
func TestGitHubTokenFor(t *testing.T) {
	m := newTestManager(t)
	m.SetPaddockOf(func(pid string) string {
		if pid == "pb" {
			return "pdA"
		}
		return ""
	})
	src := newFakeTokens(m)
	src.set(func() {
		src.conns["personal"] = [2]string{"alice", testGitHubToken}
		src.conns["corp"] = [2]string{"alice-corp", corpGitHubToken}
		src.def["u1"] = "personal"
		src.choice["u1/p2"] = "corp"
		src.choice["u1/p3"] = "none"
	})
	want := func(what, pid, token string) {
		t.Helper()
		if got := m.GitHubTokenFor(pid, "u1"); got != token {
			t.Errorf("%s: another token than expected in %s (%d bytes)", what, pid, len(got))
		}
	}
	write := func(path, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want("the default connection", "p1", testGitHubToken)
	want("the one chosen", "p2", corpGitHubToken)
	want("none chosen", "p3", "")
	want("a name that is no project's", "../p1", "")
	if got := m.GitHubTokenFor("p1", "u2"); got != "" {
		t.Error("u2 has no connection, and u1's isn't theirs")
	}
	// The global environment's is for those without a connection.
	write(m.SharedEnvPath(), "GH_TOKEN=github_pat_bot\n")
	want("a connection and a global token", "p1", testGitHubToken)
	want("only a global token", "p3", "github_pat_bot")
	want("a global token isn't for a paddock", "pb", testGitHubToken)
	src.set(func() { src.choice["u1/pb"] = "none" })
	want("a global token isn't for a paddock", "pb", "")
	src.set(func() { delete(src.choice, "u1/pb") })
	// The project's own secrets come before the connection.
	write(m.ProjectEnvPath("p1"), "GITHUB_TOKEN=github_pat_project\n")
	want("a project's token", "p1", "github_pat_project")
	write(m.ProjectEnvPath("p1"), "GH_TOKEN=\n")
	want("an empty one", "p1", testGitHubToken)

	// In a paddock its secrets' comes first; where only connections that
	// fit are taken, a project's own token doesn't count.
	write(m.ProjectEnvPath("pb"), "GH_TOKEN=github_pat_project\n")
	want("a project's token in a paddock", "pb", "github_pat_project")
	fitOnly := true
	m.SetPaddockRules(func(string) PaddockRules { return PaddockRules{GitHubFitOnly: fitOnly} })
	want("a project's token where only fitting connections are taken", "pb", testGitHubToken)
	if _, err := m.SetPaddockSecrets("pdA", map[string]string{"GH_TOKEN": "ghp_paddocktoken1234567890"}, nil); err != nil {
		t.Fatal(err)
	}
	want("the paddock's token", "pb", "ghp_paddocktoken1234567890")
	fitOnly = false
	want("the paddock's token", "pb", "ghp_paddocktoken1234567890")
	// A walled-off Home gets nothing at all.
	m.SetWalled(func(pid string) bool { return pid == "p2" })
	want("a walled-off project", "p2", "")
}
