package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/session"
)

// What one's agents use on GitHub: their own connection by default, in each
// project and in each paddock they see, or a token in a variable instead,
// which is what their processes really get. Everyone gets their own only,
// without a token, the name of a variable, or anything of the GitHub App
// but what choosing its repositories takes; and GitHub isn't asked.
func TestGitHubUsed(t *testing.T) {
	s := newPaddockServer(t)
	sb := s.m.Sandbox()
	var asked atomic.Int32
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		http.Error(w, "{}", http.StatusNotFound)
	}))
	t.Cleanup(gh.Close)
	svc := github.New(github.Config{DataDir: s.data, UserDir: sb.UserDir, PaddockOf: s.m.ProjectPaddock, PaddockFits: s.m.PaddockGitHubFits, Web: gh.URL, API: gh.URL, Client: gh.Client()})
	s.opt.GitHub = svc
	s.m.SetGitHub(svc)
	sb.SetGitHub(svc)
	write := func(path string, v any) {
		t.Helper()
		b, isText := v.(string)
		if !isText {
			x, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			b = string(x)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(s.data, "github", "app.json"), github.App{ID: 990017, Slug: "collie-box", Name: "Collie (box)", Owner: "hush-owner", OwnerType: "Organization",
		HTMLURL: "https://github.com/apps/collie-box", ClientID: "Iv1.hush-client", ClientSecret: "hush-secret", CreatedAt: 1, CreatedBy: "hush-creator"})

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
		{ID: "docs", OwnerGroup: g.ID, Runtime: "container"},
		{ID: "client", OwnerGroup: g.ID, Runtime: "container", Paddock: pd.ID},
		{ID: "own", OwnerUser: member.ID, Runtime: "container"},
	} {
		p.Name, p.Path = p.ID, t.TempDir()
		s.m.Store().PutProject(p)
	}
	// Everyone has two connections, each with their name in it, and a third
	// GitHub no longer takes.
	type account struct {
		Conns    []github.Conn     `json:"conns"`
		Default  string            `json:"default"`
		Projects map[string]string `json:"projects"`
		Paddocks map[string]string `json:"paddocks"`
	}
	token := func(name string) string { return "ghp_hush" + name + strings.Repeat("0", 30) }
	accounts := map[string]*account{}
	save := func(uid string) { write(filepath.Join(sb.UserDir(uid), "github.json"), accounts[uid]) }
	people := map[string]string{admin.ID: "alice", owner.ID: "bob", member.ID: "carol", stranger.ID: "dave"}
	for uid, name := range people {
		conn := func(what, broken string) github.Conn {
			return github.Conn{ID: name + "-" + what, Kind: github.KindToken, Label: name + "-label-" + what, Login: name + "-" + what, AccessToken: token(name + what), ConnectedAt: 1, Broken: broken}
		}
		accounts[uid] = &account{Conns: []github.Conn{conn("one", ""), conn("two", ""), conn("gone", "GitHub no longer accepts it")},
			Default: name + "-one", Projects: map[string]string{"site": name + "-two", "docs": github.None}, Paddocks: map[string]string{}}
		save(uid)
	}

	get := func(uid string) session.GitHubUsed {
		t.Helper()
		me := s.signIn(t, uid)
		w := s.do("GET", "/api/me/github/used", "", me)
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		// (The list of my connections has their names, and of the app what it had.)
		conns := s.do("GET", "/api/me/github", "", me)
		both := strings.ToLower(w.Body.String() + conns.Body.String())
		for _, x := range []string{"hush", "990017", "iv1.", "settingsurl", "/settings/apps/", "gh_token", "github_token"} {
			if i := strings.Index(both, x); i >= 0 {
				t.Errorf("%s's answer has %q: …%s", people[uid], x, both[max(0, i-40):min(i+40, len(both))])
			}
		}
		for other, name := range people {
			if other != uid && strings.Contains(both, name) {
				t.Errorf("%s's answer has what is %s's", people[uid], name)
			}
		}
		var app struct {
			App map[string]string `json:"app"`
		}
		_ = json.Unmarshal(conns.Body.Bytes(), &app)
		if want := map[string]string{"name": "Collie (box)", "url": "https://github.com/apps/collie-box", "installUrl": "https://github.com/apps/collie-box/installations/new"}; !reflect.DeepEqual(app.App, want) {
			t.Errorf("%s is told of the app: %v", people[uid], app.App)
		}
		var v session.GitHubUsed
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		// It is what their processes get.
		for pid, u := range v.Projects {
			tok := sb.GitHubTokenFor(pid, uid)
			var mine string
			for _, c := range accounts[uid].Conns {
				if c.ID == u.Conn {
					mine = c.AccessToken
				}
			}
			switch {
			case u.From == "" && tok != "", u.From == session.GitHubUsedFrom && tok != mine, u.From != "" && tok == "", u.From != "" && u.From != session.GitHubUsedFrom && tok != token(u.From):
				t.Errorf("%s in %s: said to be %+v, which isn't what the agents get", people[uid], pid, u)
			}
		}
		return v
	}
	use := func(name, what string) session.GitHubUse {
		return session.GitHubUse{From: session.GitHubUsedFrom, Conn: name + "-" + what}
	}
	for _, c := range []struct {
		who, id  string
		projects []string
		paddock  bool
	}{
		{"an admin outside of the group", admin.ID, nil, false},
		{"the group's owner", owner.ID, []string{"shop", "site", "docs", "client"}, true},
		{"a member", member.ID, []string{"shop", "site", "docs", "client", "own"}, true},
		{"somebody else", stranger.ID, nil, false},
	} {
		t.Run(c.who, func(t *testing.T) {
			name := people[c.id]
			want := session.GitHubUsed{Default: use(name, "one"), Projects: map[string]session.GitHubUse{}, Paddocks: map[string]session.GitHubUse{}}
			every := map[string]session.GitHubUse{"shop": use(name, "one"), "site": use(name, "two"), "docs": {}, "client": {}, "own": use(name, "one")}
			for _, p := range c.projects {
				want.Projects[p] = every[p]
			}
			if c.paddock {
				want.Paddocks[pd.ID] = session.GitHubUse{}
			}
			if v := get(c.id); !reflect.DeepEqual(v, want) {
				t.Errorf("%+v\nnot %+v", v, want)
			}
		})
	}

	// Of a variable, where it is: over the connection, or for want of one.
	check := func(what string, got, want session.GitHubUse) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %+v, not %+v", what, got, want)
		}
	}
	set := func(path, from string) { write(path, "GH_TOKEN="+token(from)+"\n") }
	set(sb.SharedEnvPath(), "server")
	v := get(member.ID)
	check("a connection, and a token of the server's", v.Default, use("carol", "one"))
	check("no connection, and a token of the server's", v.Projects["docs"], session.GitHubUse{From: "server"})
	check("in a paddock, a token of the server's", v.Projects["client"], session.GitHubUse{})
	set(sb.ProjectEnvPath("shop"), "project")
	for _, uid := range []string{owner.ID, member.ID} {
		check("a token in the project's secrets", get(uid).Projects["shop"], session.GitHubUse{From: "project", Conn: people[uid] + "-one"})
	}
	set(sb.UserEnvPath(member.ID), "mine")
	v = get(member.ID)
	check("a token in My environment", v.Default, session.GitHubUse{From: "mine", Conn: "carol-one"})
	check("a token in My environment, where none is chosen", v.Projects["docs"], session.GitHubUse{From: "mine"})
	check("a token in My environment and the project's secrets", v.Projects["shop"], session.GitHubUse{From: "project", Conn: "carol-one"})
	check("in a paddock, a token in My environment", v.Projects["client"], session.GitHubUse{})
	check("somebody else's, with a token in mine", get(owner.ID).Default, use("bob", "one"))

	// In a paddock: the connection for it, my variables there, its secrets.
	accounts[member.ID].Paddocks[pd.ID] = "carol-two"
	save(member.ID)
	v = get(member.ID)
	check("the paddock's connection", v.Paddocks[pd.ID], use("carol", "two"))
	check("the paddock's connection, in a project there", v.Projects["client"], use("carol", "two"))
	set(sb.PaddockEnvPath(member.ID, pd.ID), "my-variables")
	v = get(member.ID)
	check("a token in my variables for it", v.Paddocks[pd.ID], session.GitHubUse{From: "my-variables", Conn: "carol-two"})
	check("a token in my variables for it, in a project there", v.Projects["client"], session.GitHubUse{From: "my-variables", Conn: "carol-two"})
	pd.GitHubFitOnly = true
	s.m.Store().PutPaddock(pd)
	v = get(member.ID)
	check("only ones that fit, and this wasn't found to", v.Paddocks[pd.ID], session.GitHubUse{Conn: "carol-two", Off: "fit"})
	check("only ones that fit, in a project there", v.Projects["client"], session.GitHubUse{Conn: "carol-two", Off: "fit"})
	set(sb.PaddockSecretsPath(pd.ID), "paddock")
	check("a token in the paddock's secrets", get(owner.ID).Paddocks[pd.ID], session.GitHubUse{From: "paddock"})
	check("a token in the paddock's secrets, in a project there", get(member.ID).Projects["client"], session.GitHubUse{From: "paddock", Conn: "carol-two", Off: "fit"})

	// One GitHub no longer takes isn't used.
	accounts[owner.ID].Default = "bob-gone"
	save(owner.ID)
	v = get(owner.ID)
	check("a broken connection, and a token of the server's", v.Default, session.GitHubUse{From: "server", Conn: "bob-gone", Off: "broken"})
	_ = os.Remove(sb.SharedEnvPath())
	check("a broken connection", get(owner.ID).Default, session.GitHubUse{Conn: "bob-gone", Off: "broken"})

	if n := asked.Load(); n != 0 {
		t.Errorf("GitHub was asked %d times", n)
	}
	if w := s.do("GET", "/api/me/github/used", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d %s", w.Code, w.Body.String())
	}
	// The app's own page stays the admins'.
	for uid, name := range people {
		if w := s.do("GET", "/api/admin/github", "", s.signIn(t, uid)); (w.Code == http.StatusOK) != (uid == admin.ID) {
			t.Errorf("the app's page, for %s: %d", name, w.Code)
		}
	}
	s.opt.GitHub = nil
	if w := s.do("GET", "/api/me/github/used", "", s.signIn(t, member.ID)); w.Code != http.StatusNotFound {
		t.Errorf("without GitHub: %d %s", w.Code, w.Body.String())
	}
}
