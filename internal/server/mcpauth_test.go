package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/model"
)

// The MCP sign-in endpoints answer in words the pages can show.
func TestMCPSignInEndpoints(t *testing.T) {
	s := newTestServer(t, Options{})
	if err := s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c1")}, ""); err != nil {
		t.Fatal(err)
	}
	secret, _ := s.users.NewSession(s.owner, "test", "")
	st := s.m.Store()
	st.PutProject(model.Project{ID: "p1", Name: "web", Path: t.TempDir(), OwnerUser: s.owner, Runtime: "host"})
	st.PutSession(model.Session{ID: "s1", ProjectID: "p1", Owner: s.owner, Agent: "claude", Cwd: t.TempDir(), MCPAuth: []string{"linear"}})
	me := cookie(sessionCookie, secret)

	// Its agent isn't running: there is nothing to sign in.
	w := s.do("POST", "/api/sessions/s1/mcp/signin", `{"server":"linear"}`, me)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "isn't running") {
		t.Fatalf("signin without an agent: %d %s", w.Code, w.Body.String())
	}
	// A browser coming back to no sign-in.
	w = s.do("POST", "/api/mcp/return", `{"query":"code=c&state=nope"}`, me)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "isn't waiting anymore") {
		t.Fatalf("return to nothing: %d %s", w.Code, w.Body.String())
	}
	// Not signed in to Collie (another browser): the page has the
	// address pasted instead.
	if w := s.do("POST", "/api/mcp/return", `{"query":"code=c&state=nope"}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("return signed out: %d %s", w.Code, w.Body.String())
	}
	// Another site can't make a signed-in browser hand Collie a code.
	w = s.do("POST", "/api/mcp/return", `{"query":"code=c&state=nope"}`, me, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") })
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-site return: %d %s", w.Code, w.Body.String())
	}
}
