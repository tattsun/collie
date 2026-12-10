package store

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

func TestIssuesPersist(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if k := s.EnsureIssueKey("p1", func(i int) string { return "API" }); k != "API" {
		t.Fatalf("key %s", k)
	}
	// Taken by another project: the next choice.
	if k := s.EnsureIssueKey("p2", func(i int) string { return []string{"API", "API2"}[i] }); k != "API2" {
		t.Fatalf("second key %s", k)
	}
	a := s.AddIssue(model.Issue{ID: "a", ProjectID: "p1", Title: "one", CreatedAt: 1})
	b := s.AddIssue(model.Issue{ID: "b", ProjectID: "p1", Title: "two", CreatedAt: 2})
	if a.Number != 1 || b.Number != 2 {
		t.Fatalf("numbers %d %d", a.Number, b.Number)
	}
	s.PutEpic(model.Epic{ID: "e", Name: "Passkeys", OwnerUser: "u", Projects: []string{"p1", "p2"}, CreatedAt: 1})
	s.PutEpic(model.Epic{ID: "e2", Name: "Other", OwnerUser: "u", Projects: []string{"p2"}, CreatedAt: 2})
	s.UpdateIssue("a", func(x *model.Issue) bool { x.Epic = "e"; return true })
	s.DeleteIssue("b")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// Kept apart from state.json.
	if b, _ := os.ReadFile(filepath.Join(dir, "state.json")); strings.Contains(string(b), "Passkeys") {
		t.Fatal("issues written into state.json")
	}

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if x, ok := s.Issue("a"); !ok || x.Epic != "e" || x.Number != 1 {
		t.Fatalf("after reopening: %+v %v", x, ok)
	}
	if _, ok := s.Issue("b"); ok {
		t.Fatal("a deleted issue came back")
	}
	if e, ok := s.Epic("e"); !ok || e.Name != "Passkeys" || !slices.Equal(e.Projects, []string{"p1", "p2"}) {
		t.Fatalf("the epic is gone or changed: %+v", e)
	}
	// A project gone: unlinked from the epics that had it, others alone.
	changed := s.UnlinkEpicProject("p2")
	if len(changed) != 2 || changed[0].ID != "e" || !slices.Equal(changed[0].Projects, []string{"p1"}) || changed[1].Projects != nil {
		t.Fatalf("unlinked: %+v", changed)
	}
	if e, _ := s.Epic("e"); !slices.Equal(e.Projects, []string{"p1"}) {
		t.Fatalf("after unlinking: %v", e.Projects)
	}
	if len(s.UnlinkEpicProject("p3")) != 0 {
		t.Fatal("unlinked a project no epic had")
	}
	// Numbers go on from where they were, not reused.
	if c := s.AddIssue(model.Issue{ID: "c", ProjectID: "p1"}); c.Number != 3 {
		t.Fatalf("next number %d", c.Number)
	}
	if s.IssueKey("p2") != "API2" {
		t.Fatal("keys not kept")
	}
}

func TestIssuesBrokenFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, IssuesFile), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(s.Issues()) != 0 {
		t.Fatal("issues from a broken file")
	}
	m, _ := filepath.Glob(filepath.Join(dir, IssuesFile+".broken-*"))
	if len(m) != 1 {
		t.Fatalf("the broken file wasn't kept aside: %v", m)
	}
}
