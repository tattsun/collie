package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

func TestStorageScanAndLeftovers(t *testing.T) {
	m, s := cleanupFixture(t, "run")
	alice := Actor{ID: "alice", Name: "alice"}
	// A project of alice's, and one deleted from Collie whose files stayed.
	p, err := m.CreateProject(Actor{ID: "alice", Name: "alice", Admin: true}, CreateProjectReq{Name: "kept", Runtime: "host"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Path, "big"), make([]byte, 200<<10), 0o600); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(m.cfg.ProjectRoot, "users", "alice", "gone")
	if err := os.MkdirAll(filepath.Join(gone, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(gone, "src", "x"), make([]byte, 100<<10), 0o600)
	orphan := filepath.Join(m.st.Dir(), "homes", "00000000deadbeef")
	_ = os.MkdirAll(orphan, 0o700)
	// Shared by every container, not a project's.
	_ = os.MkdirAll(filepath.Join(m.st.Dir(), "nested", "hooks.d"), 0o755)
	// A worktree from before they were grouped by project.
	legacy := filepath.Join(m.st.WorktreesDir(), "1111111111111111")
	_ = os.MkdirAll(legacy, 0o700)
	m.st.PutSession(model.Session{ID: "1111111111111111", ProjectID: "p", Cwd: legacy, Worktree: true, Owner: "root"})
	_ = m.st.AppendItem(s["run"].ID, &model.Item{ID: "a", Kind: model.KindText, Text: strings.Repeat("x", 5000)})

	if !m.StartStorageScan() {
		t.Fatal("scan not started")
	}
	var rep *StorageReport
	for deadline := time.Now().Add(10 * time.Second); ; {
		r, running := m.StorageReport()
		if !running && r != nil {
			rep = r
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scan never finished")
		}
		time.Sleep(10 * time.Millisecond)
	}
	var kept *ProjectStorage
	for i := range rep.Projects {
		if rep.Projects[i].ID == p.ID {
			kept = &rep.Projects[i]
		}
	}
	if kept == nil || kept.Files < 200<<10 || kept.Owner != "alice" {
		t.Fatalf("project %+v", kept)
	}
	var run *SessionStorage
	for i := range rep.Sessions {
		if rep.Sessions[i].ID == s["run"].ID {
			run = &rep.Sessions[i]
		}
	}
	if len(rep.Sessions) != 2 || run == nil || run.Log == 0 || run.Worktree == 0 {
		t.Fatalf("sessions %+v", rep.Sessions)
	}
	paths := map[string]string{}
	for _, l := range rep.Leftovers {
		paths[l.Path] = l.Kind
	}
	if paths[gone] != "project" || paths[orphan] != "data" || len(paths) != 2 {
		t.Fatalf("leftovers %+v", rep.Leftovers)
	}

	// The same name can't be had until the leftover is deleted.
	if _, err := m.CreateProject(Actor{ID: "alice", Name: "alice", Admin: true}, CreateProjectReq{Name: "gone", Runtime: "host"}); err == nil || !strings.Contains(err.Error(), "Settings → Containers and storage → What takes the space") {
		t.Fatalf("create over a leftover: %v", err)
	}
	root := Actor{ID: "root", Name: "root", Admin: true}
	if err := m.DeleteLeftover(alice, gone, "gone"); err == nil {
		t.Fatal("a member deleted a leftover")
	}
	if err := m.DeleteLeftover(root, gone, "nope"); err == nil {
		t.Fatal("deleted without the name typed")
	}
	if err := m.DeleteLeftover(root, p.Path, "kept"); err == nil {
		t.Fatal("deleted a project's folder")
	}
	if err := m.DeleteLeftover(root, filepath.Join(gone, "src"), "src"); err == nil {
		t.Fatal("deleted something inside a leftover that isn't one itself")
	}
	if err := m.DeleteLeftover(root, gone, "gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Fatal("not deleted")
	}
	if r, _ := m.StorageReport(); len(r.Leftovers) != 1 {
		t.Fatalf("report still lists it: %+v", r.Leftovers)
	}
}
