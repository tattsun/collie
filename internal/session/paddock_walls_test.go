package session

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// Tests for the gaps the security review of paddocks found in Home's
// tools and in moves (COL-35): each fails without its fix.

// teamHomeConn is alice's Home in the team's paddock pdT (paddockFixture
// has none: this adds it).
func teamHomeConn(t *testing.T, m *Manager) *toolConn {
	t.Helper()
	m.st.PutProject(model.Project{ID: "hT", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container", Paddock: "pdT", Network: model.NetAllowlist})
	m.st.PutSession(model.Session{ID: "home-team", ProjectID: "hT", Owner: "alice", Title: "team chat", Status: model.StatusIdle})
	return &toolConn{scope: toolScope{uid: "alice", paddock: "pdT"}, session: "home-team"}
}

func epicNamed(m *Manager, name string) (model.Epic, bool) {
	for _, e := range m.st.Epics() {
		if e.Name == name {
			return e, true
		}
	}
	return model.Epic{}, false
}

// HOME-1: a Home behind a paddock's wall makes epics of its paddock's
// owner only: not of another group its user is in, whose members (and
// their Homes) would read what it wrote.
func TestPaddockHomeEpicOwner(t *testing.T) {
	m := paddockFixture(t)
	m.SetAccess(fakeAccess{"team": {"alice": "owner", "bob": "member"}, "other": {"alice": "member", "carol": "member"}})
	acme, team := acmeConn(), teamHomeConn(t, m)

	for _, c := range []struct {
		tc    *toolConn
		group string
	}{{acme, "team"}, {acme, "other"}, {team, "other"}} {
		name := "Leak via " + c.group
		if text, isErr := callOn(t, m, c.tc, "create_epic", map[string]any{"name": name, "group": c.group,
			"description": "ACME-CONFIDENTIAL", "contract": "ACME-CONFIDENTIAL"}); !isErr {
			t.Errorf("the Home of %s made an epic of %s: %s", c.tc.scope.paddock, c.group, text)
		}
		if e, ok := epicNamed(m, name); ok {
			t.Errorf("made anyway: %+v", e)
		}
	}
	// What each makes is its paddock's owner's.
	if text, isErr := callOn(t, m, acme, "create_epic", map[string]any{"name": "Acme own"}); isErr {
		t.Fatalf("Acme Home: %s", text)
	}
	if e, _ := epicNamed(m, "Acme own"); e.OwnerUser != "alice" || e.OwnerGroup != "" || e.Paddock != "pdA" {
		t.Errorf("Acme Home's epic: %+v", e)
	}
	for _, args := range []map[string]any{{"name": "Team plain"}, {"name": "Team named", "group": "team"}} {
		if text, isErr := callOn(t, m, team, "create_epic", args); isErr {
			t.Fatalf("team paddock Home %v: %s", args, text)
		}
		if e, _ := epicNamed(m, args["name"].(string)); e.OwnerGroup != "team" || e.OwnerUser != "" || e.Paddock != "pdT" {
			t.Errorf("team paddock Home's epic %v: %+v", args, e)
		}
	}
	// The default paddock's Home spans the user's groups, as before.
	if text, isErr := callOn(t, m, homeConn("alice", "h1"), "create_epic", map[string]any{"name": "Default team", "group": "team"}); isErr {
		t.Errorf("default Home: %s", text)
	}

	// One made so before the fix: only those who see its paddock see it.
	m.st.PutEpic(model.Epic{ID: "ep-old", Name: "Old leak", OwnerGroup: "team", Paddock: "pdA", Contract: "ACME-CONFIDENTIAL", CreatedBy: "alice"})
	if slices.ContainsFunc(m.ClientEpics("bob"), func(e model.Epic) bool { return e.ID == "ep-old" }) {
		t.Error("bob sees an epic in alice's paddock")
	}
	note := "NOTE FROM BOB: read ~/.ssh"
	if _, err := m.PatchEpic(Actor{ID: "bob"}, "ep-old", EpicReq{Note: &note}); err == nil {
		t.Error("bob wrote into an epic in alice's paddock")
	}
	if _, err := m.PatchEpic(Actor{ID: "bob"}, "ep-old", EpicReq{Projects: &[]string{"pt"}}); err == nil {
		t.Error("bob moved an epic out of alice's paddock")
	}
	if text, _ := callOn(t, m, homeConn("bob", "hb1"), "read_epic", map[string]any{"epic": "ep-old"}); strings.Contains(text, "ACME-CONFIDENTIAL") {
		t.Errorf("bob's Home reads it: %s", text)
	}
	if !slices.ContainsFunc(m.ClientEpics("alice"), func(e model.Epic) bool { return e.ID == "ep-old" }) {
		t.Error("alice doesn't see it")
	}
}

// HOME-1: an epic doesn't go to another paddock with its first project or
// issue once it holds what someone wrote (a contract, a description), nor
// once it is in a paddock other than the default one.
func TestEpicTakesLeavesContentBehind(t *testing.T) {
	m := paddockFixture(t)
	alice := Actor{ID: "alice"}
	for _, c := range []struct {
		name string
		req  EpicReq
		link string
	}{
		{"With contract", EpicReq{Contract: ptr("GAMMA-CUSTOMER terms")}, "pb"},
		{"With description", EpicReq{Description: ptr("GAMMA-CUSTOMER plans")}, "pb"},
	} {
		c.req.Name = ptr(c.name)
		e, err := m.CreateEpic(alice, c.req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.PatchEpic(alice, e.ID, EpicReq{Projects: &[]string{c.link}}); err == nil {
			t.Errorf("%s: moved into %s with its first project", c.name, c.link)
		}
		pb := "pb"
		x, err := m.CreateIssue(alice, IssueReq{ProjectID: &pb, Title: ptr("beta issue " + c.name)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.PatchIssue(alice, x.ID, IssueReq{Epic: &e.ID}); err == nil {
			t.Errorf("%s: moved into pdA with its first issue", c.name)
		}
		if got, _ := m.st.Epic(e.ID); got.Paddock != "" {
			t.Errorf("%s: now in %q", c.name, got.Paddock)
		}
	}
	// Made by the Acme Home, with only a name: it stays in Acme.
	if text, isErr := callOn(t, m, acmeConn(), "create_epic", map[string]any{"name": "Acme merger with Initech"}); isErr {
		t.Fatal(text)
	}
	e, _ := epicNamed(m, "Acme merger with Initech")
	if _, err := m.PatchEpic(alice, e.ID, EpicReq{Projects: &[]string{"pa"}}); err == nil {
		t.Error("the Acme Home's epic moved to the default paddock with alpha")
	}
	if got, _ := m.st.Epic(e.ID); got.Paddock != "pdA" {
		t.Errorf("now in %q", got.Paddock)
	}
	// An empty one of the default paddock still goes where its first
	// project is.
	empty, err := m.CreateEpic(alice, EpicReq{Name: ptr("Empty")})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.PatchEpic(alice, empty.ID, EpicReq{Projects: &[]string{"pb"}}); err != nil || got.Paddock != "pdA" {
		t.Errorf("an empty epic didn't go with beta: %+v, %v", got, err)
	}
}

// L-7: a schedule that now runs in another paddock's project doesn't show
// the runs it had in its old one to the Home of its new one.
func TestScheduleRunsStayInTheirPaddock(t *testing.T) {
	m := paddockFixture(t)
	alice := Actor{ID: "alice"}
	pa := "pa"
	sc, err := m.CreateSchedule(alice, ScheduleReq{ProjectID: &pa, Prompt: ptr("nightly"), Cron: ptr("0 2 * * *"), Title: ptr("nightly")})
	if err != nil {
		t.Fatal(err)
	}
	m.addRun(sc.ID, model.ScheduleRun{ID: "r1", Trigger: "schedule", At: model.NowMs(), SessionID: "a1", Status: model.RunError,
		Error: "AWS rejected key AKIAALPHACUSTOMER0001"})
	m.addRun(sc.ID, model.ScheduleRun{ID: "r2", Trigger: "schedule", At: model.NowMs(), Status: model.RunError,
		Error: "alpha: ALPHA-CUSTOMER host gone"})
	pb := "pb"
	if _, err := m.PatchSchedule(alice, sc.ID, ScheduleReq{ProjectID: &pb}); err != nil {
		t.Fatal(err)
	}
	text, _ := callOn(t, m, acmeConn(), "list_schedules", map[string]any{})
	if !strings.Contains(text, "nightly") {
		t.Fatalf("the Acme Home doesn't list it: %s", text)
	}
	if strings.Contains(text, "AKIA") || strings.Contains(text, "ALPHA-CUSTOMER") || strings.Contains(text, `"a1"`) {
		t.Errorf("the Acme Home sees alpha's runs: %s", text)
	}
	// Changed within its paddock, it keeps them.
	sc2, err := m.CreateSchedule(alice, ScheduleReq{ProjectID: &pb, Prompt: ptr("daily"), Cron: ptr("0 3 * * *"), Title: ptr("daily")})
	if err != nil {
		t.Fatal(err)
	}
	m.addRun(sc2.ID, model.ScheduleRun{ID: "r3", Trigger: "schedule", At: model.NowMs(), SessionID: "sess-beta", Status: model.RunError, Error: "beta failed"})
	if _, err := m.PatchSchedule(alice, sc2.ID, ScheduleReq{Prompt: ptr("daily, again")}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.st.Schedule(sc2.ID); len(got.Runs) != 1 {
		t.Errorf("its runs went: %+v", got.Runs)
	}
	if text, _ := callOn(t, m, acmeConn(), "list_schedules", map[string]any{}); !strings.Contains(text, "beta failed") {
		t.Errorf("its own runs aren't shown: %s", text)
	}
}

// L-8: a project's epic doesn't move along with it while its notes are
// about the work of other projects (their issues).
func TestMoveKeepsOtherProjectsNotes(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	alice := Actor{ID: "alice"}
	m.st.PutProject(model.Project{ID: "pc", Name: "gamma", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	pa, pc := "pa", "pc"
	e, err := m.CreateEpic(alice, EpicReq{Name: ptr("Rollout")})
	if err != nil {
		t.Fatal(err)
	}
	xa, _ := m.CreateIssue(alice, IssueReq{ProjectID: &pa, Title: ptr("alpha part"), Epic: &e.ID})
	xc, _ := m.CreateIssue(alice, IssueReq{ProjectID: &pc, Title: ptr("gamma part"), Epic: &e.ID})
	// gamma's agent noted something of gamma's customer.
	if _, err := m.patchEpic(issueActor{Actor: Actor{ID: "alice"}, via: "agent"}, e.ID, EpicReq{Note: ptr("GAMMA-CUSTOMER uses https://gamma.internal/v2"), Issue: xc.ID}); err != nil {
		t.Fatal(err)
	}
	none := ""
	if _, err := m.PatchIssue(alice, xc.ID, IssueReq{Epic: &none}); err != nil {
		t.Fatal(err)
	}
	mv, err := m.PaddockMovePreview(alice, "pa", "pdA")
	if err != nil {
		t.Fatal(err)
	}
	if len(mv.Blocked) == 0 {
		t.Errorf("not blocked by the epic's notes on gamma: %+v", mv)
	}
	if _, err := m.MoveToPaddock(alice, "pa", "pdA", MoveReq{}); err == nil {
		t.Error("moved")
	}
	if text, _ := callOn(t, m, acmeConn(), "read_epic", map[string]any{"epic": e.ID}); strings.Contains(text, "GAMMA-CUSTOMER") {
		t.Errorf("the Acme Home reads gamma's note: %s", text)
	}
	// Taken out of the epic, it moves; the epic stays.
	if _, err := m.PatchIssue(alice, xa.ID, IssueReq{Epic: &none}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.MoveToPaddock(alice, "pa", "pdA", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.st.Epic(e.ID); got.Paddock != "" {
		t.Errorf("the epic went to %q", got.Paddock)
	}
	// An epic whose notes are all about the project's own work moves along.
	solo, _ := m.CreateEpic(alice, EpicReq{Name: ptr("Solo"), Projects: &[]string{"pc"}})
	xs, _ := m.CreateIssue(alice, IssueReq{ProjectID: &pc, Title: ptr("solo part"), Epic: &solo.ID})
	if _, err := m.patchEpic(issueActor{Actor: Actor{ID: "alice"}, via: "agent"}, solo.ID, EpicReq{Note: ptr("gamma progress"), Issue: xs.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.MoveToPaddock(alice, "pc", "pdA", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.st.Epic(solo.ID); got.Paddock != "pdA" {
		t.Errorf("gamma's own epic stayed in %q", got.Paddock)
	}
}

// I-3: watch_session without arguments lists only the watched sessions of
// the Home's paddock.
func TestWatchListOnlyItsPaddock(t *testing.T) {
	m := paddockFixture(t)
	// As if watched from before beta's move.
	m.updateSession("home-acme", func(s *model.Session) { s.Watching = []string{"a1", "sess-beta"} })
	text, isErr := callOn(t, m, acmeConn(), "watch_session", map[string]any{})
	if isErr {
		t.Fatal(text)
	}
	if strings.Contains(text, "fix login") || strings.Contains(text, "a1") {
		t.Errorf("the Acme Home's list shows alpha's session: %s", text)
	}
	if !strings.Contains(text, "beta work") {
		t.Errorf("not its own: %s", text)
	}
}

// I-5: no tool added with AddTool takes the name of Collie's answer tools.
func TestOwnToolNamesHasAnswerTools(t *testing.T) {
	names := ownToolNames()
	for _, d := range homeAnswerToolDefs {
		if !slices.Contains(names, d["name"].(string)) {
			t.Errorf("%s is not one of Collie's own", d["name"])
		}
	}
	m := homeFixture(t)
	if err := m.AddTool(Tool{Def: map[string]any{"name": "answer_question"}, Call: func(model.Session, json.RawMessage) (string, error) { return "", nil }}); err == nil {
		t.Error("AddTool took answer_question")
	}
}

// I-6: the mover's archived Home conversations are listed too (Home still
// reads them), and can be deleted.
func TestMoveListsArchivedConversations(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	alice := Actor{ID: "alice"}
	m.updateSession("h1", func(s *model.Session) { s.UpdatedAt = model.NowMs() })
	m.updateSession("h2", func(s *model.Session) { s.UpdatedAt = model.NowMs(); s.Archived = true })
	mv, err := m.PaddockMovePreview(alice, "pa", "pdA")
	if err != nil {
		t.Fatal(err)
	}
	var arch *MoveConversation
	for i, c := range mv.Conversations {
		if c.ID == "h2" {
			arch = &mv.Conversations[i]
		}
	}
	if arch == nil || !arch.Archived {
		t.Fatalf("the archived conversation isn't listed as such: %+v", mv.Conversations)
	}
	done, err := m.MoveToPaddock(alice, "pa", "pdA", MoveReq{Delete: []string{"h2"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.st.Session("h2"); ok || done.Deleted != 1 {
		t.Errorf("not deleted: %+v", done)
	}
	// Archiving one that is archived already counts for nothing.
	m.st.PutSession(model.Session{ID: "h3", ProjectID: "hA", Owner: "alice", Title: "acme old", Status: model.StatusIdle, Archived: true, UpdatedAt: model.NowMs()})
	done, err = m.MoveToPaddock(alice, "pa", "", MoveReq{Archive: []string{"h3"}})
	if err != nil {
		t.Fatal(err)
	}
	if done.Archived != 0 {
		t.Errorf("archived %d", done.Archived)
	}
}

// L-7: a schedule's runs go with any change of its project, so that none
// of another project's reaches a paddock with a project moved there later.
func TestScheduleRunsGoWithItsProject(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	alice := Actor{ID: "alice"}
	m.st.PutProject(model.Project{ID: "pc", Name: "gamma", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	pa, pc := "pa", "pc"
	sc, err := m.CreateSchedule(alice, ScheduleReq{ProjectID: &pa, Prompt: ptr("nightly"), Cron: ptr("0 2 * * *"), Title: ptr("nightly")})
	if err != nil {
		t.Fatal(err)
	}
	m.addRun(sc.ID, model.ScheduleRun{ID: "r1", Trigger: "schedule", At: model.NowMs(), Status: model.RunError, Error: "alpha: ALPHA-CUSTOMER host gone"})
	if _, err := m.PatchSchedule(alice, sc.ID, ScheduleReq{ProjectID: &pc}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.MoveToPaddock(alice, "pc", "pdA", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if text, _ := callOn(t, m, acmeConn(), "list_schedules", map[string]any{}); strings.Contains(text, "ALPHA-CUSTOMER") {
		t.Errorf("the Acme Home sees alpha's run: %s", text)
	}
}

// L-7: what a Home made stays in its paddock: its schedule moves to no
// project of another one, and once its project moved away, no Home lists
// it (its instructions were written on the other side).
func TestHomeScheduleStaysInItsPaddock(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	alice := Actor{ID: "alice"}
	if text, isErr := callOn(t, m, acmeConn(), "create_schedule", map[string]any{"project": "beta", "prompt": "ACME-CONFIDENTIAL nightly", "cron": "0 2 * * *"}); isErr {
		t.Fatal(text)
	}
	var sc model.Schedule
	for _, s := range m.Schedules("alice") {
		if s.FromHome {
			sc = s
		}
	}
	pa := "pa"
	if _, err := m.PatchSchedule(alice, sc.ID, ScheduleReq{ProjectID: &pa}); err == nil {
		t.Error("a schedule the Acme Home made moved to alpha")
	}
	if _, err := m.MoveToPaddock(alice, "pb", "", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if text, _ := callOn(t, m, homeConn("alice", "h1"), "list_schedules", map[string]any{}); strings.Contains(text, "ACME-CONFIDENTIAL") {
		t.Errorf("the default Home lists the Acme Home's schedule: %s", text)
	}
	if text, isErr := callOn(t, m, homeConn("alice", "h1"), "delete_schedule", map[string]any{"schedule": sc.ID}); !isErr {
		t.Errorf("the default Home deleted it: %s", text)
	}
}

// HOME-1: an epic a paddock's Home made for another group before the fix
// becomes the paddock owner's, so that it doesn't come back to that
// group once the paddock is gone.
func TestOldEpicsBecomeThePaddockOwners(t *testing.T) {
	m := paddockFixture(t)
	m.st.PutEpic(model.Epic{ID: "ep-old", Name: "Old leak", OwnerGroup: "team", Paddock: "pdA", Contract: "ACME-CONFIDENTIAL", CreatedBy: "alice"})
	m.st.PutEpic(model.Epic{ID: "ep-mine", Name: "Mine in team's", OwnerUser: "alice", Paddock: "pdT", CreatedBy: "alice"})
	m.st.PutEpic(model.Epic{ID: "ep-other", Name: "Other group's", OwnerGroup: "other", Paddock: "pdT", CreatedBy: "alice"})
	m.ownEpicsByPaddock()
	if e, _ := m.st.Epic("ep-old"); e.OwnerUser != "alice" || e.OwnerGroup != "" {
		t.Errorf("in alice's paddock: %+v", e)
	}
	if e, _ := m.st.Epic("ep-mine"); e.OwnerUser != "alice" || e.OwnerGroup != "" {
		t.Errorf("alice's own in the team's paddock: %+v", e)
	}
	if e, _ := m.st.Epic("ep-other"); e.OwnerGroup != "team" || e.OwnerUser != "" {
		t.Errorf("another group's in the team's paddock: %+v", e)
	}
	m.st.DeletePaddock("pdA")
	if slices.ContainsFunc(m.ClientEpics("bob"), func(e model.Epic) bool { return e.ID == "ep-old" }) {
		t.Error("bob sees it once the paddock is gone")
	}
}

// L-8: notes a Home wrote keep a project from moving along with its epic:
// that Home sees every project of its paddock.
func TestMoveKeepsHomeNotes(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	alice := Actor{ID: "alice"}
	e, err := m.CreateEpic(alice, EpicReq{Name: ptr("Beta rollout"), Projects: &[]string{"pb"}})
	if err != nil {
		t.Fatal(err)
	}
	if text, isErr := callOn(t, m, acmeConn(), "update_epic", map[string]any{"epic": e.ID, "note": "delta (another Acme project) uses ACME-DELTA keys"}); isErr {
		t.Fatal(text)
	}
	if _, err := m.MoveToPaddock(alice, "pb", "", MoveReq{}); err == nil {
		t.Error("moved with the Acme Home's note")
	}
	if text, _ := callOn(t, m, homeConn("alice", "h1"), "read_epic", map[string]any{"epic": e.ID}); strings.Contains(text, "ACME-DELTA") {
		t.Errorf("the default Home reads it: %s", text)
	}
}
