package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// gitHubFake plays package github: the choices a user makes (for the
// session manager) and the tokens they lead to (for the sandbox).
type gitHubFake struct {
	mu     sync.Mutex
	conns  map[string][2]string // id → login, token
	choice map[string]string    // uid/project → id
}

func newGitHubFake(m *Manager) *gitHubFake {
	g := &gitHubFake{conns: map[string][2]string{
		"personal": {"alice", "ghu_personal0123456789abcdefghij"},
		"corp":     {"alice-corp", "ghu_corp0123456789abcdefghijklm"},
	}, choice: map[string]string{}}
	m.SetGitHub(g)
	m.sb.SetGitHub(g)
	return g
}

func (g *gitHubFake) CheckChoice(uid, id string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.conns[id]; ok || id == "" || id == "none" {
		return nil
	}
	return errors.New("no such GitHub connection")
}

func (g *gitHubFake) SetProject(uid, projectID, id string) error {
	if err := g.CheckChoice(uid, id); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.choice[uid+"/"+projectID] = id
	return nil
}

func (g *gitHubFake) chosen(uid, projectID string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.choice[uid+"/"+projectID]
}

// ForProject: "personal" is the default.
func (g *gitHubFake) ForProject(uid, projectID string) (string, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	id, ok := g.choice[uid+"/"+projectID]
	if !ok || id == "" {
		id = "personal"
	}
	c := g.conns[id]
	return c[0], c[1]
}

func (g *gitHubFake) Tokens(string) []string {
	return []string{g.conns["personal"][1], g.conns["corp"][1]}
}

// The issue: a private repository of a second GitHub account couldn't be
// cloned. The new-project form now chooses the connection the clone runs
// with, which stays the project's; cloning again uses the project's
// choice then.
func TestCloneWithChosenGitHubConnection(t *testing.T) {
	m, f, _ := cloneManager(t)
	g := newGitHubFake(m)
	bob := Actor{ID: "bob", Name: "bob"}
	got := filepath.Join(t.TempDir(), "token")
	// The clone records the token its container has for the project (the
	// fake container sees the server's files).
	clones := func(dir, fail string) {
		then := `: > "` + dir + `/README"`
		if fail != "" {
			then = `echo "` + fail + `" >&2; exit 128`
		}
		f.set("inside", `case "$*" in *" git clone --quiet -- "*) cat `+m.sb.UserDir("bob")+`/github/*/token > "`+got+`" 2>/dev/null; `+then+` ;; esac`)
	}
	token := func() string { b, _ := os.ReadFile(got); return strings.TrimSpace(string(b)) }

	// An unknown connection is refused before anything is made.
	if _, err := m.CreateProject(bob, CreateProjectReq{Kind: "clone", URL: "https://github.com/acme/app.git", GitHub: "nope"}); err == nil {
		t.Fatal("cloned with a connection bob doesn't have")
	}
	if len(m.st.Projects()) != 0 {
		t.Fatal("a project was made")
	}

	dir := filepath.Join(m.cfg.ProjectRoot, "users", "bob", "app")
	clones(dir, "")
	p, err := m.CreateProject(bob, CreateProjectReq{Kind: "clone", URL: "https://github.com/acme/app.git", GitHub: "corp"})
	if err != nil {
		t.Fatal(err)
	}
	if p = waitClone(t, m, p.ID); p.Status != "" {
		t.Fatalf("after the clone: %+v", p)
	}
	if token() != g.conns["corp"][1] || g.chosen("bob", p.ID) != "corp" {
		t.Errorf("cloned with %q; the project's choice: %q", token(), g.chosen("bob", p.ID))
	}
	var clone, run string
	for _, l := range strings.Split(f.get("log"), "\n") {
		if strings.HasPrefix(l, "exec ") && strings.Contains(l, " git clone ") {
			clone = l
		}
		if strings.HasPrefix(l, "run ") {
			run = l
		}
	}
	if !strings.Contains(clone, "-e GH_CONFIG_DIR=/opt/collie/github ") || strings.Contains(clone, "ghu_") {
		t.Errorf("the clone's exec: %s", clone)
	}
	if !strings.Contains(run, "-v "+m.sb.GitHubDir(p.ID, "bob")+":/opt/collie/github:ro ") {
		t.Errorf("the container doesn't mount the project's GitHub folder: %s", run)
	}

	// Without a choice: the default. A failed clone is cloned again with
	// the connection chosen then.
	dir2 := filepath.Join(m.cfg.ProjectRoot, "users", "bob", "corp-only")
	if err := os.RemoveAll(filepath.Join(m.sb.UserDir("bob"), "github", p.ID)); err != nil {
		t.Fatal(err)
	}
	clones(dir2, "remote: Repository not found.")
	f.set("state", "missing")
	q, err := m.CreateProject(bob, CreateProjectReq{Kind: "clone", URL: "https://github.com/acme/corp-only.git"})
	if err != nil {
		t.Fatal(err)
	}
	if q = waitClone(t, m, q.ID); q.Status == "" || token() != g.conns["personal"][1] {
		t.Fatalf("with the default: %+v, token %q", q, token())
	}
	if _, ok := g.choice["bob/"+q.ID]; ok {
		t.Error("a choice was recorded without one")
	}
	clones(dir2, "")
	if err := m.SetGitHubProject("bob", q.ID, "nope"); err == nil {
		t.Error("chose a connection bob doesn't have")
	}
	if err := m.SetGitHubProject("alice", q.ID, "corp"); !errors.Is(err, ErrNotFound) {
		t.Errorf("alice chose for bob's project: %v", err)
	}
	if err := m.SetGitHubProject("bob", q.ID, "corp"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RetryClone(bob, q.ID, ""); err != nil {
		t.Fatal(err)
	}
	if q = waitClone(t, m, q.ID); q.Status != "" || token() != g.conns["corp"][1] || g.chosen("bob", q.ID) != "corp" {
		t.Errorf("cloned again: %+v, token %q", q, token())
	}
}
