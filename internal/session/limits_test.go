package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/sandbox"
)

// A podman whose containers are: alice's Home and her container for "a"
// running; nothing else.
func limitsFixture(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	ps := `[{"Names":["c1"],"State":"running","Labels":{"collie.project":"home","collie.user":"alice"}},` +
		`{"Names":["c2"],"State":"running","Labels":{"collie.project":"a","collie.user":"alice"}},` +
		`{"Names":["c3"],"State":"exited","Labels":{"collie.project":"b","collie.user":"alice"}}]`
	script := "#!/bin/sh\nwhile [ $# -gt 0 ]; do case \"$1\" in --*) shift ;; *) break ;; esac; done\n" +
		"case \"$1\" in\nps) echo '" + ps + "' ;;\n" +
		"container) case \"$*\" in *collie-a-alice*) echo 'true|x|<no value>' ;; *) echo 'false|x|<no value>' ;; esac ;;\nesac\n"
	bin := filepath.Join(dir, "podman")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m, _ := newTestManager(t)
	m.sb = sandbox.New(sandbox.Config{Podman: bin, DataDir: t.TempDir()})
	if !m.sb.Available() {
		t.Skip("isolation needs Linux")
	}
	m.st.PutProject(model.Project{ID: "home", OwnerUser: "alice", Runtime: "container", Home: true})
	for _, id := range []string{"a", "b"} {
		m.st.PutProject(model.Project{ID: id, OwnerUser: "alice", Runtime: "container"})
	}
	return m
}

func TestContainersPerPersonCanBeCapped(t *testing.T) {
	m := limitsFixture(t)
	p := func(id string) model.Project { x, _ := m.st.Project(id); return x }
	if err := m.mayStart(p("b"), "alice"); err != nil {
		t.Fatalf("no cap: %v", err)
	}
	m.st.UpdateSettings(func(s *model.Settings) { s.MaxContainers = 1 })
	err := m.mayStart(p("b"), "alice")
	if err == nil || !strings.Contains(err.Error(), "already have 1 project containers running") {
		t.Fatalf("over the cap: %v", err)
	}
	if err := m.mayStart(p("a"), "alice"); err != nil {
		t.Fatalf("one that runs already: %v", err)
	}
	if err := m.mayStart(p("home"), "alice"); err != nil {
		t.Fatalf("Home doesn't count: %v", err)
	}
	m.st.UpdateSettings(func(s *model.Settings) { s.MaxContainers = 2 })
	if err := m.mayStart(p("b"), "alice"); err != nil {
		t.Fatalf("within the cap: %v", err)
	}
	m.DiskFull = func() error { return &ops.DiskFullError{Path: "/data", Pct: 97} }
	if err := m.mayStart(p("b"), "alice"); err == nil || !strings.Contains(err.Error(), "almost full") {
		t.Fatalf("disk full: %v", err)
	}
	if err := m.mayStart(p("a"), "alice"); err != nil {
		t.Fatalf("a running one on a full disk: %v", err)
	}
}
