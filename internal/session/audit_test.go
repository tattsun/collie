package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
)

func withAudit(t *testing.T, m *Manager) {
	t.Helper()
	l, err := audit.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.Audit = l
}

func actions(m *Manager, f audit.Filter) []string {
	got, _ := m.Audit.Query(f)
	var out []string
	for _, e := range got {
		out = append(out, e.Action)
	}
	return out
}

// Who answered which request, at the same point the approval card learns
// who answered it; and what the session's starter changed about it.
func TestSessionActionsAreRecorded(t *testing.T) {
	m, _ := viewOnlyFixture(t)
	withAudit(t, m)
	bob := Actor{ID: "bob", Name: "bob", IP: "198.51.100.4", Agent: "iPhone", Device: "d1"}
	if err := m.Reply(bob, "s", "ask-1", agent.Reply{Option: "allow"}); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.Approval}})
	if len(got) != 1 {
		t.Fatalf("approval entries: %+v", got)
	}
	e := got[0]
	if e.Actor != "bob" || e.Target != "session:s" || e.Detail["tool"] != "Bash" || e.Detail["answer"] != "allow" ||
		e.IP != "198.51.100.4" || e.Scope != audit.ScopePersonal || e.User != "bob" {
		t.Errorf("approval entry: %+v", e)
	}
	if _, err := m.Patch(bob, "s", PatchSessionReq{Mode: ptr("acceptEdits")}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Patch(bob, "s", PatchSessionReq{Archived: ptr(true), Shared: ptr(false), Title: ptr("renamed")}); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteSession(bob, "s", false); err != nil {
		t.Fatal(err)
	}
	want := []string{audit.SessionDelete, audit.SessionShare, audit.SessionArchive, audit.SessionMode, audit.Approval}
	if got := actions(m, audit.Filter{About: "bob"}); !slices.Equal(got, want) {
		t.Errorf("bob's entries: %v, want %v", got, want)
	}
	// Never the session's title, or what was asked.
	all, _ := m.Audit.Query(audit.Filter{})
	for _, e := range all {
		for _, s := range []string{"renamed", "bob's", "rm -rf"} {
			if strings.Contains(e.TargetName+e.ActorName+e.UserName+e.GroupName, s) {
				t.Errorf("%s keeps %q: %+v", e.Action, s, e)
			}
		}
		for k, v := range e.Detail {
			if str, ok := v.(string); ok && (strings.Contains(str, "renamed") || strings.Contains(str, "rm -rf")) {
				t.Errorf("%s detail %s keeps %q", e.Action, k, str)
			}
		}
	}
}

func TestAnswerKinds(t *testing.T) {
	for opt, want := range map[string]string{"allow": "allow", "approve_accept": "allow", "turn": "allow", "always": "always",
		"session": "always", "deny": "deny", "": "answer", "2": "answer"} {
		if got := answerKind(agent.Reply{Option: opt}); got != want {
			t.Errorf("%q: %s, want %s", opt, got, want)
		}
	}
}

// A group's projects are the group's business, a personal project's only
// its owner's: admins read the former, and entries about the latter say
// nothing about it but its id.
func TestProjectEntriesKeepPersonalProjectsPersonal(t *testing.T) {
	m, _ := newTestManager(t)
	withAudit(t, m)
	m.st.PutProject(model.Project{ID: "mine", Name: "secret-plans", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	m.st.PutProject(model.Project{ID: "pt", Name: "team-app", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container"})
	alice := Actor{ID: "alice", Name: "alice"}
	_ = m.StopProject(alice, "mine", "", false)
	_ = m.StopProject(alice, "pt", "alice", false)
	got, _ := m.Audit.Query(audit.Filter{})
	if len(got) != 2 {
		t.Fatalf("entries: %+v", got)
	}
	group, personal := got[0], got[1]
	if group.Scope != audit.ScopeGroups || group.TargetName != "team-app" || group.Group != "team" {
		t.Errorf("group project: %+v", group)
	}
	if personal.Scope != audit.ScopePersonal || personal.TargetName != "" || personal.Target != "project:mine" {
		t.Errorf("personal project: %+v", personal)
	}
	if adm, _ := m.Audit.Query(audit.Filter{Scopes: audit.AdminScopes}); len(adm) != 1 || adm[0].Target != "project:pt" {
		t.Errorf("admins read: %+v", adm)
	}
}
