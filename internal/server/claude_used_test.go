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
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
)

// What one's Claude agents run on: one's own account by default, in each
// project and in each paddock they see, or a key found elsewhere instead.
// Everyone gets their own only, and neither a key nor the name of a
// variable, whether they are an admin, own the group, are in it, or
// neither.
func TestClaudeUsed(t *testing.T) {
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
	w := s.do("POST", "/api/paddocks", `{"name":"Client A","group":"`+g.ID+`"}`, s.signIn(t, owner.ID))
	var pd model.Paddock
	_ = json.Unmarshal(w.Body.Bytes(), &pd)
	if pd.ID == "" {
		t.Fatalf("paddock: %d %s", w.Code, w.Body.String())
	}
	for _, p := range []model.Project{
		{ID: "shop", OwnerGroup: g.ID, Runtime: "container"},
		{ID: "site", OwnerGroup: g.ID, Runtime: "container"},
		{ID: "client", OwnerGroup: g.ID, Runtime: "container", Paddock: pd.ID},
		{ID: "client-app", OwnerGroup: g.ID, Runtime: "container", Paddock: pd.ID},
		{ID: "own", OwnerUser: member.ID, Runtime: "container"},
		{ID: "tools", OwnerUser: admin.ID, Runtime: "host"},
		{ID: "home-carol", OwnerUser: member.ID, Runtime: "container", Home: true},
	} {
		p.Name, p.Path = p.ID, t.TempDir()
		s.m.Store().PutProject(p)
	}
	// Everyone has three accounts, each with their name in it, and chose
	// one for a project and one for the paddock, if they see them.
	people := map[string]string{admin.ID: "alice", owner.ID: "bob", member.ID: "carol", stranger.ID: "dave"}
	account := map[string]string{} // "<name>-<what>" → its id
	for uid, name := range people {
		for _, what := range []string{"plan", "work", "client"} {
			in := sandbox.AccountInput{Name: name + "-label-" + what, Kind: sandbox.KindAPIKey, Values: map[string]string{"ANTHROPIC_API_KEY": "sk-hush-" + name}}
			if what == "client" {
				in = sandbox.AccountInput{Name: name + "-label-" + what, Kind: sandbox.KindSubscription, Values: map[string]string{sandbox.EnvOAuthToken: "sk-ant-oat01-hush-" + name}}
			}
			id, err := sb.SaveAccount(uid, in)
			if err != nil {
				t.Fatal(err)
			}
			account[name+"-"+what] = id
		}
	}
	choose := func(uid, path, id string) int {
		t.Helper()
		return s.do("PUT", "/api/me/claude/"+path, `{"id":"`+id+`"}`, s.signIn(t, uid)).Code
	}
	for uid, name := range people {
		in := uid == owner.ID || uid == member.ID
		for path, what := range map[string]string{"projects/site": "work", "projects/client-app": "plan", "paddocks/" + pd.ID: "client"} {
			if got := choose(uid, path, account[name+"-"+what]); (got == http.StatusOK) != in {
				t.Errorf("%s chooses an account for %s: %d", name, path, got)
			}
		}
		// (Somebody else's account can't be chosen.)
		for other, theirs := range people {
			if other != uid && (choose(uid, "default", account[theirs+"-plan"]) == http.StatusOK || in && choose(uid, "projects/shop", account[theirs+"-plan"]) == http.StatusOK) {
				t.Errorf("%s can choose %s's account", name, theirs)
			}
		}
	}

	get := func(uid string) session.ClaudeUsed {
		t.Helper()
		me := s.signIn(t, uid)
		w := s.do("GET", "/api/me/claude/used", "", me)
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		// (The list of my accounts has their names; neither has a key.)
		both := strings.ToLower(w.Body.String() + s.do("GET", "/api/me/claude/accounts", "", me).Body.String())
		for _, x := range []string{"hush", "sk-ant"} {
			if strings.Contains(both, x) {
				t.Errorf("%s's answer has %q", people[uid], x)
			}
		}
		if x := strings.ToLower(w.Body.String()); strings.Contains(x, "label") || strings.Contains(x, "anthropic") || strings.Contains(x, "usage") || strings.Contains(x, "email") {
			t.Errorf("%s's answer has more than where: %s", people[uid], x)
		}
		for other, name := range people {
			if other == uid {
				continue
			}
			for _, x := range []string{name, account[name+"-plan"], account[name+"-work"], account[name+"-client"]} {
				if strings.Contains(both, x) && x != "" {
					t.Errorf("%s's answer has what is %s's (%s)", people[uid], name, x)
				}
			}
		}
		var v session.ClaudeUsed
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	on := func(name, what string) sandbox.ClaudeUse {
		return sandbox.ClaudeUse{From: sandbox.ClaudeFromAccount, Account: account[name+"-"+what]}
	}
	for _, c := range []struct {
		who, id  string
		projects []string
		paddock  bool
	}{
		{"an admin outside of the group", admin.ID, []string{"tools"}, false},
		{"the group's owner", owner.ID, []string{"shop", "site", "client", "client-app"}, true},
		{"a member", member.ID, []string{"shop", "site", "client", "client-app", "own"}, true},
		{"somebody else", stranger.ID, nil, false},
	} {
		t.Run(c.who, func(t *testing.T) {
			name := people[c.id]
			want := session.ClaudeUsed{Default: on(name, "plan"), Projects: map[string]sandbox.ClaudeUse{}, Paddocks: map[string]sandbox.ClaudeUse{}}
			every := map[string]sandbox.ClaudeUse{"shop": on(name, "plan"), "site": on(name, "work"), "client": on(name, "client"), "client-app": on(name, "plan"), "own": on(name, "plan"), "tools": on(name, "plan")}
			for _, p := range c.projects {
				want.Projects[p] = every[p]
			}
			if c.paddock {
				want.Paddocks[pd.ID] = on(name, "client")
			}
			if v := get(c.id); !reflect.DeepEqual(v, want) {
				t.Errorf("%+v\nnot %+v", v, want)
			}
		})
	}

	check := func(what string, got, want sandbox.ClaudeUse) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %+v, not %+v", what, got, want)
		}
	}
	// A key of mine wins over a plan's token; nobody else's agents have it.
	write(sb.UserEnvPath(member.ID), "ANTHROPIC_API_KEY=sk-hush-mine\n")
	v := get(member.ID)
	check("a key in My environment, over an account with a key", v.Default, on("carol", "plan"))
	check("a key in My environment, over a plan", v.Paddocks[pd.ID], sandbox.ClaudeUse{From: sandbox.ClaudeFromMine, Account: account["carol-client"]})
	check("somebody else's, with a key in mine", get(owner.ID).Paddocks[pd.ID], on("bob", "client"))
	// Deleted: told to who had it, and only where it was chosen.
	if w := s.do("DELETE", "/api/me/claude/accounts/"+account["bob-client"], "", s.signIn(t, owner.ID)); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	v = get(owner.ID)
	check("deleted, in the paddock", v.Paddocks[pd.ID], sandbox.ClaudeUse{Lost: true})
	check("deleted, in a project there", v.Projects["client"], sandbox.ClaudeUse{Lost: true})
	check("deleted, in one with a choice of its own", v.Projects["client-app"], on("bob", "plan"))
	check("deleted, a member's", get(member.ID).Projects["client"], sandbox.ClaudeUse{From: sandbox.ClaudeFromMine, Account: account["carol-client"]})

	if w := s.do("GET", "/api/me/claude/used", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d %s", w.Code, w.Body.String())
	}
}

