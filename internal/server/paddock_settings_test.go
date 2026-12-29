package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
)

// What nobody but whom it is for may read of a paddock has one of these
// words in it: "hush" what is the paddock's, "sesame" the values of its
// secrets, and "own-<name>" what is one member's.
const (
	hush   = "hush"
	sesame = "sesame"
)

// paddockPeople are those a paddock's settings tell apart, on a server with
// a group's paddock ("team") and one of bob's own ("bobs"), both with
// something set everywhere, by its owners and by everyone who is in it:
//
//	carol owns the group
//	bob   is in it
//	erin  is in it, and an admin
//	alice is an admin, and not in it
//	dave  is neither
func paddockPeople(t *testing.T) (*testServer, map[string]reqOpt) {
	t.Helper()
	s := newPaddockServer(t)
	sb := s.m.Sandbox()
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/user/repos" {
			_, _ = w.Write([]byte(`[{"full_name":"hush-org/shop","owner":{"login":"hush-org"}}]`))
			return
		}
		http.Error(w, "{}", http.StatusNotFound)
	}))
	t.Cleanup(gh.Close)
	svc := github.New(github.Config{DataDir: s.data, UserDir: sb.UserDir, PaddockOf: s.m.ProjectPaddock, PaddockFits: s.m.PaddockGitHubFits, Web: gh.URL, API: gh.URL, Client: gh.Client()})
	s.opt.GitHub = svc
	s.m.SetGitHub(svc)
	sb.SetGitHub(svc)
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	ids := map[string]string{}
	for _, name := range []string{"alice", "bob", "carol", "dave", "erin"} {
		u, err := s.users.CreateUser(name, "", name == "alice" || name == "erin")
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = u.ID
	}
	g, err := s.users.CreateGroup("acme", ids["carol"])
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bob", "erin"} {
		if err := s.users.SetMember(g.ID, ids[name], "member"); err != nil {
			t.Fatal(err)
		}
	}
	if err := sandbox.WritePluginSet(sb.GroupPluginsPath(g.ID), sandbox.PluginSet{EnabledPlugins: map[string]bool{"hush-one@m1": true, "hush-two@m1": true}}); err != nil {
		t.Fatal(err)
	}
	pd := model.Paddock{Name: "hush client", NetAllow: []string{"hush.example.com", "hush.example.net"}, GitHubOwners: []string{"hush-org"}, AllowOwn: true, AllowConnectors: true, CreatedAt: 1, UpdatedAt: 1}
	pd.ID, pd.OwnerGroup, pd.GroupPlugins = "team", g.ID, []string{"hush-one@m1"}
	s.m.Store().PutPaddock(pd)
	pd.ID, pd.OwnerGroup, pd.OwnerUser, pd.GroupPlugins = "bobs", "", ids["bob"], nil
	s.m.Store().PutPaddock(pd)
	s.m.Store().PutProject(model.Project{ID: "shop", Name: "hush shop", Path: t.TempDir(), OwnerGroup: g.ID, Runtime: "container", Paddock: "team", Network: model.NetAllowlist})
	for _, id := range []string{"team", "bobs"} {
		if _, err := sb.SetPaddockSecrets(id, map[string]string{"HUSH_API_KEY": sesame + "-1", "HUSH_REGION": sesame + "-2"}, nil); err != nil {
			t.Fatal(err)
		}
		s.m.Store().UpdatePaddock(id, func(p *model.Paddock) { p.Secrets = []string{"HUSH_API_KEY", "HUSH_REGION"} })
	}
	as := map[string]reqOpt{}
	for name, uid := range ids {
		as[name] = s.signIn(t, uid)
		in := []string{"team"}
		if name == "alice" || name == "dave" {
			in = nil
		} else if name == "bob" {
			in = append(in, "bobs")
		}
		write(filepath.Join(sb.PersonalDir(uid), "claude", "mcp.json"), `{"mcpServers":{"own-`+name+`-server":{"command":"x"},"own-`+name+`-other":{"command":"y"}}}`)
		conn := github.Conn{ID: "own-" + name + "-conn", Kind: github.KindToken, Label: "own-" + name, Login: "own-" + name, AccessToken: "ghp_" + strings.Repeat("0", 36), ConnectedAt: 1}
		two := conn
		two.ID, two.Login = "own-"+name+"-two", "own-"+name+"-two"
		chosen := map[string]string{}
		for _, id := range in {
			chosen[id] = conn.ID
			write(sb.PaddockEnvPath(uid, id), "OWN_VAR=own-"+name+"\n")
			setVerifiedAt(t, s, time.Now())
			if w := s.do("PUT", "/api/paddocks/"+id+"/bring", `{"mcp":["own-`+name+`-server"],"connectors":true}`, as[name]); w.Code != http.StatusOK {
				t.Fatalf("%s brings a server into %s: %d %s", name, id, w.Code, w.Body)
			}
			if _, err := s.m.SetAnswerRules(uid, id, []session.AnswerRuleIn{{Text: "own-" + name}}, true); err != nil {
				t.Fatal(err)
			}
		}
		b, _ := json.Marshal(map[string]any{"conns": []github.Conn{conn, two}, "paddocks": chosen})
		write(filepath.Join(sb.UserDir(uid), "github.json"), string(b))
	}
	return s, as
}

