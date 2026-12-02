package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
)

func TestOffboardingEndpoints(t *testing.T) {
	s := newTestServer(t, Options{})
	_ = s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c0")}, "")
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	g, _ := s.users.CreateGroup("team", bob.ID)
	st := s.m.Store()
	st.PutProject(model.Project{ID: "pb", Name: "bobs", Path: t.TempDir(), OwnerUser: bob.ID, Runtime: "container"})
	st.PutProject(model.Project{ID: "pt", Name: "teamproj", Path: t.TempDir(), OwnerGroup: g.ID, Runtime: "container"})
	st.PutSession(model.Session{ID: "shared", ProjectID: "pt", Owner: bob.ID, Shared: true})
	secret, _ := s.users.NewSession(s.owner, "x", "")
	me := cookie(sessionCookie, secret)

	var events []ops.Event
	defer ops.Subscribe(func(e ops.Event) { events = append(events, e) })()

	w := s.do("GET", "/api/admin/users/"+bob.ID+"/offboarding", "", me)
	if w.Code != 200 {
		t.Fatalf("preview: %d %s", w.Code, w.Body.String())
	}
	var pv struct {
		SoleOwnerOf []string `json:"soleOwnerOf"`
		Preview     struct {
			Projects    []struct{ Name string } `json:"projects"`
			GroupShared int                     `json:"groupShared"`
		} `json:"preview"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &pv)
	if len(pv.SoleOwnerOf) != 1 || pv.SoleOwnerOf[0] != "team" || len(pv.Preview.Projects) != 1 || pv.Preview.GroupShared != 1 {
		t.Fatalf("preview %s", w.Body.String())
	}
	// bob is the team's only owner: deleting him is refused, naming it.
	if w := s.do("DELETE", "/api/admin/users/"+bob.ID, "", me); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "only owner of team") {
		t.Fatalf("deleting the only owner: %d %s", w.Code, w.Body.String())
	}
	// Moving his projects to carol.
	if w := s.do("POST", "/api/admin/users/"+bob.ID+"/transfer", `{"to":"user:`+carol.ID+`"}`, me); w.Code != 200 {
		t.Fatalf("transfer: %d %s", w.Code, w.Body.String())
	}
	if p, _ := st.Project("pb"); p.OwnerUser != carol.ID {
		t.Fatalf("pb = %+v", p)
	}
	if w := s.do("POST", "/api/admin/users/"+bob.ID+"/transfer", `{"to":"group:nope"}`, me); w.Code != http.StatusBadRequest {
		t.Fatalf("to a missing group: %d %s", w.Code, w.Body.String())
	}
	// Once carol owns the team too, bob can go; his shared session stays.
	_ = s.users.SetMember(g.ID, carol.ID, "owner")
	if w := s.do("DELETE", "/api/admin/users/"+bob.ID, "", me); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	kinds := map[string]string{}
	for _, e := range events {
		kinds[e.Kind] = e.Actor
	}
	if kinds["user.transferred"] != s.owner || kinds["user.deleted"] != s.owner {
		t.Fatalf("events %+v", events)
	}

	// Transfers need a recent passkey check, like the rest of user management.
	s.stalePasskeyCheck(t)
	if w := s.do("POST", "/api/admin/users/"+carol.ID+"/transfer", `{"to":"user:`+s.owner+`"}`, me); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "reauth") {
		t.Fatalf("transfer with a stale check: %d %s", w.Code, w.Body.String())
	}
}
