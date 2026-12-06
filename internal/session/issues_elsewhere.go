package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/model"
)

// Issues of projects that run on another server (see Remote). One server
// keeps the issues and epics. Its IssueProjects says which projects run
// elsewhere but have their issues here, and it treats those as it treats
// its own projects: who sees and changes their issues, keys, epics across
// projects, Done once the work is merged. The server that runs such a
// project has IssuesElsewhere instead: a session started from an issue,
// and its agent's issue tools, go to the keeping server, which checks that
// the session's issue is of the session's project.

// IssueProjects are projects run elsewhere whose issues are kept here.
type IssueProjects interface {
	// IssueProject is such a project, as users here see it.
	IssueProject(id string) (model.Project, bool)
	// IssueProjects are all of them.
	IssueProjects() []model.Project
	// MergeState tells how the branches of sessions of the project stand
	// (see MergeStateHere).
	MergeState(p model.Project, sids []string) (MergeState, error)
}

// MergeState is how the worktree branches of a project's sessions stand.
type MergeState struct {
	// Counted are the sessions that worked on a worktree branch and
	// aren't at work: whether their branches are merged decides.
	Counted []string `json:"counted"`
	// Merged says, of those that could be checked, whether the branch is
	// merged with commits of its own (true) or has none of its own
	// (false).
	Merged map[string]bool `json:"merged"`
}

// SetIssueProjects has this server keep the issues of projects that run
// elsewhere.
func (m *Manager) SetIssueProjects(x IssueProjects) { m.issueProjects = x }

// IssuesElsewhere keeps the issues of this server's projects.
type IssuesElsewhere interface {
	// ForSession checks that uid's session in p may start from the issue
	// ref, and returns it (with its Key).
	ForSession(uid string, p model.Project, ref string) (model.Issue, error)
	// Linked records that the session s (of uid, via "" for a person,
	// "home" or "collie") started from the issue.
	Linked(uid, via, issueID string, s model.Session)
	// SessionIssue is the issue a session started from (its ID, Key,
	// Title and Epic), if it is still there.
	SessionIssue(uid string, s model.Session) (model.Issue, bool)
	// AgentTool runs an issue tool of the session's agent.
	AgentTool(uid string, s model.Session, name string, args json.RawMessage) (string, error)
	// ProjectGone: a project here was deleted.
	ProjectGone(pid string)
	// Kick: a session of an issue ended its turn, so its branch may be
	// merged soon. Called with the sessions' lock held: it mustn't block.
	Kick()
}

// SetIssuesElsewhere has the issues of this server's projects kept by x.
func (m *Manager) SetIssuesElsewhere(x IssuesElsewhere) { m.issuesElsewhere = x }

// issueProject is a project whose issues are kept here: one of this
// server's, or one elsewhere (IssueProjects).
func (m *Manager) issueProject(id string) (model.Project, bool) {
	if p, ok := m.st.Project(id); ok {
		return p, true
	}
	if m.issueProjects != nil {
		return m.issueProjects.IssueProject(id)
	}
	return model.Project{}, false
}

// visibleIssueProject is a project whose issues are kept here, if the
// user sees it.
func (m *Manager) visibleIssueProject(uid, pid string) (model.Project, error) {
	p, ok := m.issueProject(pid)
	if !ok || !m.ProjectVisible(uid, p) {
		return model.Project{}, ErrNotFound
	}
	return p, nil
}

// issueWorkProject finds, for Home's issue tools, a project by its id or
// name: one of this server's (workProject), or one elsewhere whose issues
// are kept here.
func (m *Manager) issueWorkProject(uid, ref string) (model.Project, error) {
	p, err := m.workProject(uid, ref)
	if err == nil || m.issueProjects == nil || strings.HasPrefix(err.Error(), "several") {
		return p, err
	}
	ref = strings.TrimSpace(ref)
	var named []model.Project
	for _, o := range m.issueProjects.IssueProjects() {
		if o.Home || !m.ProjectVisible(uid, o) {
			continue
		}
		if o.ID == ref {
			return o, nil
		}
		if strings.EqualFold(o.Name, ref) {
			named = append(named, o)
		}
	}
	switch len(named) {
	case 1:
		return named[0], nil
	case 0:
		return model.Project{}, err
	}
	return model.Project{}, fmt.Errorf("several projects are named %q; use its id", ref)
}

// ---- the keeping server, for sessions elsewhere ----