// sees and owns: whether they are in the paddock, and may change it.
func sees(who, id string) bool {
	return who == "bob" || id == "team" && (who == "carol" || who == "erin")
}
func owns(who, id string) bool { return id == "team" && who == "carol" || id == "bobs" && who == "bob" }

var everybody = []string{"alice", "bob", "carol", "dave", "erin"}

// state is what is set for the paddock and by everyone in it, to tell
// whether a request changed anything.
func (s *testServer) paddockState(t *testing.T, id string) string {
	t.Helper()
	pd, _ := s.m.Store().Paddock(id)
	pd.UpdatedAt = 0
	b, _ := json.Marshal(pd)
	out := string(b)
	for _, dir := range []string{"paddocks/" + id, "users"} {
		_ = filepath.WalkDir(filepath.Join(s.data, dir), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				c, _ := os.ReadFile(p)
				out += "\n" + p + ": " + string(c)
			}
			return nil
		})
	}
	return out
}

// Each of a paddock's settings is one's to change by oneself, sent alone,
// and only by its owners; what each member chose there is theirs alone.
// Being an admin counts for nothing. Whoever isn't in it hears that there is
// no such paddock.
func TestPaddockSettingsByRole(t *testing.T) {
	s, as := paddockPeople(t)
	for _, c := range []struct {
		method, path, body string
		owners             bool // only its owners; else everyone in it
	}{
		{"PUT", "/env", `{"env":"A=1\n"}`, false},
		{"PUT", "/bring", `{"mcp":[]}`, false},
		{"PUT", "/bring", `{"connectors":false}`, false},
		{"PUT", "/github", `{"id":"none"}`, false},
		{"PATCH", "", `{"name":"other"}`, true},
		{"PATCH", "", `{"netAllow":["example.org"]}`, true},
		{"PATCH", "", `{"homeNet":"internet"}`, true},
		{"PATCH", "", `{"githubFitOnly":true}`, true},
		{"PATCH", "", `{"allowOwn":false}`, true},
		{"PATCH", "", `{"allowConnectors":false}`, true},
		{"PATCH", "", `{"groupPlugins":[]}`, true},
		{"PUT", "/secrets", `{"set":{"NEW_KEY":"x"}}`, true},
		{"PUT", "/secrets", `{"remove":["HUSH_REGION"]}`, true},
		{"GET", "/owners", "", true},
		{"POST", "/owners", `{"owners":[]}`, true},
		{"GET", "/github/members", "", true},
		{"DELETE", "", "", true},
		{"GET", "/env", "", false},
		{"GET", "/secrets", "", false},
		{"GET", "/bring", "", false},
		{"GET", "/plugins", "", false},
		{"GET", "/github", "", false},
		{"GET", "/sign-ins", "", false},
	} {
		for _, id := range []string{"team", "bobs"} {
			for _, who := range everybody {
				may := sees(who, id) && (!c.owners || owns(who, id))
				if may && c.method == "DELETE" {
					continue // (below)
				}
				setVerifiedAt(t, s, time.Now())
				before := s.paddockState(t, id)
				w := s.do(c.method, "/api/paddocks/"+id+c.path, c.body, as[who])
				after := s.paddockState(t, id)
				what := fmt.Sprintf("%s: %s %s%s %s", who, c.method, id, c.path, c.body)
				switch {
				case may && w.Code != http.StatusOK:
					t.Errorf("%s: %d %s", what, w.Code, w.Body)
				case !sees(who, id) && w.Code != http.StatusNotFound:
					t.Errorf("%s: a stranger is told %d %s", what, w.Code, w.Body)
				case sees(who, id) && !may && (w.Code != http.StatusForbidden || reauthAsked(w)):
					t.Errorf("%s: a member is told %d %s", what, w.Code, w.Body)
				}
				if (!may || c.method == "GET") && before != after {
					t.Errorf("%s changed\n%s\nto\n%s", what, before, after)
				}
				if may && c.method != "GET" && before == after && c.path != "/owners" && c.body != `{"groupPlugins":[]}` {
					t.Errorf("%s changed nothing", what)
				}
				if may && c.method == "PATCH" { // for the next one
					was, _ := s.m.Store().Paddock(id)
					s.m.Store().UpdatePaddock(id, func(p *model.Paddock) {
						*p = was
						p.Name, p.NetAllow, p.HomeNet, p.GitHubFitOnly, p.AllowOwn, p.AllowConnectors = "hush client", []string{"hush.example.com"}, "", false, true, true
					})
				}
			}
		}
	}
	// Deleted by its owner, once nothing is in it.
	if w := s.do("DELETE", "/api/paddocks/team", "", as["carol"]); w.Code == http.StatusOK {
		t.Error("deleted with a project in it")
	}
	s.m.Store().UpdateProject("shop", func(p *model.Project) { p.Paddock = "" })
	if w := s.do("DELETE", "/api/paddocks/team", "", as["carol"]); w.Code != http.StatusOK {
		t.Errorf("deleted by its owner: %d %s", w.Code, w.Body)
	}
	// Made by a group's owners only, and for oneself by everyone.
	g := s.users.Groups()[0].ID
	for who, code := range map[string]int{"alice": 404, "bob": 403, "carol": 200, "dave": 404, "erin": 403} {
		if w := s.do("POST", "/api/paddocks", `{"name":"New","group":"`+g+`"}`, as[who]); w.Code != code {
			t.Errorf("%s makes one for the group: %d %s", who, w.Code, w.Body)
		}
		if w := s.do("POST", "/api/paddocks", `{"name":"New"}`, as[who]); w.Code != http.StatusOK {
			t.Errorf("%s makes their own: %d %s", who, w.Code, w.Body)
		}
	}
}

