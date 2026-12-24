package session

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// paddockFixture is homeFixture with a paddock of alice's, Acme, holding
// her project beta (session sess-beta) and her Home there (conversation
// home-acme), and an empty paddock of the team's.
func paddockFixture(t *testing.T) *Manager {
	t.Helper()
	m := homeFixture(t)
	m.st.PutPaddock(model.Paddock{ID: "pdA", Name: "Acme", OwnerUser: "alice"})
	m.st.PutPaddock(model.Paddock{ID: "pdT", Name: "Team client", OwnerGroup: "team"})
	m.st.PutProject(model.Project{ID: "pb", Name: "beta", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container", Paddock: "pdA"})
	m.st.PutProject(model.Project{ID: "hA", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container", Paddock: "pdA", Network: model.NetAllowlist})
	m.st.PutSession(model.Session{ID: "sess-beta", ProjectID: "pb", Owner: "alice", Title: "beta work", Status: model.StatusIdle})
	m.st.PutSession(model.Session{ID: "home-acme", ProjectID: "hA", Owner: "alice", Title: "acme chat", Status: model.StatusIdle})
	return m
}

func acmeConn() *toolConn {
	return &toolConn{scope: toolScope{uid: "alice", paddock: "pdA"}, session: "home-acme"}
}

func hasID(text, id string) bool {
	return strings.Contains(text, `"id":"`+id+`"`) || strings.Contains(text, `"id": "`+id+`"`)
}

// withPodman gives m a sandbox whose podman is faked, as paddocks need
// containers.
func withPodman(t *testing.T, m *Manager) podmanFake {
	t.Helper()
	f := newPodmanFake(t)
	m.sb = sandbox.New(sandbox.Config{Podman: filepath.Join(f.dir, "podman"), DataDir: m.st.Dir()})
	if !m.sb.Available() {
		t.Skip("isolation is not supported here")
	}
	m.sb.SetNetRules(m.netProject) // (as NewManager does)
	m.sb.SetWalled(m.walledHome)
	m.sb.SetWalledOpen(m.openHome)
	m.sb.SetPaddockOf(m.ProjectPaddock)
	m.sb.SetPaddockRules(m.paddockRules)
	m.ctrActive = map[string]time.Time{}
	return f
}

// What existed before paddocks is in the default paddock, and its Home
// sees it as before; a Home in a paddock sees only that paddock's.
func TestPaddockListsOnlyItsOwn(t *testing.T) {
	m := paddockFixture(t)
	def, acme := homeConn("alice", "h1"), acmeConn()

	text, _ := callOn(t, m, def, "list_projects", map[string]any{})
	if !strings.Contains(text, "alpha") || !strings.Contains(text, "teamproj") || strings.Contains(text, "beta") {
		t.Errorf("default Home's projects: %s", text)
	}
	text, _ = callOn(t, m, acme, "list_projects", map[string]any{})
	if !strings.Contains(text, "beta") || strings.Contains(text, "alpha") || strings.Contains(text, "teamproj") {
		t.Errorf("Acme Home's projects: %s", text)
	}

	text, _ = callOn(t, m, def, "list_sessions", map[string]any{})
	for id, want := range map[string]bool{"a1": true, "t-alice": true, "h1": true, "h2": true, "sess-beta": false, "home-acme": false} {
		if hasID(text, id) != want {
			t.Errorf("default Home lists %s: %v, want %v\n%s", id, !want, want, text)
		}
	}
	text, _ = callOn(t, m, acme, "list_sessions", map[string]any{})
	for id, want := range map[string]bool{"sess-beta": true, "home-acme": true, "a1": false, "t-alice": false, "h1": false, "h2": false} {
		if hasID(text, id) != want {
			t.Errorf("Acme Home lists %s: %v, want %v\n%s", id, !want, want, text)
		}
	}
	// Naming a project of the other side finds nothing either.
	if text, isErr := callOn(t, m, acme, "list_sessions", map[string]any{"project": "alpha"}); !isErr {
		t.Errorf("Acme Home lists alpha's sessions: %s", text)
	}
	if text, isErr := callOn(t, m, def, "list_sessions", map[string]any{"project": "pb"}); !isErr {
		t.Errorf("default Home lists beta's sessions: %s", text)
	}
}

// Every tool that names a session or a project refuses those across the
// wall, both ways, Home conversations included.
func TestPaddockToolsRefuseTheOtherSide(t *testing.T) {
	m := paddockFixture(t)
	def, acme := homeConn("alice", "h1"), acmeConn()
	cases := []struct {
		tc   *toolConn
		tool string
		args map[string]any
	}{
		{acme, "read_session", map[string]any{"session": "a1"}},
		{acme, "read_session", map[string]any{"session": "h1"}},
		{acme, "read_session", map[string]any{"session": "t-alice"}},
		{def, "read_session", map[string]any{"session": "sess-beta"}},
		{def, "read_session", map[string]any{"session": "home-acme"}},
		{acme, "read_diff", map[string]any{"session": "a1"}},
		{def, "read_diff", map[string]any{"session": "sess-beta"}},
		{acme, "start_session", map[string]any{"project": "alpha", "prompt": "hi"}},
		{acme, "start_session", map[string]any{"project": "pa", "prompt": "hi"}},
		{def, "start_session", map[string]any{"project": "beta", "prompt": "hi"}},
		{def, "start_session", map[string]any{"project": "pb", "prompt": "hi"}},
		{acme, "send_message", map[string]any{"session": "a1", "text": "hi"}},
		{def, "send_message", map[string]any{"session": "sess-beta", "text": "hi"}},
		{acme, "watch_session", map[string]any{"session": "a1"}},
		{def, "watch_session", map[string]any{"session": "sess-beta"}},
		{acme, "stop_session", map[string]any{"session": "a1"}},
		{def, "stop_session", map[string]any{"session": "sess-beta"}},
		{acme, "archive_session", map[string]any{"session": "a1"}},
		{acme, "archive_session", map[string]any{"session": "h2"}},
		{def, "archive_session", map[string]any{"session": "home-acme"}},
		{def, "archive_session", map[string]any{"session": "sess-beta"}},
		{acme, "get_attachment", map[string]any{"session": "a1", "attachment": "x"}},
		{def, "get_attachment", map[string]any{"session": "sess-beta", "attachment": "x"}},
		{acme, "list_answer_rules", map[string]any{"project": "alpha"}},
		{def, "list_answer_rules", map[string]any{"project": "beta"}},
		{acme, "answer_question", map[string]any{"session": "a1", "rule": "r", "answers": map[string]any{"q": "a"}}},
		{def, "answer_question", map[string]any{"session": "sess-beta", "rule": "r", "answers": map[string]any{"q": "a"}}},
		{acme, "create_schedule", map[string]any{"project": "alpha", "prompt": "hi", "cron": "0 9 * * *"}},
		{def, "create_schedule", map[string]any{"project": "beta", "prompt": "hi", "cron": "0 9 * * *"}},
	}
	for _, c := range cases {
		who := "default Home"
		if c.tc == acme {
			who = "Acme Home"
		}
		if text, isErr := callOn(t, m, c.tc, c.tool, c.args); !isErr {
			t.Errorf("%s: %s %v went through: %s", who, c.tool, c.args, text)
		}
	}
	// Nothing changed on either side.
	for _, id := range []string{"a1", "h2", "sess-beta", "home-acme"} {
		if s, _ := m.st.Session(id); s.Archived || s.Status != model.StatusIdle {
			t.Errorf("%s changed: %+v", id, s)
		}
	}
	if h, _ := m.st.Session("h1"); len(h.Watching) > 0 {
		t.Errorf("the default Home watches %v", h.Watching)
	}
	if h, _ := m.st.Session("home-acme"); len(h.Watching) > 0 {
		t.Errorf("the Acme Home watches %v", h.Watching)
	}
	if n := len(m.Schedules("alice")); n != 0 {
		t.Errorf("%d schedules made", n)
	}
	// Its own side works.
	if text, isErr := callOn(t, m, acme, "read_session", map[string]any{"session": "sess-beta"}); isErr {
		t.Errorf("Acme Home can't read beta's session: %s", text)
	}
	if text, isErr := callOn(t, m, acme, "watch_session", map[string]any{"session": "sess-beta"}); isErr {
		t.Errorf("Acme Home can't watch beta's session: %s", text)
	}
}

// Schedules: Home lists only those of its paddock, and those it makes run
// in it.
func TestPaddockSchedules(t *testing.T) {
	m := paddockFixture(t)
	def, acme := homeConn("alice", "h1"), acmeConn()
	alice := Actor{ID: "alice"}
	pa, pb := "pa", "pb"
	if _, err := m.CreateSchedule(alice, ScheduleReq{ProjectID: &pa, Prompt: ptr("alpha job"), Cron: ptr("0 9 * * *"), Title: ptr("alpha job")}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateSchedule(alice, ScheduleReq{ProjectID: &pb, Prompt: ptr("beta job"), Cron: ptr("0 9 * * *"), Title: ptr("beta job")}); err != nil {
		t.Fatal(err)
	}
	text, _ := callOn(t, m, acme, "list_schedules", map[string]any{})
	if !strings.Contains(text, "beta job") || strings.Contains(text, "alpha job") {
		t.Errorf("Acme Home's schedules: %s", text)
	}
	text, _ = callOn(t, m, def, "list_schedules", map[string]any{})
	if strings.Contains(text, "beta job") || !strings.Contains(text, "alpha job") {
		t.Errorf("default Home's schedules: %s", text)
	}
	var alphaID string
	for _, sc := range m.Schedules("alice") {
		if sc.ProjectID == "pa" {
			alphaID = sc.ID
		}
	}
	if text, isErr := callOn(t, m, acme, "delete_schedule", map[string]any{"schedule": alphaID}); !isErr {
		t.Errorf("Acme Home deleted alpha's schedule: %s", text)
	}
	if text, isErr := callOn(t, m, acme, "create_schedule", map[string]any{"project": "beta", "prompt": "nightly", "cron": "0 2 * * *"}); isErr {
		t.Fatalf("Acme Home can't schedule in beta: %s", text)
	}
	if text, isErr := callOn(t, m, acme, "create_schedule", map[string]any{"project": "home", "prompt": "morning", "cron": "0 7 * * *"}); isErr {
		t.Fatalf("Acme Home can't schedule in Home: %s", text)
	}
	for _, sc := range m.Schedules("alice") {
		if !sc.FromHome {
			continue
		}
		if sc.Paddock != "pdA" {
			t.Errorf("schedule %q made by the Acme Home is in paddock %q", sc.Title, sc.Paddock)
		}
		if strings.Contains(sc.Prompt, "morning") && sc.ProjectID != "hA" {
			t.Errorf("its Home schedule runs in %s, not the Acme Home", sc.ProjectID)
		}
	}
	// Such a schedule's runs act as that Home: not in the default paddock.
	who := m.toolActor("alice", "pdA")
	if _, err := m.createSession(who, CreateSessionReq{ProjectID: "pa", Agent: "claude"}, "schedule"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a run of the Acme Home's schedule started in alpha: %v", err)
	}
}

// Issues and epics: a Home sees and changes only its paddock's; an epic
// stays within one paddock, and issues wait only for their paddock's.
func TestPaddockIssuesAndEpics(t *testing.T) {
	m := paddockFixture(t)
	def, acme := homeConn("alice", "h1"), acmeConn()
	alice := Actor{ID: "alice"}
	pa, pb := "pa", "pb"
	xa, err := m.CreateIssue(alice, IssueReq{ProjectID: &pa, Title: ptr("alpha issue")})
	if err != nil {
		t.Fatal(err)
	}
	xb, err := m.CreateIssue(alice, IssueReq{ProjectID: &pb, Title: ptr("beta issue")})
	if err != nil {
		t.Fatal(err)
	}
	ea, err := m.CreateEpic(alice, EpicReq{Name: ptr("Alpha epic"), Projects: &[]string{"pa"}})
	if err != nil {
		t.Fatal(err)
	}
	eb, err := m.CreateEpic(alice, EpicReq{Name: ptr("Beta epic"), Projects: &[]string{"pb"}})
	if err != nil {
		t.Fatal(err)
	}
	if ea.Paddock != "" || eb.Paddock != "pdA" {
		t.Fatalf("epics in %q and %q", ea.Paddock, eb.Paddock)
	}

	text, _ := callOn(t, m, acme, "list_issues", map[string]any{})
	if !strings.Contains(text, "beta issue") || strings.Contains(text, "alpha issue") {
		t.Errorf("Acme Home's issues: %s", text)
	}
	text, _ = callOn(t, m, def, "list_issues", map[string]any{})
	if strings.Contains(text, "beta issue") || !strings.Contains(text, "alpha issue") {
		t.Errorf("default Home's issues: %s", text)
	}
	text, _ = callOn(t, m, acme, "list_epics", map[string]any{})
	if !strings.Contains(text, "Beta epic") || strings.Contains(text, "Alpha epic") {
		t.Errorf("Acme Home's epics: %s", text)
	}
	text, _ = callOn(t, m, def, "list_epics", map[string]any{})
	if strings.Contains(text, "Beta epic") || !strings.Contains(text, "Alpha epic") {
		t.Errorf("default Home's epics: %s", text)
	}
	for _, c := range []struct {
		tc   *toolConn
		tool string
		args map[string]any
	}{
		{acme, "read_issue", map[string]any{"issue": xa.ID}},
		{def, "read_issue", map[string]any{"issue": xb.ID}},
		{acme, "update_issue", map[string]any{"issue": xa.ID, "title": "x"}},
		{def, "update_issue", map[string]any{"issue": xb.ID, "title": "x"}},
		{acme, "create_issue", map[string]any{"project": "alpha", "title": "x"}},
		{def, "create_issue", map[string]any{"project": "beta", "title": "x"}},
		{acme, "read_epic", map[string]any{"epic": ea.ID}},
		{def, "read_epic", map[string]any{"epic": eb.ID}},
		{acme, "update_epic", map[string]any{"epic": ea.ID, "name": "x"}},
		{acme, "update_epic", map[string]any{"epic": eb.ID, "projects": []string{"pb", "pa"}}},
		{acme, "update_issue", map[string]any{"issue": xb.ID, "blocked_by": []string{xa.ID}}},
		{acme, "start_session", map[string]any{"project": "alpha", "prompt": "x", "issue": xa.ID}},
	} {
		if text, isErr := callOn(t, m, c.tc, c.tool, c.args); !isErr {
			t.Errorf("%s %v went through: %s", c.tool, c.args, text)
		}
	}
	if x, _ := m.st.Issue(xa.ID); x.Title != "alpha issue" {
		t.Errorf("alpha's issue changed: %+v", x)
	}

	// People: one epic doesn't span paddocks, nor do waits.
	if _, err := m.PatchEpic(alice, ea.ID, EpicReq{Projects: &[]string{"pa", "pb"}}); err == nil {
		t.Error("an epic linked projects of two paddocks")
	}
	if _, err := m.PatchIssue(alice, xb.ID, IssueReq{Epic: &ea.ID}); err == nil {
		t.Error("beta's issue joined the default paddock's epic")
	}
	if _, err := m.PatchIssue(alice, xb.ID, IssueReq{BlockedBy: &[]string{xa.ID}}); err == nil {
		t.Error("beta's issue waits for alpha's")
	}
	// An empty epic goes where its first issue is.
	ee, err := m.CreateEpic(alice, EpicReq{Name: ptr("Empty")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.PatchIssue(alice, xb.ID, IssueReq{Epic: &ee.ID}); err != nil {
		t.Fatalf("beta's issue can't join an empty epic: %v", err)
	}
	if e, _ := m.st.Epic(ee.ID); e.Paddock != "pdA" {
		t.Errorf("the epic stayed in %q", e.Paddock)
	}
	if _, err := m.PatchIssue(alice, xa.ID, IssueReq{Epic: &ee.ID}); err == nil {
		t.Error("alpha's issue joined an epic of Acme's")
	}

	// What the Acme Home makes is Acme's.
	if text, isErr := callOn(t, m, acme, "create_epic", map[string]any{"name": "Acme launch"}); isErr {
		t.Fatalf("create_epic: %s", text)
	}
	for _, e := range m.st.Epics() {
		if e.Name == "Acme launch" && e.Paddock != "pdA" {
			t.Errorf("the Acme Home's epic is in %q", e.Paddock)
		}
	}
	if text, _ := callOn(t, m, def, "list_epics", map[string]any{}); strings.Contains(text, "Acme launch") {
		t.Errorf("the default Home sees the Acme Home's epic: %s", text)
	}
}

// "[Collie]" notifications: only the Home of the session's paddock is told,
// and is said to follow it.
func TestPaddockNotesStayInside(t *testing.T) {
	m := paddockFixture(t)
	// As if watched from before the wall: the default Home's notes about
	// beta say nothing.
	m.updateSession("h1", func(s *model.Session) { s.Watching = []string{"sess-beta"} })
	h1, _ := m.st.Session("h1")
	if n, ok := m.noteFor(m.homeActor(h1), "sess-beta", "done"); ok {
		t.Errorf("the default Home is told about beta: %+v", n)
	}
	if n, ok := m.noteFor(m.homeActor(h1), "sess-beta", "done issue:x"); ok {
		t.Errorf("the default Home is told about beta's issue: %+v", n)
	}
	s, _ := m.st.Session("sess-beta")
	if m.homeFollows(s) {
		t.Error("the default Home counts as following beta's session")
	}
	// A Home conversation whose Home is gone reaches nothing.
	if a := m.homeActor(model.Session{ID: "x", ProjectID: "gone", Owner: "alice"}); m.reaches(a, mustProject(t, m, "pa")) {
		t.Error("an orphan Home conversation reaches alpha")
	}
}

func mustProject(t *testing.T, m *Manager, id string) model.Project {
	t.Helper()
	p, ok := m.st.Project(id)
	if !ok {
		t.Fatalf("no project %s", id)
	}
	return p
}

// The tools socket of a paddock's Home serves only its conversations.
func TestPaddockToolsSocketScope(t *testing.T) {
	m := paddockFixture(t)
	acme, def := toolScope{uid: "alice", paddock: "pdA"}, toolScope{uid: "alice"}
	for _, c := range []struct {
		sc   toolScope
		sid  string
		want bool
	}{
		{acme, "home-acme", true}, {acme, "h1", false}, {acme, "sess-beta", false},
		{def, "h1", true}, {def, "home-acme", false},
	} {
		if got := m.toolSessionOK(c.sc, c.sid); got != c.want {
			t.Errorf("scope %+v, session %s: %v", c.sc, c.sid, got)
		}
	}
	if acme.key() == def.key() || m.toolDir(acme) == m.toolDir(def) || strings.HasPrefix(m.toolDir(acme), m.toolDir(def)) {
		t.Errorf("the Acme Home's socket isn't its own: %s vs %s", m.toolDir(acme), m.toolDir(def))
	}
}

// Tools added by AddTool reach a paddock's Home only when they keep to it.
func TestPaddockAddedTools(t *testing.T) {
	m := paddockFixture(t)
	call := func(s model.Session, _ json.RawMessage) (string, error) { return "ok", nil }
	if err := m.AddTool(Tool{Def: map[string]any{"name": "far_reach"}, Call: call}); err != nil {
		t.Fatal(err)
	}
	if err := m.AddTool(Tool{Def: map[string]any{"name": "kept_in"}, Call: call, Paddocks: true}); err != nil {
		t.Fatal(err)
	}
	names := func(tc *toolConn) []string {
		_, tools := m.addedTools(tc)
		var out []string
		for _, t := range tools {
			out = append(out, t.Def["name"].(string))
		}
		return out
	}
	if got := names(acmeConn()); !slices.Equal(got, []string{"kept_in"}) {
		t.Errorf("Acme Home gets %v", got)
	}
	if got := names(&toolConn{scope: toolScope{uid: "alice", project: "pb"}, session: "sess-beta"}); !slices.Equal(got, []string{"kept_in"}) {
		t.Errorf("beta's agent gets %v", got)
	}
	if got := names(homeConn("alice", "h1")); !slices.Equal(got, []string{"far_reach", "kept_in"}) {
		t.Errorf("the default Home gets %v", got)
	}
	if text, isErr := callOn(t, m, acmeConn(), "far_reach", map[string]any{}); !isErr {
		t.Errorf("Acme Home called far_reach: %s", text)
	}
}

// Read-only mounts: a Home mounts only its paddock's projects, and the
// default one no owner folder holding a project of a paddock (nor what a
// deleted one left).
func TestPaddockMounts(t *testing.T) {
	m, _ := newTestManager(t)
	root := m.cfg.ProjectRoot
	users := filepath.Join(root, "users")
	alpha := mkdir(t, users, "alice", "alpha")
	beta := mkdir(t, users, "alice", "beta")
	m.st.PutPaddock(model.Paddock{ID: "pdA", Name: "Acme", OwnerUser: "alice"})
	m.st.PutProject(model.Project{ID: "pa", Path: alpha, OwnerUser: "alice"})
	m.st.PutProject(model.Project{ID: "pb", Path: beta, OwnerUser: "alice", Paddock: "pdA"})

	got := m.homeMounts("alice", "", true)
	if slices.Contains(got, filepath.Join(users, "alice")) || slices.Contains(got, beta) || !slices.Contains(got, alpha) {
		t.Errorf("default Home mounts %v", got)
	}
	got = m.homeMounts("alice", "pdA", true)
	if !slices.Equal(got, []string{beta}) {
		t.Errorf("Acme Home mounts %v", got)
	}
	// A paddock nobody sees (a dangling reference) is seen by no Home.
	m.st.PutProject(model.Project{ID: "pz", Path: mkdir(t, users, "alice", "zeta"), OwnerUser: "alice", Paddock: "gone"})
	for _, pd := range []string{"", "pdA"} {
		if got := m.homeMounts("alice", pd, false); slices.Contains(got, filepath.Join(users, "alice", "zeta")) {
			t.Errorf("Home %q mounts a project of a deleted paddock", pd)
		}
	}

	// Once beta is deleted, its folder stays: the owner folder still
	// isn't mounted whole.
	m.deleteProject("pb")
	m.deleteProject("pz")
	if got := m.homeMounts("alice", "", false); slices.Contains(got, filepath.Join(users, "alice")) || slices.Contains(got, beta) {
		t.Errorf("after deleting beta, the default Home mounts %v", got)
	}
	// Removed for good: the owner folder can be mounted again.
	_ = os.RemoveAll(beta)
	_ = os.RemoveAll(filepath.Join(users, "alice", "zeta"))
	if got := m.homeMounts("alice", "", false); !slices.Contains(got, filepath.Join(users, "alice")) {
		t.Errorf("with beta's folder gone: %v", got)
	}
}

// Paddocks belong to a user or a group; the group's owners manage its.
// Projects go only into their owner's paddocks, moved by whoever manages
// them, and a paddock with projects isn't deleted.
func TestPaddockOwnersAndMoves(t *testing.T) {
	m := paddockFixture(t)
	alice, bob := Actor{ID: "alice"}, Actor{ID: "bob"}
	if _, err := m.CreatePaddock(alice, PaddockReq{Name: ptr("X")}); !errors.Is(err, errPaddockHomes) {
		t.Errorf("without containers: %v", err)
	}
	withPodman(t, m)
	if _, err := m.CreatePaddock(bob, PaddockReq{Name: ptr("Bob's"), Group: ptr("team")}); !errors.Is(err, ErrForbidden) {
		t.Errorf("a member made a group paddock: %v", err)
	}
	if _, err := m.CreatePaddock(bob, PaddockReq{Name: ptr("x"), Group: ptr("other")}); err == nil {
		t.Error("a paddock for a group bob isn't in")
	}
	pd, err := m.CreatePaddock(alice, PaddockReq{Name: ptr("  Globex  "), NetAllow: &[]string{"api.globex.example"}, Fresh: true})
	if err != nil || pd.Name != "Globex" || pd.OwnerUser != "alice" || !slices.Equal(pd.NetAllow, []string{"api.globex.example"}) {
		t.Fatalf("CreatePaddock: %+v, %v", pd, err)
	}
	if _, err := m.PatchPaddock(bob, pd.ID, PaddockReq{Name: ptr("mine")}); err == nil {
		t.Error("bob renamed alice's paddock")
	}
	if _, err := m.PatchPaddock(bob, "pdT", PaddockReq{Name: ptr("mine")}); !errors.Is(err, ErrForbidden) {
		t.Errorf("a member renamed the group's paddock: %v", err)
	}

	// Personal projects into personal paddocks, group ones into the group's.
	if _, err := m.MoveToPaddock(alice, "pt", "pdA", MoveReq{}); err == nil {
		t.Error("a group project went into alice's paddock")
	}
	if _, err := m.MoveToPaddock(alice, "pa", "pdT", MoveReq{}); err == nil {
		t.Error("alice's project went into the group's paddock")
	}
	if _, err := m.MoveToPaddock(bob, "pt", "pdT", MoveReq{}); err == nil {
		t.Error("a member moved the group's project")
	}
	if err := m.DeletePaddock(alice, "pdA"); !errors.Is(err, errPaddockInUse) {
		t.Errorf("deleting a paddock with a project: %v", err)
	}

	// A policy (a build's) can refuse.
	m.PaddockPolicy = func(a Actor, c PaddockChange) error {
		if c.Op == "move" && c.To == pd.ID {
			return errors.New("not by policy")
		}
		return nil
	}
	if _, err := m.MoveToPaddock(alice, "pa", pd.ID, MoveReq{}); err == nil || !strings.Contains(err.Error(), "policy") {
		t.Errorf("policy: %v", err)
	}
	m.PaddockPolicy = nil
}

// Moving a project: the preview names the Home conversations of the
// paddock it leaves that may have read it, and its memory; the move
// archives or deletes those chosen, stops watches across the wall, and pauses
// schedules Home made there. An epic with other projects keeps it from
// moving.
func TestPaddockMoveProject(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	alice := Actor{ID: "alice"}
	ws := mustProject(t, m, "ha").Path
	if err := os.WriteFile(filepath.Join(ws, "NOTES.md"), []byte("alpha notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	// h1 watched a1, and was active since alpha came into the default paddock.
	m.updateSession("h1", func(s *model.Session) { s.Watching = []string{"a1"}; s.UpdatedAt = model.NowMs() })
	m.updateSession("h2", func(s *model.Session) { s.UpdatedAt = model.NowMs() })
	pa := "pa"
	sc, err := m.CreateSchedule(alice, ScheduleReq{ProjectID: &pa, Prompt: ptr("job"), Cron: ptr("0 9 * * *"), fromHome: true})
	if err != nil {
		t.Fatal(err)
	}

	// In an epic with another project: not until it leaves the epic.
	e, err := m.CreateEpic(alice, EpicReq{Name: ptr("Both"), Projects: &[]string{"pa", "ha"}})
	if err == nil {
		t.Fatalf("an epic linked a Home: %+v", e)
	}
	m.st.PutProject(model.Project{ID: "pc", Name: "gamma", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	e, err = m.CreateEpic(alice, EpicReq{Name: ptr("Both"), Projects: &[]string{"pa", "pc"}})
	if err != nil {
		t.Fatal(err)
	}
	mv, err := m.PaddockMovePreview(alice, "pa", "pdA")
	if err != nil {
		t.Fatal(err)
	}
	if len(mv.Blocked) == 0 {
		t.Fatalf("not blocked by the epic: %+v", mv)
	}
	if _, err := m.MoveToPaddock(alice, "pa", "pdA", MoveReq{}); err == nil {
		t.Fatal("moved while in an epic with gamma")
	}
	if _, err := m.PatchEpic(alice, e.ID, EpicReq{Projects: &[]string{"pc"}}); err != nil {
		t.Fatal(err)
	}
	solo, err := m.CreateEpic(alice, EpicReq{Name: ptr("Solo"), Projects: &[]string{"pa"}})
	if err != nil {
		t.Fatal(err)
	}

	mv, err = m.PaddockMovePreview(alice, "pa", "pdA")
	if err != nil || len(mv.Blocked) > 0 {
		t.Fatalf("preview: %+v, %v", mv, err)
	}
	var convs []string
	for _, c := range mv.Conversations {
		convs = append(convs, c.ID)
	}
	if !slices.Contains(convs, "h1") || !slices.Contains(convs, "h2") || slices.Contains(convs, "home-acme") || !mv.Memory || len(mv.Schedules) != 1 {
		t.Errorf("preview: %+v", mv)
	}
	done, err := m.MoveToPaddock(alice, "pa", "pdA", MoveReq{Archive: []string{"h1", "h2", "home-acme", "a1"}, Delete: []string{"h2", "home-acme", "a1"}})
	if err != nil {
		t.Fatal(err)
	}
	if p := mustProject(t, m, "pa"); p.Paddock != "pdA" || p.PaddockAt == 0 {
		t.Errorf("after the move: %+v", p)
	}
	if e, _ := m.st.Epic(solo.ID); e.Paddock != "pdA" {
		t.Errorf("its epic stayed in %q", e.Paddock)
	}
	if h, _ := m.st.Session("h1"); done.Archived != 1 || !h.Archived {
		t.Errorf("archived %d (only the mover's conversations of the old paddock may be)", done.Archived)
	}
	if _, ok := m.st.Session("h2"); ok || done.Deleted != 1 {
		t.Errorf("deleted %d; h2 is still there: %v", done.Deleted, ok)
	}
	if h, ok := m.st.Session("home-acme"); !ok || h.Archived {
		t.Error("a conversation of the new paddock was archived or deleted")
	}
	if s, ok := m.st.Session("a1"); !ok || s.Archived {
		t.Error("a session of the project was archived or deleted")
	}
	if h, _ := m.st.Session("h1"); slices.Contains(h.Watching, "a1") {
		t.Error("the default Home still watches a1")
	}
	if got, _ := m.st.Schedule(sc.ID); !got.Paused {
		t.Error("the default Home's schedule in alpha still runs")
	}
	// And now the walls are where they should be.
	if text, _ := callOn(t, m, homeConn("alice", "h1"), "list_projects", map[string]any{}); strings.Contains(text, "alpha") {
		t.Errorf("the default Home still lists alpha: %s", text)
	}
	if text, _ := callOn(t, m, acmeConn(), "list_projects", map[string]any{}); !strings.Contains(text, "alpha") {
		t.Errorf("the Acme Home doesn't list alpha: %s", text)
	}
	// Back to the default paddock.
	if _, err := m.MoveToPaddock(alice, "pa", "", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if p := mustProject(t, m, "pa"); p.Paddock != "" {
		t.Errorf("back: %+v", p)
	}
}

// Moving a project out of a paddock drops the agents' sign-ins from its
// container homes: they were the old paddock's, and its next start puts
// the new one's in (sandbox/signins.go). Other projects' homes keep theirs.
func TestPaddockMoveDropsSignIns(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	plant := func(pid string) {
		t.Helper()
		r, err := os.OpenRoot(mkdirAll(t, m.sb.HomeDir(pid, "alice")))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if err := r.MkdirAll(".codex", 0o700); err != nil {
			t.Fatal(err)
		}
		if err := r.WriteFile(".codex/auth.json", []byte(`{"OPENAI_API_KEY":"sk-`+pid+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	has := func(pid string) bool {
		_, err := os.Lstat(filepath.Join(m.sb.HomeDir(pid, "alice"), ".codex", "auth.json"))
		return err == nil
	}
	plant("pa")
	plant("pb")
	if _, err := m.MoveToPaddock(Actor{ID: "alice"}, "pa", "pdA", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if has("pa") {
		t.Error("the moved project's home kept the default paddock's Codex login")
	}
	if !has("pb") {
		t.Error("a project that stayed lost its login")
	}
	plant("pa")
	if _, err := m.MoveToPaddock(Actor{ID: "alice"}, "pa", "", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if has("pa") {
		t.Error("moved back: the home kept pdA's Codex login")
	}
}

func mkdirAll(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A paddock's Home runs in a container with no network of its own, its
// proxy allowing only the agents' hosts and the paddock's list; it has no
// GitHub, and no agent whose own tools reach out past the proxy.
func TestPaddockHomeRuns(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	m.st.UpdatePaddock("pdA", func(x *model.Paddock) { x.NetAllow = []string{"api.acme.example"} })
	alice := Actor{ID: "alice"}
	h, err := m.EnsureHomeIn(alice, "pdA")
	if err != nil {
		t.Fatal(err)
	}
	if h.ID != "hA" {
		t.Errorf("a second Home in Acme: %+v", h)
	}
	if _, err := m.EnsureHomeIn(Actor{ID: "bob"}, "pdA"); err == nil {
		t.Error("bob got a Home in alice's paddock")
	}
	bobs, err := m.EnsureHomeIn(Actor{ID: "bob"}, "pdT")
	if err != nil {
		t.Fatal(err)
	}
	if bobs.Paddock != "pdT" || bobs.Network != model.NetAllowlist || bobs.Runtime != "container" || bobs.OwnerUser != "bob" {
		t.Errorf("bob's Home in the team's paddock: %+v", bobs)
	}
	net := m.homeNet(h)
	if net.Network != model.NetAllowlist || !slices.Contains(net.NetAllow, "api.acme.example") {
		t.Errorf("the Acme Home's network: %+v", net)
	}
	if !m.walledHome("hA") || m.walledHome("ha") || m.walledHome("pb") {
		t.Error("walledHome")
	}
	// Its container: no network of its own, only beta mounted (read-only).
	t.Cleanup(func() { m.closeToolSockets("hA") })
	if err := m.ensureContainer(mustProject(t, m, "hA"), "alice", nil); err != nil {
		t.Fatal(err)
	}
	var run string
	for _, l := range strings.Split(f.get("log"), "\n") {
		if strings.HasPrefix(l, "run ") {
			run = l
		}
	}
	pa, pb := mustProject(t, m, "pa"), mustProject(t, m, "pb")
	if !strings.Contains(run, "--network none") || !strings.Contains(run, "HTTPS_PROXY=") ||
		!strings.Contains(run, pb.Path+":") || strings.Contains(run, pa.Path) {
		t.Errorf("the Acme Home's container: %s", run)
	}
	if _, err := m.createSession(alice, CreateSessionReq{ProjectID: "hA", Agent: "antigravity"}, ""); !errors.Is(err, errPaddockAgent) {
		t.Errorf("Antigravity in the Acme Home: %v", err)
	}
	// One value, in the form Claude Code takes (checked with 2.1: system/init
	// then lists neither tool), so nothing after it is read as a tool name.
	if !slices.Equal(walledClaudeArgs, []string{"--disallowedTools", "WebFetch,WebSearch"}) {
		t.Errorf("Claude Code's web tools stay on: %v", walledClaudeArgs)
	}
}

// Ways across the wall found in review: sessions on another server,
// hints in errors, an epic carrying its notes over, and links printed.
func TestPaddockNoWayRound(t *testing.T) {
	m := paddockFixture(t)
	acme := acmeConn()
	def := func() *toolConn { return homeConn("alice", "h1") }
	alice := Actor{ID: "alice"}

	// Another server's sessions are in the default paddock: the Acme Home
	// doesn't watch them, nor is it told about them.
	far, _ := newTestManager(t)
	far.toolLn = map[string]net.Listener{}
	far.st.PutProject(model.Project{ID: "fp", Name: "far", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	far.st.PutSession(model.Session{ID: "f1", ProjectID: "fp", Owner: "alice", Title: "far work", Status: model.StatusIdle})
	m.SetRemote(&watchRemote{toolsRemote{other: far}})
	var up atomic.Bool
	up.Store(true)
	far.SetNotesElsewhere(farNotes{to: m, up: &up})
	if text, isErr := callOn(t, m, acme, "watch_session", map[string]any{"session": "f1"}); !isErr || strings.Contains(text, "another server") {
		t.Errorf("the Acme Home watches a session on another server: %s", text)
	}
	if s, _ := far.st.Session("f1"); len(s.WatchedElsewhere) > 0 {
		t.Errorf("watched there for %v", s.WatchedElsewhere)
	}
	// (While the default Home can.)
	if text, isErr := callOn(t, m, def(), "watch_session", map[string]any{"session": "f1"}); isErr || !strings.Contains(text, "another server") {
		t.Fatalf("the default Home can't watch f1: %s", text)
	}
	m.updateSession("home-acme", func(s *model.Session) { s.Watching = []string{"f1"} })
	m.NotesFromElsewhere("alice", []model.Note{{Session: "f1", Event: "done", Title: "far work"}})
	m.noteMu.Lock()
	b := m.notes["home-acme"]
	m.noteMu.Unlock()
	if b != nil && len(b.far) > 0 {
		t.Errorf("the Acme Home is told about f1: %+v", b.far)
	}

	pa, pb := "pa", "pb"
	xa, err := m.CreateIssue(alice, IssueReq{ProjectID: &pa, Title: ptr("alpha secret plan")})
	if err != nil {
		t.Fatal(err)
	}
	// Starting beta's session from alpha's issue: no hint that it exists.
	text, isErr := callOn(t, m, acme, "start_session", map[string]any{"project": "beta", "prompt": "x", "issue": m.withKey(xa).Key})
	if !isErr || strings.Contains(text, "issue's project") {
		t.Errorf("start_session with alpha's issue: %s", text)
	}

	// A link made before the wall (by hand here) shows no title across.
	xb, err := m.CreateIssue(alice, IssueReq{ProjectID: &pb, Title: ptr("beta issue")})
	if err != nil {
		t.Fatal(err)
	}
	m.st.UpdateIssue(xb.ID, func(x *model.Issue) bool { x.BlockedBy = []string{xa.ID}; return true })
	if text, _ := callOn(t, m, acme, "read_issue", map[string]any{"issue": xb.ID}); strings.Contains(text, "secret plan") || !strings.Contains(text, "out of your reach") {
		t.Errorf("the Acme Home reads alpha's issue through the link: %s", text)
	}

	// An empty epic with notes from its work stays where that work was.
	ea, err := m.CreateEpic(alice, EpicReq{Name: ptr("Alpha launch")})
	if err != nil {
		t.Fatal(err)
	}
	m.st.UpdateEpic(ea.ID, func(e *model.Epic) bool {
		e.Notes = append(e.Notes, model.EpicNote{Text: "alpha's endpoint is /v2/secret"})
		return true
	})
	if _, err := m.PatchIssue(alice, xb.ID, IssueReq{Epic: &ea.ID}); err == nil {
		t.Error("beta's issue took alpha's epic, notes and all, into Acme")
	}
}

// A project can be made straight into one of its owner's paddocks, by
// whoever may make it; a build's policy hears of every new project (and
// may refuse one) before anything is made.
func TestPaddockAtCreate(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	var heard []PaddockChange
	m.PaddockPolicy = func(a Actor, c PaddockChange) error {
		heard = append(heard, c)
		if c.Op == "new" && c.Project.Name == "refused" {
			return errors.New("not by policy")
		}
		return nil
	}
	p, err := m.CreateProject(alice, CreateProjectReq{Kind: "empty", Name: "acme-app", Paddock: "pdA"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Paddock != "pdA" || p.PaddockAt == 0 || mustProject(t, m, p.ID).Paddock != "pdA" {
		t.Errorf("made into Acme: %+v", p)
	}
	if len(heard) != 1 || heard[0].Op != "new" || heard[0].To != "pdA" || heard[0].Paddock.ID != "pdA" || heard[0].Project.OwnerUser != "alice" || heard[0].Project.Path != p.Path {
		t.Errorf("the policy heard %+v", heard)
	}
	// Only Acme's Home mounts it; the default one doesn't, nor alice's
	// folder whole.
	if got := m.homeMounts("alice", "", false); slices.ContainsFunc(got, func(d string) bool { return within(p.Path, d) }) {
		t.Errorf("the default Home mounts %v", got)
	}
	if got := m.homeMounts("alice", "pdA", false); !slices.Contains(got, p.Path) {
		t.Errorf("the Acme Home mounts %v", got)
	}
	if text, _ := callOn(t, m, homeConn("alice", "h1"), "list_projects", map[string]any{}); hasID(text, p.ID) {
		t.Errorf("the default Home lists it: %s", text)
	}
	heard = nil
	d, err := m.CreateProject(alice, CreateProjectReq{Kind: "empty", Name: "plain"})
	if err != nil || d.Paddock != "" || len(heard) != 1 || heard[0].Op != "new" || heard[0].To != "" {
		t.Errorf("made into the default paddock: %+v, %v; heard %+v", d, err, heard)
	}

	// Refused by the policy: nothing is made.
	if _, err := m.CreateProject(alice, CreateProjectReq{Kind: "empty", Name: "refused", Paddock: "pdA"}); err == nil || !strings.Contains(err.Error(), "policy") {
		t.Errorf("policy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p.Path), "refused")); err == nil {
		t.Error("a refused project's folder was made")
	}

	// Only into its owner's paddocks.
	for _, c := range []struct {
		a   Actor
		req CreateProjectReq
	}{
		{alice, CreateProjectReq{Kind: "empty", Name: "x1", Paddock: "pdT"}},                // a group's, for her own
		{alice, CreateProjectReq{Kind: "empty", Name: "x2", Paddock: "pdA", Group: "team"}}, // hers, for the group's
		{bob, CreateProjectReq{Kind: "empty", Name: "x3", Paddock: "pdA"}},                  // alice's
		{alice, CreateProjectReq{Kind: "empty", Name: "x4", Paddock: "nope"}},
	} {
		if p, err := m.CreateProject(c.a, c.req); err == nil {
			t.Errorf("%s made %+v", c.a.ID, p)
		}
	}
	// A member makes the group's project in the group's paddock.
	g, err := m.CreateProject(bob, CreateProjectReq{Kind: "empty", Name: "team-client", Group: "team", Paddock: "pdT"})
	if err != nil || g.Paddock != "pdT" || g.OwnerGroup != "team" {
		t.Errorf("bob's group project: %+v, %v", g, err)
	}

	// Not while a Home of someone who would see it runs on the server.
	m.st.UpdateProject("ha", func(x *model.Project) { x.Runtime = "host" })
	if _, err := m.CreateProject(alice, CreateProjectReq{Kind: "empty", Name: "x5", Paddock: "pdA"}); err == nil || !strings.Contains(err.Error(), "directly on the server") {
		t.Errorf("with a Home on the server: %v", err)
	}
	if _, err := m.CreateProject(bob, CreateProjectReq{Kind: "empty", Name: "x6", Group: "team", Paddock: "pdT"}); err == nil {
		t.Error("a group project into a paddock, while a member's Home runs on the server")
	}
}

// A build may wall the default paddock's Homes off too: then they reach
// out as a paddock's Homes do, and still see the default paddock's
// projects.
func TestDefaultHomeWall(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	ha := mustProject(t, m, "ha")
	allowlisted := func(p model.Project) bool { return p.Allowlisted() }
	if m.homeWalled(ha) || m.walledHome("ha") || allowlisted(m.homeNet(ha)) {
		t.Fatal("the default Home is walled off without the build asking")
	}
	walled := true
	m.DefaultHomeWall = func() (bool, []string) { return walled, []string{"api.corp.example"} }
	m.DefaultHomeWallChanged()
	if !m.homeWalled(ha) || !m.walledHome("ha") || m.walledHome("pa") {
		t.Error("homeWalled")
	}
	if net := m.homeNet(ha); !allowlisted(net) || !slices.Equal(net.NetAllow, []string{"api.corp.example"}) {
		t.Errorf("its network: %+v", net)
	}
	t.Cleanup(func() { m.closeToolSockets("ha") })
	if err := m.ensureContainer(ha, "alice", nil); err != nil {
		t.Fatal(err)
	}
	var run string
	for _, l := range strings.Split(f.get("log"), "\n") {
		if strings.HasPrefix(l, "run ") {
			run = l
		}
	}
	if !strings.Contains(run, "--network none") || !strings.Contains(run, "HTTPS_PROXY=") || !strings.Contains(run, "/etc/claude-code:ro") {
		t.Errorf("its container: %s", run)
	}
	if _, err := m.createSession(Actor{ID: "alice"}, CreateSessionReq{ProjectID: "ha", Agent: "antigravity"}, ""); !errors.Is(err, errPaddockAgent) {
		t.Errorf("Antigravity in the walled default Home: %v", err)
	}
	// What it sees doesn't change.
	if text, _ := callOn(t, m, homeConn("alice", "h1"), "list_projects", map[string]any{}); !hasID(text, "pa") || hasID(text, "pb") {
		t.Errorf("the walled default Home lists %s", text)
	}
	// No Home on the server itself then.
	n := newHomeTestManager(t)
	n.DefaultHomeWall = m.DefaultHomeWall
	if _, err := n.EnsureHome(Actor{ID: "root", Name: "root", Admin: true}); !errors.Is(err, errHomeUnavailable) {
		t.Errorf("an admin's Home on the server: %v", err)
	}
	walled = false
	m.DefaultHomeWallChanged()
	if m.homeWalled(ha) || allowlisted(m.homeNet(ha)) {
		t.Error("still walled off")
	}
}

// A paddock's Home asks only about its paddock's issues, and what the user
// confirms is marked Done only while it is still in the asking Home's
// paddock.
func TestPaddockDoneAsks(t *testing.T) {
	m := paddockFixture(t)
	def, acme := homeConn("alice", "h1"), acmeConn()
	alice := Actor{ID: "alice"}
	pa, pb := "pa", "pb"
	xa, err := m.CreateIssue(alice, IssueReq{ProjectID: &pa, Title: ptr("alpha secret plan")})
	if err != nil {
		t.Fatal(err)
	}
	xb, err := m.CreateIssue(alice, IssueReq{ProjectID: &pb, Title: ptr("beta issue")})
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{xa.Key, xa.ID} {
		if text, isErr := callOn(t, m, acme, "propose_done", map[string]any{"issues": []string{ref, xb.Key}}); !isErr || strings.Contains(text, "secret") {
			t.Errorf("the Acme Home asks about alpha's issue (%s): %s", ref, text)
		}
	}
	if text, isErr := callOn(t, m, def, "propose_done", map[string]any{"issues": []string{xb.Key}}); !isErr || strings.Contains(text, "beta") {
		t.Errorf("the default Home asks about beta's issue: %s", text)
	}
	if text, isErr := callOn(t, m, acme, "propose_done", map[string]any{"issues": []string{xb.Key}}); isErr {
		t.Fatalf("the Acme Home asks about its own: %s", text)
	}
	if text, isErr := callOn(t, m, def, "propose_done", map[string]any{"issues": []string{xa.Key}}); isErr {
		t.Fatalf("the default Home asks about its own: %s", text)
	}
	acmeAsk, defAsk := doneAskItems(t, m, "home-acme")[0], doneAskItems(t, m, "h1")[0]

	// The walls move before she confirms: alpha into Acme, beta out of it.
	a, b := mustProject(t, m, "pa"), mustProject(t, m, "pb")
	a.Paddock, b.Paddock = "pdA", ""
	m.st.PutProject(a)
	m.st.PutProject(b)
	for _, c := range []struct {
		sid, item, issue string
	}{{"home-acme", acmeAsk.ID, xb.ID}, {"h1", defAsk.ID, xa.ID}} {
		da, err := m.AnswerDoneAsk(alice, c.sid, c.item, DoneAskReply{Confirm: []string{c.issue}})
		if err != nil || len(da.Done) != 0 || !slices.Equal(da.Skipped, []string{c.issue}) {
			t.Errorf("%s: %+v %v", c.sid, da, err)
		}
		if mustGet(t, m, c.issue).Status == model.IssueDone {
			t.Errorf("%s: marked done across the wall", c.sid)
		}
	}
}
