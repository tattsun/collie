package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/store"
)

// The MCP sign-in endpoints answer in words the pages can show.
func TestMCPSignInEndpoints(t *testing.T) {
	s := newTestServer(t, Options{})
	if err := s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c1")}, ""); err != nil {
		t.Fatal(err)
	}
	secret, _ := s.users.NewSession(s.owner, "test", "")
	st := s.m.Store()
	st.PutProject(model.Project{ID: "p1", Name: "web", Path: t.TempDir(), OwnerUser: s.owner, Runtime: "host"})
	st.PutSession(model.Session{ID: "s1", ProjectID: "p1", Owner: s.owner, Agent: "claude", Cwd: t.TempDir(), MCPAuth: []string{"linear"}})
	me := cookie(sessionCookie, secret)

	// Its agent isn't running: there is nothing to sign in.
	w := s.do("POST", "/api/sessions/s1/mcp/signin", `{"server":"linear"}`, me)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "isn't running") {
		t.Fatalf("signin without an agent: %d %s", w.Code, w.Body.String())
	}
	w = s.do("POST", "/api/sessions/s1/mcp/reconnect", `{"server":"claude.ai Drive"}`, me)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "isn't running") {
		t.Fatalf("reconnect without an agent: %d %s", w.Code, w.Body.String())
	}
	// A browser coming back to no sign-in.
	w = s.do("POST", "/api/mcp/return", `{"query":"code=c&state=nope"}`, me)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "isn't waiting anymore") {
		t.Fatalf("return to nothing: %d %s", w.Code, w.Body.String())
	}
	// Not signed in to Collie (another browser): the page has the
	// address pasted instead.
	if w := s.do("POST", "/api/mcp/return", `{"query":"code=c&state=nope"}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("return signed out: %d %s", w.Code, w.Body.String())
	}
	// Another site can't make a signed-in browser hand Collie a code.
	w = s.do("POST", "/api/mcp/return", `{"query":"code=c&state=nope"}`, me, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") })
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-site return: %d %s", w.Code, w.Body.String())
	}
}

// Keeping a plugin's MCP server out of a project from the session turns
// its plugin off at the project's level: like that level's own page, a
// group project's needs a recent passkey check, a personal one's doesn't.
func TestMCPServerOffEndpoints(t *testing.T) {
	data := t.TempDir()
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	users, err := auth.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	owner, _ := users.EnsureBootstrapAdmin("admin")
	sb := sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: data})
	mgr := session.NewManager(session.Config{ClaudeBin: "/nonexistent/claude", CodexBin: "/nonexistent/codex", ProjectRoot: t.TempDir(), HostOwner: owner}, st, session.NewHub(), sb)
	t.Cleanup(mgr.Close)
	mgr.SetAccess(users)
	s := &testServer{Server: newServer(t, mgr, users, Options{Owner: owner, Token: "t"}), users: users, data: data, owner: owner}
	_ = users.AddPasskey(owner, webauthn.Credential{ID: []byte("c0")}, "")
	g, err := users.CreateGroup("team", owner)
	if err != nil {
		t.Fatal(err)
	}

	const linear, id = "plugin:linear:linear", "linear@" + sandbox.BuiltinMarketplace
	if err := sandbox.WritePluginSet(sb.PersonalPluginsPath(owner), sandbox.PluginSet{EnabledPlugins: map[string]bool{id: true}}); err != nil {
		t.Fatal(err)
	}
	put := func(path string, v any) {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		b, _ := json.Marshal(v)
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []model.Project{
		{ID: "gp", Name: "gp", Path: t.TempDir(), OwnerGroup: g.ID, Runtime: "container"},
		{ID: "mine", Name: "mine", Path: t.TempDir(), OwnerUser: owner, Runtime: "container"},
	} {
		st.PutProject(p)
		st.PutSession(model.Session{ID: "s-" + p.ID, ProjectID: p.ID, Owner: owner, Agent: "claude", Cwd: t.TempDir(), MCPAuth: []string{linear, "github"}})
		home := sb.HomeDir(p.ID, owner)
		put(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), map[string]any{"plugins": map[string]any{id: []map[string]string{{"scope": "user"}}}})
		put(filepath.Join(home, ".claude", "collie-plugins.json"), map[string]any{"managed": []string{id}})
	}
	secret, _ := users.NewSession(owner, "test", "")
	_, sess, _ := users.LookupSession(secret)
	s.stalePasskeyCheck(t)
	me := cookie(sessionCookie, secret)
	off := func(pid string) bool {
		set, _ := sandbox.ReadPluginSet(sb.ProjectPluginsPath(pid))
		on, found := set.EnabledPlugins[id]
		return found && !on
	}

	if w := s.do("GET", "/api/sessions/s-gp/mcp/off", "", me); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"servers":["plugin:linear:linear"]}` {
		t.Fatalf("offable: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("POST", "/api/sessions/s-gp/mcp/off", `{"server":"github"}`, me); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "doesn't come from a plugin") {
		t.Fatalf("not a plugin's: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("POST", "/api/sessions/s-gp/mcp/off", `{"server":"`+linear+`"}`, me); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "reauth") || off("gp") {
		t.Fatalf("group project, stale check: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("POST", "/api/sessions/s-mine/mcp/off", `{"server":"`+linear+`"}`, me); w.Code != 200 || !strings.Contains(w.Body.String(), id) || !off("mine") {
		t.Fatalf("personal project: %d %s", w.Code, w.Body.String())
	}
	_ = users.MarkVerified(sess.Hash)
	if w := s.do("POST", "/api/sessions/s-gp/mcp/off", `{"server":"`+linear+`"}`, me); w.Code != 200 || !off("gp") {
		t.Fatalf("group project, checked: %d %s", w.Code, w.Body.String())
	}
	if got, _ := st.Session("s-gp"); len(got.MCPAuth) != 1 || got.MCPAuth[0] != "github" {
		t.Fatalf("session lists %q", got.MCPAuth)
	}
}
