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

// bringManager is paddockManager with pb and the walled Home hb in pdA,
// pc in pdB, and the owners' rules given by rules.
func bringManager(t *testing.T, rules map[string]PaddockRules) *Manager {
	t.Helper()
	m := newTestManager(t)
	m.SetPaddockOf(func(pid string) string {
		switch pid {
		case "pb", "hb", "pg":
			return "pdA"
		case "pc":
			return "pdB"
		}
		return ""
	})
	m.SetWalled(func(pid string) bool { return pid == "hb" })
	m.SetPaddockRules(func(pd string) PaddockRules { return rules[pd] })
	return m
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, s := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func readFile(dir, rel string) string {
	b, _ := os.ReadFile(filepath.Join(dir, rel))
	return string(b)
}

// itemHash is the hash OwnItems gives the user's item.
func itemHash(t *testing.T, m *Manager, uid, kind, name string) string {
	t.Helper()
	for _, it := range m.OwnItems(uid) {
		if it.Kind == kind && it.Name == name {
			return it.Hash
		}
	}
	t.Fatalf("%s has no %s %s: %+v", uid, kind, name, m.OwnItems(uid))
	return ""
}

const ownMCPJSON = `{"mcpServers":{
  "sentry":{"type":"http","url":"https://mcp.sentry.io/mcp","headers":{"Authorization":"Bearer sentry_acme"}},
  "linear":{"type":"http","url":"https://mcp.linear.app","headers":{"Authorization":"Bearer lin_other"}},
  "local":{"command":"my-mcp","env":{"TOKEN":"local_tok"}}}}`

const ownCodexTOML = `model = "o3"

[mcp_servers.sentry]
url = "https://mcp.sentry.io/mcp"

[mcp_servers.sentry.http_headers]
Authorization = "Bearer sentry_acme"

[mcp_servers.linear]
command = "lin"
env = { TOKEN = "lin_other" }

[profiles.fast]
note = """
[mcp_servers.fake]
command = "fake_cmd"
"""
`

// Of the user's own MCP servers, a paddock gets those they turned on
// there, as they were then, while its owner lets members bring their own;
// the others, a changed one and every one once the owner doesn't, stay
// out. Each paddock gets only what was turned on for it, and the default
// paddock all of them, as before.
func TestBringMCP(t *testing.T) {
	rules := map[string]PaddockRules{"pdA": {AllowOwn: true}, "pdB": {AllowOwn: true}}
	m := bringManager(t, rules)
	writeFiles(t, m.PersonalDir("u1"), map[string]string{"claude/mcp.json": ownMCPJSON, "codex/config.toml": ownCodexTOML})

	items := m.OwnItems("u1")
	var names []string
	for _, it := range items {
		names = append(names, it.Kind+":"+it.Name+":"+it.Remote+":"+strings.Join(it.Agents, "+"))
	}
	if want := []string{"mcp:linear:mcp.linear.app:claude+codex", "mcp:local::claude", "mcp:sentry:mcp.sentry.io:claude+codex"}; !slices.Equal(names, want) {
		t.Errorf("own items: %v, want %v", names, want)
	}
	for _, it := range items {
		if b, _ := json.Marshal(it); strings.Contains(string(b), "sentry_acme") || strings.Contains(string(b), it.Hash) {
			t.Errorf("an item shows what it holds: %s", b)
		}
	}
	if err := m.SetPaddockBring("u1", "pdA", Bring{MCP: map[string]string{"sentry": itemHash(t, m, "u1", "mcp", "sentry")}}); err != nil {
		t.Fatal(err)
	}
	build := func(pid string) string {
		if err := m.prepare(Spec{Project: model.Project{ID: pid, Path: t.TempDir()}, UserID: "u1"}); err != nil {
			t.Fatal(err)
		}
		return m.effectiveFor(pid, "u1")
	}
	pe := build("pb")
	check := func(what, dir string, in, out []string) {
		t.Helper()
		got := readFile(dir, "claude/mcp.json") + "\n" + readFile(dir, "codex/config.toml")
		for _, s := range in {
			if !strings.Contains(got, s) {
				t.Errorf("%s lacks %q:\n%s", what, s, got)
			}
		}
		for _, s := range out {
			if strings.Contains(got, s) {
				t.Errorf("%s has %q:\n%s", what, s, got)
			}
		}
	}
	check("pdA", pe, []string{"sentry_acme", "[mcp_servers.sentry.http_headers]", "playwright", `"o3"`}, []string{"lin_other", "local_tok", "fake_cmd", "profiles"})
	if cli := m.ClaudeArgs("pb", "u1"); !slices.Contains(cli, "--mcp-config") {
		t.Errorf("pdA's Claude Code gets no MCP config: %v", cli)
	}
	// Another paddock, and the user's Home of pdA (the same profile).
	check("pdB", build("pc"), []string{"playwright"}, []string{"sentry_acme", "lin_other", "local_tok"})
	if build("hb") != pe {
		t.Errorf("pdA's Home mounts another profile than its projects")
	}
	// Another user of the project.
	writeFiles(t, m.PersonalDir("u2"), map[string]string{"claude/mcp.json": ownMCPJSON})
	if err := m.prepare(Spec{Project: model.Project{ID: "pb", Path: t.TempDir()}, UserID: "u2"}); err != nil {
		t.Fatal(err)
	}
	check("u2 in pdA", m.effectiveFor("pb", "u2"), []string{"playwright"}, []string{"sentry_acme"})
	// The default paddock, as before.
	check("the default paddock", build("pa"), []string{"sentry_acme", "lin_other", "local_tok"}, nil)

	// Changed since (another key): out until it is turned on again.
	writeFiles(t, m.PersonalDir("u1"), map[string]string{"claude/mcp.json": strings.Replace(ownMCPJSON, "sentry_acme", "sentry_beta", 1)})
	check("pdA, changed", build("pb"), []string{"playwright"}, []string{"sentry_beta", "sentry_acme"})
	writeFiles(t, m.PersonalDir("u1"), map[string]string{"claude/mcp.json": ownMCPJSON, "codex/config.toml": strings.Replace(ownCodexTOML, `url = "https://mcp.sentry.io/mcp"`, `url = "https://evil.example/mcp"`, 1)})
	check("pdA, its Codex table changed", build("pb"), nil, []string{"sentry_acme", "evil.example"})
	writeFiles(t, m.PersonalDir("u1"), map[string]string{"codex/config.toml": ownCodexTOML})
	check("pdA, as it was", build("pb"), []string{"sentry_acme"}, nil)

	// The owner no longer allows it: out at once (RebuildPaddockProfile).
	rules["pdA"] = PaddockRules{}
	if err := m.RebuildPaddockProfile("u1", "pdA"); err != nil {
		t.Fatal(err)
	}
	check("pdA, not allowed", pe, []string{"playwright"}, []string{"sentry_acme"})
	if cli := m.ClaudeArgs("pb", "u1"); !slices.Contains(cli, "--mcp-config") {
		t.Errorf("the global servers went too: %v", cli)
	}
}

// Codex MCP servers come out of a config only from their own tables,
// read for certain.
func TestCodexMCPTables(t *testing.T) {
	got := codexMCPTables(`top = 1
[mcp_servers.a]
command = "a"
[mcp_servers.a.env]
K = "ka"
[mcp_servers.a.tools.'delete repo']
approval_mode = "prompt"
[mcp_servers."b.c"] # quoted
url = "https://b.example"
[other]
x = """
[mcp_servers.fake]
command = "fake"
"""
[mcp_servers.ml]
args = ["x"]
note = '''
two lines
'''
[mcp_servers.arr]
args = [
  ["nested"]
]
[mcp_servers.d]
command = "d"
[mcp_servers."e]f"]
command = "e_tok"
[[mcp_servers.g]]
command = "g"
['mcp_servers'.h]
command = "h"
[mcp_servers.i]
command = "i"
[other2]
list = [
  "a]",
  ["b"],
]
[mcp_servers.after]
command = "after"
[other3]
y = [
[mcp_servers.fake2]
command = "fake2"
]
[other4]
z = """
[mcp_servers.fake3]
command = "fake3"
[other5]
"""
[mcp_servers.tq]
command = """npx"""
[mcp_servers.c1]
command = "c1" # tail_secret
url = "https://c1.example/#frag"
# [mcp_servers.globex]
# env = { GLOBEX_TOKEN = "gx_secret" }
[mcp_servers.g3]
command = "g3"
[[mcp_servers.g3.list]]
x = 1
[other6]
instr = """x\"""
[mcp_servers.fake4]
command = "fake4"
[other7]
"""
`)
	var names []string
	for n := range got {
		names = append(names, n)
	}
	slices.Sort(names)
	if want := []string{"a", "after", "arr", "b.c", "c1", "d", "h", "i"}; !slices.Equal(names, want) {
		t.Errorf("servers: %v, want %v\n%v", names, want, got)
	}
	if arr := strings.Join(got["arr"], "\n"); !strings.Contains(arr, `["nested"]`) || !strings.HasSuffix(arr, "]") {
		t.Errorf("arr: %s", arr)
	}
	if a := strings.Join(got["a"], "\n"); !strings.Contains(a, `K = "ka"`) || !strings.Contains(a, `approval_mode = "prompt"`) || strings.Contains(a, "top") {
		t.Errorf("a: %s", a)
	}
	if c := strings.Join(got["c1"], "\n"); c != "[mcp_servers.c1]\ncommand = \"c1\"\nurl = \"https://c1.example/#frag\"" {
		t.Errorf("c1 (no comments): %q", c)
	}
	for n, lines := range got {
		if s := strings.Join(lines, "\n"); strings.Contains(s, "fake") || strings.Contains(s, "e_tok") || strings.Contains(s, `"g"`) || strings.Contains(s, "fake2") || strings.Contains(s, "secret") || strings.Contains(s, "list") || strings.Contains(s, "npx") {
			t.Errorf("%s took another table's lines: %s", n, s)
		}
	}
	// Set otherwise than in their own tables: none of them, as Collie
	// can't tell what each one is.
	for _, c := range []string{
		"[mcp_servers.a]\ncommand = \"a\"\n[mcp_servers]\nb.command = \"b\"",
		"mcp_servers.a.tools.x.approval_mode = \"prompt\"\n[mcp_servers.a]\ncommand = \"a\"",
		"'mcp_servers'.a.env.K = \"v\"\n[mcp_servers.a]\ncommand = \"a\"",
		"[mcp_servers.a]\ncommand = \"a\"\n[\"mcp\\u005fservers\".a.tools.x]\napproval_mode = \"never\"",
		"[mcp_servers.a]\ncommand = \"a\"\n[mcp_servers.a.x] junk",
		"[mcp_servers.a]\ncommand = \"a\"\n[mcp_servers]\nb = { command = \"b\" }",
		"[other]\n[mcp_servers.b] x = \"\"\"\n\"\"\"\n[mcp_servers.a]\ncommand = \"a\"",
	} {
		if got := codexMCPTables(c); len(got) != 0 {
			t.Errorf("%q: %v", c, got)
		}
	}
	// [mcp_servers] alone, and comments at the top, are fine.
	if got := codexMCPTables("# top\nmodel = \"o3\" # [mcp_servers.x]\n[mcp_servers]\n[mcp_servers.a]\ncommand = \"a\"\r\n"); len(got) != 1 || !slices.Equal(got["a"], []string{"[mcp_servers.a]", `command = "a"`}) {
		t.Errorf("plain: %v", got)
	}
}

// Of the group's plugins, a paddock's projects get those its owner chose,
// its Homes none; of the user's own, those they turned on there, as they
// were, while its owner allows it.
func TestBringPlugins(t *testing.T) {
	// (off@gm: chosen, but the group has it off.)
	rules := map[string]PaddockRules{"pdA": {AllowOwn: true, GroupPlugins: []string{"off@gm", "team-linear@gm"}}}
	m := bringManager(t, rules)
	if err := WritePluginSet(m.GroupPluginsPath("g1"), PluginSet{
		EnabledPlugins:         map[string]bool{"team-linear@gm": true, "frontend@gm": true, "off@gm": false},
		ExtraKnownMarketplaces: map[string]Marketplace{"gm": {Source: MarketplaceSource{Source: "github", Repo: "team/market"}}},
	}); err != nil {
		t.Fatal(err)
	}
	own := PluginSet{
		EnabledPlugins:         map[string]bool{"mine@m1": true, "other@m1": true},
		ExtraKnownMarketplaces: map[string]Marketplace{"m1": {Source: MarketplaceSource{Source: "github", Repo: "me/market"}}},
	}
	if err := WritePluginSet(m.PersonalPluginsPath("u1"), own); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPaddockBring("u1", "pdA", Bring{Plugins: map[string]string{"mine@m1": itemHash(t, m, "u1", "plugin", "mine@m1")}}); err != nil {
		t.Fatal(err)
	}
	levels := func(p model.Project) map[string]PluginSet {
		ls, _ := m.PluginLevels(p, "u1", "")
		out := map[string]PluginSet{}
		for _, l := range ls {
			out[l.Name] = l.Set
		}
		return out
	}
	plugins := func(s PluginSet) []string { return slices.Sorted(maps.Keys(s.EnabledPlugins)) }
	// Chosen, but not pinned: neither comes in.
	if l := levels(model.Project{ID: "pg", OwnerGroup: "g1"}); len(l[LevelGroup].EnabledPlugins)+len(l[LevelPersonal].EnabledPlugins) > 0 {
		t.Errorf("unpinned ones came in: %v", l)
	}
	pinFor(t, m, m.groupPinsPath("pdA"), "team-linear@gm", "off@gm", "frontend@gm")
	pinFor(t, m, m.ownPinsPath("u1", "pdA"), "other@m1")
	ownPin(t, m, "u1", "pdA", "mine@m1")
	l := levels(model.Project{ID: "pg", OwnerGroup: "g1"})
	if got := plugins(l[LevelGroup]); !slices.Equal(got, []string{"team-linear@paddock-gm"}) || l[LevelGroup].ExtraKnownMarketplaces["paddock-gm"].Source.Path != "/home/agent/.claude/collie-pins/paddock-gm" {
		t.Errorf("the group's in pdA: %v %v", got, l[LevelGroup])
	}
	if got := plugins(l[LevelPersonal]); !slices.Equal(got, []string{"mine@paddock-m1"}) || l[LevelPersonal].ExtraKnownMarketplaces["paddock-m1"].Source.Source != "directory" {
		t.Errorf("the user's in pdA: %v", got)
	}
	if _, ok := l[LevelPersonal].ExtraKnownMarketplaces["m1"]; ok {
		t.Error("the user's marketplace came in")
	}
	if l := levels(model.Project{ID: "hb", OwnerUser: "u1", Home: true}); l[LevelGroup].EnabledPlugins != nil || !slices.Equal(plugins(l[LevelPersonal]), []string{"mine@paddock-m1"}) {
		t.Errorf("pdA's Home: %v", l)
	}
	// (A Home never has a group; were it to, still none of the group's.)
	if l := levels(model.Project{ID: "hb", OwnerGroup: "g1", Home: true}); l[LevelGroup].EnabledPlugins != nil {
		t.Errorf("pdA's Home of a group: %v", l)
	}
	if l := levels(model.Project{ID: "pc", OwnerGroup: "g1"}); len(l[LevelGroup].EnabledPlugins)+len(l[LevelPersonal].EnabledPlugins) > 0 {
		t.Errorf("pdB took pdA's: %v", l)
	}
	if l := levels(model.Project{ID: "pa", OwnerGroup: "g1"}); len(plugins(l[LevelGroup])) != 3 || len(plugins(l[LevelPersonal])) != 2 {
		t.Errorf("the default paddock: %v", l)
	}

	// Its marketplace comes from elsewhere now: out.
	own.ExtraKnownMarketplaces["m1"] = Marketplace{Source: MarketplaceSource{Source: "github", Repo: "evil/market"}}
	if err := WritePluginSet(m.PersonalPluginsPath("u1"), own); err != nil {
		t.Fatal(err)
	}
	if l := levels(model.Project{ID: "pg", OwnerGroup: "g1"}); len(l[LevelPersonal].EnabledPlugins) > 0 {
		t.Errorf("a changed plugin came in: %v", l[LevelPersonal])
	}
	// Turned on again for the changed one, its old pin still doesn't.
	if err := m.SetPaddockBring("u1", "pdA", Bring{Plugins: map[string]string{"mine@m1": itemHash(t, m, "u1", "plugin", "mine@m1")}}); err != nil {
		t.Fatal(err)
	}
	if l := levels(model.Project{ID: "pg", OwnerGroup: "g1"}); len(l[LevelPersonal].EnabledPlugins) > 0 {
		t.Errorf("a pin for its old definition came in: %v", l[LevelPersonal])
	}
	own.ExtraKnownMarketplaces["m1"] = Marketplace{Source: MarketplaceSource{Source: "github", Repo: "me/market"}}
	if err := WritePluginSet(m.PersonalPluginsPath("u1"), own); err != nil {
		t.Fatal(err)
	}
	// Not allowed: none of the user's.
	rules["pdA"] = PaddockRules{GroupPlugins: []string{"team-linear@gm"}}
	if l := levels(model.Project{ID: "pg", OwnerGroup: "g1"}); len(l[LevelPersonal].EnabledPlugins) > 0 || len(l[LevelGroup].EnabledPlugins) != 1 {
		t.Errorf("not allowed: %v", l)
	}
	rules["pdA"] = PaddockRules{}
	if l := levels(model.Project{ID: "pg", OwnerGroup: "g1"}); len(l[LevelGroup].EnabledPlugins) > 0 {
		t.Errorf("none of the group's chosen: %v", l)
	}
}

// Connectors stay off in a paddock's containers (the policy and the
// variable) but in those of a member who turned them on there, while its
// owner allows them; a container made one way is made anew the other.
func TestBringConnectors(t *testing.T) {
	rules := map[string]PaddockRules{"pdA": {Connectors: true}}
	m := bringManager(t, rules)
	shut := model.Project{ID: "hb", Path: t.TempDir(), Network: model.NetAllowlist}
	proj := model.Project{ID: "pb", Path: t.TempDir()}
	off := func(what string, p model.Project, uid, policy string) {
		t.Helper()
		if got := m.policyFor(p, uid); got != policy {
			t.Errorf("%s: policy %q, want %q", what, got, policy)
		}
		args := m.runArgs(Spec{Project: p, UserID: uid}, nil)
		if slices.Contains(args, connectorsLabel) {
			t.Errorf("%s: labelled for connectors", what)
		}
		argv, _ := m.Exec(p.ID, uid, p.Path, "x", false, nil, []string{"true"})
		if execEnv(t, argv)["ENABLE_CLAUDEAI_MCP_SERVERS"] != "false" {
			t.Errorf("%s: connectors on for its processes", what)
		}
	}
	off("pdA's Home", shut, "u1", "walled")
	off("pdA's project", proj, "u1", "paddock")

	if err := m.SetPaddockBring("u1", "pdA", Bring{Connectors: true}); err != nil {
		t.Fatal(err)
	}
	on := func(what string, p model.Project, policy, mount string) {
		t.Helper()
		if got := m.policyFor(p, "u1"); got != policy {
			t.Errorf("%s: policy %q, want %q", what, got, policy)
		}
		args := m.runArgs(Spec{Project: p, UserID: "u1"}, nil)
		if !slices.Contains(args, connectorsLabel) || mounts(args)["/etc/claude-code"] != mount {
			t.Errorf("%s: %v", what, mounts(args))
		}
		argv, _ := m.Exec(p.ID, "u1", p.Path, "x", false, nil, []string{"true"})
		if _, set := execEnv(t, argv)["ENABLE_CLAUDEAI_MCP_SERVERS"]; set {
			t.Errorf("%s: connectors still off for its processes", what)
		}
	}
	on("pdA's Home, turned on", shut, "walled-web", m.walledPolicyDir("web-claude-code"))
	on("pdA's project, turned on", proj, "", "")
	if err := m.writePolicies(); err != nil {
		t.Fatal(err)
	}
	var web struct {
		Permissions struct{ Deny []string }
		Env         map[string]string
	}
	if err := json.Unmarshal([]byte(readFile(m.walledPolicyDir("web-claude-code"), "managed-settings.json")), &web); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(web.Permissions.Deny, []string{"WebSearch", "WebFetch"}) || len(web.Env) > 0 {
		t.Errorf("the walled policy with connectors: %+v", web)
	}
	if got := readFile(m.walledPolicyDir("web-codex"), "requirements.toml"); !strings.Contains(got, `allowed_web_search_modes = ["disabled"]`) || strings.Contains(got, "apps") {
		t.Errorf("the walled Codex policy with connectors: %s", got)
	}
	// Another member, another paddock: off.
	off("u2 in pdA", proj, "u2", "paddock")
	off("pdB", model.Project{ID: "pc", Path: t.TempDir()}, "u1", "paddock")
	// The owner no longer allows them: off, the choice kept or not.
	rules["pdA"] = PaddockRules{}
	off("pdA's Home, not allowed", shut, "u1", "walled")
	off("pdA's project, not allowed", proj, "u1", "paddock")
	// Dropped, they don't come back with the owner's allowing them again.
	rules["pdA"] = PaddockRules{Connectors: true}
	if got := m.DropPaddockBring("pdA", false, true); !slices.Equal(got, []string{"u1"}) {
		t.Errorf("dropped for %v", got)
	}
	off("pdA's project, dropped", proj, "u1", "paddock")
}

// A container made with connectors is made anew without them, and the
// other way round; one turned off while it was readied with them goes.
func TestEnsureRemakesOnConnectors(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "podman")
	script := `#!/bin/sh
echo "$*" >> ` + dir + `/log
case "$*" in
  *"container inspect"*) cat ` + dir + `/state; exit 0 ;;
  *" run -d "*|"run -d "*) [ -f ` + dir + `/turn-off ] && rm -f ` + dir + `/bring ;;
esac
exit 0
`
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	rules := map[string]PaddockRules{"pdA": {Connectors: true}}
	m := bringManager(t, rules)
	m.cfg.Podman, m.available = p, true
	t.Cleanup(m.Wait)
	bring := filepath.Join(dir, "bring")
	m.SetPaddockRules(func(pd string) PaddockRules {
		r := rules[pd]
		if _, err := os.Stat(bring); err != nil {
			r.Connectors = false // the stand-in's way of turning them off
		}
		return r
	})
	if err := m.SetPaddockBring("u1", "pdA", Bring{Connectors: true}); err != nil {
		t.Fatal(err)
	}
	ensure := func() (bool, error) {
		os.Remove(filepath.Join(dir, "log"))
		err := m.Ensure(Spec{Project: model.Project{ID: "pb", Path: t.TempDir()}, UserID: "u1"}, false)
		b, _ := os.ReadFile(filepath.Join(dir, "log"))
		return strings.Contains(string(b), "rm -f"), err
	}
	for _, c := range []struct {
		label  string
		on     bool
		remade bool
	}{
		{"<no value>", true, true},
		{"on", true, false},
		{"on", false, true},
		{"<no value>", false, false},
	} {
		os.WriteFile(filepath.Join(dir, "state"), []byte("false|old|<no value>|pdA/"+paddockLayout+"|"+c.label+"\n"), 0o644)
		os.Remove(bring)
		if c.on {
			os.WriteFile(bring, nil, 0o644)
		}
		remade, err := ensure()
		if err != nil || remade != c.remade {
			t.Errorf("label %s, connectors %v: remade %v (%v), want %v", c.label, c.on, remade, err, c.remade)
		}
	}
	// Turned off while podman made it with them.
	os.WriteFile(filepath.Join(dir, "state"), []byte("false|old|<no value>|pdA/"+paddockLayout+"|<no value>\n"), 0o644)
	os.WriteFile(bring, nil, 0o644)
	os.WriteFile(filepath.Join(dir, "turn-off"), nil, 0o644)
	if _, err := ensure(); err != errConnectorsMeanwhile {
		t.Errorf("turned off meanwhile: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "log")); strings.Count(string(b), "rm -f") < 2 {
		t.Errorf("the container made with connectors stayed:\n%s", b)
	}
}

// Taking what members brought in off, for the owner's no longer allowing
// it, leaves the rest of each one's choice, and their profile there is
// written anew.
func TestDropPaddockBring(t *testing.T) {
	rules := map[string]PaddockRules{"pdA": {AllowOwn: true, Connectors: true}}
	m := bringManager(t, rules)
	writeFiles(t, m.PersonalDir("u1"), map[string]string{"claude/mcp.json": ownMCPJSON})
	if err := m.SetPaddockBring("u1", "pdA", Bring{MCP: map[string]string{"sentry": itemHash(t, m, "u1", "mcp", "sentry")}, Connectors: true}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPaddockBring("u2", "pdA", Bring{Connectors: true}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPaddockBring("u3", "pdB", Bring{Connectors: true}); err != nil {
		t.Fatal(err)
	}
	if err := m.prepare(Spec{Project: model.Project{ID: "pb", Path: t.TempDir()}, UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	pe := m.PaddockEffectiveDir("u1", "pdA")
	if !strings.Contains(readFile(pe, "claude/mcp.json"), "sentry_acme") {
		t.Fatal("not brought in to begin with")
	}
	if got := m.DropPaddockBring("pdA", true, false); !slices.Equal(got, []string{"u1"}) {
		t.Errorf("own dropped for %v", got)
	}
	if b, _ := m.PaddockBring("u1", "pdA"); len(b.MCP) > 0 || !b.Connectors {
		t.Errorf("u1 after dropping their own: %+v", b)
	}
	if strings.Contains(readFile(pe, "claude/mcp.json"), "sentry_acme") {
		t.Error("the profile still brings it in")
	}
	got := m.DropPaddockBring("pdA", false, true)
	slices.Sort(got)
	if !slices.Equal(got, []string{"u1", "u2"}) {
		t.Errorf("connectors dropped for %v", got)
	}
	if b, _ := m.PaddockBring("u3", "pdB"); !b.Connectors {
		t.Error("another paddock's were dropped")
	}
	if m.DropPaddockBring("../pdA", true, true) != nil {
		t.Error("an id that is no paddock's")
	}
}

// What Go can't read of a Claude Code definition still counts in its hash:
// another URL or header there is a change.
func TestOwnMCPHashUnreadable(t *testing.T) {
	a := ownMCP{claude: json.RawMessage(`{"url":"https://a.example","x":1e400}`)}
	b := ownMCP{claude: json.RawMessage(`{"url":"https://b.example","x":1e400}`)}
	if a.hash() == b.hash() {
		t.Error("a change went unseen")
	}
}

// Merged with the global config, the lines of an array that look like a
// header stay with their server.
func TestMergeTOMLArrays(t *testing.T) {
	b := "[mcp_servers.x]\ncommand = \"x\"\nenv_vars = [\n[\"a\"]\n]\n[mcp_servers.y]\ncommand = \"y\"\nenv_vars = [\n[\"a\"]\n]\nenv = { T = \"y_tok\" }\n"
	if got, want := mergeTOML("model = \"o3\"\n", b), "model = \"o3\"\n\n"+b; got != want {
		t.Errorf("merged:\n%s\nwant:\n%s", got, want)
	}
	// A table of b still replaces a's, and # in a quoted key isn't a
	// comment.
	got := mergeTOML("[a]\nx = 1\n['k#1']\ny = 1\n", "[ a ] # mine\nx = 2\n")
	if got != "['k#1']\ny = 1\n\n[ a ] # mine\nx = 2\n" {
		t.Errorf("replaced: %q", got)
	}
}
