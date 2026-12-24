package session

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// signingDriver is a running agent that signs in to MCP servers: it
// answers MCPSignIn with next and records what it is asked to finish with.
type signingDriver struct {
	*fakeDriver
	mu        sync.Mutex
	next      agent.MCPAuth
	redirects []string
	finished  []string // server + " " + address
	reconnect error    // what MCPReconnect answers
}

func (d *signingDriver) MCPSignIn(server, redirect string) (agent.MCPAuth, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.redirects = append(d.redirects, redirect)
	return d.next, nil
}

func (d *signingDriver) MCPFinish(server, addr string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.finished = append(d.finished, server+" "+addr)
	return nil
}

func (d *signingDriver) MCPReconnect(server string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.reconnect
}

// mcpFixture: bob's session in a group project, its agent running and
// waiting for him to sign in to linear. carol is in the group too.
func mcpFixture(t *testing.T) (*Manager, *signingDriver) {
	t.Helper()
	m := newHomeTestManager(t)
	m.SetAccess(fakeAccess{"team": {"bob": "member", "carol": "member"}})
	m.st.PutProject(model.Project{ID: "pt", Name: "team", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "pt", Owner: "bob", Agent: "claude", Mode: "default", Title: "bob's", Shared: true,
		Cwd: t.TempDir(), Status: model.StatusIdle, MCPAuth: []string{"linear", "claude.ai Drive"}, MCPConnectors: []string{"claude.ai Drive"}})
	fd := running(t, m, "s")
	d := &signingDriver{fakeDriver: fd}
	r, _ := m.runtime("s")
	r.mu.Lock()
	r.drv = d
	r.mu.Unlock()
	return m, d
}

const redirect = "https://collie.example/mcp/callback"

func TestMCPSignInComesBackToItsStarter(t *testing.T) {
	m, d := mcpFixture(t)
	bob, carol := Actor{ID: "bob", Name: "bob"}, Actor{ID: "carol", Name: "carol"}

	// Only the session's owner signs its agent in: it runs with their
	// accounts.
	d.next = agent.MCPAuth{URL: "https://auth.example/a", State: "st1"}
	if _, err := m.MCPSignIn(carol, "s", "linear", redirect); !errors.Is(err, ErrViewOnly) {
		t.Fatalf("carol signs bob's agent in: %v", err)
	}
	a, err := m.MCPSignIn(bob, "s", "linear", redirect)
	if err != nil || a.URL != "https://auth.example/a" {
		t.Fatalf("bob: %+v %v", a, err)
	}
	if !slices.Equal(d.redirects, []string{redirect}) {
		t.Fatalf("redirects: %q", d.redirects)
	}

	// The browser came back to Collie signed in as carol (a link bob's
	// sign-in sent her, say): refused, and that sign-in is over.
	if _, _, err := m.MCPReturn(carol, "code=c1&state=st1"); !errors.Is(err, ErrMCPOtherUser) {
		t.Fatalf("carol finishes bob's sign-in: %v", err)
	}
	if _, _, err := m.MCPReturn(bob, "code=c1&state=st1"); !errors.Is(err, ErrMCPNotWaiting) {
		t.Fatalf("after carol: %v", err)
	}
	if len(d.finished) != 0 {
		t.Fatalf("finished: %q", d.finished)
	}

	// Again; bob's browser comes back.
	d.next = agent.MCPAuth{URL: "https://auth.example/b", State: "st2"}
	if _, err := m.MCPSignIn(bob, "s", "linear", redirect); err != nil {
		t.Fatal(err)
	}
	sid, server, err := m.MCPReturn(bob, "?code=c2&state=st2")
	if err != nil || sid != "s" || server != "linear" {
		t.Fatalf("return: %q %q %v", sid, server, err)
	}
	if want := []string{"linear " + redirect + "?code=c2&state=st2"}; !slices.Equal(d.finished, want) {
		t.Fatalf("finished: %q, want %q", d.finished, want)
	}
	if it := lastItem(t, m, "s"); it.Kind != model.KindNotice || it.Text != "Signed in to linear. The agent can use it now." {
		t.Fatalf("last item: %+v", it)
	}
	// The code is taken once.
	if _, _, err := m.MCPReturn(bob, "code=c2&state=st2"); !errors.Is(err, ErrMCPNotWaiting) {
		t.Fatalf("second return: %v", err)
	}

	// A sign-in waits only so long.
	d.next = agent.MCPAuth{URL: "https://auth.example/c", State: "st3"}
	if _, err := m.MCPSignIn(bob, "s", "linear", redirect); err != nil {
		t.Fatal(err)
	}
	m.mcpMu.Lock()
	m.mcpSignIns["st3"].at = time.Now().Add(-mcpSignInTTL - time.Minute)
	m.mcpMu.Unlock()
	if _, _, err := m.MCPReturn(bob, "code=c3&state=st3"); !errors.Is(err, ErrMCPNotWaiting) {
		t.Fatalf("late return: %v", err)
	}
}

