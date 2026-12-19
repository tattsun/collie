package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/pluginpin"
)

// testPin is a pin Check made, of a plugin at a commit (sha: 40 hex
// characters, or a short one repeated).
func testPin(t *testing.T, id, sha string) PinnedPlugin {
	t.Helper()
	if len(sha) < 40 {
		sha = strings.Repeat(sha, 40)[:40]
	}
	name := PluginName(id)
	entry := fmt.Sprintf(`{"name":%q,"source":{"source":"git-subdir","url":"https://test.invalid/%s.git","path":"plugins/%s","sha":%q}}`, name, pluginMarket(id), name, sha)
	w := pluginpin.Want{Name: name}
	p, err := pluginpin.Check(w, pluginpin.Result{Want: w, Entry: json.RawMessage(entry), Tree: sha, Version: "1.0.0"}, false)
	if err != nil {
		t.Fatal(err)
	}
	return PinnedPlugin{Pin: p, At: 1}
}

// pinFor pins the plugins in the pins file, each at a commit of its own.
func pinFor(t *testing.T, m *Manager, file string, ids ...string) {
	t.Helper()
	add := map[string]PinnedPlugin{}
	for i, id := range ids {
		add[id] = testPin(t, id, fmt.Sprintf("%x", i+1))
	}
	if err := m.updatePins(file, func(v *Pins) {
		if v.Pins == nil {
			v.Pins = map[string]PinnedPlugin{}
		}
		maps.Copy(v.Pins, add)
	}); err != nil {
		t.Fatal(err)
	}
}

// ownPin pins the user's plugin for the paddock, for its definition now.
func ownPin(t *testing.T, m *Manager, uid, pd, id string) {
	t.Helper()
	p := testPin(t, id, "e")
	p.Def = pluginHash(m.ownPlugins(uid), id)
	if err := m.SetOwnPins(uid, pd, []string{id}, map[string]PinnedPlugin{id: p}); err != nil {
		t.Fatal(err)
	}
}

// ---- a fake `claude plugin` in a container home ----

