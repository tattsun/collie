package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/model"
)

// Choosing a GitHub connection inside a paddock (for the paddock, one of
// its projects, a project made there), renewing one a paddock uses and
// noting its owners again let more out of it: each takes a passkey check
// from the last moveCheck. None doesn't; nobody else's paddock at all.
func TestPaddockGitHubAPI(t *testing.T) {
	s := newPaddockServer(t)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/user":
			_, _ = w.Write([]byte(`{"login":"bob","id":7}`))
		case "/user/repos":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.Error(w, "{}", 404)
		}
	}))
	t.Cleanup(gh.Close)
	svc := github.New(github.Config{DataDir: s.data, UserDir: func(uid string) string { return filepath.Join(s.data, "users", uid) },
		PaddockOf: s.m.ProjectPaddock, Web: gh.URL, API: gh.URL, Client: gh.Client()})
	s.opt.GitHub = svc
	s.m.SetGitHub(svc)

	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	me, other := s.signIn(t, bob.ID), s.signIn(t, carol.ID)
	w := s.do("POST", "/api/paddocks", `{"name":"Acme"}`, me)
	var pd model.Paddock
	_ = json.Unmarshal(w.Body.Bytes(), &pd)
	if w.Code != http.StatusOK || pd.ID == "" {
		t.Fatalf("paddock: %d %s", w.Code, w.Body.String())
	}
	s.m.Store().PutProject(model.Project{ID: "pb", Name: "beta", Path: t.TempDir(), OwnerUser: bob.ID, Runtime: "container", Paddock: pd.ID})
	w = s.do("POST", "/api/me/github/token", `{"token":"github_pat_`+strings.Repeat("a", 40)+`","label":"Acme"}`, me)
	var added struct {
		Conn github.ConnStatus `json:"conn"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &added)
	conn := added.Conn.ID
	if w.Code != http.StatusOK || conn == "" {
		t.Fatalf("token: %d %s", w.Code, w.Body.String())
	}

	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	for _, c := range []struct{ method, path, body string }{
		{"PUT", "/api/paddocks/" + pd.ID + "/github", `{"id":"` + conn + `"}`},
		{"PUT", "/api/me/github/projects/pb", `{"id":"` + conn + `"}`},
		{"PUT", "/api/me/github/projects/pb", `{"id":""}`},
		{"POST", "/api/projects", `{"kind":"empty","name":"new","paddock":"` + pd.ID + `","github":"` + conn + `"}`},
		{"POST", "/api/paddocks/" + pd.ID + "/owners", `{"owners":[]}`},
	} {
		if w := s.do(c.method, c.path, c.body, me); !reauthAsked(w) {
			t.Errorf("%s %s %s without a fresh check: %d %s", c.method, c.path, c.body, w.Code, w.Body.String())
		}
	}
	if svc.PaddockChoice(bob.ID, pd.ID) != "" || svc.UsedIn(bob.ID, "pb") != "" {
		t.Fatalf("chosen without the check: %q %q", svc.PaddockChoice(bob.ID, pd.ID), svc.UsedIn(bob.ID, "pb"))
	}
	for _, c := range []struct{ method, path, body string }{
		{"PUT", "/api/paddocks/" + pd.ID + "/github", `{"id":"none"}`},
		{"PUT", "/api/me/github/projects/pb", `{"id":"none"}`},
	} {
		if w := s.do(c.method, c.path, c.body, me); w.Code != http.StatusOK {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, w.Code, w.Body.String())
		}
	}

	setVerifiedAt(t, s, time.Now())
	if w := s.do("PUT", "/api/paddocks/"+pd.ID+"/github", `{"id":"`+conn+`"}`, me); w.Code != http.StatusOK {
		t.Fatalf("with a fresh check: %d %s", w.Code, w.Body.String())
	}
	if svc.PaddockChoice(bob.ID, pd.ID) != conn {
		t.Fatalf("not chosen: %q", svc.PaddockChoice(bob.ID, pd.ID))
	}
	// Renewing it, now that the paddock uses it: a fresh check again.
	setVerifiedAt(t, s, time.Now().Add(-moveCheck-time.Second))
	if w := s.do("POST", "/api/me/github/token", `{"token":"ghp_`+strings.Repeat("w", 36)+`","replace":"`+conn+`"}`, me); !reauthAsked(w) {
		t.Errorf("renewed the paddock's connection without a fresh check: %d %s", w.Code, w.Body.String())
	}

	// Carol: not her paddock, not her connection.
	setVerifiedAt(t, s, time.Now())
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/paddocks/" + pd.ID + "/github?conn=" + conn, ""},
		{"PUT", "/api/paddocks/" + pd.ID + "/github", `{"id":"none"}`},
		{"POST", "/api/paddocks/" + pd.ID + "/owners", `{"owners":[]}`},
	} {
		if w := s.do(c.method, c.path, c.body, other); w.Code == http.StatusOK {
			t.Errorf("carol: %s %s: %s", c.method, c.path, w.Body.String())
		}
	}
}
