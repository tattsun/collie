package server

import (
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/term"
)

// moreAdmins is a build's Access that knows admins the user store
// doesn't.
type moreAdmins struct {
	*auth.Store
	mu     sync.Mutex
	admins map[string]bool
}

func (a *moreAdmins) IsAdmin(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.admins[id] || a.Store.IsAdmin(id)
}

func (a *moreAdmins) set(id string, admin bool) {
	a.mu.Lock()
	a.admins[id] = admin
	a.mu.Unlock()
}

// Shells on the server itself go by the sessions' Access, as agents do: an
// admin only it knows keeps theirs, and loses it when EnforceAccess runs
// after they stopped being one.
func TestShellsGoByTheSessionsAccess(t *testing.T) {
	s := newTestServer(t, Options{})
	far, err := s.users.CreateUser("far", "", false)
	if err != nil {
		t.Fatal(err)
	}
	acc := &moreAdmins{Store: s.users, admins: map[string]bool{far.ID: true}}
	s.m.SetAccess(acc)
	p := model.Project{ID: "hp", Name: "on the host", Path: t.TempDir(), OwnerUser: far.ID}
	s.m.Store().PutProject(p)
	tt, err := s.terms.Create(term.Spec{Cols: 80, Rows: 24, User: far.ID, Project: p.ID, Owner: p.ID, Cwd: p.Path})
	if err != nil {
		t.Fatal(err)
	}
	defer tt.Close()
	if tt.Info.Isolated || !s.termAllowed(tt.Info) {
		t.Fatalf("the admin's shell on the server isn't allowed: %+v", tt.Info)
	}
	s.m.EnforceAccess()
	select {
	case <-tt.Done():
		t.Fatal("closed while still an admin")
	case <-time.After(100 * time.Millisecond):
	}
	acc.set(far.ID, false)
	s.m.EnforceAccess()
	select {
	case <-tt.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the shell is still running")
	}
}
