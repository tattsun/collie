package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/model"
)

// My variables for a paddock reach inside it: saving them takes a passkey
// check from the last moveCheck, and nobody else reads or sets them.
func TestPaddockEnvAPI(t *testing.T) {
	s := newPaddockServer(t)
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	me, other := s.signIn(t, bob.ID), s.signIn(t, carol.ID)
	w := s.do("POST", "/api/paddocks", `{"name":"Acme"}`, me)
	var pd model.Paddock
	_ = json.Unmarshal(w.Body.Bytes(), &pd)
	if w.Code != http.StatusOK || pd.ID == "" {
		t.Fatalf("paddock: %d %s", w.Code, w.Body.String())
	}
	path := s.m.Sandbox().PaddockEnvPath(bob.ID, pd.ID)

	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	if w := s.do("PUT", "/api/paddocks/"+pd.ID+"/env", `{"env":"ACME_TOKEN=a"}`, me); !reauthAsked(w) {
		t.Errorf("saved without a fresh check: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("written without the check: %v", err)
	}
	setVerifiedAt(t, s, time.Now())
	if w := s.do("PUT", "/api/paddocks/"+pd.ID+"/env", `{"env":"ACME_TOKEN=a"}`, me); w.Code != http.StatusOK {
		t.Fatalf("with a fresh check: %d %s", w.Code, w.Body.String())
	}
	w = s.do("GET", "/api/paddocks/"+pd.ID+"/env", "", me)
	if w.Code != http.StatusOK || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("GET: %d %s", w.Code, w.Body.String())
	}
	var v struct{ Env string }
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	if v.Env != "ACME_TOKEN=a" {
		t.Errorf("GET: %s", w.Body.String())
	}
	for _, c := range []struct{ method, body string }{{"GET", ""}, {"PUT", `{"env":"X=1"}`}} {
		if w := s.do(c.method, "/api/paddocks/"+pd.ID+"/env", c.body, other); w.Code == http.StatusOK {
			t.Errorf("carol: %s: %s", c.method, w.Body.String())
		}
	}
	if b, _ := os.ReadFile(path); string(b) != "ACME_TOKEN=a" {
		t.Errorf("after carol: %q", b)
	}
}

// A project in a paddock that runs on the server (from before that was
// refused) opens no shell there: it would have everything the server has.
func TestPaddockHostRunTerminal(t *testing.T) {
	s := newPaddockServer(t)
	bob, _ := s.users.CreateUser("bob", "", true)
	me := s.signIn(t, bob.ID)
	w := s.do("POST", "/api/paddocks", `{"name":"Acme"}`, me)
	var pd model.Paddock
	_ = json.Unmarshal(w.Body.Bytes(), &pd)
	if w.Code != http.StatusOK || pd.ID == "" {
		t.Fatalf("paddock: %d %s", w.Code, w.Body.String())
	}
	w = s.do("POST", "/api/projects", `{"name":"hostp","runtime":"host","git":false}`, me)
	var p model.Project
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	if w.Code != http.StatusOK || p.ID == "" {
		t.Fatalf("project: %d %s", w.Code, w.Body.String())
	}
	p, _ = s.m.Store().Project(p.ID)
	p.Paddock = pd.ID
	s.m.Store().PutProject(p)
	w = s.do("POST", "/api/terms", `{"projectId":"`+p.ID+`","cols":80,"rows":24}`, me)
	if w.Code == http.StatusOK {
		var ti struct{ ID string }
		_ = json.Unmarshal(w.Body.Bytes(), &ti)
		if tt, ok := s.terms.Get(ti.ID); ok {
			tt.Close()
		}
	}
	if w.Code != http.StatusConflict {
		t.Errorf("a shell on the server for a project in Acme: %d %s", w.Code, w.Body.String())
	}
}

