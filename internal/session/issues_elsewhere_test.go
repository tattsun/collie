package session

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// farProjects are projects run by another server, whose issues the
// keeping server keeps.
type farProjects struct {
	ps     []model.Project
	merges MergeState
	asked  []string
}

func (f *farProjects) IssueProject(id string) (model.Project, bool) {
	for _, p := range f.ps {
		if p.ID == id {
			return p, true
		}
	}
	return model.Project{}, false
}
func (f *farProjects) IssueProjects() []model.Project { return f.ps }
func (f *farProjects) MergeState(p model.Project, sids []string) (MergeState, error) {
	f.asked = append(f.asked, sids...)
	return f.merges, nil
}

// keptThere is the running server's way to the keeping one (here, the
// keeper's own methods).
type keptThere struct {
	keeper *Manager
	gone   []string
	kicks  int
}

func (k *keptThere) ForSession(uid string, p model.Project, ref string) (model.Issue, error) {
	return k.keeper.IssueForSessionElsewhere(uid, p.ID, ref)
}
func (k *keptThere) Linked(uid, via, issueID string, s model.Session) {
	_ = k.keeper.LinkSessionElsewhere(uid, via, issueID, s)
}
func (k *keptThere) SessionIssue(uid string, s model.Session) (model.Issue, bool) {
	return k.keeper.SessionIssueElsewhere(uid, s)
}
func (k *keptThere) AgentTool(uid string, s model.Session, name string, args json.RawMessage) (string, error) {
	return k.keeper.AgentIssueToolElsewhere(uid, s, name, args)
}
func (k *keptThere) ProjectGone(pid string) {
	k.gone = append(k.gone, pid)
	k.keeper.ForgetProjectIssues(pid)
}
func (k *keptThere) Kick() { k.kicks++ }

