package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Where Settings says a GitHub token comes from is where it does: with one
// in each of the env files or not, in every combination, inside a paddock
// and outside of it, GitHubVar names the file whose token GitHubTokenFor
// takes.
func TestGitHubVar(t *testing.T) {
	m := newTestManager(t)
	m.SetPaddockOf(func(pid string) string {
		if pid == "pb" {
			return "pdA"
		}
		return ""
	})
	fitOnly := false
	m.SetPaddockRules(func(string) PaddockRules { return PaddockRules{GitHubFitOnly: fitOnly} })
	src := newFakeTokens(m)
	src.set(func() { src.conns["personal"] = [2]string{"alice", testGitHubToken} })
	acct, err := m.SaveAccount("u1", AccountInput{Name: "Proxy", Kind: KindCustom, Raw: "ANTHROPIC_BASE_URL=https://proxy.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		GitHubVarServer: m.SharedEnvPath(), GitHubVarMine: m.UserEnvPath("u1"), GitHubVarAccount: m.AccountEnvPath("u1", acct),
		GitHubVarPaddock: m.PaddockSecretsPath("pdA"), GitHubVarMyVariables: m.PaddockEnvPath("u1", "pdA"),
	}
	write := func(path, s string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Each holds nothing, one of the two variables, both, or an empty one,
	// which takes away what comes before it.
	holds := func(from string, how int) string {
		a, b := "GH_TOKEN=ghp_a_"+from+"\n", "GITHUB_TOKEN=ghp_b_"+from+"\n"
		return []string{"KEY=1\n", a, b, "GH_TOKEN=\n" + b, "GH_TOKEN=\n"}[how]
	}
	const ways, slots = 5, 4
	seen := map[string]int{}
	for _, c := range []struct {
		pid   string
		fit   []bool
		slots [slots][]string
	}{
		{"p1", []bool{false}, [slots][]string{{GitHubVarServer}, {GitHubVarMine}, {GitHubVarProject}, {GitHubVarAccount}}},
		// (What is for all of my projects doesn't reach into a paddock.)
		{"pb", []bool{false, true}, [slots][]string{{GitHubVarPaddock}, {GitHubVarMyVariables}, {GitHubVarProject}, {GitHubVarServer, GitHubVarMine, GitHubVarAccount}}},
	} {
		files[GitHubVarProject] = m.ProjectEnvPath(c.pid)
		for i := range ways * ways * ways * ways {
			var state []string
			for j, x := 0, i; j < slots; j, x = j+1, x/ways {
				for _, from := range c.slots[j] {
					write(files[from], holds(from, x%ways))
				}
				state = append(state, fmt.Sprint(c.slots[j], "=", x%ways))
			}
			for _, fitOnly = range c.fit {
				for _, conn := range []string{"", "personal"} {
					src.set(func() { src.def["u1"] = conn })
					own, server := m.GitHubVar(c.pid, "", "u1")
					got := own
					if got == "" && conn != "" {
						got = "connection"
					} else if got == "" {
						got = server
					}
					seen[got]++
					want := ""
					switch tok := m.GitHubTokenFor(c.pid, "u1"); {
					case tok == testGitHubToken:
						want = "connection"
					case tok != "":
						want = strings.TrimPrefix(strings.TrimPrefix(tok, "ghp_a_"), "ghp_b_")
					}
					if got != want {
						t.Fatalf("%s (fit only: %v, connection %q) with %v: said to be %q, is %q", c.pid, fitOnly, conn, state, got, want)
					}
				}
			}
		}
	}
	for _, from := range []string{"", "connection", GitHubVarServer, GitHubVarMine, GitHubVarPaddock, GitHubVarMyVariables, GitHubVarProject, GitHubVarAccount} {
		if seen[from] == 0 {
			t.Errorf("no case came out as %q", from)
		}
	}

	// For projects with nothing of their own.
	delete(files, GitHubVarProject)
	for from, path := range files {
		write(path, holds(from, 1))
	}
	for _, pid := range []string{"p1", "pb"} {
		_ = os.Remove(m.ProjectEnvPath(pid))
	}
	fitOnly = false
	for _, c := range [][2]string{{"p1", ""}, {"pb", "pdA"}} {
		own, _ := m.GitHubVar(c[0], "", "u1")
		if every, _ := m.GitHubVar("", c[1], "u1"); every != own || own == "" {
			t.Errorf("any project in paddock %q: %q, and one with nothing of its own %q", c[1], every, own)
		}
	}
	write(m.PaddockSecretsPath("pdA"), "KEY=1\n")
	fitOnly = true
	if own, server := m.GitHubVar("", "pdA", "u1"); own != "" || server != "" {
		t.Errorf("where only connections that fit are taken: %q %q", own, server)
	}
	// A walled-off Home takes none of them.
	m.SetWalled(func(pid string) bool { return pid == "p1" })
	if own, server := m.GitHubVar("p1", "", "u1"); own != "" || server != "" {
		t.Errorf("in a walled-off Home: %q %q", own, server)
	}
}

// Looking at it makes none of the copies that processes get.
func TestGitHubVarOnlyReads(t *testing.T) {
	m := newTestManager(t)
	m.SetPaddockOf(func(string) string { return "pdA" })
	for p, s := range map[string]string{m.UserEnvPath("u1"): "ANTHROPIC_API_KEY=1\nGH_TOKEN=ghp_mine\n", m.ProjectEnvPath("pb"): "LD_PRELOAD=x\nKEY=1\n", m.PaddockSecretsPath("pdA"): "LD_PRELOAD=x\nKEY=1\n"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list := func() (out []string) {
		_ = filepath.WalkDir(m.cfg.DataDir, func(p string, _ os.DirEntry, _ error) error {
			out = append(out, p)
			return nil
		})
		return out
	}
	before := list()
	m.GitHubVar("pb", "", "u1")
	m.GitHubVar("", "pdA", "u1")
	m.GitHubVar("", "", "u1")
	if after := list(); len(after) != len(before) {
		t.Errorf("it made files:\n%s\n→\n%s", strings.Join(before, "\n"), strings.Join(after, "\n"))
	}
}
