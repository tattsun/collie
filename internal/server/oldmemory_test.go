package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// A group project's old shared memory: its owners read and empty it; its
// members and admins outside the group don't.
func TestOldMemoryForTheGroupsOwners(t *testing.T) {
	s := newAuditedServer(t, Options{})
	alice, _ := s.users.CreateUser("alice", "", false)
	bob, _ := s.users.CreateUser("bob", "", false)
	g, _ := s.users.CreateGroup("team", alice.ID)
	_ = s.users.SetMember(g.ID, bob.ID, "member")
	s.m.Store().PutProject(model.Project{ID: "gp", Name: "app", Path: t.TempDir(), OwnerGroup: g.ID, Runtime: "container"})
	dir := s.m.Sandbox().MemoryDir("gp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "MEMORY.md"), []byte("- the IAM user is bedrock-user-bob\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	as := func(uid string) reqOpt {
		secret, err := s.users.NewSession(uid, "test", "")
		if err != nil {
			t.Fatal(err)
		}
		return cookie(sessionCookie, secret)
	}
	asAlice, asBob, asAdmin := as(alice.ID), as(bob.ID), as(s.owner)

	for _, c := range []struct {
		who    string
		opt    reqOpt
		method string
		code   int
	}{
		{"a member", asBob, "GET", 403},
		{"a member", asBob, "DELETE", 403},
		{"an admin outside the group", asAdmin, "GET", 404},
		{"an admin outside the group", asAdmin, "DELETE", 404},
	} {
		if w := s.do(c.method, "/api/projects/gp/old-memory", "", c.opt); w.Code != c.code {
			t.Errorf("%s: %s: %d %s, want %d", c.who, c.method, w.Code, w.Body.String(), c.code)
		}
	}

	read := func() sandbox.OldMemory {
		t.Helper()
		w := s.do("GET", "/api/projects/gp/old-memory", "", asAlice)
		var mem sandbox.OldMemory
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &mem) != nil {
			t.Fatalf("the owner reads it: %d %s", w.Code, w.Body.String())
		}
		return mem
	}
	if mem := read(); len(mem.Files) != 1 || mem.Files[0].Name != "MEMORY.md" || mem.Files[0].Text != "- the IAM user is bedrock-user-bob\n" {
		t.Fatalf("read %+v", mem)
	}
	if w := s.do("DELETE", "/api/projects/gp/old-memory", "", asAlice); w.Code != 200 {
		t.Fatalf("the owner empties it: %d %s", w.Code, w.Body.String())
	}
	if mem := read(); len(mem.Files) != 0 {
		t.Fatalf("after emptying: %+v", mem)
	}
}