// Nothing any answer has tells anyone of a paddock what isn't theirs to
// know: strangers and admins nothing at all, its members no value of its
// secrets and nothing another member chose, its owners neither. That goes
// for what the lists of Settings are filled from, for refusals, and for what
// is answered when something changed meanwhile.
func TestPaddockSettingsTellNobody(t *testing.T) {
	s, as := paddockPeople(t)
	for _, who := range everybody {
		type answer struct{ what, text string }
		var got []answer
		ask := func(method, path, body string) string {
			setVerifiedAt(t, s, time.Now())
			w := s.do(method, path, body, as[who])
			got = append(got, answer{fmt.Sprintf("%s %s %s (%d)", method, path, body, w.Code), strings.ToLower(w.Body.String())})
			return w.Body.String()
		}
		for _, p := range []string{"/api/state", "/api/paddocks", "/api/me/github", "/api/me/github/used", "/api/me/claude", "/api/me/claude/used", "/api/me/home-answers", "/api/me/env"} {
			ask("GET", p, "")
		}
		// (A group's own plugins are the group's, for admins to read too.
		// Which of them come into the paddock isn't.)
		var levels map[string]json.RawMessage
		if err := json.Unmarshal([]byte(ask("GET", "/api/settings/tools", "")), &levels); err != nil || len(levels["paddocks"]) == 0 {
			t.Fatalf("%s gets %v (%v)", who, levels, err)
		}
		delete(levels, "groups")
		rest, _ := json.Marshal(levels)
		got[len(got)-1].text = strings.ToLower(string(rest))
		var secrets []string
		for _, id := range []string{"team", "bobs"} {
			at := "/api/paddocks/" + id
			for _, p := range []string{"/github", "/env", "/env?names=1", "/bring", "/plugins", "/owners", "/github/members", "/sign-ins"} {
				ask("GET", at+p, "")
			}
			secrets = append(secrets, ask("GET", at+"/secrets", ""))
			// What another device has changed meanwhile.
			for _, x := range [][3]string{
				{"PATCH", "", `{"name":"x","was":{"name":"y"}}`},
				{"PATCH", "", `{"netAllow":["example.org"],"was":{"netAllow":[]}}`},
				{"PATCH", "", `{"groupPlugins":["other@m1"],"was":{"groupPlugins":[]}}`},
				{"PUT", "/secrets", `{"set":{"HUSH_API_KEY":"x"},"was":{"HUSH_API_KEY":""}}`},
				{"PUT", "/env", `{"env":"A=1\n","was":""}`},
				{"PUT", "/bring", `{"mcp":[],"was":{"mcp":["another"]}}`},
				{"PUT", "/github", `{"id":"own-` + who + `-two","was":"another"}`},
			} {
				body := ask(x[0], at+x[1], x[2])
				if x[1] == "/secrets" {
					secrets = append(secrets, body)
				}
			}
		}
		for _, a := range got {
			if strings.Contains(a.text, sesame) {
				t.Errorf("%s reads a secret's value in %s: %s", who, a.what, a.text)
			}
			if (who == "alice" || who == "dave") && strings.Contains(a.text, hush) {
				t.Errorf("%s, who isn't in it, reads of it in %s: %s", who, a.what, a.text)
			}
			for _, other := range everybody {
				if other != who && strings.Contains(a.text, "own-"+other) {
					t.Errorf("%s reads what is %s's in %s: %s", who, other, a.what, a.text)
				}
			}
			if strings.Contains(a.what, "names=1") && strings.Contains(a.text, "own-") {
				t.Errorf("%s asks for the names alone, and gets %s", who, a.text)
			}
		}
		// Which value a secret has is told apart only for who may change it.
		if all := strings.Join(secrets, "\n"); strings.Contains(all, "revs") != (who == "carol" || who == "bob") {
			t.Errorf("%s gets %s", who, all)
		}
	}
	if w := s.do("GET", "/api/paddocks/team/secrets", "", as["bob"]); strings.Contains(w.Body.String(), "revs") || !strings.Contains(w.Body.String(), "HUSH_API_KEY") {
		t.Errorf("a member gets %s", w.Body)
	}
}