// A sign-in that is going on is its starter's: with its id nobody else
// sees it, gives it a code or ends it, so a page may keep the id to find it
// again after a reload.
func TestSignInsAreTheirStarters(t *testing.T) {
	s := newPaddockServer(t)
	alice, _ := s.users.CreateUser("alice", "", true)
	bob, _ := s.users.CreateUser("bob", "", false)
	s.logins.put(&claudeLogin{id: "claude1", uid: bob.ID, state: "link", url: "https://claude.ai/oauth/hush"})
	s.awsLogins.put(&awsLogin{id: "aws1", uid: bob.ID, account: "a1", state: "link", url: "https://acme.awsapps.com/hush", userCode: "HUSH-HUSH", cancel: func() {}})
	s.codexLogins.put(&codexLogin{id: "codex1", uid: bob.ID, in: sandbox.SignIns{User: bob.ID}, state: "code", url: "https://auth.openai.com/hush", userCode: "HUSH-HUSH", stop: make(chan struct{})})
	s.agyLogins.put(&agyLogin{id: "agy1", uid: bob.ID, in: sandbox.SignIns{User: bob.ID}, state: "url", url: "https://accounts.google.com/hush", stop: make(chan struct{}), codes: make(chan string, 1)})
	for _, path := range []string{"/api/me/claude/login/claude1", "/api/me/claude/aws-login/aws1", "/api/me/codex/login/codex1", "/api/me/antigravity/login/agy1"} {
		me, other := s.signIn(t, bob.ID), s.signIn(t, alice.ID)
		_ = s.do("DELETE", path, "", other)
		if strings.Contains(path, "claude") || strings.Contains(path, "agy") || strings.Contains(path, "antigravity") {
			if w := s.do("POST", path+"/code", `{"code":"x"}`, other); w.Code != http.StatusNotFound {
				t.Errorf("%s: somebody else gives it a code: %d %s", path, w.Code, w.Body.String())
			}
		}
		if w := s.do("GET", path, "", other); w.Code != http.StatusNotFound || strings.Contains(strings.ToLower(w.Body.String()), "hush") {
			t.Errorf("%s: somebody else gets %d %s", path, w.Code, w.Body.String())
		}
		if w := s.do("GET", path, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: signed out: %d %s", path, w.Code, w.Body.String())
		}
		if w := s.do("GET", path, "", me); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "/hush") {
			t.Errorf("%s: its starter gets %d %s", path, w.Code, w.Body.String())
		}
	}
}
