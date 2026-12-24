package server

import (
	"encoding/json"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// A project's runtime is how containers and agents stand on the server
// running it, for those who see the project.
func TestProjectRuntime(t *testing.T) {
	s := newTestServer(t, Options{})
	token := header("Authorization", "Bearer the-setup-token")
	s.m.Store().PutProject(model.Project{ID: "p1", Name: "mine", OwnerUser: s.owner})
	s.m.Store().PutProject(model.Project{ID: "p2", Name: "theirs", OwnerUser: "someone-else"})
	w := s.do("GET", "/api/projects/p1/runtime", "", token)
	var got struct {
		Sandbox struct{ Available bool }
		Agents  map[string]map[string]bool
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Sandbox.Available || got.Agents == nil {
		t.Fatalf("runtime: %d %s", w.Code, w.Body)
	}
	for _, id := range []string{"p2", "none"} {
		if w := s.do("GET", "/api/projects/"+id+"/runtime", "", token); w.Code != 404 {
			t.Fatalf("%s: %d", id, w.Code)
		}
	}
}
