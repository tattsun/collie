package session

import (
	"errors"
	"fmt"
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
	x, err := m.visibleIssue(Actor{ID: "bob"}, "api-2")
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
	// Agents and Home never mark an issue done; agents don't cancel one
	// either, but Home may (and open it again).
	for _, a := range []issueActor{agent, home} {
		if _, err := m.patchIssue(a, x.ID, IssueReq{Status: ptr(model.IssueDone)}); !errors.Is(err, errDoneByPeople) {
			t.Errorf("%s to done: %v", a.via, err)
		}
	}
	if _, err := m.patchIssue(agent, x.ID, IssueReq{Status: ptr(model.IssueCanceled)}); !errors.Is(err, errAgentCancel) {
		t.Errorf("agent to canceled: %v", err)
	}
	dup := mustIssue(t, m, alice, "api", "duplicate")
	if c, err := m.patchIssue(home, dup.ID, IssueReq{Status: ptr(model.IssueCanceled)}); err != nil || c.Status != model.IssueCanceled || c.Events[len(c.Events)-1].Via != "home" {
		t.Fatalf("Home cancels: %v %+v", err, c)
	}
	if c, err := m.patchIssue(home, dup.ID, IssueReq{Status: ptr(model.IssueTodo)}); err != nil || c.Status != model.IssueTodo {
		t.Fatalf("Home opens it again: %v %+v", err, c)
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
	// A session has a few proposals waiting at most; accepting or
	// declining one makes room (p, accepted above, doesn't count).
	var more []model.Issue
	for range maxProposals {
		y, err := m.createIssue(agent, IssueReq{ProjectID: ptr("api"), Title: ptr("more")})
		if err != nil {
			t.Fatal(err)
		}
		more = append(more, y)
	}
	if _, err := m.createIssue(agent, IssueReq{ProjectID: ptr("api"), Title: ptr("too many")}); !errors.Is(err, errTooManyProposals) {
		t.Fatalf("no limit on proposals: %v", err)
	}
	if _, err := m.createIssue(issueActor{Actor: alice, via: "agent", session: "s2"}, IssueReq{ProjectID: ptr("api"), Title: ptr("another session's")}); err != nil {
		t.Fatalf("the limit is per session: %v", err)
	}
	if d, err := m.PatchIssue(alice, more[0].ID, IssueReq{Status: ptr(model.IssueCanceled)}); err != nil || d.Events[len(d.Events)-1].Kind != "status" {
		t.Fatalf("decline: %v %+v", err, d.Events)
	}
	if _, err := m.createIssue(agent, IssueReq{ProjectID: ptr("api"), Title: ptr("one more")}); err != nil {
		t.Fatalf("after a decline: %v", err)
	}
}

func TestIssueProposalRevise(t *testing.T) {
	m := issueSetup(t)
	alice := Actor{ID: "alice"}
	agent := issueActor{Actor: alice, via: "agent", session: "s1"}
	other := issueActor{Actor: alice, via: "agent", session: "s2"}
	p, err := m.createIssue(agent, IssueReq{ProjectID: ptr("api"), Title: ptr("imported"), Priority: ptr(2), Labels: &[]string{"perf"}, Suggested: ptr(model.IssueInProgress)})
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != model.IssueTriage || p.Priority != 2 || !slices.Equal(p.Labels, []string{"perf"}) || p.Suggested != model.IssueInProgress {
		t.Fatalf("proposal: %+v", p)
	}
	if _, err := m.createIssue(agent, IssueReq{ProjectID: ptr("api"), Title: ptr("x"), Suggested: ptr(model.IssueDone)}); err == nil {
		t.Fatal("a proposal suggested Done")
	}
	// Its session's agent changes it; another session's doesn't.
	nx, err := m.patchIssue(agent, p.ID, IssueReq{Title: ptr("imported, fixed"), Description: ptr("see [LIN-5](https://linear.app/x/issue/LIN-5)"), Suggested: ptr(model.IssueBacklog)})
	if err != nil || nx.Title != "imported, fixed" || nx.Suggested != model.IssueBacklog || nx.Events[len(nx.Events)-1].Via != "agent" {
		t.Fatalf("revise: %v %+v", err, nx)
	}
	if _, err := m.patchIssue(other, p.ID, IssueReq{Title: ptr("mine")}); err == nil {
		t.Fatal("another session's agent changed the proposal")
	}
	// Not its status, assignee or epic: a person accepts it.
	for _, req := range []IssueReq{{Status: ptr(model.IssueTodo)}, {Status: ptr(model.IssueInProgress)}, {Assignee: ptr("alice")}, {Epic: ptr("")}} {
		if _, err := m.patchIssue(agent, p.ID, req); err == nil {
			t.Fatalf("the agent changed %+v of its proposal", req)
		}
	}
	if _, err := m.withdrawProposal(other, p.ID); !errors.Is(err, errNotProposal) {
		t.Fatalf("another session withdrew it: %v", err)
	}
	// Accepted, it is a person's: the suggestion goes, the agent can't change it.
	acc, err := m.PatchIssue(alice, p.ID, IssueReq{Status: ptr(model.IssueBacklog)})
	if err != nil || acc.Suggested != "" || acc.Status != model.IssueBacklog {
		t.Fatalf("accept: %v %+v", err, acc)
	}
	if _, err := m.patchIssue(agent, p.ID, IssueReq{Title: ptr("again")}); err == nil {
		t.Fatal("the agent changed an accepted proposal")
	}
	if _, err := m.withdrawProposal(agent, p.ID); !errors.Is(err, errNotProposal) {
		t.Fatalf("withdrew an accepted proposal: %v", err)
	}
	// Withdrawn, it is gone, and others no longer wait for it.
	q, _ := m.createIssue(agent, IssueReq{ProjectID: ptr("api"), Title: ptr("mistake")})
	w := mustIssue(t, m, alice, "api", "waits")
	if _, err := m.PatchIssue(alice, w.ID, IssueReq{BlockedBy: &[]string{q.ID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.withdrawProposal(agent, q.Key); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.st.Issue(q.ID); ok {
		t.Fatal("the withdrawn proposal is still there")
	}
	if got := mustGet(t, m, w.ID); len(got.BlockedBy) != 0 {
		t.Fatalf("still waits for the withdrawn proposal: %v", got.BlockedBy)
	}
}

func TestIssueExternalKey(t *testing.T) {
	m := issueSetup(t)
	alice := Actor{ID: "alice"}
	req := IssueReq{ProjectID: ptr("api"), Title: ptr("from Linear"), ExternalKey: ptr("ENG-52"), ExternalURL: ptr("https://linear.app/x/issue/ENG-52")}
	x, existed, err := m.createOrFind(issueActor{Actor: alice}, req)
	if err != nil || existed || x.ExternalKey != "ENG-52" || x.ExternalURL != "https://linear.app/x/issue/ENG-52" {
		t.Fatalf("create: %v %v %+v", err, existed, x)
	}
	// Again (any case, from anyone): the same issue, nothing new.
	again := req
	again.ExternalKey, again.Title = ptr(" eng-52 "), ptr("again")
	y, existed, err := m.createOrFind(issueActor{Actor: alice, via: "agent", session: "s1"}, again)
	if err != nil || !existed || y.ID != x.ID || y.Key != x.Key {
		t.Fatalf("again: %v %v %+v", err, existed, y)
	}
	if n := len(m.ClientIssues("alice")); n != 1 {
		t.Fatalf("%d issues", n)
	}
	// Another project may have the same key; within one, it's taken.
	if _, err := m.CreateIssue(alice, IssueReq{ProjectID: ptr("web"), Title: ptr("same key"), ExternalKey: ptr("ENG-52")}); err != nil {
		t.Fatal(err)
	}
	z := mustIssue(t, m, alice, "api", "other")
	if _, err := m.PatchIssue(alice, z.ID, IssueReq{ExternalKey: ptr("ENG-52")}); err == nil || !strings.Contains(err.Error(), x.Key) {
		t.Fatalf("a taken external key: %v", err)
	}
	for _, bad := range []IssueReq{{ExternalURL: ptr("javascript:alert(1)")}, {ExternalURL: ptr("linear.app/x")}, {ExternalKey: ptr("a\nb")}, {ExternalKey: ptr(strings.Repeat("k", maxExternalKey+1))}} {
		if _, err := m.PatchIssue(alice, z.ID, bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	nz, err := m.PatchIssue(alice, z.ID, IssueReq{ExternalKey: ptr("ENG-53"), ExternalURL: ptr("https://linear.app/x/issue/ENG-53")})
	if err != nil || nz.ExternalKey != "ENG-53" {
		t.Fatalf("set: %v %+v", err, nz)
	}
	if ev := nz.Events[len(nz.Events)-1]; ev.Kind != "external" || ev.To != "ENG-53" || ev.Text != "https://linear.app/x/issue/ENG-53" || len(nz.Events) != 2 {
		t.Fatalf("event: %+v", nz.Events)
	}
	nz, err = m.PatchIssue(alice, z.ID, IssueReq{ExternalKey: ptr(""), ExternalURL: ptr("")})
	if err != nil || nz.ExternalKey != "" || nz.ExternalURL != "" {
		t.Fatalf("clear: %v %+v", err, nz)
	}
}

func TestSetIssueKey(t *testing.T) {
	m := issueSetup(t)
	alice, bob := Actor{ID: "alice"}, Actor{ID: "bob"}
	// Before its first issue: the key it would get.
	if k, err := m.IssueKeyOf("bob", "api"); err != nil || k != "API" {
		t.Fatalf("before: %q %v", k, err)
	}
	if _, err := m.IssueKeyOf("carol", "api"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("carol: %v", err)
	}
	w := mustIssue(t, m, alice, "web", "screen")
	x := mustIssue(t, m, alice, "api", "endpoint")
	if _, err := m.SetIssueKey(bob, "api", "SRV", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a member changed the key: %v", err)
	}
	for _, bad := range []string{"", "1AB", "A-B", "ABCDEFGHIJK", "日本"} {
		if _, err := m.SetIssueKey(alice, "api", bad, ""); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if _, err := m.SetIssueKey(alice, "api", "web", ""); err == nil || !strings.Contains(err.Error(), "WEB") {
		t.Fatalf("took web-client's key: %v", err)
	}
	k, err := m.SetIssueKey(alice, "api", " srv ", "")
	if err != nil || k != "SRV" {
		t.Fatalf("set: %q %v", k, err)
	}
	if got, _ := m.visibleIssue(Actor{ID: "bob"}, "SRV-1"); got.ID != x.ID || got.Key != "SRV-1" {
		t.Fatalf("by its new key: %+v", got)
	}
	if _, err := m.visibleIssue(Actor{ID: "bob"}, "API-1"); err == nil {
		t.Fatal("found by its old key")
	}
	if y := mustIssue(t, m, alice, "api", "next"); y.Key != "SRV-2" {
		t.Fatalf("next: %s", y.Key)
	}
	if got := mustGet(t, m, w.ID); m.withKey(got).Key != "WEB-1" {
		t.Fatalf("another project's key changed: %s", m.withKey(got).Key)
	}
	// Its old key is free again.
	if _, err := m.SetIssueKey(alice, "web", "API", ""); err != nil {
		t.Fatal(err)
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
	text := m.issueText(Actor{ID: "alice"}, m.withKey(mustGet(t, m, x.ID)), false)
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
	if got := names(tc); !slices.Equal(got, []string{"issue_get", "issue_list", "issue_update", "issue_create", "issue_revise"}) {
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
	if text, err := call(tc, "issue_create", `{"title":"flaky test"}`); err != nil || !strings.Contains(text, "Triage") || !strings.Contains(text, fmt.Sprintf("%d more", maxProposals-1)) {
		t.Fatalf("issue_create: %v %s", err, text)
	}
	// Brought in from another tracker: once per external key.
	imp := `{"title":"from Linear","status":"in_progress","priority":2,"labels":["perf"],"external_key":"LIN-7","external_url":"https://linear.app/x/issue/LIN-7"}`
	if text, err := call(tc, "issue_create", imp); err != nil || !strings.Contains(text, "API-3") {
		t.Fatalf("import: %v %s", err, text)
	}
	if text, err := call(tc, "issue_create", imp); err != nil || !strings.Contains(text, "API-3 already has the external key LIN-7") {
		t.Fatalf("import again: %v %s", err, text)
	}
	if text, _ := call(tc, "issue_list", `{}`); !strings.Contains(text, "API-3 [triage] high from Linear (from LIN-7) — proposed by this session") {
		t.Fatalf("issue_list: %s", text)
	}
	if text, _ := call(tc, "issue_get", `{"issue":"API-3"}`); !strings.Contains(text, "it suggests In Progress") || !strings.Contains(text, "LIN-7 https://linear.app/x/issue/LIN-7") {
		t.Fatalf("issue_get of a proposal: %s", text)
	}
	if text, err := call(tc, "issue_revise", `{"issue":"API-3","title":"from Linear (LIN-7)"}`); err != nil || !strings.Contains(text, "still in Triage") {
		t.Fatalf("issue_revise: %v %s", err, text)
	}
	if _, err := call(tc, "issue_revise", `{"issue":"API-1","title":"x"}`); !errors.Is(err, errNotProposal) {
		t.Fatalf("revised its own issue: %v", err)
	}
	if _, err := call(&toolConn{scope: tc.scope, session: "s2"}, "issue_revise", `{"issue":"API-3","withdraw":true}`); !errors.Is(err, errNotProposal) {
		t.Fatalf("another session withdrew it: %v", err)
	}
	if text, err := call(tc, "issue_revise", `{"issue":"API-3","withdraw":true}`); err != nil || !strings.Contains(text, "Withdrew API-3") {
		t.Fatalf("withdraw: %v %s", err, text)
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
	// Moving issues in: no Triage, any open status, once per external key.
	mv := []byte(`{"project":"web-client","title":"moved","status":"in_progress","external_key":"LIN-9","external_url":"https://linear.app/x/issue/LIN-9"}`)
	if text, err := m.callHomeIssueTool(htc, "create_issue", mv); err != nil || !strings.Contains(text, "WEB-3 in web-client (In Progress)") {
		t.Fatalf("create_issue moved in: %v %s", err, text)
	}
	if text, err := m.callHomeIssueTool(htc, "create_issue", mv); err != nil || !strings.Contains(text, "WEB-3 already has the external key LIN-9") {
		t.Fatalf("create_issue again: %v %s", err, text)
	}
	if _, err := m.callHomeIssueTool(htc, "update_issue", []byte(`{"issue":"WEB-3","external_key":"LIN-10"}`)); err != nil {
		t.Fatal(err)
	}
	if text, _ := m.callHomeIssueTool(htc, "read_issue", []byte(`{"issue":"WEB-3"}`)); !strings.Contains(text, "LIN-10 https://linear.app/x/issue/LIN-9") {
		t.Fatalf("read_issue: %s", text)
	}
	if text, err := m.callHomeIssueTool(htc, "update_issue", []byte(`{"issue":"WEB-3","status":"canceled"}`)); err != nil || !strings.Contains(text, "Canceled") {
		t.Fatalf("Home cancels: %v %s", err, text)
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

func TestEpicProjects(t *testing.T) {
	m := issueSetup(t)
	m.st.PutProject(model.Project{ID: "theirs", Name: "their-app", OwnerUser: "bob"})
	m.st.PutProject(model.Project{ID: "home", Name: "Home", OwnerUser: "alice", Home: true})
	alice, bob := Actor{ID: "alice"}, Actor{ID: "bob"}

	// A group's epic links the group's projects, before they have issues.
	e, err := m.CreateEpic(bob, EpicReq{Name: ptr("Roadmap"), Group: ptr("team"), Projects: &[]string{"api", " web ", "api", ""}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(e.Projects, []string{"api", "web"}) {
		t.Fatalf("linked %v", e.Projects)
	}
	// Only projects of the epic's owner: not a personal one, not Home, not
	// one the user doesn't see or that doesn't exist.
	for _, pid := range []string{"mine", "home", "theirs", "nope"} {
		if _, err := m.PatchEpic(alice, e.ID, EpicReq{Projects: &[]string{"api", pid}}); err == nil {
			t.Errorf("linked %s to the group's epic", pid)
		}
	}
	if _, err := m.CreateEpic(alice, EpicReq{Name: ptr("Mine"), Projects: &[]string{"api"}}); err == nil {
		t.Fatal("a personal epic linked to a group's project")
	}
	mine, err := m.CreateEpic(alice, EpicReq{Name: ptr("Mine"), Projects: &[]string{"mine"}})
	if err != nil || !slices.Equal(mine.Projects, []string{"mine"}) {
		t.Fatalf("a personal epic: %v %v", err, mine.Projects)
	}
	if _, err := m.CreateEpic(bob, EpicReq{Name: ptr("Not mine"), Projects: &[]string{"mine"}}); err == nil {
		t.Fatal("bob linked alice's project")
	}
	// Agents don't change them.
	agent := issueActor{Actor: alice, via: "agent", session: "s1"}
	if _, err := m.patchEpic(agent, e.ID, EpicReq{Projects: &[]string{}}); err == nil {
		t.Fatal("an agent changed the epic's projects")
	}
	// Unchanged when a patch fails.
	if cur, _ := m.st.Epic(e.ID); !slices.Equal(cur.Projects, []string{"api", "web"}) {
		t.Fatalf("after refused changes: %v", cur.Projects)
	}

	// The epic's projects: linked by hand, and those of its issues.
	m.st.PutProject(model.Project{ID: "ios", Name: "ios-app", OwnerGroup: "team"})
	x := mustIssue(t, m, alice, "ios", "screen")
	if _, err := m.PatchIssue(alice, x.ID, IssueReq{Epic: &e.ID}); err != nil {
		t.Fatal(err)
	}
	cur, _ := m.st.Epic(e.ID)
	linked, through := m.epicProjects(Actor{ID: "alice"}, cur, m.ClientIssues("alice"))
	if !slices.Equal(linked, []string{"api", "web"}) || !slices.Equal(through, []string{"ios"}) {
		t.Fatalf("projects: linked %v, through %v", linked, through)
	}
	of := func(uid, pid string) (names []string) {
		for _, e := range m.EpicsOfProject(uid, pid) {
			names = append(names, e.Name)
		}
		return names
	}
	if got := of("alice", "api"); !slices.Equal(got, []string{"Roadmap"}) {
		t.Fatalf("epics of api: %v", got)
	}
	if got := of("alice", "ios"); !slices.Equal(got, []string{"Roadmap"}) {
		t.Fatalf("epics of ios (through an issue): %v", got)
	}
	if got := of("alice", "mine"); !slices.Equal(got, []string{"Mine"}) {
		t.Fatalf("epics of mine: %v", got)
	}
	if got := of("carol", "api"); len(got) != 0 {
		t.Fatalf("carol sees %v", got)
	}
	// Unlinking keeps the projects of its issues.
	if _, err := m.PatchEpic(alice, e.ID, EpicReq{Projects: &[]string{"web", "ios"}}); err != nil {
		t.Fatal(err)
	}
	if got := of("alice", "api"); len(got) != 0 {
		t.Fatalf("api after unlinking: %v", got)
	}

	// A deleted project leaves the epics linked to it.
	m.forgetProjectIssues("web")
	cur, _ = m.st.Epic(e.ID)
	if !slices.Equal(cur.Projects, []string{"ios"}) {
		t.Fatalf("after deleting web: %v", cur.Projects)
	}
	m.forgetProjectIssues("mine")
	if cur, _ := m.st.Epic(mine.ID); cur.Projects != nil {
		t.Fatalf("after deleting mine: %v", cur.Projects)
	}
}

func TestEpicProjectsHomeTools(t *testing.T) {
	m := issueSetup(t)
	alice := Actor{ID: "alice"}
	htc := &toolConn{scope: toolScope{uid: "alice"}}
	call := func(name, args string) string {
		t.Helper()
		text, err := m.callHomeIssueTool(htc, name, []byte(args))
		if err != nil {
			t.Fatalf("%s %s: %v", name, args, err)
		}
		return text
	}
	// By name or id.
	if text := call("create_epic", `{"name":"Passkeys","group":"team","projects":["api-server","web"]}`); !strings.Contains(text, "Linked to api-server, web-client") {
		t.Fatalf("create_epic: %s", text)
	}
	call("create_epic", `{"name":"Billing","group":"team"}`)
	call("create_epic", `{"name":"Mine","projects":["my-app"]}`)
	if _, err := m.callHomeIssueTool(htc, "create_epic", []byte(`{"name":"Wrong","projects":["api-server"]}`)); err == nil || !strings.Contains(err.Error(), "group") {
		t.Fatalf("a personal epic with a group's project: %v", err)
	}
	if _, err := m.callHomeIssueTool(htc, "update_epic", []byte(`{"epic":"Billing","projects":["nope"]}`)); err == nil {
		t.Fatal("linked a project that doesn't exist")
	}
	// An issue in Billing makes api-server one of its projects.
	x := mustIssue(t, m, alice, "api", "invoice")
	call("update_issue", `{"issue":"`+x.Key+`","epic":"Billing"}`)

	list := call("list_epics", `{}`)
	for _, want := range []string{"Passkeys (id", "projects api-server, web-client", "Billing (id", "Mine (id"} {
		if !strings.Contains(list, want) {
			t.Errorf("list_epics lacks %q:\n%s", want, list)
		}
	}
	list = call("list_epics", `{"project":"api-server"}`)
	if !strings.Contains(list, "Passkeys") || !strings.Contains(list, "Billing") || strings.Contains(list, "Mine") {
		t.Fatalf("list_epics of api-server:\n%s", list)
	}
	list = call("list_epics", `{"project":"web-client"}`)
	if !strings.Contains(list, "Passkeys") || strings.Contains(list, "Billing") {
		t.Fatalf("list_epics of web-client:\n%s", list)
	}
	if _, err := m.callHomeIssueTool(htc, "list_epics", []byte(`{"project":"nope"}`)); err == nil {
		t.Fatal("list_epics of a project that doesn't exist")
	}

	text := call("read_epic", `{"epic":"Billing"}`)
	if !strings.Contains(text, "Projects: api-server (through its issues).") {
		t.Fatalf("read_epic Billing:\n%s", text)
	}
	if text := call("update_epic", `{"epic":"Billing","projects":["web-client","api"]}`); !strings.Contains(text, "Linked to web-client, api-server") {
		t.Fatalf("update_epic: %s", text)
	}
	text = call("read_epic", `{"epic":"Billing"}`)
	if !strings.Contains(text, "Projects: web-client, api-server (linked to it).") {
		t.Fatalf("read_epic Billing after linking:\n%s", text)
	}
	// [] unlinks them all; the issue's project stays.
	call("update_epic", `{"epic":"Billing","projects":[]}`)
	text = call("read_epic", `{"epic":"Billing"}`)
	if !strings.Contains(text, "Projects: api-server (through its issues).") {
		t.Fatalf("read_epic Billing after unlinking:\n%s", text)
	}
	if e, _ := m.visibleEpic(Actor{ID: "alice"}, "Billing"); e.Projects != nil {
		t.Fatalf("still linked: %v", e.Projects)
	}
	if text := call("read_epic", `{"epic":"Mine"}`); !strings.Contains(text, "Projects: my-app (linked to it).") {
		t.Fatalf("read_epic Mine:\n%s", text)
	}
}
