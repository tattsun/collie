package sandbox

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/awssso"
)

func writeFor(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// What Settings says one's Claude agents run on is what they do: with a key
// of each sort in each of the env files or not, on each kind of account,
// inside a paddock and outside of it, ClaudeUsed names the place of the key
// that Claude Code takes from what its process gets.
func TestClaudeUsed(t *testing.T) {
	for _, pid := range []string{"p1", "pb"} { // (one in a paddock)
		for half := range 2 {
			t.Run(fmt.Sprint(pid, half), func(t *testing.T) {
				t.Parallel()
				testClaudeUsed(t, pid, half)
			})
		}
	}
}

func testClaudeUsed(t *testing.T, pid string, half int) {
	m := newTestManager(t)
	m.SetPaddockOf(func(pid string) string { return map[string]string{"pb": "pdA"}[pid] })
	save := func(in AccountInput) string {
		t.Helper()
		id, err := m.SaveAccount("u1", in)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	const key = "ANTHROPIC_API_KEY"
	accounts := []string{
		"",
		save(AccountInput{Name: "Personal", Kind: KindSubscription, Values: map[string]string{EnvOAuthToken: "from-account"}}),
		save(AccountInput{Name: "Work", Kind: KindAPIKey, Values: map[string]string{key: "from-account"}}),
		save(AccountInput{Name: "Keys", Kind: KindBedrock, Values: map[string]string{"AWS_ACCESS_KEY_ID": "from-account", "AWS_SECRET_ACCESS_KEY": "x"}}),
		save(AccountInput{Name: "Acme", Kind: KindBedrock, SSO: &awssso.Config{StartURL: "https://acme.awsapps.com/start", Region: "eu-west-1", AccountID: "123456789012", RoleName: "Bedrock"}}),
		save(AccountInput{Name: "Gateway", Kind: KindCustom, Raw: "ANTHROPIC_BASE_URL=https://llm.example.com\nANTHROPIC_AUTH_TOKEN=from-account"}),
	}
	// (Told apart by how they are written: the one that turns Bedrock on.)
	on := map[string]string{ClaudeFromServer: `"1"`, ClaudeFromMine: "true", ClaudeFromMyVariables: "TRUE", ClaudeFromProject: "True", ClaudeFromPaddock: "tRUE", ClaudeFromAccount: "1"}
	// Each file holds nothing, a key of some sort, or an empty one, which
	// takes away what comes before it.
	holds := func(from string, how int) string {
		return "KEY=1\n" + []string{
			"",
			key + "=from-" + from,
			"ANTHROPIC_AUTH_TOKEN='from-" + from + "'",
			EnvOAuthToken + "=from-" + from,
			EnvUseBedrock + "=" + on[from] + "\nAWS_ACCESS_KEY_ID=from-" + from + "\nAWS_SECRET_ACCESS_KEY=x",
			"AWS_BEARER_TOKEN_BEDROCK=from-" + from,
			key + "=\nANTHROPIC_AUTH_TOKEN=",
		}[how] + "\n"
	}
	settings := func(how int) string {
		return []string{"{}", `{"apiKeyHelper":"from-settings"}`, `{"env":{"ANTHROPIC_API_KEY":"from-settings"}}`}[how]
	}
	// What Claude Code takes from the environment and the settings of its
	// process, by the order in its documentation.
	takes := func(account string) string {
		env := map[string]string{}
		for _, f := range m.envFiles(pid, "u1") {
			for k, v := range readEnv(f) {
				env[k] = strings.Trim(v, `'`)
			}
		}
		b, err := os.ReadFile(filepath.Join(m.effectiveFor(pid, "u1"), "claude", "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			Helper string            `json:"apiKeyHelper"`
			Env    map[string]string `json:"env"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		for k, v := range s.Env {
			env[k] = v
		}
		order := []string{env["ANTHROPIC_AUTH_TOKEN"], env[key], s.Helper, env[EnvOAuthToken]}
		if flag := env[EnvUseBedrock]; flag != "" {
			role := ""
			if account == accounts[4] {
				role = "from-account"
			}
			order = []string{env["AWS_BEARER_TOKEN_BEDROCK"], role, env["AWS_ACCESS_KEY_ID"]}
			for from, v := range on {
				if v == flag {
					order = append(order, from) // (without keys)
				}
			}
		}
		for _, v := range order {
			if v != "" {
				return strings.TrimPrefix(v, "from-")
			}
		}
		return ""
	}
	const ways, slots = 7, 3
	seen := map[string]bool{}
	files := [slots][2]string{{m.SharedEnvPath(), ClaudeFromServer}, {m.UserEnvPath("u1"), ClaudeFromMine}, {m.ProjectEnvPath(pid), ClaudeFromProject}}
	if pid == "pb" {
		files = [slots][2]string{{m.UserEnvPath("u1"), ClaudeFromMine}, {m.PaddockEnvPath("u1", "pdA"), ClaudeFromMyVariables}, {m.PaddockSecretsPath("pdA"), ClaudeFromPaddock}}
	}
	for n := range 9 * len(accounts) {
		a, n := accounts[n%len(accounts)], n/len(accounts)
		writeFor(t, filepath.Join(m.SharedPath(), "claude", "settings.json"), settings(n%3))
		writeFor(t, filepath.Join(m.PersonalDir("u1"), "claude", "settings.json"), settings(n/3))
		if err := m.buildEffective("u1", m.effectiveFor(pid, "u1"), m.fenced(pid), m.paddock(pid)); err != nil {
			t.Fatal(err)
		}
		list, err := os.ReadFile(m.accountsPath("u1"))
		if err != nil {
			t.Fatal(err)
		}
		if a == "" { // none at all
			writeFor(t, m.accountsPath("u1"), "{}")
		} else if err := m.SetDefaultAccount("u1", a); err != nil {
			t.Fatal(err)
		}
		for i := range ways * ways * ways {
			if i%2 != half || n > 0 && i%13 != 0 {
				continue // (the settings with some of them)
			}
			var state []string
			for j, x := 0, i; j < slots; j, x = j+1, x/ways {
				writeFor(t, files[j][0], holds(files[j][1], x%ways))
				state = append(state, fmt.Sprint(files[j][1], "=", x%ways))
			}
			u, want := m.ClaudeUsed(pid, "", "u1"), takes(a)
			seen[u.From] = true
			if u != (ClaudeUse{From: want, Account: a}) {
				t.Fatalf("%s on account %d with %v, settings %d: said to be %+v, is %q", pid, slices.Index(accounts, a), state, n, u, want)
			}
		}
		if a == "" {
			writeFor(t, m.accountsPath("u1"), string(list))
		}
	}
	want := []string{ClaudeFromAccount, ClaudeFromMine, ClaudeFromSettings, files[0][1], files[1][1]}
	if pid == "p1" {
		want = append(want, ClaudeFromProject)
	}
	for _, from := range want {
		if !seen[from] {
			t.Errorf("no case came out as %q", from)
		}
	}
}

// Which account: the project's, its paddock's or the default; none once the
// one chosen there was deleted, whatever keys there are.
func TestClaudeUsedChoice(t *testing.T) {
	m := newTestManager(t)
	m.SetPaddockOf(func(pid string) string { return map[string]string{"pb": "pdA", "pc": "pdA"}[pid] })
	personal, acme, beta := accountsFor(t, m)
	check := func(what string, got, want ClaudeUse) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %+v, not %+v", what, got, want)
		}
	}
	on := func(a string) ClaudeUse { return ClaudeUse{From: ClaudeFromAccount, Account: a} }
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	do(m.SetPaddockAccount("u1", "pdA", acme))
	do(m.SetProjectAccount("u1", "pc", beta))
	do(m.SetProjectAccount("u1", "p2", beta))
	check("by default", m.ClaudeUsed("", "", "u1"), on(personal))
	check("a project with no choice", m.ClaudeUsed("p1", "", "u1"), on(personal))
	check("a project with one", m.ClaudeUsed("p2", "", "u1"), on(beta))
	check("the paddock's", m.ClaudeUsed("", "pdA", "u1"), on(acme))
	check("a project there", m.ClaudeUsed("pb", "", "u1"), on(acme))
	check("a project there with a choice of its own", m.ClaudeUsed("pc", "", "u1"), on(beta))
	check("somebody else", m.ClaudeUsed("p2", "", "u2"), ClaudeUse{})
	do(m.DeleteAccount("u1", acme))
	writeFor(t, m.UserEnvPath("u1"), "ANTHROPIC_API_KEY=x\n")
	check("deleted, the paddock's", m.ClaudeUsed("", "pdA", "u1"), ClaudeUse{Lost: true})
	check("deleted, a project there", m.ClaudeUsed("pb", "", "u1"), ClaudeUse{Lost: true})
	for _, pid := range []string{"p1", "p2", "pb", "pc"} {
		if u := m.ClaudeUsed(pid, "", "u1"); u.Lost != m.AccountLost(pid, "u1") {
			t.Errorf("%s: %+v, though AccountLost says %v", pid, u, !u.Lost)
		}
	}
	check("a key over an account", m.ClaudeUsed("p1", "", "u1"), ClaudeUse{From: ClaudeFromMine, Account: personal})

	// Without any: a login in the project's container, or the server user's.
	writeFor(t, filepath.Join(m.HomeDir("p1", "u2"), ".claude", ".credentials.json"), `{"claudeAiOauth":{}}`)
	check("a login in the container", m.ClaudeUsed("p1", "", "u2"), ClaudeUse{From: ClaudeFromLogin})
	check("not for another project", m.ClaudeUsed("p2", "", "u2"), ClaudeUse{})
	for _, k := range claudeAuthVars {
		t.Setenv(k, "")
	}
	check("on the server itself", m.ClaudeUsedOnHost("p1", "u2"), ClaudeUse{From: ClaudeFromHost})
	_ = os.Remove(m.UserEnvPath("u1"))
	check("on the server itself, with an account", m.ClaudeUsedOnHost("p1", "u1"), on(personal))
	t.Setenv("ANTHROPIC_API_KEY", "x")
	check("on the server itself, started with a key", m.ClaudeUsedOnHost("p1", "u1"), ClaudeUse{From: ClaudeFromHost, Account: personal})
	check("started with a key, in a container", m.ClaudeUsed("p1", "", "u1"), on(personal))
}

// Looking at it makes none of the copies that processes get.
func TestClaudeUsedOnlyReads(t *testing.T) {
	m := newTestManager(t)
	m.SetPaddockOf(func(string) string { return "pdA" })
	_, _, beta := accountsFor(t, m)
	if err := m.SetDefaultAccount("u1", beta); err != nil {
		t.Fatal(err)
	}
	writeFor(t, m.UserEnvPath("u1"), "ANTHROPIC_API_KEY=1\nGH_TOKEN=ghp_mine\n")
	writeFor(t, m.ProjectEnvPath("pb"), "LD_PRELOAD=x\nKEY=1\n")
	writeFor(t, m.PaddockSecretsPath("pdA"), "LD_PRELOAD=x\nKEY=1\n")
	list := func() (out []string) {
		_ = filepath.WalkDir(m.cfg.DataDir, func(p string, _ os.DirEntry, _ error) error {
			out = append(out, p)
			return nil
		})
		return out
	}
	before := list()
	m.ClaudeUsed("pb", "", "u1")
	m.ClaudeUsed("", "pdA", "u1")
	m.ClaudeUsed("", "", "u1")
	m.ClaudeUsedOnHost("p1", "u1")
	if after := list(); len(after) != len(before) {
		t.Errorf("it made files:\n%s\n→\n%s", strings.Join(before, "\n"), strings.Join(after, "\n"))
	}
}
