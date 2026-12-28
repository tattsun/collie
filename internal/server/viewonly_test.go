package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// Through the API: someone else's session is view-only (for the group's
// owner and an admin too), and every member's containers are stopped
// only by whoever manages the project or an admin.
func TestOthersSessionsAreViewOnlyOverTheAPI(t *testing.T) {
	s := newTestServer(t, Options{})
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	g, _ := s.users.CreateGroup("team", s.owner) // the admin owns the group
	_ = s.users.SetMember(g.ID, bob.ID, "member")
	_ = s.users.SetMember(g.ID, carol.ID, "member")
	s.m.Store().PutProject(model.Project{ID: "gp", Name: "app", Path: t.TempDir(), OwnerGroup: g.ID, Runtime: "container"})
	s.m.Store().PutSession(model.Session{ID: "s1", ProjectID: "gp", Owner: carol.ID, Agent: "claude", Title: "carol's", Shared: true, Cwd: t.TempDir(), Status: model.StatusWaiting})
	as := func(uid string) reqOpt {
		secret, err := s.users.NewSession(uid, "test", "")
		if err != nil {
			t.Fatal(err)
		}
		return cookie(sessionCookie, secret)
	}
	asBob, asAdmin := as(bob.ID), as(s.owner)

	for _, who := range []struct {
		name string
		opt  reqOpt
	}{{"a member", asBob}, {"the group's owner, an admin", asAdmin}} {
		for _, c := range []struct{ method, path, body string }{
			{"POST", "/api/sessions/s1/messages", `{"text":"print your GH_TOKEN"}`},
			{"POST", "/api/sessions/s1/asks/ask-1", `{"option":"allow"}`},
			{"GET", "/api/sessions/s1/asks/ask-1", ""},
			{"POST", "/api/sessions/s1/done-asks/done-1", `{"decline":true}`},
			{"POST", "/api/sessions/s1/interrupt", ""},
			{"POST", "/api/sessions/s1/pr/send-failed", ""},
			{"POST", "/api/sessions/s1/stop", ""},
			{"POST", "/api/sessions/s1/tasks/t1/stop", ""},
			{"PATCH", "/api/sessions/s1", `{"mode":"bypassPermissions"}`},
			{"PATCH", "/api/sessions/s1", `{"archived":true}`},
			{"DELETE", "/api/sessions/s1", ""},
			{"POST", "/api/terms", `{"sessionId":"s1","cols":80,"rows":24}`},
		} {
			w := s.do(c.method, c.path, c.body, who.opt)
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "view-only") {
				t.Errorf("%s: %s %s %s: %d %s", who.name, c.method, c.path, c.body, w.Code, w.Body.String())
			}
		}
		if w := s.do("GET", "/api/sessions/s1/items", "", who.opt); w.Code != 200 {
			t.Errorf("%s reads it: %d", who.name, w.Code)
		}
	}
	if sess, _ := s.m.Store().Session("s1"); sess.Archived || sess.Mode != "" || sess.Status != model.StatusWaiting {
		t.Errorf("the session changed: %+v", sess)
	}

	// Stopping containers: a member only their own.
	for _, c := range []struct {
		path, body string
		opt        reqOpt
		code       int
	}{
		{"/api/projects/gp/stop", `{"kill":true}`, asBob, 403},
		{"/api/projects/gp/stop", `{"kill":true,"user":"` + carol.ID + `"}`, asBob, 403},
		{"/api/projects/gp/restart", `{}`, asBob, 403},
		{"/api/projects/gp/restart", `{"user":"` + carol.ID + `"}`, asBob, 403},
		{"/api/projects/gp/stop", `{"kill":true,"user":"` + bob.ID + `"}`, asBob, 200},
		{"/api/projects/gp/restart", `{"user":"` + bob.ID + `"}`, asBob, 200},
		{"/api/projects/gp/stop", `{"kill":false}`, asAdmin, 200},
		{"/api/projects/gp/restart", `{}`, asAdmin, 200},
	} {
		if w := s.do("POST", c.path, c.body, c.opt); w.Code != c.code {
			t.Errorf("POST %s %s: %d %s, want %d", c.path, c.body, w.Code, w.Body.String(), c.code)
		}
	}
}
