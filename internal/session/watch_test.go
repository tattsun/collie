package session

import (
	"sync"
	"testing"

	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
)

// OnChange hears a session come, change and go, in order, until stopped;
// FromRev starts a worktree at the given revision.
func TestOnChangeAndFromRev(t *testing.T) {
	m := newHomeTestManager(t)
	gitInProcess(m)
	m.SetAccess(fakeAccess{"team": {"bob": "owner"}})
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	first := gitutil.HeadCommit(repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "second")
	m.st.PutProject(model.Project{ID: "pt", Name: "team", Path: repo, OwnerGroup: "team", Runtime: "container", Git: true})
	bob := Actor{ID: "bob", Name: "bob"}

	var mu sync.Mutex
	var heard []string
	listen := func(before, after model.Session) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case before.ID == "":
			heard = append(heard, "new "+after.Title)
		case after.ID == "":
			heard = append(heard, "gone "+before.Title)
		default:
			heard = append(heard, before.Title+" → "+after.Title)
		}
	}
	got := func() []string {
		mu.Lock()
		defer mu.Unlock()
		h := heard
		heard = nil
		return h
	}
	stop := m.OnChange(listen)

	if _, err := m.CreateSession(bob, CreateSessionReq{ProjectID: "pt", Agent: "codex", FromRev: first}); err == nil {
		t.Error("FromRev without a worktree was accepted")
	}
	var created string
	s, err := m.CreateSession(bob, CreateSessionReq{ProjectID: "pt", Agent: "codex", Worktree: true, FromRev: first, Title: "a",
		Created: func(s model.Session) { created = s.ID }})
	if err != nil {
		t.Fatal(err)
	}
	if created != s.ID {
		t.Errorf("Created got %q, the session is %q", created, s.ID)
	}
	if s.Base != first || gitutil.HeadCommit(s.Cwd) != first {
		t.Errorf("worktree at %s (base %s), want %s", gitutil.HeadCommit(s.Cwd), s.Base, first)
	}
	m.updateSession(s.ID, func(x *model.Session) { x.Title = "b" })
	m.updateSession(s.ID, func(x *model.Session) { x.Title = "b" }) // no change: nothing to hear
	m.updateSession(s.ID, func(x *model.Session) { x.Title = "c" })
	if h := got(); len(h) != 3 || h[0] != "new a" || h[1] != "a → b" || h[2] != "b → c" {
		t.Errorf("heard %q", h)
	}

	stop()
	m.updateSession(s.ID, func(x *model.Session) { x.Title = "d" })
	if h := got(); len(h) != 0 {
		t.Errorf("heard after stop: %q", h)
	}

	defer m.OnChange(listen)()
	if err := m.DeleteSession(bob, s.ID, true); err != nil {
		t.Fatal(err)
	}
	if h := got(); len(h) != 1 || h[0] != "gone d" {
		t.Errorf("heard %q", h)
	}
}