// elsewhereProject is a project run elsewhere whose issues are kept here,
// if the user sees it.
func (m *Manager) elsewhereProject(uid, pid string) (model.Project, error) {
	if m.issueProjects == nil {
		return model.Project{}, ErrNotFound
	}
	p, ok := m.issueProjects.IssueProject(pid)
	if !ok || !m.ProjectVisible(uid, p) {
		return model.Project{}, ErrNotFound
	}
	return p, nil
}

// sessionIssue is the issue the session s elsewhere started from, if uid
// sees it and it is of the session's project.
func (m *Manager) sessionIssueOf(uid string, s model.Session) (model.Issue, bool) {
	if s.Issue == "" {
		return model.Issue{}, false
	}
	x, ok := m.st.Issue(s.Issue)
	if !ok || x.ProjectID != s.ProjectID || !m.IssueVisible(uid, x) {
		return model.Issue{}, false
	}
	return m.withKey(x), true
}

// IssueForSessionElsewhere checks, for the server running the project pid
// (elsewhere), that uid's session there may start from the issue ref.
func (m *Manager) IssueForSessionElsewhere(uid, pid, ref string) (model.Issue, error) {
	p, err := m.elsewhereProject(uid, pid)
	if err != nil {
		return model.Issue{}, err
	}
	return m.issueForSessionHere(uid, p, ref)
}

// LinkSessionElsewhere records that uid's session s elsewhere started
// from the issue.
func (m *Manager) LinkSessionElsewhere(uid, via, issueID string, s model.Session) error {
	if _, err := m.elsewhereProject(uid, s.ProjectID); err != nil {
		return err
	}
	if !slices.Contains([]string{"", "home", "collie"}, via) || s.ID == "" {
		return errors.New("bad request")
	}
	s.Issue = issueID
	if _, ok := m.sessionIssueOf(uid, s); !ok {
		return ErrNotFound
	}
	m.linkSessionHere(m.toolActor(uid), via, issueID, s)
	return nil
}

// SessionIssueElsewhere is the issue uid's session s elsewhere started
// from (its ID, Key, Title and Epic).
func (m *Manager) SessionIssueElsewhere(uid string, s model.Session) (model.Issue, bool) {
	if _, err := m.elsewhereProject(uid, s.ProjectID); err != nil {
		return model.Issue{}, false
	}
	x, ok := m.sessionIssueOf(uid, s)
	if !ok {
		return model.Issue{}, false
	}
	return model.Issue{ID: x.ID, ProjectID: x.ProjectID, Key: x.Key, Title: x.Title, Epic: x.Epic, Status: x.Status}, true
}

// AgentIssueToolElsewhere runs an issue tool of the agent of uid's
// session s elsewhere.
func (m *Manager) AgentIssueToolElsewhere(uid string, s model.Session, name string, args json.RawMessage) (string, error) {
	if !agentIssueTool(name) {
		return "", fmt.Errorf("unknown tool %q", name)
	}
	if _, err := m.elsewhereProject(uid, s.ProjectID); err != nil {
		return "", err
	}
	return m.agentIssueTool(uid, s, name, args, false)
}

// ForgetProjectIssues removes the issues of a project that is gone.
func (m *Manager) ForgetProjectIssues(pid string) { m.forgetProjectIssues(pid) }

// KickMerges has Collie look for merged branches of issues soon.
func (m *Manager) KickMerges() { m.kickMerges() }

// ---- the server running the project ----

// MergeStateHere tells how the branches of sessions of a project here
// stand, for the server that keeps its issues: those that worked on a
// worktree branch and aren't at work count; of those, whether each is
// merged with commits of its own, where that can be checked now.
func (m *Manager) MergeStateHere(pid string, sids []string) MergeState {
	out := MergeState{Counted: []string{}, Merged: map[string]bool{}}
	p, ok := m.st.Project(pid)
	if !ok {
		return out
	}
	byOwner := map[string][]model.Session{}
	for _, sid := range sids {
		s, ok := m.st.Session(sid)
		if !ok || s.ProjectID != pid || !mergeCounts(s) {
			continue
		}
		out.Counted = append(out.Counted, s.ID)
		byOwner[s.Owner] = append(byOwner[s.Owner], s)
	}
	for owner, ss := range byOwner {
		for sid, ok := range m.merged(p, owner, ss) {
			out.Merged[sid] = ok
		}
	}
	return out
}

// mergeCounts: the session worked on a worktree branch and isn't at work,
// so whether its branch is merged counts for its issue.
func mergeCounts(s model.Session) bool {
	return s.Worktree && s.Branch != "" && s.Status != model.StatusRunning && s.Status != model.StatusWaiting && s.Status != model.StatusStarting
}