// A project run by another server has its issues on the server that
// keeps them, as its own projects do; sessions there start from them and
// their agents report on them, but only on their own project's issues.
func TestIssuesOfProjectsElsewhere(t *testing.T) {
	keeper := issueSetup(t)
	far := &farProjects{ps: []model.Project{{ID: "far", Name: "gpu-work", OwnerGroup: "team", Elsewhere: &model.Elsewhere{Name: "n1", Issues: true}}}}
	keeper.SetIssueProjects(far)
	runner, _ := newTestManager(t)
	runner.st.PutProject(model.Project{ID: "far", Name: "gpu-work", OwnerGroup: "team"})
	there := &keptThere{keeper: keeper}
	runner.SetIssuesElsewhere(there)
	alice := Actor{ID: "alice"}

	// Kept here as for this server's projects.
	x := mustIssue(t, keeper, alice, "far", "train it")
	if !strings.HasPrefix(x.Key, "GPU") || !keeper.IssueVisible("alice", x) || len(keeper.ClientIssues("alice")) != 1 {
		t.Fatalf("an issue of a project elsewhere: %+v", x)
	}
	if l := keeper.ClientBriefIssues("alice"); len(l) != 1 || !l[0].Brief || l[0].Key != x.Key {
		t.Fatalf("in brief: %+v", l)
	}
	if got, err := keeper.IssueFor(alice, x.ID); err != nil || len(got.Events) != len(x.Events) {
		t.Fatalf("all of it: %+v %v", got, err)
	}
	if p, err := keeper.issueWorkProject(Actor{ID: "alice"}, "gpu-work"); err != nil || p.ID != "far" {
		t.Fatalf("Home's issue tools find it: %v %v", p.ID, err)
	}
	var arg struct{ Project string }
	json.Unmarshal(keeper.issueProjectArg(keeper.toolActor("alice", ""), json.RawMessage(`{"issue":"`+x.Key+`"}`)), &arg)
	if arg.Project != "far" {
		t.Fatalf("start_session from an issue goes to its project: %q", arg.Project)
	}

	// A session there starts from it (out of Triage: people's issues are).
	p, _ := runner.st.Project("far")
	got, err := runner.issueForSession("alice", p, x.Key)
	if err != nil || got.ID != x.ID || got.Key != x.Key {
		t.Fatalf("for a session there: %+v %v", got, err)
	}
	s := model.Session{ID: "fs1aaaaaaa", ProjectID: "far", Owner: "alice", Issue: x.ID, Worktree: true, Branch: issueBranch(x.Key, "fs1aaaaaaa"), Status: model.StatusIdle}
	runner.st.PutSession(s)
	runner.linkSession(alice, "", x.ID, s)
	if x = mustGet(t, keeper, x.ID); x.Status != model.IssueInProgress || !slices.Equal(x.Sessions, []string{s.ID}) {
		t.Fatalf("linked: %s %v", x.Status, x.Sessions)
	}
	if !strings.Contains(runner.issueInstructions(s), x.Key) {
		t.Fatal("the agent there isn't told of its issue")
	}

	// Its agent's tools go to the keeping server.
	tc := &toolConn{scope: toolScope{uid: "alice", project: "far"}, session: s.ID}
	var names []string
	for _, d := range runner.agentIssueDefs(tc) {
		names = append(names, d["name"].(string))
	}
	if !slices.Contains(names, "issue_update") || slices.Contains(names, "epic_note") {
		t.Fatalf("tools there: %v", names)
	}
	if text, err := runner.callAgentIssueTool(tc, "issue_get", []byte(`{}`)); err != nil || !strings.Contains(text, "train it") {
		t.Fatalf("issue_get there: %v %s", err, text)
	}
	if _, err := runner.callAgentIssueTool(tc, "issue_update", []byte(`{"status":"in_review"}`)); err != nil {
		t.Fatal(err)
	}
	if x = mustGet(t, keeper, x.ID); x.Status != model.IssueInReview {
		t.Fatalf("reported there: %s", x.Status)
	}

	// Only the session's project's issues: another one's can't be its own.
	mine := mustIssue(t, keeper, alice, "api", "not yours")
	if _, err := keeper.AgentIssueToolElsewhere("alice", model.Session{ID: "x", ProjectID: "far", Issue: mine.ID}, "issue_update", json.RawMessage(`{"comment":"hi"}`)); err == nil {
		t.Fatal("an agent elsewhere changed another project's issue")
	}
	if err := keeper.LinkSessionElsewhere("alice", "", mine.ID, model.Session{ID: "x", ProjectID: "far"}); err == nil {
		t.Fatal("a session elsewhere was linked to another project's issue")
	}
	if _, err := keeper.AgentIssueToolElsewhere("alice", model.Session{ID: "x", ProjectID: "api", Issue: mine.ID}, "issue_get", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a session elsewhere in this server's project: %v", err)
	}
	if _, err := keeper.IssueForSessionElsewhere("mallory", "far", x.Key); err == nil {
		t.Fatal("someone who doesn't see the project started from its issue")
	}

	// Merged there: done here.
	far.merges = MergeState{Counted: []string{s.ID}, Merged: map[string]bool{s.ID: true}}
	keeper.checkMerges()
	if x = mustGet(t, keeper, x.ID); x.Status != model.IssueDone || !slices.Contains(far.asked, s.ID) {
		t.Fatalf("after the merge there: %s (asked %v)", x.Status, far.asked)
	}

	// What the running server tells of its sessions' branches.
	runner.mergedFor = func(p model.Project, owner string, ss []model.Session) map[string]bool {
		return map[string]bool{ss[0].ID: true}
	}
	runner.st.PutSession(model.Session{ID: "busy", ProjectID: "far", Owner: "alice", Worktree: true, Branch: "b", Status: model.StatusRunning})
	if st := runner.MergeStateHere("far", []string{s.ID, "busy", "nope"}); !slices.Equal(st.Counted, []string{s.ID}) || !st.Merged[s.ID] {
		t.Fatalf("merge state there: %+v", st)
	}

	// The project goes there: its issues go here.
	if err := runner.DeleteProject(alice, "far"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(there.gone, "far") {
		t.Fatal("the keeping server wasn't told")
	}
	if _, ok := keeper.st.Issue(x.ID); ok {
		t.Fatal("the issues of a project gone there stayed")
	}
}
