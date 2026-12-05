package session

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

func issueSetup(t *testing.T) *Manager {
	t.Helper()
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "api", Name: "api-server", OwnerGroup: "team"})
	m.st.PutProject(model.Project{ID: "web", Name: "web-client", OwnerGroup: "team"})
	m.st.PutProject(model.Project{ID: "mine", Name: "my-app", OwnerUser: "alice"})
	return m
}

func mustIssue(t *testing.T, m *Manager, a Actor, pid, title string) model.Issue {
	t.Helper()
	x, err := m.CreateIssue(a, IssueReq{ProjectID: &pid, Title: &title})
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func TestKeyBase(t *testing.T) {
	for name, want := range map[string]string{
		"api-server": "API", "web": "WEB", "my-app": "MA", "x": "X", "ios": "IOS",
		"日本語": "P", "2fa-service": "P2FA", "a b c d": "ABC", "Collie": "COL",
	} {
		if got := keyBase(name); got != want {
			t.Errorf("keyBase(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestIssueKeysAndNumbers(t *testing.T) {
	m := issueSetup(t)
	m.st.PutProject(model.Project{ID: "api2", Name: "api-gateway", OwnerGroup: "team"})
	alice := Actor{ID: "alice"}
	a1 := mustIssue(t, m, alice, "api", "one")
	a2 := mustIssue(t, m, alice, "api", "two")
	g1 := mustIssue(t, m, alice, "api2", "gateway")
	if a1.Key != "API-1" || a2.Key != "API-2" || g1.Key != "API2-1" {
		t.Fatalf("keys %s %s %s", a1.Key, a2.Key, g1.Key)
	}
	if a1.Status != model.IssueTodo || a1.CreatedBy != "alice" || len(a1.Events) != 1 || a1.Events[0].Kind != "created" {
		t.Fatalf("new issue: %+v", a1)
	}
	// Found by its key, any case.
	x, err := m.visibleIssue("bob", "api-2")
	if err != nil || x.ID != a2.ID {
		t.Fatalf("by key: %v %v", x.ID, err)
	}
	// A deleted issue's number isn't used again.
	if err := m.DeleteIssue(alice, a2.ID); err != nil {
		t.Fatal(err)
	}
	if a3 := mustIssue(t, m, alice, "api", "three"); a3.Key != "API-3" {
		t.Fatalf("after a delete: %s", a3.Key)
	}
}

func TestIssueVisibility(t *testing.T) {
	m := issueSetup(t)
	alice, bob, carol := Actor{ID: "alice"}, Actor{ID: "bob"}, Actor{ID: "carol"}
	mustIssue(t, m, alice, "mine", "private")
	g := mustIssue(t, m, alice, "api", "group")
	if n := len(m.ClientIssues("bob")); n != 1 {
		t.Fatalf("bob sees %d issues, want the group's 1", n)
	}
	if n := len(m.ClientIssues("carol")); n != 0 {
		t.Fatalf("carol sees %d issues", n)
	}
	if _, err := m.CreateIssue(bob, IssueReq{ProjectID: ptr("mine"), Title: ptr("x")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob in alice's project: %v", err)
	}
	if _, err := m.PatchIssue(carol, g.ID, IssueReq{Title: ptr("x")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("carol changes a group issue: %v", err)
	}
	// bob (a member) changes it, but deleting is for its creator and the
	// project's managers.
	if _, err := m.PatchIssue(bob, g.ID, IssueReq{Status: ptr(model.IssueDone)}); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteIssue(bob, g.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("bob deletes alice's issue: %v", err)
	}
	b := mustIssue(t, m, bob, "api", "bob's")
	if err := m.DeleteIssue(alice, b.ID); err != nil {
		t.Fatalf("the group's owner deletes bob's issue: %v", err)
	}
	// Assignees see the project.
	if _, err := m.PatchIssue(alice, g.ID, IssueReq{Assignee: ptr("carol")}); err == nil {
		t.Fatal("carol assigned an issue she can't see")
	}
}

func TestIssueAgentsAndHome(t *testing.T) {
	m := issueSetup(t)
	alice := Actor{ID: "alice"}
	x := mustIssue(t, m, alice, "api", "work")
	agent := issueActor{Actor: alice, via: "agent", session: "s1"}
	home := issueActor{Actor: alice, via: "home"}

	// What an agent proposes waits in Triage.
	p, err := m.createIssue(agent, IssueReq{ProjectID: ptr("api"), Title: ptr("found a bug"), Status: ptr(model.IssueTodo)})
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != model.IssueTriage || p.ProposedBy != "s1" || p.Events[0].Kind != "proposed" {
		t.Fatalf("proposal: %+v", p)
	}
	// Agents and Home never mark an issue done or canceled.
	for _, a := range []issueActor{agent, home} {
		for _, st := range []string{model.IssueDone, model.IssueCanceled} {
			if _, err := m.patchIssue(a, x.ID, IssueReq{Status: ptr(st)}); !errors.Is(err, errDoneByPeople) {
				t.Errorf("%s to %s: %v", a.via, st, err)
			}
		}
	}
	// An agent: in review, a comment, a tick; nothing else.
	if _, err := m.patchIssue(agent, x.ID, IssueReq{Status: ptr(model.IssueBacklog)}); !errors.Is(err, errAgentStatus) {
		t.Fatalf("agent to backlog: %v", err)
	}
	if _, err := m.patchIssue(agent, x.ID, IssueReq{Title: ptr("mine now")}); err == nil {
		t.Fatal("an agent renamed its issue")
	}
	if _, err := m.PatchIssue(alice, x.ID, IssueReq{Checklist: &[]model.CheckItem{{Text: "tests"}, {Text: "docs"}}}); err != nil {
		t.Fatal(err)
	}
	nx, err := m.patchIssue(agent, x.ID, IssueReq{Status: ptr(model.IssueInReview), Check: ptr(1), Checked: ptr(true), Comment: ptr("done, see PR")})
	if err != nil {
		t.Fatal(err)
	}
	if nx.Status != model.IssueInReview || !nx.Checklist[1].Done || nx.Checklist[1].By != "agent" || nx.Checklist[0].Done {
		t.Fatalf("after the agent: %+v", nx)
	}
	last := nx.Events[len(nx.Events)-1]
	if last.Kind != "summary" || last.Via != "agent" || last.Session != "s1" || last.Text != "done, see PR" {
		t.Fatalf("the agent's note: %+v", last)
	}
	// A person accepts the proposal.
	acc, err := m.PatchIssue(alice, p.ID, IssueReq{Status: ptr(model.IssueTodo)})
	if err != nil || acc.Events[len(acc.Events)-1].Kind != "accepted" {
		t.Fatalf("accept: %v %+v", err, acc.Events)
	}
	// Agents propose a few per session at most.
	for i := 1; i < maxProposals; i++ {
		if _, err := m.createIssue(agent, IssueReq{ProjectID: ptr("api"), Title: ptr("more")}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.createIssue(agent, IssueReq{ProjectID: ptr("api"), Title: ptr("too many")}); err == nil {
		t.Fatal("no limit on proposals")
	}
}

func TestIssueBlockedBy(t *testing.T) {
	m := issueSetup(t)
	alice := Actor{ID: "alice"}
	server := mustIssue(t, m, alice, "api", "endpoint")
	client := mustIssue(t, m, alice, "web", "screen")
	ios := mustIssue(t, m, alice, "web", "app")
	if _, err := m.PatchIssue(alice, client.ID, IssueReq{BlockedBy: &[]string{server.Key}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PatchIssue(alice, ios.ID, IssueReq{BlockedBy: &[]string{client.ID}}); err != nil {
		t.Fatal(err)
	}
	// No loops, direct or through others, and not itself.
	if _, err := m.PatchIssue(alice, server.ID, IssueReq{BlockedBy: &[]string{ios.ID}}); err == nil {
		t.Fatal("a loop through client")
	}
	if _, err := m.PatchIssue(alice, server.ID, IssueReq{BlockedBy: &[]string{server.ID}}); err == nil {
		t.Fatal("waits for itself")
	}
	// The server's issue done: the client's waits for nothing now; the
	// app's still waits for the client's.
	if _, err := m.PatchIssue(alice, server.ID, IssueReq{Status: ptr(model.IssueDone)}); err != nil {
		t.Fatal(err)
	}
	c, _ := m.st.Issue(client.ID)
	if ev := c.Events[len(c.Events)-1]; ev.Kind != "unblocked" || ev.Text != server.Key || ev.Via != "collie" {
		t.Fatalf("client after the server's done: %+v", ev)
	}
	i, _ := m.st.Issue(ios.ID)
	if i.Events[len(i.Events)-1].Kind == "unblocked" {
		t.Fatal("the app's issue was freed while the client's isn't done")
	}
	// Deleting an issue drops it from what others wait for.
	if err := m.DeleteIssue(alice, client.ID); err != nil {
		t.Fatal(err)
	}
	if i, _ := m.st.Issue(ios.ID); len(i.BlockedBy) != 0 {
		t.Fatalf("still waits for a deleted issue: %v", i.BlockedBy)
	}
}

func TestEpics(t *testing.T) {
	m := issueSetup(t)
	alice, bob, carol := Actor{ID: "alice"}, Actor{ID: "bob"}, Actor{ID: "carol"}
	e, err := m.CreateEpic(bob, EpicReq{Name: ptr("Passkeys"), Group: ptr("team"), Contract: ptr("POST /login")})
	if err != nil {
		t.Fatal(err)
	}
	if e.Version != 1 || e.OwnerGroup != "team" || e.OwnerUser != "" {
		t.Fatalf("epic: %+v", e)
	}
	if _, err := m.CreateEpic(carol, EpicReq{Name: ptr("x"), Group: ptr("team")}); err == nil {
		t.Fatal("carol made an epic for a group she isn't in")
	}
	// Issues of the group's projects only.
	x := mustIssue(t, m, alice, "api", "server")
	if _, err := m.PatchIssue(alice, x.ID, IssueReq{Epic: ptr("Passkeys")}); err != nil {
		t.Fatal(err)
	}
	own := mustIssue(t, m, alice, "mine", "personal")
	if _, err := m.PatchIssue(alice, own.ID, IssueReq{Epic: &e.ID}); err == nil {
		t.Fatal("a personal project's issue in a group's epic")
	}
	if len(m.ClientEpics("carol")) != 0 || len(m.ClientEpics("alice")) != 1 {
		t.Fatal("epic visibility")
	}
	// An agent adds notes, nothing else.
	agent := issueActor{Actor: alice, via: "agent", session: "s1"}
	if _, err := m.patchEpic(agent, e.ID, EpicReq{Contract: ptr("changed")}); err == nil {
		t.Fatal("an agent changed the contract")
	}
	ne, err := m.patchEpic(agent, e.ID, EpicReq{Note: ptr("register returns credentialId"), Issue: x.ID})
	if err != nil || len(ne.Notes) != 1 || ne.Notes[0].Via != "agent" || ne.Notes[0].Issue != x.ID {
		t.Fatalf("note: %v %+v", err, ne.Notes)
	}
	// A changed contract is a new version; the same text isn't.
	ne, _ = m.PatchEpic(alice, e.ID, EpicReq{Contract: ptr("POST /login\nPOST /register")})
	ne, _ = m.PatchEpic(alice, e.ID, EpicReq{Contract: ptr("POST /login\nPOST /register")})
	if ne.Version != 2 || ne.ContractBy != "alice" {
		t.Fatalf("contract version %d by %s", ne.Version, ne.ContractBy)
	}
	// The issue's agent reads the contract and the note.
	text := m.issueText("alice", m.withKey(mustGet(t, m, x.ID)), false)
	for _, want := range []string{"Contract (version 2", "POST /register", "register returns credentialId"} {
		if !strings.Contains(text, want) {
			t.Errorf("issue text lacks %q:\n%s", want, text)
		}
	}
	// Deleting: its creator or the group's owners; its issues stay.
	if err := m.DeleteEpic(Actor{ID: "dave"}, e.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an outsider deletes: %v", err)
	}
	if err := m.DeleteEpic(alice, e.ID); err != nil {
		t.Fatal(err)
	}
	if x := mustGet(t, m, x.ID); x.Epic != "" {
		t.Fatal("the issue kept a deleted epic")
	}
}

func mustGet(t *testing.T, m *Manager, id string) model.Issue {
	t.Helper()
	x, ok := m.st.Issue(id)
	if !ok {
		t.Fatalf("no issue %s", id)
	}
	return x
}

func TestIssueSessionsAndMerge(t *testing.T) {
	m := issueSetup(t)
	alice := Actor{ID: "alice"}
	x := mustIssue(t, m, alice, "api", "endpoint")
	if _, err := m.issueForSession("alice", model.Project{ID: "web"}, x.Key); err == nil {
		t.Fatal("a session in another project")
	}
	s := model.Session{ID: "s1aaaaaaaa", ProjectID: "api", Owner: "alice", Worktree: true, Branch: issueBranch(x.Key, "s1aaaaaaaa"), Status: model.StatusIdle, Agent: "claude"}
	if s.Branch != "collie/api-1-s1aaaa" {
		t.Fatalf("branch %s", s.Branch)
	}
	m.st.PutSession(s)
	m.linkSession(alice, "", x.ID, s)
	x = mustGet(t, m, x.ID)
	if x.Status != model.IssueInProgress || !slices.Equal(x.Sessions, []string{"s1aaaaaaaa"}) {
		t.Fatalf("after starting a session: %s %v", x.Status, x.Sessions)
	}

	merged := map[string]bool{}
	m.mergedFor = func(p model.Project, owner string, ss []model.Session) map[string]bool {
		out := map[string]bool{}
		for _, s := range ss {
			if v, ok := merged[s.ID]; ok {
				out[s.ID] = v
			}
		}
		return out
	}
	// In progress: not looked at.
	merged["s1aaaaaaaa"] = true
	m.checkMerges()
	if x = mustGet(t, m, x.ID); x.Status != model.IssueInProgress {
		t.Fatalf("an issue in progress became %s", x.Status)
	}
	if _, err := m.patchIssue(issueActor{Actor: alice, via: "agent", session: s.ID}, x.ID, IssueReq{Status: ptr(model.IssueInReview)}); err != nil {
		t.Fatal(err)
	}
	// In review, but its branch has no commits of its own: stays.
	merged["s1aaaaaaaa"] = false
	m.checkMerges()
	if x = mustGet(t, m, x.ID); x.Status != model.IssueInReview {
		t.Fatalf("no commits, yet %s", x.Status)
	}
	// Merged: done, by Collie.
	merged["s1aaaaaaaa"] = true
	m.checkMerges()
	x = mustGet(t, m, x.ID)
	ev := x.Events[len(x.Events)-1]
	if x.Status != model.IssueDone || x.DoneAt == 0 || ev.Via != "collie" || ev.Text != "merged" {
		t.Fatalf("after the merge: %s %+v", x.Status, ev)
	}
}

func TestIssueTools(t *testing.T) {
	m := issueSetup(t)
	alice := Actor{ID: "alice"}
	x := mustIssue(t, m, alice, "api", "endpoint")
	other := mustIssue(t, m, alice, "web", "screen")
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "api", Owner: "alice", Issue: x.ID})
	m.st.PutSession(model.Session{ID: "s2", ProjectID: "api", Owner: "alice"})
	tc := &toolConn{scope: toolScope{uid: "alice", project: "api"}, session: "s1"}
	names := func(tc *toolConn) (out []string) {
		for _, d := range m.agentIssueDefs(tc) {
			out = append(out, d["name"].(string))
		}
		return out
	}
	if got := names(tc); !slices.Equal(got, []string{"issue_get", "issue_list", "issue_update", "issue_create"}) {
		t.Fatalf("tools of an issue's session: %v", got)
	}
	if got := names(&toolConn{scope: tc.scope, session: "s2"}); slices.Contains(got, "issue_update") {
		t.Fatalf("issue_update for a session without an issue: %v", got)
	}
	call := func(tc *toolConn, name, args string) (string, error) {
		return m.callAgentIssueTool(tc, name, []byte(args))
	}
	if text, err := call(tc, "issue_get", `{}`); err != nil || !strings.Contains(text, "API-1: endpoint") {
		t.Fatalf("issue_get: %v\n%s", err, text)
	}
	// Another project's issue: only of the session's epic.
	if _, err := call(tc, "issue_get", `{"issue":"`+other.Key+`"}`); err == nil {
		t.Fatal("read another project's issue outside its epic")
	}
	if _, err := call(tc, "issue_update", `{"status":"done"}`); err == nil {
		t.Fatal("an agent marked its issue done")
	}
	if _, err := call(&toolConn{scope: tc.scope, session: "s2"}, "issue_update", `{"status":"in_review"}`); !errors.Is(err, errAgentIssue) {
		t.Fatalf("issue_update without an issue: %v", err)
	}
	if text, err := call(tc, "issue_create", `{"title":"flaky test"}`); err != nil || !strings.Contains(text, "Triage") {
		t.Fatalf("issue_create: %v %s", err, text)
	}
	// Home: create with an epic, list, read.
	htc := &toolConn{scope: toolScope{uid: "alice"}}
	if _, err := m.callHomeIssueTool(htc, "create_epic", []byte(`{"name":"Passkeys","group":"team","contract":"POST /login"}`)); err != nil {
		t.Fatal(err)
	}
	text, err := m.callHomeIssueTool(htc, "create_issue", []byte(`{"project":"web-client","title":"login screen","epic":"Passkeys","blocked_by":["API-1"],"assignee":"me","checklist":["button","error"]}`))
	if err != nil || !strings.Contains(text, "WEB-2") {
		t.Fatalf("create_issue: %v %s", err, text)
	}
	if _, err := m.callHomeIssueTool(htc, "update_issue", []byte(`{"issue":"WEB-2","status":"done"}`)); err == nil {
		t.Fatal("Home marked an issue done")
	}
	list, _ := m.callHomeIssueTool(htc, "list_issues", []byte(`{"assignee":"me"}`))
	if !strings.Contains(list, "WEB-2") || !strings.Contains(list, "waits for API-1") || strings.Contains(list, "API-1 [") {
		t.Fatalf("list_issues: %s", list)
	}
	epic, _ := m.callHomeIssueTool(htc, "read_epic", []byte(`{"epic":"passkeys"}`))
	if !strings.Contains(epic, "POST /login") || !strings.Contains(epic, "WEB-2") {
		t.Fatalf("read_epic: %s", epic)
	}
}

func TestIssueNoteEvents(t *testing.T) {
	for _, c := range [][3]string{
		{"", "done", "done"},
		{"done", "issue:X", "done issue:X"},
		{"done issue:X", "waiting", "waiting issue:X"},
		{"issue:X", "done", "done issue:X"},
		{"", "issue:X", "issue:X"},
	} {
		if got := mergeNoteEvent(c[0], c[1]); got != c[2] {
			t.Errorf("mergeNoteEvent(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
	if b, i := splitNoteEvent("done issue:X"); b != "done" || i != "X" {
		t.Errorf("split: %q %q", b, i)
	}
}

func TestForgetProjectIssues(t *testing.T) {
	m := issueSetup(t)
	alice := Actor{ID: "alice"}
	a := mustIssue(t, m, alice, "api", "a")
	w := mustIssue(t, m, alice, "web", "w")
	if _, err := m.PatchIssue(alice, w.ID, IssueReq{BlockedBy: &[]string{a.ID}}); err != nil {
		t.Fatal(err)
	}
	m.forgetProjectIssues("api")
	if _, ok := m.st.Issue(a.ID); ok {
		t.Fatal("the project's issue stayed")
	}
	if w := mustGet(t, m, w.ID); len(w.BlockedBy) != 0 {
		t.Fatal("still waits for a gone project's issue")
	}
	if m.st.IssueKey("api") != "" {
		t.Fatal("the key stayed")
	}
}