// Putting a paddock's Homes on the whole internet, or adding a host to
// its allowlist, takes a passkey check from the last moveCheck; going
// back to the allowlist doesn't. A member of the group doesn't change it.
func TestPaddockHomeNetAPI(t *testing.T) {
	s := newPaddockServer(t)
	bob, _ := s.users.CreateUser("bob", "", false)
	me := s.signIn(t, bob.ID)
	w := s.do("POST", "/api/paddocks", `{"name":"Acme"}`, me)
	var pd model.Paddock
	_ = json.Unmarshal(w.Body.Bytes(), &pd)
	if w.Code != http.StatusOK || pd.ID == "" {
		t.Fatalf("paddock: %d %s", w.Code, w.Body.String())
	}
	homeNet := func() string { p, _ := s.m.Store().Paddock(pd.ID); return p.HomeNet }

	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	for _, body := range []string{`{"homeNet":"internet"}`, `{"netAllow":["api.acme.example"]}`} {
		if w := s.do("PATCH", "/api/paddocks/"+pd.ID, body, me); !reauthAsked(w) {
			t.Errorf("%s without a fresh check: %d %s", body, w.Code, w.Body.String())
		}
	}
	if w := s.do("POST", "/api/paddocks", `{"name":"Beta","homeNet":"internet"}`, me); !reauthAsked(w) {
		t.Errorf("made on the internet without a fresh check: %d %s", w.Code, w.Body.String())
	}
	if p, _ := s.m.Store().Paddock(pd.ID); p.HomeNet != "" || len(p.NetAllow) != 0 {
		t.Fatalf("changed without the check: %+v", p)
	}
	setVerifiedAt(t, s, time.Now())
	if w := s.do("PATCH", "/api/paddocks/"+pd.ID, `{"homeNet":"internet"}`, me); w.Code != http.StatusOK || homeNet() != "internet" {
		t.Fatalf("with a fresh check: %d %s", w.Code, w.Body.String())
	}
	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	if w := s.do("PATCH", "/api/paddocks/"+pd.ID, `{"homeNet":""}`, me); w.Code != http.StatusOK || homeNet() != "" {
		t.Errorf("back to the allowlist: %d %s", w.Code, w.Body.String())
	}
}

// A paddock's secrets are given by its owner, with a passkey check from
// the last moveCheck, and taken away with a recent one; its members read
// their names, nobody their values. Only its owner sees how the members'
// GitHub connections fit it.
func TestPaddockSecretsAPI(t *testing.T) {
	s := newPaddockServer(t)
	gh := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(gh.Close)
	svc := github.New(github.Config{DataDir: s.data, UserDir: func(uid string) string { return filepath.Join(s.data, "users", uid) },
		PaddockOf: s.m.ProjectPaddock, Web: gh.URL, API: gh.URL, Client: gh.Client()})
	s.opt.GitHub = svc
	s.m.SetGitHub(svc)
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	dave, _ := s.users.CreateUser("dave", "", false)
	me, asCarol, asDave := s.signIn(t, bob.ID), s.signIn(t, carol.ID), s.signIn(t, dave.ID)
	g, _ := s.users.CreateGroup("team", bob.ID)
	if err := s.users.SetMember(g.ID, dave.ID, "member"); err != nil {
		t.Fatal(err)
	}
	w := s.do("POST", "/api/paddocks", `{"name":"Team","group":"`+g.ID+`"}`, me)
	var pd model.Paddock
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &pd) != nil || pd.ID == "" {
		t.Fatalf("paddock: %d %s", w.Code, w.Body.String())
	}
	path := "/api/paddocks/" + pd.ID + "/secrets"
	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	if w := s.do("PUT", path, `{"set":{"ACME_KEY":"acme-value-1234567"}}`, me); !reauthAsked(w) {
		t.Errorf("set without a fresh check: %d %s", w.Code, w.Body.String())
	}
	setVerifiedAt(t, s, time.Now())
	if w := s.do("PUT", path, `{"set":{"ACME_KEY":"acme-value-1234567","OLD":"x"}}`, me); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"secrets":["ACME_KEY","OLD"]`) {
		t.Fatalf("set: %d %s", w.Code, w.Body.String())
	}
	for _, as := range []reqOpt{me, asDave} {
		if w := s.do("GET", path, "", as); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"keys":["ACME_KEY","OLD"]`) || strings.Contains(w.Body.String(), "acme-value") {
			t.Errorf("GET: %d %s", w.Code, w.Body.String())
		}
	}
	if w := s.do("GET", "/api/paddocks", "", asDave); strings.Contains(w.Body.String(), "acme-value") {
		t.Errorf("a value in the list: %s", w.Body.String())
	}
	for _, c := range []struct {
		as         reqOpt
		method, at string
	}{{asDave, "PUT", path}, {asCarol, "PUT", path}, {asCarol, "GET", path}, {asDave, "GET", "/api/paddocks/" + pd.ID + "/github/members"}, {asCarol, "GET", "/api/paddocks/" + pd.ID + "/github/members"}} {
		if w := s.do(c.method, c.at, `{"remove":["ACME_KEY"]}`, c.as); w.Code == http.StatusOK {
			t.Errorf("%s %s by someone else: %s", c.method, c.at, w.Body.String())
		}
	}
	setVerifiedAt(t, s, time.Now().Add(-auth.VerifyTTL-time.Minute))
	if w := s.do("PUT", path, `{"remove":["OLD"]}`, me); !reauthAsked(w) {
		t.Errorf("removed without a recent check: %d %s", w.Code, w.Body.String())
	}
	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	if w := s.do("PUT", path, `{"remove":["OLD"]}`, me); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"secrets":["ACME_KEY"]`) {
		t.Errorf("remove with a recent check: %d %s", w.Code, w.Body.String())
	}
	w = s.do("GET", "/api/paddocks/"+pd.ID+"/github/members", "", me)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"user":"`+dave.ID+`"`) || strings.Contains(w.Body.String(), carol.ID) {
		t.Errorf("members: %d %s", w.Code, w.Body.String())
	}
}

