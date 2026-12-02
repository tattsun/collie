package session

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
)

// leaverFixture: alice has a personal project with a session, sessions in
// the team's project (shared and private), a session in carol's project,
// and schedules in both of hers and the team's.
func leaverFixture(t *testing.T) *Manager {
	t.Helper()
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "pa", Name: "alpha", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	m.st.PutProject(model.Project{ID: "ph", Name: "hostrun", Path: t.TempDir(), OwnerUser: "alice", Runtime: "host"})
	m.st.PutProject(model.Project{ID: "pt", Name: "teamproj", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container"})
	m.st.PutProject(model.Project{ID: "pc", Name: "carols", Path: t.TempDir(), OwnerUser: "carol", Runtime: "container"})
	m.st.PutSession(model.Session{ID: "a1", ProjectID: "pa", Owner: "alice", Worktree: true, Branch: "collie/a1", Cwd: t.TempDir()})
	m.st.PutSession(model.Session{ID: "a2", ProjectID: "pa", Owner: "alice", Worktree: true, Branch: "collie/a2", Cwd: t.TempDir()})
	m.st.PutSession(model.Session{ID: "t-shared", ProjectID: "pt", Owner: "alice", Shared: true, Worktree: true, Branch: "collie/ts", Cwd: t.TempDir()})
	m.st.PutSession(model.Session{ID: "t-private", ProjectID: "pt", Owner: "alice", Worktree: true, Branch: "collie/tp", Cwd: t.TempDir()})
	m.st.PutSession(model.Session{ID: "t-bob", ProjectID: "pt", Owner: "bob", Shared: true})
	m.st.PutSession(model.Session{ID: "c-alice", ProjectID: "pc", Owner: "alice"})
	m.st.PutSchedule(model.Schedule{ID: "s-alpha", Owner: "alice", ProjectID: "pa", Title: "nightly", Cron: "0 3 * * *", TZ: "UTC", NextAt: 1})
	m.st.PutSchedule(model.Schedule{ID: "s-team", Owner: "alice", ProjectID: "pt", Cron: "0 4 * * *", TZ: "UTC", NextAt: 1, Shared: true})
	m.st.PutSchedule(model.Schedule{ID: "s-bob", Owner: "bob", ProjectID: "pt", Cron: "0 5 * * *", TZ: "UTC"})
	return m
}

func sessionIDs(m *Manager) []string {
	var out []string
	for _, s := range m.st.Sessions() {
		out = append(out, s.ID)
	}
	slices.Sort(out)
	return out
}

// Deleting a user keeps their shared sessions in group projects (read-only
// history) and removes what only they could see.
func TestPurgeUserKeepsGroupHistory(t *testing.T) {
	m := leaverFixture(t)
	m.PurgeUser("alice")
	if got := sessionIDs(m); !slices.Equal(got, []string{"t-bob", "t-shared"}) {
		t.Fatalf("sessions left: %v", got)
	}
	for _, id := range []string{"pa", "ph"} {
		if _, ok := m.st.Project(id); ok {
			t.Errorf("personal project %s left", id)
		}
	}
	if _, ok := m.st.Project("pt"); !ok {
		t.Fatal("the group's project went")
	}
	var left []string
	for _, sc := range m.st.Schedules() {
		left = append(left, sc.ID)
	}
	if !slices.Equal(left, []string{"s-bob"}) {
		t.Fatalf("schedules left: %v", left)
	}
	// The kept session is read-only: its agent ran on alice's accounts.
	m.acc = fakeAccess{"team": {"bob": "member"}}
	if err := m.Send(Actor{ID: "bob", Name: "bob"}, "t-shared", "go on", nil, nil); !errors.Is(err, errOwnerGone) && !errors.Is(err, ErrViewOnly) {
		t.Fatalf("sending to a deleted user's session: %v", err)
	}
	if _, err := m.visibleSession("bob", "t-shared"); err != nil {
		t.Fatalf("bob lost the shared history: %v", err)
	}
}

// fakeDirtyGit says which worktrees have uncommitted changes.
type fakeDirtyGit struct {
	fakeContainerGit
	dirty map[string]bool
	fail  map[string]bool
	block map[string]bool
}

func (f fakeDirtyGit) Diff(dir string, _ gitutil.DiffOpts) (*gitutil.Changes, error) {
	switch {
	case f.block[dir]:
		time.Sleep(2 * time.Second)
	case f.fail[dir]:
		return nil, errors.New("no container")
	}
	ch := &gitutil.Changes{Repo: true, Files: []gitutil.FileChange{}}
	if f.dirty[dir] {
		ch.Files = append(ch.Files, gitutil.FileChange{Path: "x", Status: "M"})
	}
	return ch, nil
}

func TestOffboardingPreview(t *testing.T) {
	m := leaverFixture(t)
	cwd := func(id string) string { s, _ := m.st.Session(id); return s.Cwd }
	f := fakeDirtyGit{dirty: map[string]bool{cwd("a1"): true}, fail: map[string]bool{cwd("t-private"): true},
		block: map[string]bool{cwd("a2"): true}}
	m.gitHelper = func(model.Project, string) gitutil.Ops { return f }
	defer func(d time.Duration) { offboardCheckTime = d }(offboardCheckTime)
	offboardCheckTime = 500 * time.Millisecond

	o := m.OffboardingPreview("alice")
	var names []string
	for _, p := range o.Projects {
		names = append(names, p.Name)
	}
	if !slices.Equal(names, []string{"alpha", "hostrun"}) || o.Projects[0].Sessions != 2 || !o.Projects[1].Host {
		t.Fatalf("projects %+v", o.Projects)
	}
	if len(o.Schedules) != 2 {
		t.Fatalf("schedules %+v", o.Schedules)
	}
	if o.GroupShared != 1 || o.GroupPrivate != 2 { // t-private, and the session in carol's project
		t.Fatalf("group sessions kept %d, deleted %d", o.GroupShared, o.GroupPrivate)
	}
	if len(o.Uncommitted) != 1 || o.Uncommitted[0] != (OffboardWorktree{Project: "alpha", Branch: "collie/a1"}) {
		t.Fatalf("uncommitted %+v", o.Uncommitted)
	}
	// One failed, one didn't answer in time; the kept shared session's
	// worktree is not looked at.
	want := []OffboardWorktree{{Project: "alpha", Branch: "collie/a2"}, {Project: "teamproj", Branch: "collie/tp"}}
	if !slices.Equal(o.Unchecked, want) {
		t.Fatalf("unchecked %+v", o.Unchecked)
	}
}

func TestTransferToUser(t *testing.T) {
	m := leaverFixture(t)
	res, err := m.TransferUser("alice", TransferReq{To: "user:carol"})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(res.Projects)
	if !slices.Equal(res.Projects, []string{"alpha", "hostrun"}) || res.Schedules != 1 {
		t.Fatalf("moved %+v", res)
	}
	for _, id := range []string{"pa", "ph"} {
		if p, _ := m.st.Project(id); p.OwnerUser != "carol" || p.OwnerGroup != "" {
			t.Errorf("%s owned by %+v", id, p)
		}
	}
	// alice's conversations there are not handed over.
	if _, err := m.visibleSession("carol", "a1"); err == nil {
		t.Fatal("carol sees alice's conversation")
	}
	if s, _ := m.st.Session("a1"); s.Owner != "alice" {
		t.Fatal("the session changed hands")
	}
	sc, _ := m.st.Schedule("s-alpha")
	if sc.Owner != "carol" || !sc.Paused || sc.NextAt != 0 || len(sc.Runs) != 1 || sc.Runs[0].Error != movedScheduleBy {
		t.Fatalf("moved schedule %+v", sc)
	}
	// carol can't see the team's project: that schedule stays alice's.
	if sc, _ := m.st.Schedule("s-team"); sc.Owner != "alice" {
		t.Fatal("a schedule moved to someone who can't see its project")
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Kind != "schedule" || res.Skipped[0].Project != "teamproj" {
		t.Fatalf("skipped %+v", res.Skipped)
	}
	// Deleting alice afterwards leaves carol's projects alone.
	m.PurgeUser("alice")
	if _, ok := m.st.Project("pa"); !ok {
		t.Fatal("the moved project was deleted with alice")
	}
	if _, ok := m.st.Session("a1"); ok {
		t.Fatal("alice's private session in a moved project survived her deletion")
	}
	if sc, ok := m.st.Schedule("s-alpha"); !ok || sc.Owner != "carol" {
		t.Fatal("the moved schedule went with alice")
	}
}

func TestTransferToGroup(t *testing.T) {
	m := leaverFixture(t)
	if _, err := m.TransferUser("alice", TransferReq{To: "group:team"}); !errors.Is(err, errScheduleOwner) {
		t.Fatalf("no one for the schedules: %v", err)
	}
	if _, err := m.TransferUser("alice", TransferReq{To: "group:team", ScheduleOwner: "carol"}); !errors.Is(err, errScheduleOwner) {
		t.Fatalf("schedules to a non-member: %v", err)
	}
	if _, err := m.TransferUser("alice", TransferReq{To: "user:alice"}); !errors.Is(err, errTransferSelf) {
		t.Fatalf("to themselves: %v", err)
	}
	if _, err := m.TransferUser("alice", TransferReq{To: "nobody"}); !errors.Is(err, errTransferTarget) {
		t.Fatalf("bad target: %v", err)
	}
	res, err := m.TransferUser("alice", TransferReq{To: "group:team", ScheduleOwner: "bob", ShareSessions: true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Projects, []string{"alpha"}) || res.Shared != 2 || res.Schedules != 2 {
		t.Fatalf("moved %+v", res)
	}
	// Group projects always run isolated: the host-run one stays.
	if p, _ := m.st.Project("ph"); p.OwnerUser != "alice" {
		t.Fatal("a host-run project went to a group")
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Why != skipHostRun {
		t.Fatalf("skipped %+v", res.Skipped)
	}
	if p, _ := m.st.Project("pa"); p.OwnerGroup != "team" || p.OwnerUser != "" {
		t.Fatalf("pa = %+v", p)
	}
	if _, err := m.visibleSession("bob", "a1"); err != nil {
		t.Fatal("bob doesn't see the shared history")
	}
	for _, id := range []string{"s-alpha", "s-team"} {
		if sc, _ := m.st.Schedule(id); sc.Owner != "bob" || !sc.Paused {
			t.Fatalf("%s = %+v", id, sc)
		}
	}
	// Deleting alice keeps the shared sessions of the moved project.
	m.PurgeUser("alice")
	if _, ok := m.st.Session("a1"); !ok {
		t.Fatal("shared history deleted")
	}
}