// A server that only takes localhost: nothing comes back to Collie; the
// owner pastes the address.
func TestMCPSignInByPasting(t *testing.T) {
	m, d := mcpFixture(t)
	bob, carol := Actor{ID: "bob", Name: "bob"}, Actor{ID: "carol", Name: "carol"}
	d.next = agent.MCPAuth{URL: "https://auth.example/a", State: "st1", Local: true}
	if _, err := m.MCPSignIn(bob, "s", "linear", redirect); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.MCPReturn(bob, "code=c1&state=st1"); !errors.Is(err, ErrMCPNotWaiting) {
		t.Fatalf("return of a localhost sign-in: %v", err)
	}
	addr := "http://localhost:4567/callback?code=c1&state=st1"
	if err := m.MCPPaste(carol, "s", "linear", addr); !errors.Is(err, ErrViewOnly) {
		t.Fatalf("carol pastes into bob's session: %v", err)
	}
	if err := m.MCPPaste(bob, "s", "linear", addr); err != nil {
		t.Fatal(err)
	}
	if want := []string{"linear " + addr}; !slices.Equal(d.finished, want) {
		t.Fatalf("finished: %q", d.finished)
	}
}

// A connector signed in to on claude.ai: nothing comes back, and the owner
// says when it is done.
func TestMCPSignInEndsElsewhere(t *testing.T) {
	m, d := mcpFixture(t)
	bob, carol := Actor{ID: "bob", Name: "bob"}, Actor{ID: "carol", Name: "carol"}
	d.next = agent.MCPAuth{URL: "https://claude.example/start", NoCallback: true}
	if a, err := m.MCPSignIn(bob, "s", "claude.ai Drive", redirect); err != nil || !a.NoCallback {
		t.Fatalf("sign-in: %+v %v", a, err)
	}
	if err := m.MCPReconnect(carol, "s", "claude.ai Drive"); !errors.Is(err, ErrViewOnly) {
		t.Fatalf("carol reconnects bob's agent: %v", err)
	}
	d.reconnect = agent.ErrMCPSignedOut
	if err := m.MCPReconnect(bob, "s", "claude.ai Drive"); !errors.Is(err, agent.ErrMCPSignedOut) {
		t.Fatalf("not done yet: %v", err)
	}
	if items, _, err := m.Items(bob, "s", 0, 100); err != nil || len(items) != 0 {
		t.Fatalf("not done yet, and the session says: %+v %v", items, err)
	}
	d.reconnect = nil
	if err := m.MCPReconnect(bob, "s", "claude.ai Drive"); err != nil {
		t.Fatal(err)
	}
	if it := lastItem(t, m, "s"); it.Kind != model.KindNotice || it.Text != "Signed in to claude.ai Drive. The agent can use it now." {
		t.Fatalf("last item: %+v", it)
	}
}

func TestMCPSignInNeedsTheAgent(t *testing.T) {
	m, d := mcpFixture(t)
	bob := Actor{ID: "bob", Name: "bob"}
	r, _ := m.runtime("s")
	r.mu.Lock()
	r.drv = d.fakeDriver // an agent that can't
	r.mu.Unlock()
	if _, err := m.MCPSignIn(bob, "s", "linear", redirect); !errors.Is(err, errMCPNoSignIn) {
		t.Fatalf("an agent that can't: %v", err)
	}

	// The agent ends: what it said of its servers goes with it.
	d.Close()
	if s, _ := m.st.Session("s"); s.MCPAuth != nil || s.MCPConnectors != nil {
		t.Fatalf("after the agent ended: MCPAuth %q, MCPConnectors %q", s.MCPAuth, s.MCPConnectors)
	}
	if _, err := m.MCPSignIn(bob, "s", "linear", redirect); !errors.Is(err, errMCPNoAgent) {
		t.Fatalf("no agent: %v", err)
	}
}