// What of mine comes into a paddock: turning something on, and the
// owner's allowing members to, take a passkey check from the last
// moveCheck; turning off doesn't; nobody else reads or sets mine.
func TestPaddockBringAPI(t *testing.T) {
	s := newPaddockServer(t)
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	me, other := s.signIn(t, bob.ID), s.signIn(t, carol.ID)
	w := s.do("POST", "/api/paddocks", `{"name":"Acme"}`, me)
	var pd model.Paddock
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &pd) != nil || pd.ID == "" {
		t.Fatalf("paddock: %d %s", w.Code, w.Body.String())
	}
	mcp := filepath.Join(s.m.Sandbox().PersonalDir(bob.ID), "claude", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(mcp), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mcp, []byte(`{"mcpServers":{"sentry":{"url":"https://mcp.sentry.io/mcp","headers":{"Authorization":"Bearer tok_value_123"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	path := "/api/paddocks/" + pd.ID + "/bring"
	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	if w := s.do("PATCH", "/api/paddocks/"+pd.ID, `{"allowOwn":true,"allowConnectors":true}`, me); !reauthAsked(w) {
		t.Errorf("allowed without a fresh check: %d %s", w.Code, w.Body.String())
	}
	setVerifiedAt(t, s, time.Now())
	if w := s.do("PATCH", "/api/paddocks/"+pd.ID, `{"allowOwn":true,"allowConnectors":true}`, me); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"allowOwn":true`) {
		t.Fatalf("allowed: %d %s", w.Code, w.Body.String())
	}
	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	if w := s.do("PUT", path, `{"mcp":["sentry"],"connectors":true}`, me); !reauthAsked(w) {
		t.Errorf("turned on without a fresh check: %d %s", w.Code, w.Body.String())
	}
	setVerifiedAt(t, s, time.Now())
	if w := s.do("PUT", path, `{"mcp":["sentry"],"connectors":true}`, me); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"on":true`) || strings.Contains(w.Body.String(), "tok_value") {
		t.Fatalf("turned on: %d %s", w.Code, w.Body.String())
	}
	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	if w := s.do("PUT", path, `{"mcp":[],"connectors":true}`, me); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"on":true`) {
		t.Errorf("turned off: %d %s", w.Code, w.Body.String())
	}
	for _, c := range []struct{ method, body string }{{"GET", ""}, {"PUT", `{"connectors":false}`}} {
		if w := s.do(c.method, path, c.body, other); w.Code == http.StatusOK {
			t.Errorf("carol: %s: %s", c.method, w.Body.String())
		}
	}
	if b, _ := s.m.Sandbox().PaddockBring(bob.ID, pd.ID); !b.Connectors {
		t.Errorf("after carol: %+v", b)
	}
}
