package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/model"
)

func TestWorktreeStatusEndpoint(t *testing.T) {
	s := newTestServer(t, Options{})
	if err := s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c1")}, ""); err != nil {
		t.Fatal(err)
	}
	secret, _ := s.users.NewSession(s.owner, "test", "")
	bob, _ := s.users.CreateUser("bob", "Bob", false)
	bobSecret, _ := s.users.NewSession(bob.ID, "test", "")
	st := s.m.Store()
	st.PutProject(model.Project{ID: "p1", Name: "web", Path: t.TempDir(), OwnerUser: s.owner, Runtime: "host"})
	st.PutSession(model.Session{ID: "s1", ProjectID: "p1", Owner: s.owner, Cwd: t.TempDir()})

	w := s.do("GET", "/api/sessions/s1/worktree-status", "", cookie(sessionCookie, secret))
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"worktree":false}` {
		t.Fatalf("no worktree: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("GET", "/api/sessions/s1/worktree-status", "", cookie(sessionCookie, bobSecret)); w.Code != http.StatusNotFound {
		t.Fatalf("someone else's session: %d %s", w.Code, w.Body.String())
	}
}
