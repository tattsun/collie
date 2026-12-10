package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

const (
	linearSrv = "plugin:linear:linear"
	linearID  = "linear@" + sandbox.BuiltinMarketplace
)

// mcpOffFixture: bob's and carol's sessions in a group project bob owns,
// their agents running and waiting for sign-ins to MCP servers from
// everywhere: linear's plugin (bob's personal level), notion's (the
// group's), one the repository turns on, one installed by hand, a
// personal profile's server and a claude.ai connector.
func mcpOffFixture(t *testing.T) *Manager {
	t.Helper()
	m := newHomeTestManager(t)
	m.sb = sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: m.st.Dir()})
	m.SetAccess(fakeAccess{"team": {"bob": "owner", "carol": "member"}})
	m.st.PutProject(model.Project{ID: "pt", Name: "team", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container"})
	on := func(path string, ids ...string) {
		set := sandbox.PluginSet{EnabledPlugins: map[string]bool{}}
		for _, id := range ids {
			set.EnabledPlugins[id] = true
		}
		if err := sandbox.WritePluginSet(path, set); err != nil {
			t.Fatal(err)
		}
	}
	dir := func(name string) string { return name + "@" + sandbox.BuiltinMarketplace }
	on(m.sb.GroupPluginsPath("team"), dir("notion"))
	servers := []string{linearSrv, "plugin:notion:notion", "plugin:repoplug:repoplug", "plugin:byhand:byhand", "github", "claude.ai Gmail"}
	for _, uid := range []string{"bob", "carol"} {
		on(m.sb.PersonalPluginsPath(uid), linearID, dir("byhand"))
		cwd := t.TempDir()
		writeJSONFile(t, filepath.Join(cwd, ".claude", "settings.json"), map[string]any{"enabledPlugins": map[string]bool{dir("repoplug"): true}})
		// What Collie and the user installed in their container home.
		home := m.sb.HomeDir("pt", uid)
		installed := map[string]any{}
		for _, n := range []string{"linear", "notion", "repoplug", "byhand"} {
			installed[dir(n)] = []map[string]string{{"scope": "user"}}
		}
		writeJSONFile(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), map[string]any{"version": 2, "plugins": installed})
		writeJSONFile(t, filepath.Join(home, ".claude", "collie-plugins.json"), map[string]any{"managed": []string{dir("linear"), dir("notion"), dir("repoplug")}})
		sid := uid[:1]
		m.st.PutSession(model.Session{ID: sid, ProjectID: "pt", Owner: uid, Agent: "claude", Mode: "default", Title: uid + "'s", Shared: true,
			Cwd: cwd, Status: model.StatusIdle, MCPAuth: slices.Clone(servers)})
		running(t, m, sid)
	}
	return m
}