// What lets more out of a paddock takes a passkey check of the last two
// minutes, sent alone as with everything else; a host taken off, a secret
// removed and the paddock deleted one of the last quarter of an hour; what
// lets less out none.
func TestPaddockSettingsPasskey(t *testing.T) {
	s, as := paddockPeople(t)
	const quarter, two, none = 15 * time.Minute, moveCheck, time.Duration(0)
	for _, c := range []struct {
		who, method, path, body string
		check                   time.Duration
		was                     func(p *model.Paddock)
	}{
		{"bob", "PUT", "team/bring", `{"mcp":["own-bob-server"]}`, none, nil}, // (as it is)
		{"bob", "PUT", "team/bring", `{"connectors":true}`, none, nil},        // (as it is)
		{"carol", "PATCH", "team", `{"name":"other"}`, none, nil},
		{"carol", "PATCH", "team", `{"homeNet":"internet"}`, two, nil},
		{"carol", "PATCH", "team", `{"homeNet":""}`, none, func(p *model.Paddock) { p.HomeNet = model.PaddockInternet }},
		{"carol", "PATCH", "team", `{"netAllow":["hush.example.com","hush.example.net","example.org"]}`, two, nil},
		{"carol", "PATCH", "team", `{"netAllow":["example.org"]}`, two, nil},
		{"carol", "PATCH", "team", `{"netAllow":["hush.example.com"]}`, quarter, nil},
		{"carol", "PATCH", "team", `{"githubFitOnly":true}`, none, nil},
		{"carol", "PATCH", "team", `{"githubFitOnly":false}`, two, func(p *model.Paddock) { p.GitHubFitOnly = true }},
		{"carol", "PATCH", "team", `{"allowOwn":false}`, none, nil},
		{"carol", "PATCH", "team", `{"allowOwn":true}`, two, func(p *model.Paddock) { p.AllowOwn = false }},
		{"carol", "PATCH", "team", `{"allowConnectors":false}`, none, nil},
		{"carol", "PATCH", "team", `{"allowConnectors":true}`, two, func(p *model.Paddock) { p.AllowConnectors = false }},
		{"carol", "PATCH", "team", `{"groupPlugins":[]}`, none, nil},
		{"carol", "PUT", "team/secrets", `{"set":{"HUSH_API_KEY":"x"}}`, two, nil},
		{"carol", "PUT", "team/secrets", `{"remove":["NO_SUCH_KEY"]}`, quarter, nil},
		{"carol", "POST", "team/owners", `{"owners":["hush-org"]}`, two, nil},
		{"bob", "PUT", "team/env", `{"env":"A=1\n"}`, two, nil},
		{"bob", "PUT", "team/github", `{"id":"own-bob-two"}`, two, nil},
		{"bob", "PUT", "team/github", `{"id":"none"}`, none, nil},
	} {
		what := fmt.Sprintf("%s: %s %s %s", c.who, c.method, c.path, c.body)
		if c.was != nil {
			s.m.Store().UpdatePaddock("team", c.was)
		}
		was, _ := s.m.Store().Paddock("team")
		for _, x := range []struct {
			ago  time.Duration
			asks bool
		}{{24 * time.Hour, c.check > 0}, {quarter + time.Second, c.check > 0}, {quarter - time.Minute, c.check == two}, {two + time.Second, c.check == two}, {0, false}} {
			setVerifiedAt(t, s, time.Now().Add(-x.ago))
			before := s.paddockState(t, "team")
			w := s.do(c.method, "/api/paddocks/"+c.path, c.body, as[c.who])
			if reauthAsked(w) != x.asks || !x.asks && w.Code != http.StatusOK {
				t.Errorf("%s, checked %s ago: %d %s", what, x.ago, w.Code, w.Body)
			}
			if x.asks && s.paddockState(t, "team") != before {
				t.Errorf("%s changed something before the check", what)
			}
			s.m.Store().UpdatePaddock("team", func(p *model.Paddock) { *p = was })
		}
		s.m.Store().UpdatePaddock("team", func(p *model.Paddock) {
			p.HomeNet, p.GitHubFitOnly, p.AllowOwn, p.AllowConnectors = "", false, true, true
		})
	}

	// Of my own, on takes a check and off none.
	for _, c := range []struct{ on, off string }{{`{"mcp":["own-bob-server","own-bob-other"]}`, `{"mcp":[]}`}, {`{"connectors":true}`, `{"connectors":false}`}} {
		setVerifiedAt(t, s, time.Now().Add(-24*time.Hour))
		if w := s.do("PUT", "/api/paddocks/team/bring", c.off, as["bob"]); w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", c.off, w.Code, w.Body)
		}
		setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
		if w := s.do("PUT", "/api/paddocks/team/bring", c.on, as["bob"]); !reauthAsked(w) {
			t.Errorf("%s: %d %s", c.on, w.Code, w.Body)
		}
		setVerifiedAt(t, s, time.Now())
		if w := s.do("PUT", "/api/paddocks/team/bring", c.on, as["bob"]); w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", c.on, w.Code, w.Body)
		}
	}

	// Making one, and deleting it.
	for _, x := range []struct {
		body string
		asks bool
	}{{`{"name":"New"}`, false}, {`{"name":"New","netAllow":[]}`, false}, {`{"name":"New","netAllow":["example.org"]}`, true}} {
		setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
		w := s.do("POST", "/api/paddocks", x.body, as["dave"])
		if reauthAsked(w) != x.asks || !x.asks && w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", x.body, w.Code, w.Body)
		}
	}
	setVerifiedAt(t, s, time.Now().Add(-quarter-time.Second))
	if w := s.do("DELETE", "/api/paddocks/bobs", "", as["bob"]); !reauthAsked(w) {
		t.Errorf("deleted without a check: %d %s", w.Code, w.Body)
	}
	if _, there := s.m.Store().Paddock("bobs"); !there {
		t.Fatal("it is gone")
	}
	setVerifiedAt(t, s, time.Now().Add(-quarter+time.Minute))
	if w := s.do("DELETE", "/api/paddocks/bobs", "", as["bob"]); w.Code != http.StatusOK {
		t.Errorf("deleted with a check: %d %s", w.Code, w.Body)
	}
}