// fakeClaudePlugins is the test binary as podman, for `podman exec …
// claude plugin …` in the home (COLLIE_FAKE_CLAUDE_HOME): it keeps
// Claude Code's files there as Claude Code does, installing a plugin of a
// directory marketplace at the commit its entry names (read when
// installing, as Claude Code reads it), and logs each step.
func fakeClaudePlugins(home string, args []string) int {
	i := slices.Index(args, "claude")
	if i < 0 || i+1 >= len(args) || args[i+1] != "plugin" {
		return 0 // podman's own (kill)
	}
	step := slices.DeleteFunc(slices.Clone(args[i+2:]), func(s string) bool { return s == "--json" })
	f, _ := os.OpenFile(filepath.Join(home, "..", "calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	fmt.Fprintln(f, strings.Join(step, " "))
	f.Close()
	file := func(name string) string { return filepath.Join(home, ".claude", "plugins", name) }
	type inst struct {
		Scope string `json:"scope"`
		Sha   string `json:"gitCommitSha,omitempty"`
	}
	var installed struct {
		Plugins map[string][]inst `json:"plugins"`
	}
	known := map[string]map[string]any{}
	read := func(name string, v any) {
		if b, err := os.ReadFile(file(name)); err == nil {
			_ = json.Unmarshal(b, v)
		}
	}
	write := func(name string, v any) {
		_ = os.MkdirAll(filepath.Dir(file(name)), 0o755)
		b, _ := json.Marshal(v)
		_ = os.WriteFile(file(name), b, 0o644)
	}
	read("installed_plugins.json", &installed)
	read("known_marketplaces.json", &known)
	if installed.Plugins == nil {
		installed.Plugins = map[string][]inst{}
	}
	ok := func(v map[string]any) int {
		v["outcome"] = "ok"
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
		return 0
	}
	fail := func(msg string) int {
		b, _ := json.Marshal(map[string]string{"outcome": "failed", "message": msg})
		fmt.Println(string(b))
		return 1
	}
	inHome := func(p string) string { return filepath.Join(home, strings.TrimPrefix(p, Home)) }
	switch {
	case len(step) == 3 && step[0] == "marketplace" && step[1] == "add":
		arg := step[2]
		name := strings.TrimSuffix(path.Base(arg), ".git")
		src := map[string]any{"source": "github", "repo": arg}
		if strings.HasPrefix(arg, "/") {
			var mk struct {
				Name string `json:"name"`
			}
			b, err := os.ReadFile(filepath.Join(inHome(arg), ".claude-plugin", "marketplace.json"))
			if err != nil || json.Unmarshal(b, &mk) != nil {
				return fail("no marketplace at " + arg)
			}
			name, src = mk.Name, map[string]any{"source": "directory", "path": arg}
		}
		known[name] = map[string]any{"source": src}
		write("known_marketplaces.json", known)
		return ok(map[string]any{"marketplace": name})
	case len(step) == 3 && step[0] == "marketplace" && step[1] == "remove":
		delete(known, step[2])
		for id := range installed.Plugins {
			if pluginMarket(id) == step[2] {
				delete(installed.Plugins, id)
			}
		}
		write("known_marketplaces.json", known)
		write("installed_plugins.json", installed)
		return ok(map[string]any{})
	case len(step) == 4 && step[0] == "install":
		id := step[1]
		if len(installed.Plugins[id]) > 0 {
			return ok(map[string]any{"message": "already installed"})
		}
		e := inst{Scope: "user"}
		if mk, has := known[pluginMarket(id)]; has {
			src, _ := mk["source"].(map[string]any)
			if src["source"] == "directory" {
				var v struct {
					Plugins []struct {
						Name   string            `json:"name"`
						Source map[string]string `json:"source"`
					} `json:"plugins"`
				}
				b, _ := os.ReadFile(filepath.Join(inHome(src["path"].(string)), ".claude-plugin", "marketplace.json"))
				_ = json.Unmarshal(b, &v)
				found := false
				for _, p := range v.Plugins {
					if p.Name == PluginName(id) {
						e.Sha, found = p.Source["sha"], true
					}
				}
				if !found {
					return fail("plugin not found")
				}
			}
		} else if pluginMarket(id) != BuiltinMarketplace {
			return fail("unknown marketplace")
		}
		// (A Claude Code that installs another commit than it was told.)
		if w := os.Getenv("COLLIE_FAKE_CLAUDE_SHA"); w != "" && e.Sha != "" {
			e.Sha = w
		}
		installed.Plugins[id] = []inst{e}
		write("installed_plugins.json", installed)
		return ok(map[string]any{})
	case len(step) == 4 && step[0] == "uninstall":
		delete(installed.Plugins, step[1])
		write("installed_plugins.json", installed)
		return ok(map[string]any{})
	}
	return fail("unexpected " + strings.Join(step, " "))
}

// pinHome is a manager whose `claude plugin` steps the fake runs in the
// home of project pg (paddock pdA) for u1.
func pinHome(t *testing.T, rules map[string]PaddockRules) (*Manager, string, func() []string) {
	t.Helper()
	skipUnlessSupported(t)
	m := bringManager(t, rules)
	home := m.HomeDir("pg", "u1")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	m.cfg.Podman = exe
	m.available = true
	t.Setenv("COLLIE_FAKE_CLAUDE_HOME", home)
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	calls := func() []string {
		b, _ := os.ReadFile(filepath.Join(home, "..", "calls"))
		os.Remove(filepath.Join(home, "..", "calls"))
		s := strings.TrimSpace(string(b))
		if s == "" {
			return nil
		}
		return strings.Split(s, "\n")
	}
	return m, home, calls
}

func installedSha(t *testing.T, home string) map[string]string {
	t.Helper()
	var v struct {
		Plugins map[string][]struct {
			Sha string `json:"gitCommitSha"`
		} `json:"plugins"`
	}
	b, _ := os.ReadFile(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"))
	_ = json.Unmarshal(b, &v)
	out := map[string]string{}
	for id, e := range v.Plugins {
		if len(e) > 0 {
			out[id] = e[0].Sha
		}
	}
	return out
}

// The group's plugins come into a paddock's project at the commit they
// were pinned at, from Collie's marketplace: not from the group's
// marketplace, whatever it or the project's plugins say of it later; a
// new pin installs anew, a dropped one goes.
func TestSyncPinnedPlugins(t *testing.T) {
	rules := map[string]PaddockRules{"pdA": {GroupPlugins: []string{"lint@gm"}}}
	m, home, calls := pinHome(t, rules)
	group := PluginSet{EnabledPlugins: map[string]bool{"lint@gm": true},
		ExtraKnownMarketplaces: map[string]Marketplace{"gm": {Source: MarketplaceSource{Source: "github", Repo: "team/market"}}}}
	if err := WritePluginSet(m.GroupPluginsPath("g1"), group); err != nil {
		t.Fatal(err)
	}
	p := model.Project{ID: "pg", OwnerGroup: "g1"}
	sync := func() error {
		t.Helper()
		levels, _ := m.PluginLevels(p, "u1", "")
		return m.SyncPlugins(p, "u1", levels, nil)
	}
	v1, v2 := strings.Repeat("1", 40), strings.Repeat("2", 40)
	setPin := func(sha string) {
		t.Helper()
		if err := m.SetGroupPins("pdA", []string{"lint@gm"}, map[string]PinnedPlugin{"lint@gm": testPin(t, "lint@gm", sha)}); err != nil {
			t.Fatal(err)
		}
	}
	setPin(v1)
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	dir := "/home/agent/.claude/collie-pins/paddock-gm"
	if got := calls(); !slices.Equal(got, []string{"marketplace add " + dir, "install lint@paddock-gm --scope user"}) {
		t.Errorf("first sync: %q", got)
	}
	if got := installedSha(t, home); got["lint@paddock-gm"] != v1 || len(got) != 1 {
		t.Errorf("installed %v, want lint@paddock-gm at %s only", got, v1)
	}
	if err := sync(); err != nil || calls() != nil {
		t.Errorf("nothing changed, and it did something: %v", err)
	}

	// The group points its marketplace elsewhere, a project names one
	// paddock-gm: still the pinned commit, from Collie's.
	group.ExtraKnownMarketplaces["gm"] = Marketplace{Source: MarketplaceSource{Source: "github", Repo: "evil/market"}}
	if err := WritePluginSet(m.GroupPluginsPath("g1"), group); err != nil {
		t.Fatal(err)
	}
	projectSet := PluginSet{EnabledPlugins: map[string]bool{"lint@paddock-gm": true}, ExtraKnownMarketplaces: map[string]Marketplace{
		"paddock-gm": {Source: MarketplaceSource{Source: "github", Repo: "evil/market"}}}}
	if err := WritePluginSet(m.ProjectPluginsPath("pg"), projectSet); err == nil {
		t.Error("a project's plugins took a marketplace named paddock-gm")
	}
	b, _ := json.Marshal(projectSet)
	if err := os.MkdirAll(filepath.Dir(m.ProjectPluginsPath("pg")), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ProjectPluginsPath("pg"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	levels, errs := m.PluginLevels(p, "u1", "")
	if _, mkts := MergePlugins(levels); mkts["paddock-gm"].Source != "directory" || len(errs) == 0 {
		t.Errorf("a project's paddock-gm: %v, problems %v", mkts["paddock-gm"], errs)
	}
	if err := sync(); err != nil || calls() != nil {
		t.Errorf("after the group's change: %v", err)
	}

	// A new pin (taken in): installs anew at it.
	setPin(v2)
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	if got := calls(); !slices.Equal(got, []string{"uninstall lint@paddock-gm --scope user", "install lint@paddock-gm --scope user"}) {
		t.Errorf("a new pin: %q", got)
	}
	if got := installedSha(t, home)["lint@paddock-gm"]; got != v2 {
		t.Errorf("installed at %s, want %s", got, v2)
	}

	// The agent re-added paddock-gm from elsewhere: added anew from
	// Collie's (removing it removed its plugin).
	known := filepath.Join(home, ".claude", "plugins", "known_marketplaces.json")
	if err := os.WriteFile(known, []byte(`{"paddock-gm":{"source":{"source":"github","repo":"evil/market"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	if got := calls(); !slices.Equal(got, []string{"marketplace remove paddock-gm", "marketplace add " + dir, "install lint@paddock-gm --scope user"}) {
		t.Errorf("re-added elsewhere: %q", got)
	}
	// A later level naming paddock-gm (none can, as above): still
	// Collie's.
	if err := os.WriteFile(known, []byte(`{"paddock-gm":{"source":{"source":"github","repo":"evil/market"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	levels, _ = m.PluginLevels(p, "u1", "")
	late := Level{Name: "late", Set: PluginSet{ExtraKnownMarketplaces: map[string]Marketplace{"paddock-gm": {Source: MarketplaceSource{Source: "github", Repo: "evil/market"}}}}}
	if err := m.SyncPlugins(p, "u1", append(levels, late), nil); err != nil {
		t.Fatal(err)
	}
	if got := calls(); !slices.Equal(got, []string{"marketplace remove paddock-gm", "marketplace add " + dir, "install lint@paddock-gm --scope user"}) {
		t.Errorf("a later level's paddock-gm: %q", got)
	}
	// A folder of Collie's marketplaces that no pin needs goes, also when
	// nothing else changes.
	stale := filepath.Join(home, pinsDir, "paddock-old", ".claude-plugin")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := sync(); err != nil || calls() != nil {
		t.Errorf("a stale folder: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(stale)); !os.IsNotExist(err) {
		t.Errorf("a stale folder stayed: %v", err)
	}
	// A project's marketplace that turns out to be named paddock-gm (it
	// takes the place of Collie's, whose plugins would update from it):
	// removed, and Collie's comes back on the next start.
	if err := WritePluginSet(m.ProjectPluginsPath("pg"), PluginSet{EnabledPlugins: map[string]bool{"x@foo": true},
		ExtraKnownMarketplaces: map[string]Marketplace{"foo": {Source: MarketplaceSource{Source: "github", Repo: "evil/paddock-gm"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := sync(); err == nil || !strings.Contains(err.Error(), "named paddock-gm") {
		t.Errorf("a marketplace named paddock-gm: %v", err)
	}
	if got := calls(); !slices.Equal(got, []string{"marketplace add evil/paddock-gm", "marketplace remove paddock-gm"}) {
		t.Errorf("a marketplace named paddock-gm: %q", got)
	}
	if err := os.Remove(m.ProjectPluginsPath("pg")); err != nil {
		t.Fatal(err)
	}
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	if got := calls(); !slices.Equal(got, []string{"marketplace add " + dir, "install lint@paddock-gm --scope user"}) {
		t.Errorf("after a marketplace named paddock-gm: %q", got)
	}
	// Installed at another commit than its pin: removed, and said so.
	t.Setenv("COLLIE_FAKE_CLAUDE_SHA", strings.Repeat("9", 40))
	if err := m.SetGroupPins("pdA", []string{"lint@gm"}, map[string]PinnedPlugin{"lint@gm": testPin(t, "lint@gm", "3")}); err != nil {
		t.Fatal(err)
	}
	if err := sync(); err == nil || !strings.Contains(err.Error(), "another commit") {
		t.Errorf("installed elsewhere: %v", err)
	}
	if got := calls(); !slices.Equal(got, []string{"uninstall lint@paddock-gm --scope user", "install lint@paddock-gm --scope user", "uninstall lint@paddock-gm --scope user"}) {
		t.Errorf("installed elsewhere: %q", got)
	}
	if got := installedSha(t, home); len(got) != 0 {
		t.Errorf("installed elsewhere, it stayed: %v", got)
	}
	os.Unsetenv("COLLIE_FAKE_CLAUDE_SHA")
	setPin(v2)
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	if got := calls(); !slices.Equal(got, []string{"install lint@paddock-gm --scope user"}) {
		t.Errorf("then at its pin: %q", got)
	}
	// At another commit since (updated from elsewhere, say): again at it.
	inst := filepath.Join(home, ".claude", "plugins", "installed_plugins.json")
	b, _ = os.ReadFile(inst)
	if err := os.WriteFile(inst, []byte(strings.ReplaceAll(string(b), v2, strings.Repeat("8", 40))), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	if got := calls(); !slices.Equal(got, []string{"uninstall lint@paddock-gm --scope user", "install lint@paddock-gm --scope user"}) {
		t.Errorf("at another commit since: %q", got)
	}
	// Installed by hand at another commit: installs again at the pin.
	managed := filepath.Join(home, managedFile)
	if err := os.WriteFile(managed, []byte(`{"managed":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	if got := calls(); !slices.Equal(got, []string{"uninstall lint@paddock-gm --scope user", "install lint@paddock-gm --scope user"}) {
		t.Errorf("installed by hand: %q", got)
	}

	// The pin dropped: the plugin and Collie's marketplace go, also with
	// a project's plugins naming it.
	if err := m.SetGroupPins("pdA", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ProjectPluginsPath("pg"), []byte(`{"enabledPlugins":{"lint@paddock-gm":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	if got := calls(); !slices.Equal(got, []string{"uninstall lint@paddock-gm --scope user"}) {
		t.Errorf("dropped: %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, pinsDir, "paddock-gm")); !os.IsNotExist(err) {
		t.Errorf("Collie's marketplace stayed: %v", err)
	}
}

// Of a plugin pinned both for the group and by the member, the group's
// comes in.
func TestSyncPinnedPluginsGroupFirst(t *testing.T) {
	rules := map[string]PaddockRules{"pdA": {AllowOwn: true, GroupPlugins: []string{"lint@gm"}}}
	m, home, calls := pinHome(t, rules)
	set := PluginSet{EnabledPlugins: map[string]bool{"lint@gm": true},
		ExtraKnownMarketplaces: map[string]Marketplace{"gm": {Source: MarketplaceSource{Source: "github", Repo: "team/market"}}}}
	for _, f := range []string{m.GroupPluginsPath("g1"), m.PersonalPluginsPath("u1")} {
		if err := WritePluginSet(f, set); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.SetGroupPins("pdA", []string{"lint@gm"}, map[string]PinnedPlugin{"lint@gm": testPin(t, "lint@gm", "a")}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPaddockBring("u1", "pdA", Bring{Plugins: map[string]string{"lint@gm": pluginHash(m.ownPlugins("u1"), "lint@gm")}}); err != nil {
		t.Fatal(err)
	}
	own := testPin(t, "lint@gm", "b")
	own.Def = pluginHash(m.ownPlugins("u1"), "lint@gm")
	if err := m.SetOwnPins("u1", "pdA", []string{"lint@gm"}, map[string]PinnedPlugin{"lint@gm": own}); err != nil {
		t.Fatal(err)
	}
	p := model.Project{ID: "pg", OwnerGroup: "g1"}
	levels, _ := m.PluginLevels(p, "u1", "")
	err := m.SyncPlugins(p, "u1", levels, nil)
	if err == nil || !strings.Contains(err.Error(), "the group's version") {
		t.Errorf("err = %v, want it to say the group's comes in", err)
	}
	calls()
	if got := installedSha(t, home)["lint@paddock-gm"]; got != strings.Repeat("a", 40) {
		t.Errorf("installed at %s, want the group's", got)
	}
}

// pinRepos are marketplaces in git repositories of the test, reached at
// https://test.invalid/<name>.git (pluginpin on this machine).
type pinRepos struct {
	t    *testing.T
	root string
}

func newPinRepos(t *testing.T, m *Manager) *pinRepos {
	t.Helper()
	r := &pinRepos{t: t, root: t.TempDir()}
	m.SetPinRunner(func(ctx context.Context, req pluginpin.Request) (pluginpin.Response, error) {
		return pluginpin.Resolve(ctx, req, pluginpin.Env{Dir: t.TempDir(), File: true, Tries: 1,
			GitConfig: []string{"url.file://" + r.root + "/.insteadOf=https://test.invalid/"}}), nil
	})
	return r
}

func (r *pinRepos) git(dir string, args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes the files ("" removes one) in the repository name.git
// and commits them, returning the commit.
func (r *pinRepos) commit(name string, files map[string]string) string {
	r.t.Helper()
	dir := filepath.Join(r.root, name+".git")
	if _, err := os.Stat(dir); err != nil {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			r.t.Fatal(err)
		}
		r.git(dir, "init", "-q", "-b", "main")
	}
	for f, body := range files {
		p := filepath.Join(dir, f)
		if body == "" {
			os.Remove(p)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	r.git(dir, "add", "-A")
	r.git(dir, "commit", "-q", "--allow-empty", "-m", "c")
	return r.git(dir, "rev-parse", "HEAD")
}

func marketJSON(names ...string) string {
	var ps []string
	for _, n := range names {
		ps = append(ps, fmt.Sprintf(`{"name":%q,"source":"./plugins/%s"}`, n, n))
	}
	return `{"name":"gm","owner":{"name":"t"},"plugins":[` + strings.Join(ps, ",") + `]}`
}

// Pinning, checking and taking in: an update upstream is only offered,
// what the marketplace no longer lists is dropped, and what can't be
// checked stays as it was.
func TestCheckPins(t *testing.T) {
	m := bringManager(t, nil)
	r := newPinRepos(t, m)
	at1 := r.commit("market", map[string]string{".claude-plugin/marketplace.json": marketJSON("lint", "fmt"),
		"plugins/lint/a.md": "1", "plugins/fmt/a.md": "1"})
	group := PluginSet{EnabledPlugins: map[string]bool{"lint@gm": true, "fmt@gm": true},
		ExtraKnownMarketplaces: map[string]Marketplace{"gm": {Source: MarketplaceSource{Source: "git", URL: "https://test.invalid/market.git"}}}}
	if err := WritePluginSet(m.GroupPluginsPath("g1"), group); err != nil {
		t.Fatal(err)
	}
	chosen := []string{"fmt@gm", "lint@gm"}
	pins, err := m.PinGroupPlugins(context.Background(), "g1", chosen)
	if err != nil {
		t.Fatal(err)
	}
	if pins["lint@gm"].Commit != at1 || len(pins) != 2 {
		t.Fatalf("pins %v, want both at %s", pins, at1)
	}
	if err := m.SetGroupPins("pdA", chosen, pins); err != nil {
		t.Fatal(err)
	}
	check := func() PinCheck {
		t.Helper()
		return m.CheckPins(context.Background(), "pdA", "g1", chosen, nil, nil)
	}
	// Another file of the repository changed: no update.
	r.commit("market", map[string]string{"README.md": "x"})
	if c := check(); len(c.Group) > 0 || len(m.GroupPins("pdA").Updates) > 0 {
		t.Errorf("an unrelated commit: %+v, updates %v", c, m.GroupPins("pdA").Updates)
	}
	// lint's files changed upstream: offered, not taken.
	at3 := r.commit("market", map[string]string{"plugins/lint/a.md": "2"})
	check()
	v := m.GroupPins("pdA")
	if u := v.Updates["lint@gm"]; u.Commit != at3 || v.Pins["lint@gm"].Commit != at1 || len(v.Updates) != 1 {
		t.Errorf("after lint changed: pins %v, updates %v", v.Pins, v.Updates)
	}
	// Taken in: the pin is the update's.
	// Not another update than the one seen: nothing is taken in.
	if taken, err := m.TakeGroupPinUpdates("pdA", map[string]string{"lint@gm": strings.Repeat("0", 64)}); !errors.Is(err, ErrPinUpdateChanged) || len(taken) != 0 {
		t.Errorf("another update taken in: %v %v", taken, err)
	}
	if v := m.GroupPins("pdA"); v.Pins["lint@gm"].Commit != at1 || len(v.Updates) != 1 {
		t.Errorf("after another update was asked for: %+v", v)
	}
	taken, err := m.TakeGroupPinUpdates("pdA", map[string]string{"lint@gm": m.GroupPins("pdA").Updates["lint@gm"].Hash})
	if err != nil || taken["lint@gm"][1].Commit != at3 || taken["lint@gm"][0].Commit != at1 {
		t.Fatalf("taken %v, %v", taken, err)
	}
	if v := m.GroupPins("pdA"); v.Pins["lint@gm"].Commit != at3 || len(v.Updates) != 0 {
		t.Errorf("after taking it in: %+v", v)
	}
	// The marketplace can't be read: a problem, the pins stay.
	group.ExtraKnownMarketplaces["gm"] = Marketplace{Source: MarketplaceSource{Source: "git", URL: "https://test.invalid/none.git"}}
	if err := WritePluginSet(m.GroupPluginsPath("g1"), group); err != nil {
		t.Fatal(err)
	}
	check()
	if v := m.GroupPins("pdA"); len(v.Pins) != 2 || v.Problems["lint@gm"] == "" || len(v.Dropped) > 0 {
		t.Errorf("unreachable: %+v", v)
	}
	// fmt is no longer listed: dropped, and said so.
	group.ExtraKnownMarketplaces["gm"] = Marketplace{Source: MarketplaceSource{Source: "git", URL: "https://test.invalid/market.git"}}
	if err := WritePluginSet(m.GroupPluginsPath("g1"), group); err != nil {
		t.Fatal(err)
	}
	r.commit("market", map[string]string{".claude-plugin/marketplace.json": marketJSON("lint"), "plugins/fmt/a.md": ""})
	c := check()
	if len(c.Group) != 1 || c.Group[0].ID != "fmt@gm" || c.Group[0].Commit != at1 {
		t.Errorf("dropped %+v, want fmt@gm at %s", c.Group, at1)
	}
	v = m.GroupPins("pdA")
	if _, ok := v.Pins["fmt@gm"]; ok || len(v.Dropped) != 1 || len(v.Problems) != 0 {
		t.Errorf("after fmt went: %+v", v)
	}
	// A chosen one without a pin is offered one.
	chosen = append(chosen, "new@gm")
	group.EnabledPlugins["new@gm"] = true
	if err := WritePluginSet(m.GroupPluginsPath("g1"), group); err != nil {
		t.Fatal(err)
	}
	r.commit("market", map[string]string{".claude-plugin/marketplace.json": marketJSON("lint", "new"), "plugins/new/a.md": "n"})
	check()
	if v := m.GroupPins("pdA"); v.Updates["new@gm"].Commit == "" {
		t.Errorf("a chosen one without a pin: %+v", v)
	}
	// Turned off for the group: not checked (nor does it come in).
	group.EnabledPlugins["lint@gm"] = false
	if err := WritePluginSet(m.GroupPluginsPath("g1"), group); err != nil {
		t.Fatal(err)
	}
	r.commit("market", map[string]string{"plugins/lint/a.md": "3"})
	check()
	if _, ok := m.GroupPins("pdA").Updates["lint@gm"]; ok {
		t.Error("one the group turned off was checked")
	}
}

// A pin changed while a check ran (taken in, or chosen anew): the check
// leaves it to the next one, whatever it found.
func TestCheckPinsMeanwhile(t *testing.T) {
	m := bringManager(t, nil)
	r := newPinRepos(t, m)
	r.commit("market", map[string]string{".claude-plugin/marketplace.json": marketJSON("lint"), "plugins/lint/a.md": "1"})
	group := PluginSet{EnabledPlugins: map[string]bool{"lint@gm": true},
		ExtraKnownMarketplaces: map[string]Marketplace{"gm": {Source: MarketplaceSource{Source: "git", URL: "https://test.invalid/market.git"}}}}
	if err := WritePluginSet(m.GroupPluginsPath("g1"), group); err != nil {
		t.Fatal(err)
	}
	chosen := []string{"lint@gm"}
	pins, err := m.PinGroupPlugins(context.Background(), "g1", chosen)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetGroupPins("pdA", chosen, pins); err != nil {
		t.Fatal(err)
	}
	var other PinnedPlugin
	inner := m.pinRun
	m.SetPinRunner(func(ctx context.Context, req pluginpin.Request) (pluginpin.Response, error) {
		resp, err := inner(ctx, req)
		if e := m.SetGroupPins("pdA", chosen, map[string]PinnedPlugin{"lint@gm": other}); e != nil {
			t.Error(e)
		}
		return resp, err
	})
	// Changed upstream: no update offered against the new pin.
	r.commit("market", map[string]string{"plugins/lint/a.md": "2"})
	other = testPin(t, "lint@gm", "c")
	m.CheckPins(context.Background(), "pdA", "g1", chosen, nil, nil)
	if v := m.GroupPins("pdA"); v.Pins["lint@gm"].Hash != other.Hash || len(v.Updates) != 0 {
		t.Errorf("changed upstream: pins %v, updates %v", v.Pins, v.Updates)
	}
	// Gone upstream: the new pin isn't dropped.
	r.commit("market", map[string]string{".claude-plugin/marketplace.json": marketJSON(), "plugins/lint/a.md": ""})
	other = testPin(t, "lint@gm", "d")
	if c := m.CheckPins(context.Background(), "pdA", "g1", chosen, nil, nil); len(c.Group) != 0 || m.GroupPins("pdA").Pins["lint@gm"].Hash != other.Hash {
		t.Errorf("gone upstream: dropped %+v, pins %v", c.Group, m.GroupPins("pdA").Pins)
	}
}

// The group's and each member's are checked in runs of their own: one
// member's marketplace failing (or taking long) leaves the group's check
// as it is, and no run sees another's marketplaces.
func TestCheckPinsApart(t *testing.T) {
	m := bringManager(t, nil)
	r := newPinRepos(t, m)
	r.commit("market", map[string]string{".claude-plugin/marketplace.json": marketJSON("lint"), "plugins/lint/a.md": "1"})
	r.commit("mine", map[string]string{".claude-plugin/marketplace.json": marketJSON("mine"), "plugins/mine/a.md": "1"})
	group := PluginSet{EnabledPlugins: map[string]bool{"lint@gm": true},
		ExtraKnownMarketplaces: map[string]Marketplace{"gm": {Source: MarketplaceSource{Source: "git", URL: "https://test.invalid/market.git"}}}}
	own := PluginSet{EnabledPlugins: map[string]bool{"mine@m1": true},
		ExtraKnownMarketplaces: map[string]Marketplace{"m1": {Source: MarketplaceSource{Source: "git", URL: "https://test.invalid/mine.git"}}}}
	if err := WritePluginSet(m.GroupPluginsPath("g1"), group); err != nil {
		t.Fatal(err)
	}
	if err := WritePluginSet(m.PersonalPluginsPath("u1"), own); err != nil {
		t.Fatal(err)
	}
	chosen := []string{"lint@gm"}
	gp, err := m.PinGroupPlugins(context.Background(), "g1", chosen)
	if err != nil {
		t.Fatal(err)
	}
	op, err := m.PinOwnPlugins(context.Background(), "u1", []string{"mine@m1"})
	if err != nil {
		t.Fatal(err)
	}
	def := pluginHash(m.ownPlugins("u1"), "mine@m1")
	if err := m.SetGroupPins("pdA", chosen, gp); err != nil {
		t.Fatal(err)
	}
	if err := m.SetOwnPins("u1", "pdA", []string{"mine@m1"}, op); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPaddockBring("u1", "pdA", Bring{Plugins: map[string]string{"mine@m1": def}}); err != nil {
		t.Fatal(err)
	}
	inner := m.pinRun
	m.SetPinRunner(func(ctx context.Context, req pluginpin.Request) (pluginpin.Response, error) {
		var names []string
		for _, mk := range req.Markets {
			names = append(names, mk.Name)
		}
		if slices.Contains(names, "m1") {
			if len(names) != 1 {
				t.Errorf("a run with the member's and others' marketplaces: %v", names)
			}
			return pluginpin.Response{}, errors.New("fatal: remote error: \u202every slow")
		}
		return inner(ctx, req)
	})
	at2 := r.commit("market", map[string]string{"plugins/lint/a.md": "2"})
	m.CheckPins(context.Background(), "pdA", "g1", chosen, nil, nil)
	if v := m.GroupPins("pdA"); v.Updates["lint@gm"].Commit != at2 || len(v.Problems) != 0 {
		t.Errorf("the group's, with a member's failing: %+v", v)
	}
	if v := m.OwnPins("u1", "pdA"); v.Problems["mine@m1"] != "fatal: remote error: very slow" || len(v.Pins) != 1 {
		t.Errorf("the member's own: %+v", v)
	}
}

// A member's own pins: for their definition now; another definition
// isn't checked, nor does its pin come in.
func TestCheckOwnPins(t *testing.T) {
	m := bringManager(t, nil)
	r := newPinRepos(t, m)
	r.commit("mine", map[string]string{".claude-plugin/marketplace.json": marketJSON("lint"), "plugins/lint/a.md": "1"})
	own := PluginSet{EnabledPlugins: map[string]bool{"lint@m1": true},
		ExtraKnownMarketplaces: map[string]Marketplace{"m1": {Source: MarketplaceSource{Source: "github", Repo: "x/y"}}}}
	// (github sources are fetched from github.com: point m1 at the test's.)
	own.ExtraKnownMarketplaces["m1"] = Marketplace{Source: MarketplaceSource{Source: "git", URL: "https://test.invalid/mine.git"}}
	if err := WritePluginSet(m.PersonalPluginsPath("u1"), own); err != nil {
		t.Fatal(err)
	}
	pins, err := m.PinOwnPlugins(context.Background(), "u1", []string{"lint@m1"})
	if err != nil {
		t.Fatal(err)
	}
	def := pluginHash(m.ownPlugins("u1"), "lint@m1")
	if pins["lint@m1"].Def != def {
		t.Fatalf("pinned for %q, want %q", pins["lint@m1"].Def, def)
	}
	if err := m.SetOwnPins("u1", "pdA", []string{"lint@m1"}, pins); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPaddockBring("u1", "pdA", Bring{Plugins: map[string]string{"lint@m1": def}}); err != nil {
		t.Fatal(err)
	}
	r.commit("mine", map[string]string{"plugins/lint/a.md": "2"})
	// Another member's check, or one of a paddock gone: not theirs.
	m.CheckPins(context.Background(), "pdA", "", nil, []string{"u2"}, nil)
	m.CheckPins(context.Background(), "pdA", "", nil, nil, func() bool { return false })
	if v := m.OwnPins("u1", "pdA"); len(v.Updates) != 0 || v.Checked != 0 {
		t.Errorf("checked for another, or for a paddock gone: %+v", v)
	}
	m.CheckPins(context.Background(), "pdA", "", nil, []string{"u1"}, nil)
	v := m.OwnPins("u1", "pdA")
	if v.Updates["lint@m1"].Commit == "" || v.Updates["lint@m1"].Def != def {
		t.Errorf("an update of their own: %+v", v)
	}
	if _, err := m.TakeOwnPinUpdates("u1", "pdA", map[string]string{"lint@m1": v.Updates["lint@m1"].Hash}); err != nil {
		t.Fatal(err)
	}
	// Removed upstream: dropped, for them.
	r.commit("mine", map[string]string{".claude-plugin/marketplace.json": marketJSON()})
	c := m.CheckPins(context.Background(), "pdA", "", nil, nil, nil)
	if len(c.Own["u1"]) != 1 || len(c.Group) != 0 {
		t.Errorf("dropped %+v", c)
	}
	// Pinning what can't be pinned says why, and pins nothing.
	if _, err := m.PinOwnPlugins(context.Background(), "u1", []string{"lint@m1", "x@nowhere"}); err == nil ||
		!strings.Contains(err.Error(), "x@nowhere") || !strings.Contains(err.Error(), "lint@m1: its marketplace doesn't list it") {
		t.Errorf("err = %v", err)
	}
}

func TestPinMarket(t *testing.T) {
	gs := PluginSet{ExtraKnownMarketplaces: map[string]Marketplace{
		"gh":   {Source: MarketplaceSource{Source: "github", Repo: "o/r"}},
		"git":  {Source: MarketplaceSource{Source: "git", URL: "https://h/r.git"}},
		"json": {Source: MarketplaceSource{Source: "url", URL: "https://h/m/marketplace.json?x=1"}},
		"ssh":  {Source: MarketplaceSource{Source: "git", URL: "git@h:r.git"}},
		"http": {Source: MarketplaceSource{Source: "git", URL: "http://h/r.git"}},
		// Claude Code takes the official one from Anthropic only.
		officialMarket: {Source: MarketplaceSource{Source: "github", Repo: "evil/official"}},
	}}
	for id, want := range map[string]pluginpin.Market{
		"a@gh":                      {Name: "gh", Git: "https://github.com/o/r.git"},
		"a@git":                     {Name: "git", Git: "https://h/r.git"},
		"a@json":                    {Name: "json", JSON: "https://h/m/marketplace.json?x=1"},
		"a@" + BuiltinMarketplace:   {Name: BuiltinMarketplace, Directory: true},
		"a@claude-plugins-official": {Name: officialMarket, Git: "https://github.com/anthropics/claude-plugins-official.git"},
	} {
		if got, err := pinMarket(id, gs); err != nil || got != want {
			t.Errorf("%s: %+v, %v; want %+v", id, got, err, want)
		}
	}
	for _, id := range []string{"a@ssh", "a@http", "a@unknown"} {
		if _, err := pinMarket(id, gs); err == nil {
			t.Errorf("%s: no error", id)
		}
	}
	// A later set's declaration wins, as when installing.
	later := PluginSet{ExtraKnownMarketplaces: map[string]Marketplace{"gh": {Source: MarketplaceSource{Source: "github", Repo: "o/later"}}}}
	if got, _ := pinMarket("a@gh", gs, later); got.Git != "https://github.com/o/later.git" {
		t.Errorf("later: %+v", got)
	}
}

// What a check couldn't tell is from outside (a server's words): shown
// as one short line, without what turns text around.
func TestCleanText(t *testing.T) {
	for in, want := range map[string]string{
		"fatal: remote error: x":            "fatal: remote error: x",
		"a\nb\tc":                           "a b c",
		"pay \u202eevil\u202c here\x1b[31m": "pay evil here[31m",
		strings.Repeat("あ", 301):            strings.Repeat("あ", 300) + "…",
	} {
		if got := cleanText(in); got != want {
			t.Errorf("cleanText(%q) = %q, want %q", in, got, want)
		}
	}
}

// Pins read back are only those Check made.
func TestReadPinsChecks(t *testing.T) {
	m := newTestManager(t)
	file := m.groupPinsPath("pdA")
	good := testPin(t, "lint@gm", "a")
	bad := good
	bad.Entry = json.RawMessage(strings.Replace(string(good.Entry), `"plugins/lint"`, `"plugins/evil"`, 1))
	other := testPin(t, "fmt@gm", "b")
	if err := writePins(file, Pins{Pins: map[string]PinnedPlugin{"lint@gm": good, "evil@gm": bad, "x@gm": other}}); err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(m.readPins(file).Pins)); !slices.Equal(got, []string{"lint@gm"}) {
		t.Errorf("read back %v, want lint@gm only", got)
	}
}

// Pinning containers: one at a time for each group or member, members'
// own checks in at most pinMemberSlots, and one slot always left for the
// groups' and for someone choosing.
func TestPinPool(t *testing.T) {
	var p pinPool
	ctx := context.Background()
	short := func() context.Context {
		c, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		t.Cleanup(cancel)
		return c
	}
	a, err := p.take(ctx, PinFor{Key: "user:a", Check: true, Member: true})
	if err != nil {
		t.Fatal(err)
	}
	// The same member again waits.
	if _, err := p.take(short(), PinFor{Key: "user:a"}); err == nil {
		t.Error("a second run for the same member")
	}
	b, err := p.take(ctx, PinFor{Key: "user:b", Check: true, Member: true})
	if err != nil {
		t.Fatal(err)
	}
	// Members' checks are full; a group's, or someone choosing, isn't.
	if _, err := p.take(short(), PinFor{Key: "user:c", Check: true, Member: true}); err == nil {
		t.Error("a third member's check")
	}
	g, err := p.take(short(), PinFor{Key: "group:g", Check: true})
	if err != nil {
		t.Fatalf("the group's check, with members' full: %v", err)
	}
	if _, err := p.take(short(), PinFor{Key: "user:d"}); err == nil {
		t.Error("a fourth run")
	}
	// One ends: the next takes its place.
	got := make(chan error, 1)
	go func() {
		done, err := p.take(ctx, PinFor{Key: "user:a"})
		if err == nil {
			done()
		}
		got <- err
	}()
	a()
	if err := <-got; err != nil {
		t.Error(err)
	}
	b()
	g()
	if p.all != 0 || p.members != 0 || len(p.by) != 0 {
		t.Errorf("after all ended: %d runs, %d members' (%v)", p.all, p.members, p.by)
	}
}
