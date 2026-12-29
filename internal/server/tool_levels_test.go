package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/session"
)

// What each level of the skills, MCP servers, plugins and variables is said
// to have: the server's to everyone, by name and number; a group's, a
// project's and a paddock's to those who see them; mine to me. Nobody gets
// what is in them, not even an admin, nor what isn't a name but an address,
// a command or a key.
func TestToolLevels(t *testing.T) {
	s := newPaddockServer(t)
	sb := s.m.Sandbox()
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Each with a secret in its definition, and in its variables' names.
	profile := func(dir, name string) {
		write(filepath.Join(dir, "claude", "skills", name+"-notes", "SKILL.md"), "hush-skill")
		write(filepath.Join(dir, "codex", "skills", name+"-notes", "SKILL.md"), "hush-skill")
		write(filepath.Join(dir, "claude", "mcp.json"), `{"mcpServers":{
			"`+name+`-tracker":{"url":"https://hush-host.example.com","headers":{"Authorization":"Bearer hush-token"}},
			"https://hush-host.example.com/mcp?key=1":{"url":"https://hush-host.example.com"},
			"hush-host.example.com":{"url":"https://hush-host.example.com"},
			"npx hush-package --token 1":{"command":"npx","args":["hush-package","--token","hush-arg"]}
		}}`)
		write(filepath.Join(dir, "codex", "config.toml"), "[mcp_servers."+name+"-search]\ncommand = \"hush-command\"\nenv = { KEY = \"hush-key\" }\n")
		write(filepath.Join(dir, "claude", "skills", "hush-0123456789abcdef0123456789abcdef", "SKILL.md"), "hush-skill")
		write(filepath.Join(dir, "claude", "settings.json"), `{"env":{"HUSH":"hush-setting"}}`)
	}
	plugins := func(name string) string {
		return `{"enabledPlugins":{"` + name + `@acme":true,"loud@acme":false,"hush@https://hush-user:hush-pass@example.com":true},"extraKnownMarketplaces":{"acme":{"source":{"source":"git","url":"https://hush-user:hush-pass@example.com/x.git"}}}}`
	}

	admin, _ := s.users.CreateUser("alice", "", true)
	owner, _ := s.users.CreateUser("bob", "", false)
	member, _ := s.users.CreateUser("carol", "", false)
	stranger, _ := s.users.CreateUser("dave", "", false)
	g, err := s.users.CreateGroup("acme", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.users.SetMember(g.ID, member.ID, auth.RoleMember); err != nil {
		t.Fatal(err)
	}
	_ = s.signIn(t, admin.ID)
	if _, err := s.m.SharedEnv(); err != nil { // (the server's profile, as it starts)
		t.Fatal(err)
	}
	profile(sb.SharedPath(), "server")
	write(sb.GlobalPluginsPath(), plugins("server-lint"))
	write(sb.SharedEnvPath(), "# hush-comment\nHUSH_ONE=hush-1\nHUSH_TWO=hush-2\n")
	profile(sb.PersonalDir(member.ID), "carol")
	write(sb.PersonalPluginsPath(member.ID), plugins("carol-lint"))
	write(sb.UserEnvPath(member.ID), "HUSH_MINE=hush-3\n")
	write(sb.GroupPluginsPath(g.ID), plugins("group-lint"))

	me := s.signIn(t, owner.ID)
	w := s.do("POST", "/api/paddocks", `{"name":"Client A","group":"`+g.ID+`"}`, me)
	var pd model.Paddock
	_ = json.Unmarshal(w.Body.Bytes(), &pd)
	if pd.ID == "" {
		t.Fatalf("paddock: %d %s", w.Code, w.Body.String())
	}
	write(sb.PaddockSecretsPath(pd.ID), "HUSH_SHARED=hush-4\n")
	write(sb.PaddockEnvPath(member.ID, pd.ID), "HUSH_A=hush-5\nHUSH_B=hush-6\n")
	p := model.Project{ID: "p1", Name: "shop", OwnerGroup: g.ID, Runtime: "container"}
	s.m.Store().PutProject(p)
	write(sb.ProjectPluginsPath(p.ID), plugins("shop-lint"))
	write(sb.ProjectEnvPath(p.ID), "HUSH_SHOP=hush-7\n")

	names := func(others int, list ...string) session.Names { return session.Names{Names: list, Others: others} }
	level := func(name string, env int) session.ProfileLevel {
		return session.ProfileLevel{
			Skills: names(1, name+"-notes"), MCP: names(3, name+"-search", name+"-tracker"),
			Plugins: &session.PluginNames{On: names(1, name+"-lint@acme"), Off: names(0, "loud@acme")}, Env: env,
		}
	}
	get := func(uid string) session.ToolLevels {
		t.Helper()
		w := s.do("GET", "/api/settings/tools", "", s.signIn(t, uid))
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if i := strings.Index(strings.ToLower(w.Body.String()), "hush"); i >= 0 {
			t.Errorf("the answer has what only the level itself may say: …%s", w.Body.String()[i:min(i+40, w.Body.Len())])
		}
		// (There is no other server whose projects couldn't be read.)
		if strings.Contains(w.Body.String(), "unread") {
			t.Errorf("something is said to be unread: %s", w.Body.String())
		}
		var v session.ToolLevels
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct {
		who                       string
		id                        string
		group, project, inPaddock bool
	}{
		{"an admin outside of the group", admin.ID, true, false, false}, // (admins see every group)
		{"the group's owner", owner.ID, true, true, true},
		{"a member", member.ID, true, true, true},
		{"somebody else", stranger.ID, false, false, false},
	} {
		t.Run(c.who, func(t *testing.T) {
			v := get(c.id)
			if !reflect.DeepEqual(v.Server, level("server", 2)) {
				t.Errorf("the server's: %+v", v.Server)
			}
			if _, ok := v.Groups[g.ID]; ok != c.group {
				t.Errorf("the group's: %v", v.Groups)
			}
			if _, ok := v.Projects[p.ID]; ok != c.project {
				t.Errorf("the project's: %v", v.Projects)
			}
			if _, ok := v.Paddocks[pd.ID]; ok != c.inPaddock {
				t.Errorf("the paddock's: %v", v.Paddocks)
			}
			mine := session.ProfileLevel{Skills: names(0, []string{}...), MCP: names(0, []string{}...), Plugins: &session.PluginNames{On: names(0, []string{}...), Off: names(0, []string{}...)}}
			if c.id == member.ID {
				mine = level("carol", 1)
			}
			if !reflect.DeepEqual(v.Me, mine) {
				t.Errorf("their own: %+v", v.Me)
			}
		})
	}

	v := get(member.ID)
	if got := v.Groups[g.ID]; got == nil || !reflect.DeepEqual(got.On, names(1, "group-lint@acme")) {
		t.Errorf("the group's: %+v", got)
	}
	if got := v.Projects[p.ID]; got.Env != 1 || got.Plugins == nil || !reflect.DeepEqual(got.Plugins.On, names(1, "shop-lint@acme")) {
		t.Errorf("the project's: %+v", got)
	}
	if got := v.Paddocks[pd.ID]; got != (session.PaddockLevel{Env: 2, Secrets: 1}) {
		t.Errorf("the paddock's: %+v", got)
	}
	// My variables for the paddock are mine: its owner sees none of theirs there.
	if got := get(owner.ID).Paddocks[pd.ID]; got != (session.PaddockLevel{Env: 0, Secrets: 1}) {
		t.Errorf("the paddock's, to its owner: %+v", got)
	}

	// What I bring in of my own is told by number too, and to me alone.
	s.m.Store().UpdatePaddock(pd.ID, func(x *model.Paddock) { x.AllowOwn = true })
	if w := s.do("PUT", "/api/paddocks/"+pd.ID+"/bring", `{"mcp":["carol-tracker"]}`, s.signIn(t, member.ID)); w.Code != http.StatusOK {
		t.Fatalf("bring: %d %s", w.Code, w.Body.String())
	}
	if got := get(member.ID).Paddocks[pd.ID]; got != (session.PaddockLevel{Env: 2, Secrets: 1, Own: 1}) {
		t.Errorf("the paddock's, one brought in: %+v", got)
	}
	if got := get(owner.ID).Paddocks[pd.ID]; got != (session.PaddockLevel{Env: 0, Secrets: 1}) {
		t.Errorf("the paddock's, to its owner, one of a member's brought in: %+v", got)
	}

	// The levels themselves stay as closed as they were.
	for _, path := range []string{"/api/profile/global/files", "/api/profile/global/file?path=claude/mcp.json", "/api/shared/plugins", "/api/shared/env"} {
		for _, uid := range []string{owner.ID, member.ID, stranger.ID} {
			if w := s.do("GET", path, "", s.signIn(t, uid)); w.Code != http.StatusForbidden {
				t.Errorf("GET %s: %d", path, w.Code)
			}
		}
	}

	// One that can't be read says so by having nothing, and breaks no other.
	write(sb.GlobalPluginsPath(), `{"enabledPlugins":{"hush`)
	write(filepath.Join(sb.SharedPath(), "claude", "mcp.json"), `{"mcpServers": hush`)
	v = get(member.ID)
	if v.Server.Plugins != nil || !reflect.DeepEqual(v.Server.MCP, names(0, "server-search")) || !reflect.DeepEqual(v.Me, level("carol", 1)) {
		t.Errorf("with broken files: %+v", v)
	}
}

// Nobody who isn't signed in gets any of it.
func TestToolLevelsSignedOut(t *testing.T) {
	s := newPaddockServer(t)
	if _, err := s.users.CreateUser("alice", "", true); err != nil {
		t.Fatal(err)
	}
	if w := s.do("GET", "/api/settings/tools", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("%d %s", w.Code, w.Body.String())
	}
}
