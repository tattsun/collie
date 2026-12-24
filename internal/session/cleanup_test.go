package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// cleanupFixture has a host-run git project of root's with one worktree
// session per name, started by schedule "sc" in that order.
func cleanupFixture(t *testing.T, names ...string) (*Manager, map[string]model.Session) {
	t.Helper()
	m, _ := newTestManager(t)
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	m.st.PutProject(model.Project{ID: "p", Name: "p", Path: repo, OwnerUser: "root", Runtime: "host", Git: true})
	root := Actor{ID: "root", Name: "root", Admin: true}
	out := map[string]model.Session{}
	for i, n := range names {
		s, err := m.createSession(root, CreateSessionReq{ProjectID: "p", Agent: "claude", Worktree: true, Title: n, schedule: "sc"}, "")
		if err != nil {
			t.Fatal(err)
		}
		s, _ = m.st.UpdateSession(s.ID, func(x *model.Session) { x.CreatedAt = int64(1000 + i) })
		out[n] = s
	}
	return m, out
}

func exists(m *Manager, s model.Session) bool {
	_, ok := m.st.Session(s.ID)
	return ok
}

func TestScheduleRunsAreTrimmed(t *testing.T) {
	m, s := cleanupFixture(t, "old-continued", "old-dirty", "old-busy", "old-committed", "old", "new1", "new2")
	m.st.UpdateSettings(func(x *model.Settings) { x.KeepScheduleRuns = 2 })
	_ = m.st.AppendItem(s["old-continued"].ID, &model.Item{ID: "u1", Kind: model.KindUser, Text: "keep going", By: "root"})
	_ = m.st.AppendItem(s["old"].ID, &model.Item{ID: "u1", Kind: model.KindUser, Text: "the schedule's prompt", Via: "schedule"})
	_ = m.st.AppendItem(s["old"].ID, &model.Item{ID: "u2", Kind: model.KindUser, Text: continueText, Via: "collie", Code: autoLimit})
	if err := os.WriteFile(filepath.Join(s["old-dirty"].Cwd, "wip.txt"), []byte("wip"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.st.UpdateSession(s["old-busy"].ID, func(x *model.Session) { x.Status = model.StatusRunning })
	gitIn(t, s["old-committed"].Cwd, "commit", "-q", "--allow-empty", "-m", "work")

	m.trimScheduleRuns("sc")

	for name, want := range map[string]bool{"new1": true, "new2": true, "old-continued": true, "old-dirty": true, "old-busy": true, "old": false, "old-committed": false} {
		if exists(m, s[name]) != want {
			t.Errorf("%s kept = %v, want %v", name, !want, want)
		}
	}
	repo := m.st.Projects()[0].Path
	branches := gitOut(t, repo, "branch", "--list")
	if strings.Contains(branches, s["old"].Branch) {
		t.Error("the untouched run's branch is left")
	}
	if !strings.Contains(branches, s["old-committed"].Branch) {
		t.Error("the branch with a commit of its own was deleted")
	}
	if _, err := os.Stat(s["old"].Cwd); !os.IsNotExist(err) {
		t.Error("the deleted run's worktree is left")
	}
	if _, err := os.Stat(filepath.Join(s["old-dirty"].Cwd, "wip.txt")); err != nil {
		t.Error("uncommitted work was deleted")
	}

	// Keeping all.
	m2, s2 := cleanupFixture(t, "a", "b", "c")
	m2.st.UpdateSettings(func(x *model.Settings) { x.KeepScheduleRuns = -1 })
	m2.trimScheduleRuns("sc")
	for _, x := range s2 {
		if !exists(m2, x) {
			t.Fatal("deleted with keep-all")
		}
	}
}

func TestArchivedSessionsExpire(t *testing.T) {
	m, s := cleanupFixture(t, "old", "recent", "active")
	now := time.Now()
	old := now.Add(-40 * 24 * time.Hour).UnixMilli()
	m.st.UpdateSession(s["old"].ID, func(x *model.Session) { x.Archived, x.UpdatedAt = true, old })
	m.st.UpdateSession(s["recent"].ID, func(x *model.Session) { x.Archived, x.UpdatedAt = true, now.UnixMilli() })
	m.st.UpdateSession(s["active"].ID, func(x *model.Session) { x.UpdatedAt = old })

	m.expireArchived(now) // off by default
	if !exists(m, s["old"]) {
		t.Fatal("deleted while the setting is off")
	}
	m.st.UpdateSettings(func(x *model.Settings) { x.ArchiveDays = 30 })
	m.expireArchived(now)
	if exists(m, s["old"]) || !exists(m, s["recent"]) || !exists(m, s["active"]) {
		t.Fatalf("old %v recent %v active %v", exists(m, s["old"]), exists(m, s["recent"]), exists(m, s["active"]))
	}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}
