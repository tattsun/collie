package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

const testGPU = "nvidia.com/gpu=0"

// projectPeople are those a project's settings tell apart, on a server with
// a project of each kind, all of them isolated but "host":
//
//	mine   alice's, an admin's
//	bobs   bob's, who is no admin
//	team   a group's: carol owns it, bob and alice (an admin) are in it
//	host   alice's, run on the server itself
//	inside bob's, in a paddock of his
//	home   alice's Home, and bobhome bob's
//
// dave sees none of them.
func projectPeople(t *testing.T) (*testServer, map[string]reqOpt) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gpu.json"), []byte(`{"cdiVersion":"0.6.0","kind":"nvidia.com/gpu","devices":[{"name":"0"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	was := sandbox.CDIDirs
	sandbox.CDIDirs = []string{dir}
	t.Cleanup(func() { sandbox.CDIDirs = was })

	s := newPaddockServer(t)
	alice, _ := s.users.CreateUser("alice", "", true)
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	dave, _ := s.users.CreateUser("dave", "", false)
	g, err := s.users.CreateGroup("acme", carol.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{alice.ID, bob.ID} {
		if err := s.users.SetMember(g.ID, id, "member"); err != nil {
			t.Fatal(err)
		}
	}
	put := func(p model.Project) {
		p.Name, p.Path = p.ID, t.TempDir()
		s.m.Store().PutProject(p)
	}
	put(model.Project{ID: "mine", OwnerUser: alice.ID, Runtime: "container"})
	put(model.Project{ID: "bobs", OwnerUser: bob.ID, Runtime: "container"})
	put(model.Project{ID: "team", OwnerGroup: g.ID, Runtime: "container"})
	put(model.Project{ID: "host", OwnerUser: alice.ID, Runtime: "host"})
	s.m.Store().PutPaddock(model.Paddock{ID: "pd", Name: "Client A", OwnerUser: bob.ID})
	put(model.Project{ID: "inside", OwnerUser: bob.ID, Runtime: "container", Paddock: "pd", Network: model.NetAllowlist, NetAllow: []string{"example.com"}})
	put(model.Project{ID: "home", OwnerUser: alice.ID, Runtime: "container", Home: true})
	put(model.Project{ID: "bobhome", OwnerUser: bob.ID, Runtime: "container", Home: true})
	as := map[string]reqOpt{}
	for name, id := range map[string]string{"alice": alice.ID, "bob": bob.ID, "carol": carol.ID, "dave": dave.ID} {
		as[name] = s.signIn(t, id)
	}
	return s, as
}

