package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// Over the API: an epic is linked to projects of its owner, and the list
// is narrowed to a project's epics (linked to it, or with issues in it).
func TestEpicProjectsOverTheAPI(t *testing.T) {
	s := newTestServer(t, Options{})
	bob, _ := s.users.CreateUser("bob", "", false)
	g, _ := s.users.CreateGroup("team", bob.ID)
	st := s.m.Store()
	st.PutProject(model.Project{ID: "api", Name: "api-server", Path: t.TempDir(), OwnerGroup: g.ID})
	st.PutProject(model.Project{ID: "web", Name: "web-client", Path: t.TempDir(), OwnerGroup: g.ID})
	st.PutProject(model.Project{ID: "mine", Name: "my-app", Path: t.TempDir(), OwnerUser: bob.ID})
	st.PutProject(model.Project{ID: "admins", Name: "admin-app", Path: t.TempDir(), OwnerUser: s.owner})
	secret, err := s.users.NewSession(bob.ID, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	asBob := cookie(sessionCookie, secret)
	decodeEpic := func(b []byte) model.Epic {
		var e model.Epic
		if err := json.Unmarshal(b, &e); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		return e
	}
	names := func(path string) (out []string) {
		w := s.do("GET", path, "", asBob)
		if w.Code != 200 {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body.String())
		}
		var es []model.Epic
		if err := json.Unmarshal(w.Body.Bytes(), &es); err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			out = append(out, e.Name)
		}
		return out
	}

	w := s.do("POST", "/api/epics", `{"name":"Roadmap","group":"`+g.ID+`","projects":["api"]}`, asBob)
	if w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	road := decodeEpic(w.Body.Bytes())
	if !slices.Equal(road.Projects, []string{"api"}) {
		t.Fatalf("created with %v", road.Projects)
	}
	if w := s.do("POST", "/api/epics", `{"name":"Mine","projects":["mine"]}`, asBob); w.Code != 200 {
		t.Fatalf("a personal epic: %d %s", w.Code, w.Body.String())
	}
	// Not another owner's project, nor one bob can't see.
	for _, body := range []string{`{"projects":["mine"]}`, `{"projects":["admins"]}`, `{"projects":["nope"]}`} {
		if w := s.do("PATCH", "/api/epics/"+road.ID, body, asBob); w.Code != http.StatusBadRequest {
			t.Errorf("PATCH %s: %d %s", body, w.Code, w.Body.String())
		}
	}
	if got := names("/api/epics"); len(got) != 2 {
		t.Fatalf("all epics: %v", got)
	}
	if got := names("/api/epics?project=api"); !slices.Equal(got, []string{"Roadmap"}) {
		t.Fatalf("epics of api: %v", got)
	}
	if got := names("/api/epics?project=web"); len(got) != 0 {
		t.Fatalf("epics of web: %v", got)
	}
	// An issue of web in the epic makes web one of its projects.
	w = s.do("POST", "/api/issues", `{"projectId":"web","title":"screen","epic":"`+road.ID+`"}`, asBob)
	if w.Code != 200 {
		t.Fatalf("issue: %d %s", w.Code, w.Body.String())
	}
	if got := names("/api/epics?project=web"); !slices.Equal(got, []string{"Roadmap"}) {
		t.Fatalf("epics of web through its issue: %v", got)
	}
	// Unlinked by hand: still web's through the issue, no longer api's.
	w = s.do("PATCH", "/api/epics/"+road.ID, `{"projects":[]}`, asBob)
	if w.Code != 200 || decodeEpic(w.Body.Bytes()).Projects != nil {
		t.Fatalf("unlink: %d %s", w.Code, w.Body.String())
	}
	if got := names("/api/epics?project=api"); len(got) != 0 {
		t.Fatalf("epics of api after unlinking: %v", got)
	}
	if got := names("/api/epics?project=web"); !slices.Equal(got, []string{"Roadmap"}) {
		t.Fatalf("epics of web after unlinking: %v", got)
	}
}