func writeJSONFile(t *testing.T, path string, v any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func mcpAuthOf(m *Manager, sid string) []string {
	s, _ := m.st.Session(sid)
	return s.MCPAuth
}

// From the session that waits for a sign-in, the project's managers keep
// a plugin's MCP server out of the project: its plugin is turned off at
// the project's level, and the session stops listing it while its agent
// runs (each turn's init lists it again).
func TestMCPServerTurnedOffForTheProject(t *testing.T) {
	m := mcpOffFixture(t)
	bob, carol := Actor{ID: "bob", Name: "bob"}, Actor{ID: "carol", Name: "carol"}

	// Only plugins Collie installed from levels the project's overrides:
	// not the repository's, not one installed by hand, not a profile's
	// server or a connector.
	got, err := m.MCPOffable(bob, "b")
	if err != nil || !slices.Equal(got, []string{linearSrv, "plugin:notion:notion"}) {
		t.Fatalf("bob's offable: %q %v", got, err)
	}
	for _, server := range []string{"plugin:repoplug:repoplug", "plugin:byhand:byhand", "github", "claude.ai Gmail", "plugin:nope:nope"} {
		if _, err := m.MCPTurnOff(bob, "b", server); !errors.Is(err, errMCPNotPlugin) {
			t.Errorf("turn off %s: %v", server, err)
		}
	}
	// A member who doesn't manage the project only gets to put it aside;
	// nobody acts on someone else's session.
	if got, err := m.MCPOffable(carol, "c"); err != nil || len(got) != 0 {
		t.Fatalf("carol's offable: %q %v", got, err)
	}
	if _, err := m.MCPTurnOff(carol, "c", linearSrv); !errors.Is(err, ErrForbidden) {
		t.Fatalf("carol turns linear off: %v", err)
	}
	if _, err := m.MCPOffable(carol, "b"); !errors.Is(err, ErrViewOnly) {
		t.Fatalf("carol reads bob's: %v", err)
	}
	if _, err := m.MCPTurnOff(carol, "b", linearSrv); !errors.Is(err, ErrViewOnly) {
		t.Fatalf("carol turns off in bob's: %v", err)
	}
	if set, _ := sandbox.ReadPluginSet(m.sb.ProjectPluginsPath("pt")); len(set.EnabledPlugins) != 0 {
		t.Fatalf("project level changed: %v", set.EnabledPlugins)
	}

	ids, err := m.MCPTurnOff(bob, "b", linearSrv)
	if err != nil || !slices.Equal(ids, []string{linearID}) {
		t.Fatalf("bob turns linear off: %q %v", ids, err)
	}
	set, _ := sandbox.ReadPluginSet(m.sb.ProjectPluginsPath("pt"))
	if on, found := set.EnabledPlugins[linearID]; !found || on || len(set.EnabledPlugins) != 1 {
		t.Fatalf("project level: %v", set.EnabledPlugins)
	}
	// The next agents in the project, bob's and carol's, go without it.
	for _, uid := range []string{"bob", "carol"} {
		eff, _ := m.ProjectEffectivePlugins(Actor{ID: uid}, "pt")
		i := slices.IndexFunc(eff.Plugins, func(p sandbox.EffectivePlugin) bool { return p.ID == linearID })
		if i < 0 || eff.Plugins[i].Enabled || eff.Plugins[i].From != sandbox.LevelProject {
			t.Fatalf("%s's linear: %+v", uid, eff.Plugins)
		}
	}
	// bob's session stops listing it, also when the agent's next turn
	// lists it again; carol's agent still has it loaded.
	if got := mcpAuthOf(m, "b"); slices.Contains(got, linearSrv) || len(got) != 5 {
		t.Fatalf("bob's session lists %q", got)
	}
	r, _ := m.runtime("b")
	r.mu.Lock()
	cur := r.cur
	r.mu.Unlock()
	cur.Meta(func(s *model.Session) { s.Started, s.MCPAuth = true, []string{linearSrv, "github"} })
	if got := mcpAuthOf(m, "b"); !slices.Equal(got, []string{"github"}) {
		t.Fatalf("after the next init: %q", got)
	}
	cur.Meta(func(s *model.Session) { s.MCPAuth = []string{linearSrv} })
	if got := mcpAuthOf(m, "b"); got != nil {
		t.Fatalf("only linear left: %q", got)
	}
	if got := mcpAuthOf(m, "c"); !slices.Contains(got, linearSrv) {
		t.Fatalf("carol's session: %q", got)
	}
	// Off already: nothing left to turn off.
	if _, err := m.MCPTurnOff(bob, "b", linearSrv); !errors.Is(err, errMCPNotPlugin) {
		t.Fatalf("again: %v", err)
	}
	// An agent started again says for itself (one that still has it, say,
	// where removing the plugin failed).
	running(t, m, "b")
	r.mu.Lock()
	cur = r.cur
	r.mu.Unlock()
	cur.Meta(func(s *model.Session) { s.MCPAuth = []string{linearSrv} })
	if got := mcpAuthOf(m, "b"); !slices.Equal(got, []string{linearSrv}) {
		t.Fatalf("next run: %q", got)
	}
}

// Where Collie doesn't install plugins (host-run projects, sealed
// sessions), there is no plugin to turn off.
func TestMCPServerOffNeedsCollieInstalledPlugins(t *testing.T) {
	m := mcpOffFixture(t)
	bob := Actor{ID: "bob", Name: "bob"}
	s, _ := m.st.Session("b")
	s.Sealed = true
	m.st.PutSession(s)
	if got, _ := m.MCPOffable(bob, "b"); len(got) != 0 {
		t.Fatalf("sealed: %q", got)
	}
	s.Sealed = false
	m.st.PutSession(s)
	p, _ := m.st.Project("pt")
	p.Runtime = "host"
	m.st.PutProject(p)
	if _, err := m.MCPTurnOff(bob, "b", linearSrv); !errors.Is(err, errMCPNotPlugin) {
		t.Fatalf("host-run: %v", err)
	}
}

func TestMCPServerPlugin(t *testing.T) {
	for in, want := range map[string]string{
		"plugin:linear:linear": "linear",
		"plugin:sentry:mcp":    "sentry",
		"plugin:a:b:c":         "a",
		"plugin::x":            "",
		"plugin:x":             "",
		"plugin:x:":            "",
		"linear":               "",
		"claude.ai Linear":     "",
	} {
		got, ok := mcpServerPlugin(in)
		if got != want && ok || ok != (want != "") {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
}