// Each of a project's settings is one's to change by oneself, sent alone,
// and only for those who may: the server says so, whatever a page shows.
func TestProjectSettingsByRole(t *testing.T) {
	s, as := projectPeople(t)
	// Where agents run is an admin's who manages the project; the rest its
	// managers'.
	const (
		admins  = "alice mine"
		theirs  = "alice mine, bob bobs, carol team"
		nobody  = ""
		hidden  = 404
		refused = 400 // (or 403)
	)
	for _, c := range []struct {
		body string
		may  string
	}{
		{`{"runtime":"container"}`, admins},
		{`{"memory":"8g"}`, admins},
		{`{"cpus":"2"}`, admins},
		{`{"pids":512}`, admins},
		{`{"nested":true}`, admins},
		{`{"gpu":"` + testGPU + `"}`, admins},
		{`{"network":"allowlist"}`, theirs},
		{`{"netAllow":["example.org"]}`, theirs},
		{`{"image":"standard"}`, theirs},
		{`{"checkCommand":"npm test"}`, theirs},
		{`{"image":"no-such-image"}`, nobody},
		{`{"network":"open"}`, nobody},
	} {
		for _, id := range []string{"mine", "bobs", "team"} {
			for _, who := range []string{"alice", "bob", "carol", "dave"} {
				before, _ := s.m.Store().Project(id)
				w := s.do("PATCH", "/api/projects/"+id, c.body, as[who])
				after, _ := s.m.Store().Project(id)
				what := fmt.Sprintf("%s: %s, %s", who, id, c.body)
				if strings.Contains(c.may, who+" "+id) {
					if w.Code != http.StatusOK {
						t.Errorf("%s: %d %s", what, w.Code, w.Body)
					}
					s.m.Store().UpdateProject(id, func(p *model.Project) { *p = before })
					continue
				}
				sees := who == "alice" && id != "bobs" || who == "bob" && id != "mine" || who == "carol" && id == "team"
				if !sees && w.Code != hidden || sees && w.Code != refused && w.Code != http.StatusForbidden {
					t.Errorf("%s: %d %s", what, w.Code, w.Body)
				}
				if fmt.Sprint(before) != fmt.Sprint(after) {
					t.Errorf("%s: %+v became %+v", what, before, after)
				}
			}
		}
	}

	// The rest of its page.
	for _, c := range []struct {
		method, path, body string
		member             int // for a member who doesn't manage it
	}{
		{"PUT", "/api/projects/team/env", `{"env":"KEY=1"}`, 403},
		{"PUT", "/api/projects/team/plugins", `{"plugins":{}}`, 403},
		{"GET", "/api/projects/team/network", "", 403},
		{"GET", "/api/projects/team/old-memory", "", 403},
		{"DELETE", "/api/projects/team/old-memory", "", 403},
		{"POST", "/api/projects/team/paddock", `{"to":""}`, 403},
		{"PUT", "/api/issue-keys/team", `{"key":"ACME"}`, 403},
		{"POST", "/api/projects/team/stop", `{"kill":true}`, 403},
		{"DELETE", "/api/projects/team", "", 403},
	} {
		if w := s.do(c.method, c.path, c.body, as["bob"]); w.Code != c.member && w.Code != refused {
			t.Errorf("a member: %s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
		if w := s.do(c.method, c.path, c.body, as["dave"]); w.Code != hidden {
			t.Errorf("a stranger: %s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
		if _, there := s.m.Store().Project("team"); !there {
			t.Fatalf("%s %s: the project is gone", c.method, c.path)
		}
	}
	if w := s.do("DELETE", "/api/projects/team", "", as["carol"]); w.Code != http.StatusOK {
		t.Errorf("the group's owner removes it: %d %s", w.Code, w.Body)
	}
}

// What takes an agent out of its walls asks for a passkey check, sent alone
// as with everything else; what puts it behind them asks for none.
func TestProjectSettingsPasskey(t *testing.T) {
	s, as := projectPeople(t)
	const quarter, two, none = 15 * time.Minute, moveCheck, time.Duration(0)
	for _, c := range []struct {
		who, method, path, body string
		check                   time.Duration
	}{
		{"alice", "PATCH", "/api/projects/mine", `{"runtime":"host"}`, quarter},
		{"alice", "PATCH", "/api/projects/host", `{"runtime":"container"}`, none},
		{"alice", "PATCH", "/api/projects/mine", `{"nested":true}`, quarter},
		{"alice", "PATCH", "/api/projects/mine", `{"nested":false}`, none},
		{"alice", "PATCH", "/api/projects/mine", `{"gpu":"` + testGPU + `"}`, quarter},
		{"alice", "PATCH", "/api/projects/mine", `{"gpu":""}`, none},
		{"alice", "PATCH", "/api/projects/home", `{"gpu":"` + testGPU + `"}`, quarter},
		{"alice", "PATCH", "/api/projects/home", `{"gpu":""}`, none},
		{"alice", "PATCH", "/api/projects/mine", `{"memory":"8g","cpus":"2","pids":512}`, none},
		{"bob", "PATCH", "/api/projects/bobs", `{"network":"allowlist","netAllow":["example.com"]}`, none},
		{"bob", "PATCH", "/api/projects/bobs", `{"network":""}`, none},
		{"bob", "PATCH", "/api/projects/inside", `{"network":""}`, two},
		{"bob", "PATCH", "/api/projects/inside", `{"netAllow":["example.com","example.org"]}`, two},
		{"bob", "PATCH", "/api/projects/inside", `{"netAllow":[]}`, none},
		{"bob", "PUT", "/api/projects/bobs/env", `{"env":"KEY=1"}`, quarter},
		{"bob", "PUT", "/api/projects/bobs/plugins", `{"plugins":{}}`, none},
		{"carol", "PUT", "/api/projects/team/plugins", `{"plugins":{}}`, quarter},
		{"bob", "POST", "/api/projects/bobs/paddock", `{"to":"pd","githubOwners":[]}`, two},
	} {
		what := fmt.Sprintf("%s: %s %s %s", c.who, c.method, c.path, c.body)
		id := strings.Split(c.path, "/")[3]
		was, _ := s.m.Store().Project(id)
		for _, x := range []struct {
			ago  time.Duration
			asks bool
		}{{24 * time.Hour, c.check > 0}, {quarter + time.Second, c.check > 0}, {quarter - time.Minute, c.check == two}, {two + time.Second, c.check == two}, {0, false}} {
			setVerifiedAt(t, s, time.Now().Add(-x.ago))
			w := s.do(c.method, c.path, c.body, as[c.who])
			var got struct{ Reauth bool }
			_ = json.Unmarshal(w.Body.Bytes(), &got)
			if asks := w.Code == http.StatusForbidden && got.Reauth; asks != x.asks || !asks && w.Code != http.StatusOK {
				t.Errorf("%s, checked %s ago: %d %s", what, x.ago, w.Code, w.Body)
			}
			if now, _ := s.m.Store().Project(id); x.asks && fmt.Sprint(now) != fmt.Sprint(was) {
				t.Errorf("%s, asked first: %+v became %+v", what, was, now)
			}
			if !x.asks {
				s.m.Store().UpdateProject(id, func(p *model.Project) { *p = was; p.Nested = strings.Contains(c.body, `"nested":false`) })
			}
		}
	}
}

// A Home's GPU is for its user alone to change, whom it takes to be an admin
// to give it one, and not to take it away. The activity says who did.
func TestHomeGPUByRole(t *testing.T) {
	s, as := projectPeople(t)
	gpu := func(id string) string { p, _ := s.m.Store().Project(id); return p.GPU }
	const give, take = `{"gpu":"` + testGPU + `"}`, `{"gpu":""}`
	for _, c := range []struct {
		who, id, body string
		code          int
		then          string
	}{
		{"bob", "bobhome", give, 400, ""},
		{"alice", "bobhome", give, 404, ""}, // (an admin doesn't see it either)
		{"bob", "home", give, 404, ""},
		{"alice", "home", `{"gpu":"nvidia.com/gpu=9"}`, 400, ""},
		{"alice", "home", `{"gpu":"` + testGPU + `","nested":true}`, 400, ""},
		{"alice", "home", `{"gpu":"` + testGPU + `","was":{"gpu":"nvidia.com/gpu=all"}}`, 409, ""},
		{"alice", "home", give, 200, testGPU},
		{"bob", "home", take, 404, testGPU},
		{"alice", "home", take, 200, ""},
	} {
		if w := s.do("PATCH", "/api/projects/"+c.id, c.body, as[c.who]); w.Code != c.code || gpu(c.id) != c.then {
			t.Errorf("%s: %s, %s: %d %s, and its GPU is %q", c.who, c.id, c.body, w.Code, w.Body, gpu(c.id))
		}
	}
	// bob gave his Home the GPU while he was an admin.
	s.m.Store().UpdateProject("bobhome", func(p *model.Project) { p.GPU = testGPU })
	for _, c := range []struct {
		body string
		code int
		then string
	}{
		{`{"gpu":"","memory":"64g"}`, 400, testGPU},
		{give, 400, testGPU},
		{take, 200, ""},
		{give, 400, ""},
	} {
		if w := s.do("PATCH", "/api/projects/bobhome", c.body, as["bob"]); w.Code != c.code || gpu("bobhome") != c.then {
			t.Errorf("bob, no admin any more: %s: %d %s, and its GPU is %q", c.body, w.Code, w.Body, gpu("bobhome"))
		}
	}
	b, err := os.ReadFile(filepath.Join(s.data, "audit", "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e struct {
			Action, Target string
			Detail         struct{ GPU *string }
		}
		if err := json.Unmarshal([]byte(l), &e); err != nil {
			t.Fatal(err)
		}
		if e.Action == "project.settings" && e.Detail.GPU != nil {
			said = append(said, e.Target+"="+*e.Detail.GPU)
		}
	}
	if got, want := strings.Join(said, " "), "project:home="+testGPU+" project:home= project:bobhome="; got != want {
		t.Errorf("the activity has %q, want %q", got, want)
	}
}

// Two devices at once: what one saved isn't lost to the other, which hears
// what there is now. What the other didn't touch is none of its matter.
func TestProjectSettingsChangedMeanwhile(t *testing.T) {
	s, as := projectPeople(t)
	mine := func() model.Project { p, _ := s.m.Store().Project("mine"); return p }
	send := func(method, path, body string, code int) string {
		t.Helper()
		w := s.do(method, path, body, as["alice"])
		if w.Code != code {
			t.Fatalf("%s %s: %d %s", path, body, w.Code, w.Body)
		}
		return w.Body.String()
	}
	s.m.Store().UpdateProject("mine", func(p *model.Project) {
		p.Memory, p.CPUs, p.Pids, p.Nested, p.GPU, p.Image, p.CheckCommand = "4g", "1", 100, true, testGPU, "standard", "make"
		p.Network, p.NetAllow = model.NetAllowlist, []string{"example.com", "example.net"}
	})
	was := mine()
	for _, body := range []string{
		`{"memory":"8g","was":{"memory":"2g"}}`,
		`{"cpus":"2","was":{"cpus":"8"}}`,
		`{"cpus":"2","pids":512,"was":{"cpus":"1","pids":7}}`,
		`{"image":"","was":{"image":"another"}}`,
		`{"netAllow":["example.org"],"was":{"netAllow":["example.com"]}}`,
		`{"checkCommand":"go test","was":{"checkCommand":"npm test"}}`,
	} {
		got := send("PATCH", "/api/projects/mine", body, http.StatusConflict)
		var answer struct {
			Error string
			Now   model.Project
		}
		if err := json.Unmarshal([]byte(got), &answer); err != nil || answer.Error == "" || fmt.Sprint(answer.Now) != fmt.Sprint(was) {
			t.Errorf("%s: the answer is %s", body, got)
		}
		if fmt.Sprint(mine()) != fmt.Sprint(was) {
			t.Errorf("%s: %+v became %+v", body, was, mine())
		}
	}
	// Turned on here, as it was there by now: nothing is lost.
	send("PATCH", "/api/projects/mine", `{"nested":true,"was":{"nested":false}}`, http.StatusOK)
	send("PATCH", "/api/projects/mine", `{"image":"standard","was":{"image":""}}`, http.StatusOK)
	// What the page says nothing of may have changed: only what it sends is
	// taken from it.
	send("PATCH", "/api/projects/mine", `{"memory":"8g","was":{"memory":"4g"}}`, http.StatusOK)
	send("PATCH", "/api/projects/mine", `{"checkCommand":" go test ","was":{"checkCommand":"make"}}`, http.StatusOK)
	if p := mine(); p.Memory != "8g" || p.CPUs != "1" || p.Pids != 100 || p.GPU != testGPU || !p.Nested || p.Image != "standard" || p.Network != model.NetAllowlist || len(p.NetAllow) != 2 || p.CheckCommand != "go test" {
		t.Errorf("now %+v", p)
	}

	// Secrets: what they are now is told to who may see them.
	const env = "/api/projects/mine/env"
	send("PUT", env, `{"env":"A=1\n","was":""}`, http.StatusOK)
	if got := send("PUT", env, `{"env":"B=2\n","was":""}`, http.StatusConflict); !strings.Contains(got, `"now":{"env":"A=1\n"`) {
		t.Errorf("the answer is %s", got)
	}
	send("PUT", env, `{"env":"A=1\n","was":""}`, http.StatusOK) // (the same: nothing is lost)
	if got := send("GET", env+"?names=1", "", http.StatusOK); strings.Contains(got, "A=1") || !strings.Contains(got, `"keys":["A"]`) {
		t.Errorf("only the names: %s", got)
	}
	if got := send("GET", env, "", http.StatusOK); !strings.Contains(got, `"env":"A=1\n"`) {
		t.Errorf("the secrets: %s", got)
	}
	send("PUT", env, `{"env":"B=2\n","was":"A=1\n"}`, http.StatusOK)

	// Plugins.
	const plugins = "/api/projects/mine/plugins"
	send("PUT", plugins, `{"plugins":{"enabledPlugins":{"a@m":true}},"was":{"enabledPlugins":{},"extraKnownMarketplaces":{}}}`, http.StatusOK)
	if got := send("PUT", plugins, `{"plugins":{"enabledPlugins":{"b@m":true}},"was":{}}`, http.StatusConflict); !strings.Contains(got, `"now":{"enabledPlugins":{"a@m":true}`) {
		t.Errorf("the answer is %s", got)
	}
	send("PUT", plugins, `{"plugins":{"enabledPlugins":{"b@m":true}},"was":{"enabledPlugins":{"a@m":true}}}`, http.StatusOK)

	// The issue key.
	const key = "/api/issue-keys/mine"
	send("PUT", key, `{"key":"ONE"}`, http.StatusOK)
	if got := send("PUT", key, `{"key":"TWO","was":"MINE"}`, http.StatusConflict); !strings.Contains(got, `"now":{"key":"ONE"}`) {
		t.Errorf("the answer is %s", got)
	}
	send("PUT", key, `{"key":"TWO","was":"ONE"}`, http.StatusOK)
}