// Two devices at once: what one saved isn't lost to the other, which hears
// what there is now. What the other didn't touch is none of its matter.
func TestPaddockSettingsChangedMeanwhile(t *testing.T) {
	s, as := paddockPeople(t)
	send := func(who, method, path, body string, code int, now string) string {
		t.Helper()
		setVerifiedAt(t, s, time.Now())
		before := s.paddockState(t, "team")
		w := s.do(method, "/api/paddocks/team"+path, body, as[who])
		if w.Code != code {
			t.Fatalf("%s: %s %s %s: %d %s", who, method, path, body, w.Code, w.Body)
		}
		if code == http.StatusConflict {
			if s.paddockState(t, "team") != before {
				t.Errorf("%s %s changed something", path, body)
			}
			if !strings.Contains(w.Body.String(), now) {
				t.Errorf("%s %s: the answer is %s, without %s", path, body, w.Body, now)
			}
		}
		return w.Body.String()
	}
	patch := func(body string, code int, now string) { t.Helper(); send("carol", "PATCH", "", body, code, now) }
	pd := func() model.Paddock { p, _ := s.m.Store().Paddock("team"); return p }

	patch(`{"name":"mine","was":{"name":"another"}}`, 409, `"now":{"id":"team","name":"hush client"`)
	patch(`{"netAllow":["example.org"],"was":{"netAllow":["hush.example.com"]}}`, 409, `"netAllow":["hush.example.com","hush.example.net"]`)
	patch(`{"homeNet":"internet","was":{"homeNet":"internet"}}`, 409, `"id":"team"`)
	patch(`{"groupPlugins":["hush-two@m1"],"was":{"groupPlugins":[]}}`, 409, `"groupPlugins":["hush-one@m1"]`)
	// (One switch is as it is to be, whoever turned it.)
	patch(`{"allowOwn":true,"was":{"allowOwn":false}}`, 200, "")
	patch(`{"githubFitOnly":false,"was":{"githubFitOnly":true}}`, 200, "")
	// What the page says nothing of may have changed: only what it sends is
	// taken from it. The order of hosts is no change.
	patch(`{"name":"mine","was":{"name":"hush client"}}`, 200, "")
	patch(`{"netAllow":["hush.example.com"],"was":{"netAllow":["hush.example.net","hush.example.com"]}}`, 200, "")
	if p := pd(); p.Name != "mine" || !slices.Equal(p.NetAllow, []string{"hush.example.com"}) || !p.AllowOwn || !p.AllowConnectors || p.HomeNet != "" || len(p.GroupPlugins) != 1 {
		t.Errorf("now %+v", p)
	}

	// Secrets: one that has another value by now, is there or is gone.
	revs := func(body string) map[string]string {
		var v struct {
			Revs map[string]string
			Now  struct{ Revs map[string]string }
		}
		_ = json.Unmarshal([]byte(body), &v)
		if v.Now.Revs != nil {
			return v.Now.Revs
		}
		return v.Revs
	}
	value := func(k string) string {
		b, _ := os.ReadFile(s.m.Sandbox().PaddockSecretsPath("team"))
		return sandbox.ParseEnv(string(b))[k]
	}
	was := revs(send("carol", "GET", "/secrets", "", 200, ""))
	if len(was) != 2 || was["HUSH_API_KEY"] == "" || was["HUSH_API_KEY"] == was["HUSH_REGION"] {
		t.Fatalf("the values are told apart by %v", was)
	}
	set := func(k, v, was string) string {
		return `{"set":{"` + k + `":"` + v + `"},"was":{"` + k + `":"` + was + `"}}`
	}
	send("carol", "PUT", "/secrets", set("HUSH_API_KEY", "two", was["HUSH_API_KEY"]), 200, "")
	now := revs(send("carol", "PUT", "/secrets", set("HUSH_API_KEY", "three", was["HUSH_API_KEY"]), 409, `"keys":["HUSH_API_KEY","HUSH_REGION"]`))
	if value("HUSH_API_KEY") != "two" || now["HUSH_API_KEY"] == was["HUSH_API_KEY"] || now["HUSH_REGION"] != was["HUSH_REGION"] {
		t.Errorf("%s, %v became %v", value("HUSH_API_KEY"), was, now)
	}
	send("carol", "PUT", "/secrets", `{"remove":["HUSH_API_KEY"],"was":{"HUSH_API_KEY":"`+was["HUSH_API_KEY"]+`"}}`, 409, "")
	send("carol", "PUT", "/secrets", set("HUSH_REGION", "new", ""), 409, "") // (typed as a new one)
	send("carol", "PUT", "/secrets", `{"remove":["HUSH_API_KEY"],"was":{"HUSH_API_KEY":"`+now["HUSH_API_KEY"]+`"}}`, 200, "")
	send("carol", "PUT", "/secrets", `{"remove":["HUSH_API_KEY"],"was":{"HUSH_API_KEY":"`+now["HUSH_API_KEY"]+`"}}`, 200, "") // (gone, as it is to be)
	send("carol", "PUT", "/secrets", set("HUSH_API_KEY", "four", now["HUSH_API_KEY"]), 409, `"keys":["HUSH_REGION"]`)
	send("carol", "PUT", "/secrets", set("HUSH_API_KEY", "four", ""), 200, "")
	if value("HUSH_API_KEY") != "four" || value("HUSH_REGION") != sesame+"-2" {
		t.Errorf("%q, %q", value("HUSH_API_KEY"), value("HUSH_REGION"))
	}

	// Of my own: variables, what comes in, the connection.
	send("bob", "PUT", "/env", `{"env":"B=2\n","was":""}`, 409, `"env":"OWN_VAR=own-bob\n"`)
	send("bob", "PUT", "/env", `{"env":"B=2\n","was":"OWN_VAR=own-bob\n"}`, 200, "")
	send("bob", "PUT", "/env", `{"env":"B=2\n","was":""}`, 200, "") // (the same: nothing is lost)
	if got := send("bob", "GET", "/env?names=1", "", 200, ""); strings.Contains(got, "B=2") || !strings.Contains(got, `"keys":["B"]`) {
		t.Errorf("only the names: %s", got)
	}
	send("bob", "PUT", "/bring", `{"mcp":["own-bob-other"],"was":{"mcp":[]}}`, 409, `"name":"own-bob-server","agents":["claude"],"on":true`)
	send("bob", "PUT", "/bring", `{"mcp":["own-bob-other","own-bob-server"],"was":{"mcp":["own-bob-server"]}}`, 200, "")
	send("bob", "PUT", "/bring", `{"connectors":false,"was":{"connectors":true}}`, 200, "")
	got := send("bob", "GET", "/bring", "", 200, "")
	if strings.Count(got, `"on":true`) != 2 || !strings.Contains(got, `"connectors":false`) {
		t.Errorf("both servers are on, and the connectors off: %s", got)
	}
	send("bob", "PUT", "/github", `{"id":"own-bob-two","was":""}`, 409, `"now":{"conn":"own-bob-conn"}`)
	send("bob", "PUT", "/github", `{"id":"own-bob-two","was":"own-bob-conn"}`, 200, "")
	send("bob", "PUT", "/github", `{"id":"none","was":"own-bob-conn"}`, 409, `"now":{"conn":"own-bob-two"}`)
	send("bob", "PUT", "/github", `{"id":"none","was":"own-bob-two"}`, 200, "")
}
