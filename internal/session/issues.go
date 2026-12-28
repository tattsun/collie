package session

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/store"
)

// Issues and epics (model.Issue, model.Epic): who sees and does what.
//
//   - An issue belongs to one project (never Home): whoever sees the
//     project sees its issues and may create, change and comment on them.
//     Deleting one is for its creator and the project's managers.
//   - An epic belongs to a user or a group, as a project does, and holds
//     issues of that owner's projects only. Its projects are those linked
//     to it by hand (of the same owner, even before they have issues in
//     it) and those of its issues. Whoever sees it may change it;
//     deleting it is for its creator and the group's owners.
//   - Agents and Home act for their user, with less: they never mark an
//     issue done (people do, or Collie when the issue's branch is merged
//     or a commit closes it; Home only asks its user to),
//     agents never cancel one (Home may, to tidy the board up for its
//     user), and what an agent creates waits in Triage until a person
//     accepts it. An agent changes only the issue its session was started
//     from, and only its status (In Progress, In Review), its checklist and
//     its notes; and the issues its session proposed, while they still
//     wait in Triage (it may change them or withdraw them).
//   - Starting a session from an issue moves it to In Progress; Collie
//     moves an issue in review to Done once the branches of its sessions
//     are merged into the default branch (watchMerges), and an open issue
//     once a commit there says it closes it (issue_commits.go). Home may
//     ask its user to mark issues Done: Collie marks them once the user
//     confirms (done_asks.go).

const (
	maxIssueTitle   = 200
	maxIssueText    = 20000 // description, comment, contract, note (characters)
	maxIssueEvents  = 300   // kept per issue, the latest
	maxChecklist    = 50
	maxCheckText    = 300
	maxLabels       = 10
	maxIssueLabel   = 32
	maxBlockedBy    = 20
	maxEpicNotes    = 200
	maxEpicName     = 120
	maxEpicProjects = 50 // linked by hand
	maxProposals    = 10 // proposals one session's agent may have waiting in Triage
	maxIssuesPerPrj = 5000
	maxExternalKey  = 100
	maxExternalURL  = 2000
	maxIssueKey     = 10
	// mergeEvery is how often Collie looks for merged branches of issues
	// in review (and soon after a session of one ends its turn).
	mergeEvery = 3 * time.Minute
)

var (
	errIssueTitle       = errors.New("an issue needs a title")
	errDoneByPeople     = errors.New("only people mark an issue done (Collie does too, when its branch is merged or a commit on the default branch says `Closes KEY`): agents and Home move it to In Review at most, and Home can ask its user to confirm it with propose_done")
	errAgentCancel      = errors.New("an agent doesn't cancel issues: a person or their Home agent does")
	errAgentStatus      = errors.New("an agent moves its issue to in_progress or in_review only")
	errAgentIssue       = errors.New("this session wasn't started from an issue")
	errTooManyIssues    = fmt.Errorf("a project has at most %d issues", maxIssuesPerPrj)
	errTriageStart      = errors.New("this issue is still in Triage: accept it first")
	errTooManyProposals = fmt.Errorf("this session already has %d proposals waiting in Triage, the most it may have: "+
		"ask the user to accept or decline them (the board does several at once), or to have their Home agent create the rest (Home has no such limit)", maxProposals)
	errNotProposal = errors.New("not an issue this session proposed that still waits in Triage: once a person accepts or declines a proposal, it is theirs")
	errEpicName    = errors.New("an epic needs a name")
)

// issueActor is who changes an issue: a person in Collie (via ""), their
// Home agent ("home"), or a session's agent ("agent", in session).
type issueActor struct {
	Actor
	via     string
	session string
}

func (a issueActor) event(kind string) model.IssueEvent {
	return model.IssueEvent{At: model.NowMs(), By: a.ID, Via: a.via, Session: a.session, Kind: kind}
}

// person: a person in Collie, not their Home or an agent.
func (a issueActor) person() bool { return a.via == "" }

// ---- visibility ----

// IssueVisible: the user sees the issue's project.
func (m *Manager) IssueVisible(uid string, x model.Issue) bool {
	p, ok := m.issueProject(x.ProjectID)
	return ok && !p.Home && m.ProjectVisible(uid, p)
}

// EpicVisible: the epic is the user's, or their group's, and they see
// the paddock it is in: what a paddock's Home wrote in it reaches no one
// who can't see that paddock, whoever owns it. (One whose paddock is gone
// goes by its owner alone.)
func (m *Manager) EpicVisible(uid string, e model.Epic) bool {
	if pd, ok := m.st.Paddock(e.Paddock); ok && e.Paddock != "" && !m.PaddockVisible(uid, pd) {
		return false
	}
	if e.OwnerUser != "" {
		return e.OwnerUser == uid
	}
	return m.role(e.OwnerGroup, uid) != ""
}

// homeIssue is visibleIssue, for Home's tools.
func (m *Manager) homeIssue(a Actor, ref string) (model.Issue, error) {
	return m.visibleIssue(a, ref)
}

// issueReaches: a sees the issue: a Home agent in a paddock only the
// issues of that paddock's projects.
func (m *Manager) issueReaches(a Actor, x model.Issue) bool {
	p, ok := m.issueProject(x.ProjectID)
	return ok && !p.Home && m.reaches(a, p)
}

// epicReaches: a sees the epic: a Home agent in a paddock only the epics
// of that paddock.
func (m *Manager) epicReaches(a Actor, e model.Epic) bool {
	return m.EpicVisible(a.ID, e) && (!a.walled() || e.Paddock == a.Paddock)
}

// visibleIssue finds an issue a sees by its id or its key (API-41).
func (m *Manager) visibleIssue(a Actor, ref string) (model.Issue, error) {
	ref = strings.TrimSpace(ref)
	x, ok := m.st.Issue(ref)
	if !ok {
		x, ok = m.issueByKey(ref)
	}
	if !ok || !m.issueReaches(a, x) {
		return model.Issue{}, ErrNotFound
	}
	return m.withKey(x), nil
}

func (m *Manager) issueByKey(key string) (model.Issue, bool) {
	prefix, num, ok := strings.Cut(strings.ToUpper(strings.TrimSpace(key)), "-")
	n, err := strconv.Atoi(num)
	if !ok || err != nil || n < 1 {
		return model.Issue{}, false
	}
	for pid, k := range m.st.IssueKeys() {
		if k == prefix {
			return m.st.IssueByNumber(pid, n)
		}
	}
	return model.Issue{}, false
}

func (m *Manager) visibleEpic(a Actor, ref string) (model.Epic, error) {
	ref = strings.TrimSpace(ref)
	e, ok := m.st.Epic(ref)
	if ok && m.epicReaches(a, e) {
		return e, nil
	}
	// By name, for Home and agents.
	var named []model.Epic
	for _, e := range m.st.Epics() {
		if m.epicReaches(a, e) && strings.EqualFold(e.Name, ref) {
			named = append(named, e)
		}
	}
	if len(named) == 1 {
		return named[0], nil
	}
	return model.Epic{}, ErrNotFound
}

// ClientIssues are the issues the user sees, with their keys.
func (m *Manager) ClientIssues(uid string) []model.Issue {
	return m.actorIssues(Actor{ID: uid})
}

// BriefIssue is an issue without what only its own page shows, its
// description and its history: a page that asks for them so has less to
// load as it starts, and gets the whole issue (IssueFor) once it is
// opened. Brief says that something was left out.
type BriefIssue struct {
	model.Issue
	Brief bool `json:"brief,omitempty"`
}

// ClientBriefIssues are the issues the user sees, in brief.
func (m *Manager) ClientBriefIssues(uid string) []BriefIssue {
	xs := m.ClientIssues(uid)
	out := make([]BriefIssue, len(xs))
	for i, x := range xs {
		out[i] = BriefIssue{Brief: x.Description != "" || len(x.Events) > 0}
		x.Description, x.Events = "", nil
		out[i].Issue = x
	}
	return out
}

// IssueFor is an issue the actor sees, all of it.
func (m *Manager) IssueFor(a Actor, id string) (model.Issue, error) {
	return m.visibleIssue(a, id)
}

// actorIssues are the issues a sees (issueReaches), with their keys.
func (m *Manager) actorIssues(a Actor) []model.Issue {
	out := []model.Issue{}
	for _, x := range m.st.Issues() {
		if m.issueReaches(a, x) {
			out = append(out, m.withKey(x))
		}
	}
	return out
}

// ClientEpics are the epics the user sees.
func (m *Manager) ClientEpics(uid string) []model.Epic {
	return m.actorEpics(Actor{ID: uid})
}

// actorEpics are the epics a sees (epicReaches).
func (m *Manager) actorEpics(a Actor) []model.Epic {
	out := []model.Epic{}
	for _, e := range m.st.Epics() {
		if m.epicReaches(a, e) {
			out = append(out, e)
		}
	}
	return out
}

// ---- keys ----

// withKey fills in the issue's key.
func (m *Manager) withKey(x model.Issue) model.Issue {
	if k := m.st.IssueKey(x.ProjectID); k != "" {
		x.Key = k + "-" + strconv.Itoa(x.Number)
	}
	return x
}

// keyBase makes a project's issue key from its name: the first three
// letters of its first word (api-server: API), or the initials of its
// words when the first is shorter (my-app: MA); P for names without
// letters to use.
func keyBase(name string) string {
	var words []string
	var cur []rune
	for _, r := range name {
		if r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			cur = append(cur, unicode.ToUpper(r))
			continue
		}
		if len(cur) > 0 {
			words, cur = append(words, string(cur)), nil
		}
	}
	if len(cur) > 0 {
		words = append(words, string(cur))
	}
	base := ""
	switch {
	case len(words) == 0:
	case len(words[0]) >= 3:
		base = words[0][:3]
	case len(words) > 1:
		for _, w := range words[:min(len(words), 3)] {
			base += w[:1]
		}
	default:
		base = words[0]
	}
	if base == "" || !unicode.IsLetter(rune(base[0])) {
		base = "P" + base
	}
	return base
}

// keyChoice is the i-th key a project named so may get: API, API2, API3…
func keyChoice(base string, i int) string {
	if i == 0 {
		return base
	}
	return base + strconv.Itoa(i+1)
}

// issueKey gives the project its issue key if it has none yet.
func (m *Manager) issueKey(p model.Project) string {
	base := keyBase(p.Name)
	return m.st.EnsureIssueKey(p.ID, func(i int) string { return keyChoice(base, i) })
}

// IssueKeyOf is the key of the project's issues: the one it has, or the
// one its first issue would give it.
func (m *Manager) IssueKeyOf(uid, pid string) (string, error) {
	p, err := m.visibleIssueProject(Actor{ID: uid}, pid)
	if err != nil || p.Home {
		return "", ErrNotFound
	}
	if k := m.st.IssueKey(p.ID); k != "" {
		return k, nil
	}
	taken := map[string]bool{}
	for _, k := range m.st.IssueKeys() {
		taken[k] = true
	}
	base := keyBase(p.Name)
	for i := 0; ; i++ {
		if k := keyChoice(base, i); !taken[k] {
			return k, nil
		}
	}
}

var issueKeyRe = regexp.MustCompile(`^[A-Z][A-Z0-9]*$`)

// SetIssueKey changes the key of the project's issues (API in API-41), for
// whoever manages the project; it returns the key as kept (upper case).
// Every issue of the project takes the new key at once. Their numbers stay;
// what names the old keys (text, branch names) stays as it was. With was,
// what the user changed it from, another one by now stays, and is returned
// (ErrProjectChanged).
func (m *Manager) SetIssueKey(a Actor, pid, key, was string) (string, error) {
	p, err := m.visibleIssueProject(a, pid)
	if err != nil || p.Home {
		return "", ErrNotFound
	}
	if !m.ProjectManageable(a.ID, p) {
		return "", fmt.Errorf("%w: only whoever manages the project changes its issue key", ErrForbidden)
	}
	key = strings.ToUpper(strings.TrimSpace(key))
	if len(key) > maxIssueKey || !issueKeyRe.MatchString(key) {
		return "", fmt.Errorf("an issue key is a letter and up to %d more letters or digits (A–Z, 0–9)", maxIssueKey-1)
	}
	m.issueMu.Lock()
	defer m.issueMu.Unlock()
	now := m.st.IssueKey(p.ID)
	if now == key {
		return key, nil
	}
	if was != "" && was != now {
		return now, ErrProjectChanged
	}
	if err := m.st.SetIssueKey(p.ID, key); err != nil {
		if errors.Is(err, store.ErrIssueKeyTaken) {
			return "", fmt.Errorf("another project's issues have the key %s", key)
		}
		return "", err
	}
	for _, x := range m.st.Issues() {
		if x.ProjectID == p.ID {
			m.pushIssue(x)
		}
	}
	m.record(a, m.projectEntry(p, audit.Entry{Action: audit.ProjectSettings, Detail: map[string]any{"changed": []string{"issueKey"}, "issueKey": key, "was": now}}))
	return key, nil
}

// ---- pushing to pages ----

// pushIssue sends an issue to the pages of those who see it. Who sees an
// issue changes only with their groups (Revalidate sends them everything
// afresh), so nobody else needs telling.
func (m *Manager) pushIssue(x model.Issue) {
	x = m.withKey(x)
	b := mustJSON(map[string]any{"t": "issue", "issue": x})
	m.hub.each(func(c *Client) {
		if m.IssueVisible(c.UserID, x) {
			c.enqueue(b)
		}
	})
}

// pushIssueDeleted tells those who saw the issue that it is gone.
func (m *Manager) pushIssueDeleted(x model.Issue) {
	b := mustJSON(map[string]any{"t": "issue_del", "id": x.ID})
	m.hub.each(func(c *Client) {
		if m.IssueVisible(c.UserID, x) {
			c.enqueue(b)
		}
	})
}

func (m *Manager) pushEpic(e model.Epic) {
	b := mustJSON(map[string]any{"t": "epic", "epic": e})
	m.hub.each(func(c *Client) {
		if m.EpicVisible(c.UserID, e) {
			c.enqueue(b)
		}
	})
}

func (m *Manager) pushEpicDeleted(e model.Epic) {
	b := mustJSON(map[string]any{"t": "epic_del", "id": e.ID})
	m.hub.each(func(c *Client) {
		if m.EpicVisible(c.UserID, e) {
			c.enqueue(b)
		}
	})
}

// ---- changing issues ----

// IssueReq creates an issue (ProjectID and Title are required) or changes
// one (nil fields are left as they are).
type IssueReq struct {
	ProjectID   *string            `json:"projectId"`
	Title       *string            `json:"title"`
	Description *string            `json:"description"`
	Status      *string            `json:"status"`
	Priority    *int               `json:"priority"`
	Assignee    *string            `json:"assignee"`
	Labels      *[]string          `json:"labels"`
	Epic        *string            `json:"epic"`
	BlockedBy   *[]string          `json:"blockedBy"`
	Checklist   *[]model.CheckItem `json:"checklist"`
	// ExternalKey and ExternalURL: the issue it came from in another
	// tracker (empty to clear). Creating an issue with an external key the
	// project already has gives that issue back instead.
	ExternalKey *string `json:"externalKey"`
	ExternalURL *string `json:"externalUrl"`
	// Suggested: for a proposal in Triage, the status its agent suggests
	// accepting it into.
	Suggested *string `json:"suggested"`
	// Check ticks (Checked true) or unticks one line of the checklist, by
	// its index.
	Check   *int  `json:"check"`
	Checked *bool `json:"checked"`
	// Comment adds a comment; from an agent, a note on its progress.
	Comment *string `json:"comment"`
}

func addEvent(x *model.Issue, ev model.IssueEvent) {
	x.Events = append(x.Events, ev)
	if n := len(x.Events) - maxIssueEvents; n > 0 {
		x.Events = slices.Delete(x.Events, 0, n)
	}
}

func validStatus(s string) bool { return slices.Contains(model.IssueStatuses, s) }

func clipText(s string, max int, what string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", fmt.Errorf("%s is too long (at most %d characters)", what, max)
	}
	return s, nil
}

// CreateIssue makes an issue in a project the user sees; given an
// external key the project already has, it returns that issue instead.
func (m *Manager) CreateIssue(a Actor, req IssueReq) (model.Issue, error) {
	return m.createIssue(issueActor{Actor: a}, req)
}

func (m *Manager) createIssue(a issueActor, req IssueReq) (model.Issue, error) {
	x, _, err := m.createOrFind(a, req)
	return x, err
}

// createOrFind makes an issue, or finds the one of the project with req's
// external key (existed), so that moving issues in can be retried.
func (m *Manager) createOrFind(a issueActor, req IssueReq) (x model.Issue, existed bool, err error) {
	if req.ProjectID == nil || req.Title == nil {
		return model.Issue{}, false, errors.New("an issue needs a project and a title")
	}
	p, err := m.visibleIssueProject(a.Actor, *req.ProjectID)
	if err != nil {
		return model.Issue{}, false, err
	}
	if p.Home {
		return model.Issue{}, false, errors.New("Home has no issues: create them in a project")
	}
	m.issueMu.Lock()
	defer m.issueMu.Unlock()
	if p, err = m.projectNow(a.Actor, p); err != nil {
		return model.Issue{}, false, err
	}
	if req.ExternalKey != nil {
		if o, ok := m.externalIssue(p.ID, *req.ExternalKey, ""); ok {
			return m.withKey(o), true, nil
		}
	}
	n := 0
	for _, x := range m.st.Issues() {
		if x.ProjectID == p.ID {
			n++
		}
	}
	if n >= maxIssuesPerPrj {
		return model.Issue{}, false, errTooManyIssues
	}
	if a.via == "agent" && m.waitingProposals(a.session) >= maxProposals {
		return model.Issue{}, false, errTooManyProposals
	}
	now := model.NowMs()
	x = model.Issue{ID: model.NewID(), ProjectID: p.ID, Status: model.IssueTodo, CreatedBy: a.ID, CreatedAt: now, UpdatedAt: now}
	if err := m.applyIssue(a, p, &x, req, true); err != nil {
		return model.Issue{}, false, err
	}
	if a.via == "agent" {
		// What an agent creates waits for a person.
		x.Status, x.ProposedBy = model.IssueTriage, a.session
	} else {
		x.Suggested = ""
	}
	ev := a.event("created")
	if x.ProposedBy != "" {
		ev.Kind = "proposed"
	}
	addEvent(&x, ev)
	if err := m.claimIssueAttachments(a.ID, x.ID, issueTexts(x)...); err != nil {
		return model.Issue{}, false, err
	}
	m.issueKey(p)
	x = m.st.AddIssue(x)
	m.epicFollows(x, p)
	m.pushIssue(x)
	return m.withKey(x), false, nil
}

// externalIssue is the project's issue with the external key, other than
// except. m.issueMu must be held.
func (m *Manager) externalIssue(pid, key, except string) (model.Issue, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return model.Issue{}, false
	}
	for _, x := range m.st.Issues() {
		if x.ProjectID == pid && x.ID != except && strings.EqualFold(x.ExternalKey, key) {
			return x, true
		}
	}
	return model.Issue{}, false
}

// waitingProposals counts the proposals of the session that still wait
// in Triage. m.issueMu must be held.
func (m *Manager) waitingProposals(sid string) int {
	n := 0
	for _, x := range m.st.Issues() {
		if sid != "" && x.ProposedBy == sid && x.Status == model.IssueTriage {
			n++
		}
	}
	return n
}

// projectNow is the issue's project as it is now, under m.issueMu (read
// before it, a move to another paddock may have come in between: the
// paddock checks of applyIssue need the one it is in now).
func (m *Manager) projectNow(a Actor, p model.Project) (model.Project, error) {
	cur, ok := m.issueProject(p.ID)
	if !ok {
		cur = p // (as before: applyIssue says what is missing)
	}
	if a.walled() && !m.reaches(a, cur) {
		return p, ErrNotFound
	}
	return cur, nil
}

// PatchIssue changes an issue the user sees.
func (m *Manager) PatchIssue(a Actor, id string, req IssueReq) (model.Issue, error) {
	return m.patchIssue(issueActor{Actor: a}, id, req)
}

func (m *Manager) patchIssue(a issueActor, id string, req IssueReq) (model.Issue, error) {
	x, err := m.visibleIssue(a.Actor, id)
	if err != nil {
		return model.Issue{}, err
	}
	if req.ProjectID != nil && *req.ProjectID != x.ProjectID {
		return model.Issue{}, errors.New("an issue stays in its project")
	}
	p, _ := m.issueProject(x.ProjectID)
	// Changed on a copy, outside the store's lock (applyIssue reads the
	// store): m.issueMu keeps other changes out meanwhile.
	m.issueMu.Lock()
	defer m.issueMu.Unlock()
	if p, err = m.projectNow(a.Actor, p); err != nil {
		return model.Issue{}, err
	}
	before, ok := m.st.Issue(x.ID)
	if !ok {
		return model.Issue{}, ErrNotFound
	}
	c := cloneIssueForCompare(before)
	if err := m.applyIssue(a, p, &c, req, false); err != nil {
		return model.Issue{}, err
	}
	if issueEqual(before, c) {
		return m.withKey(before), nil
	}
	if err := m.claimIssueAttachments(a.ID, x.ID, issueTexts(c)...); err != nil {
		return model.Issue{}, err
	}
	c.UpdatedAt = model.NowMs()
	nx, changed := m.st.UpdateIssue(x.ID, func(cur *model.Issue) bool {
		*cur = c
		return true
	})
	if changed {
		m.epicFollows(nx, p)
		m.pushIssue(nx)
		m.issueChanged(before, nx)
	}
	return m.withKey(nx), nil
}

// epicFollows moves the issue's epic to the paddock of the issue's
// project p, if it is in another: it held nothing until then (applyIssue
// checked, epicTakes). m.issueMu must be held.
func (m *Manager) epicFollows(x model.Issue, p model.Project) {
	if x.Epic == "" {
		return
	}
	pd := m.PaddockOf(p)
	if e, ok := m.st.Epic(x.Epic); ok && e.Paddock != pd {
		if ne, ok := m.st.UpdateEpic(e.ID, func(c *model.Epic) bool { c.Paddock = pd; return true }); ok {
			m.pushEpic(ne)
		}
	}
}

func cloneIssueForCompare(x model.Issue) model.Issue {
	c := x
	c.Labels, c.BlockedBy, c.Checklist, c.Sessions, c.Events = slices.Clone(x.Labels), slices.Clone(x.BlockedBy), slices.Clone(x.Checklist), slices.Clone(x.Sessions), slices.Clone(x.Events)
	return c
}

func issueEqual(a, b model.Issue) bool {
	return a.Title == b.Title && a.Description == b.Description && a.Status == b.Status && a.Priority == b.Priority &&
		a.Assignee == b.Assignee && a.Epic == b.Epic && a.ProposedBy == b.ProposedBy &&
		a.Suggested == b.Suggested && a.ExternalKey == b.ExternalKey && a.ExternalURL == b.ExternalURL &&
		slices.Equal(a.Labels, b.Labels) && slices.Equal(a.BlockedBy, b.BlockedBy) && slices.Equal(a.Checklist, b.Checklist) &&
		len(a.Events) == len(b.Events)
}

// applyIssue checks and applies req to x (a new issue when create), with
// what a is allowed, recording each change in x's events (except for a
// new issue's fields).
func (m *Manager) applyIssue(a issueActor, p model.Project, x *model.Issue, req IssueReq, create bool) error {
	agent := a.via == "agent"
	// What its session proposed is the agent's to change while it waits
	// in Triage (but not to accept: a person does).
	proposal := agent && !create && a.session != "" && x.ProposedBy == a.session && x.Status == model.IssueTriage
	switch {
	case proposal:
		if req.Status != nil || req.Assignee != nil || req.Epic != nil || req.BlockedBy != nil || req.Check != nil {
			return errors.New("an agent changes a proposal's title, description, priority, labels, checklist, suggested status and source only")
		}
	case agent && !create:
		// An agent changes the status, the checklist and its notes, of
		// the issue its session works on.
		if req.Title != nil || req.Description != nil || req.Priority != nil || req.Assignee != nil || req.Labels != nil ||
			req.Epic != nil || req.BlockedBy != nil || req.Checklist != nil || req.ExternalKey != nil || req.ExternalURL != nil || req.Suggested != nil {
			return errors.New("an agent changes only its issue's status, checklist and notes")
		}
	}
	record := func(kind, from, to, text string) {
		if create {
			return
		}
		ev := a.event(kind)
		ev.From, ev.To, ev.Text = from, to, text
		addEvent(x, ev)
	}
	if req.Title != nil {
		t, err := clipText(*req.Title, maxIssueTitle, "the title")
		if err != nil {
			return err
		}
		if t == "" {
			return errIssueTitle
		}
		if t != x.Title {
			record("title", x.Title, t, "")
			x.Title = t
		}
	}
	if req.Description != nil {
		d, err := clipText(*req.Description, maxIssueText, "the description")
		if err != nil {
			return err
		}
		if d != x.Description {
			record("description", "", "", "")
			x.Description = d
		}
	}
	if req.Priority != nil {
		if *req.Priority < 0 || *req.Priority > 4 {
			return errors.New("priority is 0 (none) to 4 (low)")
		}
		if *req.Priority != x.Priority {
			record("priority", strconv.Itoa(x.Priority), strconv.Itoa(*req.Priority), "")
			x.Priority = *req.Priority
		}
	}
	if req.Assignee != nil {
		who := strings.TrimSpace(*req.Assignee)
		if who != "" && !m.ProjectVisible(who, p) {
			return errors.New("the assignee must be someone who sees the project")
		}
		if who != x.Assignee {
			record("assignee", x.Assignee, who, "")
			x.Assignee = who
		}
	}
	if req.Labels != nil {
		var labels []string
		for _, l := range *req.Labels {
			l = strings.TrimSpace(l)
			if l == "" || slices.Contains(labels, l) {
				continue
			}
			if utf8.RuneCountInString(l) > maxIssueLabel {
				return fmt.Errorf("a label has at most %d characters", maxIssueLabel)
			}
			labels = append(labels, l)
		}
		if len(labels) > maxLabels {
			return fmt.Errorf("an issue has at most %d labels", maxLabels)
		}
		if !slices.Equal(labels, x.Labels) {
			record("labels", "", strings.Join(labels, ", "), "")
			x.Labels = labels
		}
	}
	if req.Epic != nil {
		eid := strings.TrimSpace(*req.Epic)
		if eid != "" {
			e, err := m.visibleEpic(a.Actor, eid)
			if err != nil {
				return fmt.Errorf("no epic %q", eid)
			}
			if !sameOwner(e, p) {
				return errors.New("an epic holds issues of its owner's projects only: this project belongs to someone else")
			}
			if e.ID != x.Epic && !m.epicTakes(e, m.PaddockOf(p), x.ID) {
				return fmt.Errorf("the epic %q is in another paddock than this project: %s", e.Name, errEpicStays)
			}
			eid = e.ID
		}
		if eid != x.Epic {
			record("epic", x.Epic, eid, "")
			x.Epic = eid
		}
	}
	if req.BlockedBy != nil {
		var ids []string
		for _, ref := range *req.BlockedBy {
			if strings.TrimSpace(ref) == "" {
				continue
			}
			b, err := m.visibleIssue(a.Actor, ref)
			if err != nil {
				return fmt.Errorf("no issue %q", ref)
			}
			if bp, ok := m.issueProject(b.ProjectID); !ok || m.PaddockOf(bp) != m.PaddockOf(p) {
				return fmt.Errorf("the issue %s is in another paddock: an issue waits only for issues of its own paddock", m.withKey(b).Key)
			}
			if b.ID == x.ID {
				return errors.New("an issue can't wait for itself")
			}
			if !slices.Contains(ids, b.ID) {
				ids = append(ids, b.ID)
			}
		}
		if len(ids) > maxBlockedBy {
			return fmt.Errorf("an issue waits for at most %d others", maxBlockedBy)
		}
		if !create && m.waitsFor(ids, x.ID) {
			return errors.New("that would make issues wait for each other in a loop")
		}
		if !slices.Equal(ids, x.BlockedBy) {
			keys := make([]string, len(ids))
			for i, id := range ids {
				b, _ := m.st.Issue(id)
				keys[i] = m.withKey(b).Key
			}
			record("blocked", "", strings.Join(keys, ", "), "")
			x.BlockedBy = ids
		}
	}
	if req.Checklist != nil {
		var list []model.CheckItem
		for _, c := range *req.Checklist {
			t, err := clipText(c.Text, maxCheckText, "a checklist line")
			if err != nil {
				return err
			}
			if t == "" {
				continue
			}
			by := ""
			if c.Done {
				// Who ticked it stays as it was, if it was.
				by = a.ID
				for _, old := range x.Checklist {
					if old.Text == t && old.Done {
						by = old.By
						break
					}
				}
			}
			list = append(list, model.CheckItem{Text: t, Done: c.Done, By: by})
		}
		if len(list) > maxChecklist {
			return fmt.Errorf("a checklist has at most %d lines", maxChecklist)
		}
		if !slices.Equal(list, x.Checklist) {
			x.Checklist = list
		}
	}
	if req.Check != nil {
		i := *req.Check
		if i < 0 || i >= len(x.Checklist) {
			return fmt.Errorf("the checklist has no line %d (it has %d, from 0)", i, len(x.Checklist))
		}
		done := req.Checked == nil || *req.Checked
		if x.Checklist[i].Done != done {
			x.Checklist[i].Done = done
			x.Checklist[i].By = ""
			if done {
				x.Checklist[i].By = a.ID
				if agent {
					x.Checklist[i].By = "agent"
				}
			}
			record("check", "", map[bool]string{true: "done", false: "open"}[done], x.Checklist[i].Text)
		}
	}
	if req.ExternalKey != nil || req.ExternalURL != nil {
		k, u := x.ExternalKey, x.ExternalURL
		if req.ExternalKey != nil {
			k = strings.TrimSpace(*req.ExternalKey)
			if utf8.RuneCountInString(k) > maxExternalKey || strings.ContainsFunc(k, unicode.IsControl) {
				return fmt.Errorf("an external key is one line of at most %d characters", maxExternalKey)
			}
			if o, ok := m.externalIssue(p.ID, k, x.ID); ok {
				return fmt.Errorf("%s already has the external key %s", m.withKey(o).Key, k)
			}
		}
		if req.ExternalURL != nil {
			u = strings.TrimSpace(*req.ExternalURL)
			if u != "" && !webURL(u) {
				return fmt.Errorf("an external address is an http or https URL of at most %d characters", maxExternalURL)
			}
		}
		if k != x.ExternalKey || u != x.ExternalURL {
			record("external", x.ExternalKey, k, u)
			x.ExternalKey, x.ExternalURL = k, u
		}
	}
	if req.Suggested != nil {
		st := strings.TrimSpace(*req.Suggested)
		switch st {
		case "", model.IssueBacklog, model.IssueTodo, model.IssueInProgress, model.IssueInReview:
		default:
			return fmt.Errorf("a proposal is accepted into backlog, todo, in_progress or in_review, not %q", st)
		}
		x.Suggested = st
	}
	if req.Status != nil {
		st := strings.TrimSpace(*req.Status)
		if !validStatus(st) {
			return fmt.Errorf("unknown status %q (one of %s)", st, strings.Join(model.IssueStatuses, ", "))
		}
		if !a.person() && st == model.IssueDone {
			return errDoneByPeople
		}
		if agent && st == model.IssueCanceled {
			return errAgentCancel
		}
		if agent && st != model.IssueInProgress && st != model.IssueInReview && st != x.Status {
			return errAgentStatus
		}
		if agent && !create && x.Status == model.IssueTriage && st != x.Status {
			return errors.New("a person accepts a proposal, not an agent")
		}
		if create && st == model.IssueTriage && a.person() {
			st = model.IssueTriage
		}
		if st != x.Status {
			if !create {
				kind := "status"
				if x.Status == model.IssueTriage && x.ProposedBy != "" && st != model.IssueCanceled {
					kind = "accepted"
				}
				record(kind, x.Status, st, "")
			}
			if x.Status == model.IssueTriage {
				x.Suggested = ""
			}
			x.Status = st
			x.DoneAt = 0
			if st == model.IssueDone {
				x.DoneAt = model.NowMs()
			}
		}
	}
	if req.Comment != nil {
		c, err := clipText(*req.Comment, maxIssueText, "the comment")
		if err != nil {
			return err
		}
		if c != "" {
			kind := "comment"
			if agent {
				kind = "summary"
			}
			ev := a.event(kind)
			ev.Text = c
			addEvent(x, ev)
		}
	}
	if create && x.Title == "" {
		return errIssueTitle
	}
	return nil
}

// webURL: an absolute http or https address, not too long.
func webURL(s string) bool {
	if len(s) > maxExternalURL || strings.ContainsFunc(s, unicode.IsSpace) {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// waitsFor reports whether any of the issues ids waits, directly or
// through others, for target.
func (m *Manager) waitsFor(ids []string, target string) bool {
	seen := map[string]bool{}
	var walk func(id string) bool
	walk = func(id string) bool {
		if id == target {
			return true
		}
		if seen[id] {
			return false
		}
		seen[id] = true
		x, ok := m.st.Issue(id)
		if !ok {
			return false
		}
		return slices.ContainsFunc(x.BlockedBy, walk)
	}
	return slices.ContainsFunc(ids, walk)
}

// DeleteIssue removes an issue: for its creator and the project's managers.
func (m *Manager) DeleteIssue(a Actor, id string) error {
	x, err := m.visibleIssue(a, id)
	if err != nil {
		return err
	}
	p, _ := m.issueProject(x.ProjectID)
	if x.CreatedBy != a.ID && !m.ProjectManageable(a.ID, p) {
		return fmt.Errorf("%w: only whoever created the issue, or manages the project, deletes it", ErrForbidden)
	}
	m.issueMu.Lock()
	m.st.DeleteIssue(x.ID)
	m.dropBlocker(x.ID)
	m.issueMu.Unlock()
	m.pushIssueDeleted(x)
	m.removeIssueAttachments(x)
	m.record(a, audit.Entry{Action: audit.IssueDelete, Scope: audit.ScopePersonal, Target: "issue:" + x.ID,
		Detail: map[string]any{"project": x.ProjectID, "key": x.Key, "title": x.Title}})
	return nil
}

// withdrawProposal deletes an issue the agent's session proposed, while
// it still waits in Triage.
func (m *Manager) withdrawProposal(a issueActor, ref string) (model.Issue, error) {
	x, err := m.visibleIssue(a.Actor, ref)
	if err != nil {
		return model.Issue{}, err
	}
	m.issueMu.Lock()
	cur, ok := m.st.Issue(x.ID)
	if !ok || a.session == "" || cur.ProposedBy != a.session || cur.Status != model.IssueTriage {
		m.issueMu.Unlock()
		return model.Issue{}, errNotProposal
	}
	m.st.DeleteIssue(x.ID)
	m.dropBlocker(x.ID)
	m.issueMu.Unlock()
	m.pushIssueDeleted(x)
	m.removeIssueAttachments(x)
	m.record(a.Actor, audit.Entry{Action: audit.IssueDelete, Scope: audit.ScopePersonal, Target: "issue:" + x.ID,
		Detail: map[string]any{"project": x.ProjectID, "key": x.Key, "title": x.Title, "withdrawn": a.session}})
	return x, nil
}

// dropBlocker removes a gone issue from what others wait for. m.issueMu
// must be held.
func (m *Manager) dropBlocker(id string) {
	for _, o := range m.st.Issues() {
		if !slices.Contains(o.BlockedBy, id) {
			continue
		}
		if no, ok := m.st.UpdateIssue(o.ID, func(c *model.Issue) bool {
			c.BlockedBy = slices.DeleteFunc(c.BlockedBy, func(b string) bool { return b == id })
			return true
		}); ok {
			m.pushIssue(no)
		}
	}
}

// forgetProjectIssues removes a deleted project's issues, and its links
// to epics.
func (m *Manager) forgetProjectIssues(pid string) {
	m.issueMu.Lock()
	gone := m.st.ForgetProjectIssues(pid)
	for _, x := range gone {
		m.dropBlocker(x.ID)
	}
	unlinked := m.st.UnlinkEpicProject(pid)
	m.issueMu.Unlock()
	for _, x := range gone {
		m.pushIssueDeleted(x)
		m.removeIssueAttachments(x)
	}
	for _, e := range unlinked {
		m.pushEpic(e)
	}
}

// issueChanged follows up on a change: an issue done frees those that
// waited for it, and Home conversations watching its sessions hear of it.
// m.issueMu must be held.
func (m *Manager) issueChanged(before, x model.Issue) {
	if before.Status == x.Status || x.Status != model.IssueDone {
		return
	}
	key := m.withKey(x).Key
	var freed []string
	for _, o := range m.st.Issues() {
		if o.Status == model.IssueDone || o.Status == model.IssueCanceled || !slices.Contains(o.BlockedBy, x.ID) || m.blocked(o) {
			continue
		}
		no, ok := m.st.UpdateIssue(o.ID, func(c *model.Issue) bool {
			addEvent(c, model.IssueEvent{At: model.NowMs(), Via: "collie", Kind: "unblocked", Text: key})
			c.UpdatedAt = model.NowMs()
			return true
		})
		if ok {
			m.pushIssue(no)
			freed = append(freed, no.ID)
		}
	}
	m.noteIssueDone(x)
}

// blocked: some issue x waits for isn't done yet.
func (m *Manager) blocked(x model.Issue) bool {
	for _, id := range x.BlockedBy {
		if b, ok := m.st.Issue(id); ok && b.Status != model.IssueDone && b.Status != model.IssueCanceled {
			return true
		}
	}
	return false
}

// noteIssueDone tells the Home conversations that watch the issue's
// sessions that it is done (see noteFor).
func (m *Manager) noteIssueDone(x model.Issue) {
	m.noteMu.Lock()
	defer m.noteMu.Unlock()
	for _, sid := range x.Sessions {
		m.queueNote(sid, "issue:"+x.ID)
	}
}

// issueNote describes, for the Home agent a, an issue that is done.
func (m *Manager) issueNote(a Actor, id string) string {
	x, err := m.visibleIssue(a, id)
	if err != nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "its issue %s (%q) is done", x.Key, x.Title)
	var freed []string
	for _, o := range m.st.Issues() {
		if slices.Contains(o.BlockedBy, x.ID) && o.Status != model.IssueDone && o.Status != model.IssueCanceled && !m.blocked(o) && m.issueReaches(a, o) {
			p, _ := m.issueProject(o.ProjectID)
			freed = append(freed, fmt.Sprintf("%s (%s, %s)", m.withKey(o).Key, p.Name, m.assigneeName(o.Assignee)))
		}
	}
	if len(freed) > 0 {
		fmt.Fprintf(&b, "; these issues no longer wait for anything: %s", strings.Join(freed, ", "))
	}
	return b.String()
}

func (m *Manager) assigneeName(uid string) string {
	if uid == "" {
		return "unassigned"
	}
	if m.acc != nil {
		if n := m.acc.UserName(uid); n != "" {
			return "assigned to " + n
		}
	}
	return "assigned"
}

// ---- sessions from issues ----

// issueForSession checks that a session may start from the issue: one the
// user sees, in the session's project, out of Triage.
func (m *Manager) issueForSession(uid string, p model.Project, ref string) (model.Issue, error) {
	if m.issuesElsewhere != nil {
		return m.issuesElsewhere.ForSession(uid, p, ref)
	}
	return m.issueForSessionHere(uid, p, ref)
}

func (m *Manager) issueForSessionHere(uid string, p model.Project, ref string) (model.Issue, error) {
	// The issue is p's: whoever may start a session in p reaches it.
	x, err := m.visibleIssue(Actor{ID: uid}, ref)
	if err != nil {
		return model.Issue{}, fmt.Errorf("no issue %q", ref)
	}
	if x.ProjectID != p.ID {
		if ip, ok := m.issueProject(x.ProjectID); !ok || m.PaddockOf(ip) != m.PaddockOf(p) {
			// (Not a hint that it exists, to a Home behind a wall.)
			return model.Issue{}, fmt.Errorf("no issue %q", ref)
		}
		return model.Issue{}, errors.New("the session must be in the issue's project")
	}
	if x.Status == model.IssueTriage {
		return model.Issue{}, errTriageStart
	}
	return x, nil
}

// issueBranch names a worktree branch after the issue (collie/api-41-1a2b3c).
func issueBranch(key, sid string) string {
	return "collie/" + strings.ToLower(key) + "-" + sid[:6]
}

// linkSession records a session started from the issue, which moves an
// issue not yet started to In Progress.
func (m *Manager) linkSession(a Actor, via, issueID string, s model.Session) {
	if m.issuesElsewhere != nil {
		m.issuesElsewhere.Linked(a.ID, via, issueID, s)
		return
	}
	m.linkSessionHere(a, via, issueID, s)
}

func (m *Manager) linkSessionHere(a Actor, via, issueID string, s model.Session) {
	m.issueMu.Lock()
	defer m.issueMu.Unlock()
	before, _ := m.st.Issue(issueID)
	x, ok := m.st.UpdateIssue(issueID, func(c *model.Issue) bool {
		c.Sessions = append(c.Sessions, s.ID)
		ev := model.IssueEvent{At: model.NowMs(), By: a.ID, Via: via, Session: s.ID, Kind: "session", Text: s.Agent}
		addEvent(c, ev)
		switch c.Status {
		case model.IssueBacklog, model.IssueTodo, model.IssueDone, model.IssueCanceled:
			addEvent(c, model.IssueEvent{At: model.NowMs(), Via: "collie", Session: s.ID, Kind: "status", From: c.Status, To: model.IssueInProgress})
			c.Status, c.DoneAt = model.IssueInProgress, 0
		}
		c.UpdatedAt = model.NowMs()
		return true
	})
	if ok {
		m.pushIssue(x)
		m.issueChanged(before, x)
	}
}

// issueSessionChanged follows a session of an issue: when its turn ends
// with the issue in review, Collie soon looks whether its branch was
// merged (the agent may have merged it). Called on every session update,
// under m.bmu: it only kicks the watcher.
func (m *Manager) issueSessionChanged(before, s model.Session) {
	if s.Issue == "" || before.Status == s.Status || s.Status != model.StatusIdle {
		return
	}
	if m.issuesElsewhere != nil {
		m.issuesElsewhere.Kick()
		return
	}
	m.kickMerges()
}

func (m *Manager) kickMerges() {
	select {
	case m.mergeKick <- struct{}{}:
	default:
	}
}

// watchMerges moves issues in review to Done once their sessions'
// branches are merged into the default branch, and open issues once a
// commit there says it closes them (issue_commits.go): every mergeEvery,
// and soon after a session of one ends its turn.
func (m *Manager) watchMerges() {
	stop := m.bg.stopped()
	for {
		select {
		case <-time.After(mergeEvery):
		case <-m.mergeKick:
			select {
			case <-time.After(5 * time.Second): // let the turn's last git commands land
			case <-stop:
				return
			}
		case <-stop:
			return
		}
		m.checkMerges()
		m.checkLanded()
	}
}

// checkMerges looks at each issue in review whose sessions all worked on
// worktree branches: once every such branch with commits is merged, the
// issue is done. A session in an isolated project is looked at only while
// its owner's container runs (checking doesn't start one).
func (m *Manager) checkMerges() {
	type group struct {
		p     model.Project
		owner string
		ss    []model.Session
	}
	groups := map[string]*group{}
	want := map[string][]string{} // issue -> its sessions to check
	far := map[string][]string{}  // project elsewhere -> sessions to ask about
	farIssues := map[string][]model.Issue{}
	for _, x := range m.st.Issues() {
		if x.Status != model.IssueInReview || len(x.Sessions) == 0 {
			continue
		}
		p, ok := m.st.Project(x.ProjectID)
		if !ok {
			if _, ok := m.issueProject(x.ProjectID); ok {
				far[x.ProjectID] = append(far[x.ProjectID], x.Sessions...)
				farIssues[x.ProjectID] = append(farIssues[x.ProjectID], x)
			}
			continue
		}
		var ids []string
		for _, sid := range x.Sessions {
			s, ok := m.st.Session(sid)
			if !ok || !mergeCounts(s) {
				continue
			}
			k := p.ID + "\x00" + s.Owner
			g := groups[k]
			if g == nil {
				g = &group{p: p, owner: s.Owner}
				groups[k] = g
			}
			if !slices.ContainsFunc(g.ss, func(o model.Session) bool { return o.ID == s.ID }) {
				g.ss = append(g.ss, s)
			}
			ids = append(ids, s.ID)
		}
		if len(ids) > 0 {
			want[x.ID] = ids
		}
	}
	merged := map[string]bool{} // session -> merged with commits of its own
	for pid, sids := range far {
		p, _ := m.issueProject(pid)
		st, err := m.issueProjects.MergeState(p, slices.Compact(slices.Sorted(slices.Values(sids))))
		if err != nil {
			continue // (asked again next time)
		}
		for _, x := range farIssues[pid] {
			var ids []string
			for _, sid := range x.Sessions {
				if slices.Contains(st.Counted, sid) {
					ids = append(ids, sid)
				}
			}
			if len(ids) > 0 {
				want[x.ID] = ids
			}
		}
		for sid, ok := range st.Merged {
			merged[sid] = ok
		}
	}
	if len(want) == 0 {
		return
	}
	for _, g := range groups {
		for sid, ok := range m.merged(g.p, g.owner, g.ss) {
			merged[sid] = ok
		}
	}
	for id, ids := range want {
		any := false
		all := true
		for _, sid := range ids {
			ok, known := merged[sid]
			if !known {
				all = false
				break
			}
			any = any || ok
		}
		// Sessions with no commits of their own (merged or not) don't
		// hold it back, but one at least must have been merged.
		if !all || !any {
			continue
		}
		m.issueMu.Lock()
		before, _ := m.st.Issue(id)
		x, ok := m.st.UpdateIssue(id, func(c *model.Issue) bool {
			if c.Status != model.IssueInReview {
				return false
			}
			addEvent(c, model.IssueEvent{At: model.NowMs(), Via: "collie", Kind: "status", From: c.Status, To: model.IssueDone, Text: "merged"})
			c.Status, c.DoneAt, c.UpdatedAt = model.IssueDone, model.NowMs(), model.NowMs()
			return true
		})
		if ok {
			m.pushIssue(x)
			m.issueChanged(before, x)
		}
		m.issueMu.Unlock()
	}
}

// merged says, for each of the owner's sessions in the project that can
// be checked now, whether its branch is merged with commits of its own
// (true), or has nothing of its own to merge (false). Sessions missing
// from the answer aren't merged, or couldn't be checked.
func (m *Manager) merged(p model.Project, owner string, ss []model.Session) map[string]bool {
	if m.mergedFor != nil {
		return m.mergedFor(p, owner, ss)
	}
	out := map[string]bool{}
	pc, res := m.checkWorktrees(p, owner, ss)
	if pc.NotRunning || pc.Error != "" || len(res) != len(ss) {
		return out
	}
	for i, s := range ss {
		w := res[i]
		switch {
		case w.Error != "" || w.Uncommitted > 0 || (!w.Exists && !s.WorktreeRemoved):
		case w.Commits == 0:
			out[s.ID] = false
		case w.Merged && w.Commits > 0:
			out[s.ID] = true
		}
	}
	return out
}

// ---- epics ----

// EpicReq creates an epic (Name is required; Group makes it the group's)
// or changes one (nil fields are left as they are).
type EpicReq struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Group       *string `json:"group"`
	// Projects are all the projects linked to it by hand, by id.
	Projects *[]string `json:"projects"`
	Lead     *string   `json:"lead"`
	Target   *string   `json:"target"`
	Contract *string   `json:"contract"`
	Closed   *bool     `json:"closed"`
	// Note adds a note.
	Note *string `json:"note"`
	// Issue: the issue a note is about (agents: their own).
	Issue string `json:"-"`
}

func (m *Manager) CreateEpic(a Actor, req EpicReq) (model.Epic, error) {
	return m.createEpic(issueActor{Actor: a}, req)
}

func (m *Manager) createEpic(a issueActor, req EpicReq) (model.Epic, error) {
	if req.Name == nil {
		return model.Epic{}, errEpicName
	}
	now := model.NowMs()
	e := model.Epic{ID: model.NewID(), OwnerUser: a.ID, CreatedBy: a.ID, CreatedAt: now, UpdatedAt: now, Lead: a.ID}
	g := ""
	if req.Group != nil {
		g = strings.TrimSpace(*req.Group)
	}
	if g != "" {
		if m.role(g, a.ID) == "" {
			return model.Epic{}, errors.New("you can make epics only for your own groups")
		}
		e.OwnerUser, e.OwnerGroup = "", g
	}
	// A Home behind a paddock's wall makes epics of that paddock's owner
	// alone: one of another group its user is in would show what it wrote
	// to that group's members, and to their Homes.
	if a.walled() && a.Paddock != "" {
		pd, ok := m.st.Paddock(a.Paddock)
		switch {
		case !ok || !m.PaddockVisible(a.ID, pd):
			return model.Epic{}, ErrNotFound
		case pd.OwnerGroup != "" && (g == "" || g == pd.OwnerGroup):
			e.OwnerUser, e.OwnerGroup = "", pd.OwnerGroup
		case pd.OwnerGroup != "":
			return model.Epic{}, errors.New("this Home's epics are of the group whose paddock it is in: omit group")
		case g != "":
			return model.Epic{}, errors.New("this Home's epics are the user's own, as its paddock is: omit group")
		}
	}
	// A Home agent's epic is of its paddock; a person's, of the projects
	// linked to it (epicLinks), or the default one.
	e.Paddock = a.Paddock
	if err := m.applyEpic(a, &e, req); err != nil {
		return model.Epic{}, err
	}
	if e.Name == "" {
		return model.Epic{}, errEpicName
	}
	m.issueMu.Lock()
	m.st.PutEpic(e)
	m.issueMu.Unlock()
	m.pushEpic(e)
	return e, nil
}

func (m *Manager) PatchEpic(a Actor, id string, req EpicReq) (model.Epic, error) {
	return m.patchEpic(issueActor{Actor: a}, id, req)
}

func (m *Manager) patchEpic(a issueActor, id string, req EpicReq) (model.Epic, error) {
	e, err := m.visibleEpic(a.Actor, id)
	if err != nil {
		return model.Epic{}, err
	}
	if req.Group != nil {
		return model.Epic{}, errors.New("an epic stays with its owner")
	}
	m.issueMu.Lock()
	cur, ok := m.st.Epic(e.ID)
	if !ok {
		m.issueMu.Unlock()
		return model.Epic{}, ErrNotFound
	}
	if err := m.applyEpic(a, &cur, req); err != nil {
		m.issueMu.Unlock()
		return model.Epic{}, err
	}
	cur.UpdatedAt = model.NowMs()
	ne, changed := m.st.UpdateEpic(e.ID, func(c *model.Epic) bool {
		*c = cur
		return true
	})
	m.issueMu.Unlock()
	if changed {
		m.pushEpic(ne)
	}
	return ne, nil
}

func (m *Manager) applyEpic(a issueActor, e *model.Epic, req EpicReq) error {
	if a.via == "agent" && (req.Name != nil || req.Description != nil || req.Lead != nil || req.Target != nil || req.Closed != nil || req.Contract != nil || req.Projects != nil) {
		return errors.New("an agent adds notes to its epic, nothing else: people keep its contract")
	}
	// Linked first: an epic goes to the paddock of its first project only
	// as it was (epicTakes), not with what this writes in it.
	if req.Projects != nil {
		ids, pd, err := m.epicLinks(a.Actor, *e, *req.Projects)
		if err != nil {
			return err
		}
		e.Projects, e.Paddock = ids, pd
	}
	if req.Name != nil {
		n, err := clipText(*req.Name, maxEpicName, "the name")
		if err != nil {
			return err
		}
		if n == "" {
			return errEpicName
		}
		e.Name = n
	}
	if req.Description != nil {
		d, err := clipText(*req.Description, maxIssueText, "the description")
		if err != nil {
			return err
		}
		e.Description = d
	}
	if req.Lead != nil {
		who := strings.TrimSpace(*req.Lead)
		if who != "" && !m.EpicVisible(who, *e) {
			return errors.New("the lead must be someone who sees the epic")
		}
		e.Lead = who
	}
	if req.Target != nil {
		t := strings.TrimSpace(*req.Target)
		if t != "" {
			if _, err := time.Parse(time.DateOnly, t); err != nil {
				return errors.New("the target is a date, YYYY-MM-DD")
			}
		}
		e.Target = t
	}
	if req.Closed != nil {
		e.Closed = *req.Closed
	}
	if req.Contract != nil {
		c, err := clipText(*req.Contract, maxIssueText, "the contract")
		if err != nil {
			return err
		}
		if c != e.Contract {
			e.Contract, e.ContractAt, e.ContractBy = c, model.NowMs(), a.ID
			e.Version++
		}
	}
	if req.Note != nil {
		t, err := clipText(*req.Note, maxIssueText, "the note")
		if err != nil {
			return err
		}
		if t != "" {
			e.Notes = append(e.Notes, model.EpicNote{ID: model.NewID(), At: model.NowMs(), By: a.ID, Via: a.via, Session: a.session, Issue: req.Issue, Text: t})
			if n := len(e.Notes) - maxEpicNotes; n > 0 {
				e.Notes = slices.Delete(e.Notes, 0, n)
			}
		}
	}
	return nil
}

// epicLinks checks the projects to link to the epic e by hand (ids): each
// one whose issues are kept here, that a sees and that has e's owner,
// as an issue of the project may join e only then, and all of one
// paddock. Returns them without repeats, in the order given (nil for
// none), and the paddock e is in with them: theirs, which may differ
// from e's only while no issue is in e (epicTakes).
func (m *Manager) epicLinks(a Actor, e model.Epic, refs []string) ([]string, string, error) {
	var ids []string
	pd := e.Paddock
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" || slices.Contains(ids, ref) {
			continue
		}
		p, err := m.visibleIssueProject(a, ref)
		if err != nil || p.Home {
			return nil, "", fmt.Errorf("no project %q", ref)
		}
		if !sameOwner(e, p) {
			if e.OwnerGroup != "" {
				return nil, "", fmt.Errorf("the project %s isn't the group's: a group's epic is linked to that group's projects only", p.Name)
			}
			return nil, "", fmt.Errorf("the project %s isn't your own: a personal epic is linked to its owner's own projects only (a group's projects go in an epic of that group)", p.Name)
		}
		switch {
		case len(ids) > 0 && m.PaddockOf(p) != pd:
			return nil, "", errors.New("an epic's projects are all in one paddock")
		case len(ids) == 0 && m.PaddockOf(p) != pd:
			if !m.epicTakes(e, m.PaddockOf(p), "") {
				return nil, "", fmt.Errorf("the project %s is in another paddock than the epic: %s", p.Name, errEpicStays)
			}
			pd = m.PaddockOf(p)
		}
		ids = append(ids, p.ID)
	}
	if len(ids) > maxEpicProjects {
		return nil, "", fmt.Errorf("an epic is linked to at most %d projects", maxEpicProjects)
	}
	if a.walled() && pd != a.Paddock {
		return nil, "", ErrNotFound
	}
	return ids, pd, nil
}

// epicTakes: an issue (or a link) of a project in paddock pd may join e:
// e is in pd, or it is an empty epic of the default paddock, and so moves
// to pd with it. A person's empty epic goes where its first issue or
// project is; a Home agent never sees one of another paddock. Empty: it
// holds no issue (but except) and no project linked by hand, and nothing
// anyone wrote in it but its name (a description, a contract, notes),
// which would go across with it. An epic of a paddock other than the
// default one never leaves it: its Home may have named it, or written in
// it.
func (m *Manager) epicTakes(e model.Epic, pd, except string) bool {
	if e.Paddock == pd {
		return true
	}
	if e.Paddock != "" || e.Description != "" || e.Contract != "" || len(e.Projects) > 0 || len(e.Notes) > 0 {
		return false
	}
	for _, x := range m.st.Issues() {
		if x.Epic == e.ID && x.ID != except {
			return false
		}
	}
	return true
}

// errEpicStays says why an epic doesn't go along with a project (epicTakes).
const errEpicStays = "an epic stays within one paddock, and goes to another only while empty (no issues, projects, description, contract or notes) and in the default paddock: make a new epic for it"

// ownEpicsByPaddock gives an epic of a paddock of another group than the
// paddock's owner to that owner: a paddock's Home could make one before
// create_epic kept to the paddock's owner, and its group's members would
// see it again once the paddock is gone (EpicVisible). A user's own epic
// in a group's paddock stays theirs: they see it while they see the
// paddock.
func (m *Manager) ownEpicsByPaddock() {
	for _, e := range m.st.Epics() {
		pd, ok := m.st.Paddock(e.Paddock)
		if e.Paddock == "" || !ok {
			continue
		}
		if pd.OwnerUser != "" && e.OwnerUser == pd.OwnerUser || pd.OwnerGroup != "" && (e.OwnerGroup == pd.OwnerGroup || e.OwnerUser != "") {
			continue
		}
		m.st.UpdateEpic(e.ID, func(c *model.Epic) bool {
			c.OwnerUser, c.OwnerGroup = pd.OwnerUser, pd.OwnerGroup
			return true
		})
		log.Printf("epic %s: now of the owner of its paddock %s (made by its Home for another)", e.ID, pd.ID)
	}
}

// sameOwner: the project has the epic's owner, so its issues may join it
// and it may be linked to it.
func sameOwner(e model.Epic, p model.Project) bool {
	return e.OwnerUser == p.OwnerUser && e.OwnerGroup == p.OwnerGroup
}

// epicProjects are the projects of the epic e that a sees: those linked
// to it by hand (linked), then those of its issues (through), each once.
// issues are those a sees (actorIssues).
func (m *Manager) epicProjects(a Actor, e model.Epic, issues []model.Issue) (linked, through []string) {
	for _, pid := range e.Projects {
		if _, err := m.visibleIssueProject(a, pid); err == nil && !slices.Contains(linked, pid) {
			linked = append(linked, pid)
		}
	}
	for _, x := range issues {
		if x.Epic == e.ID && !slices.Contains(linked, x.ProjectID) && !slices.Contains(through, x.ProjectID) {
			through = append(through, x.ProjectID)
		}
	}
	return linked, through
}

// EpicsOfProject are the epics uid sees whose projects (epicProjects)
// include pid.
func (m *Manager) EpicsOfProject(uid, pid string) []model.Epic {
	issues := m.ClientIssues(uid)
	out := []model.Epic{}
	for _, e := range m.ClientEpics(uid) {
		linked, through := m.epicProjects(Actor{ID: uid}, e, issues)
		if slices.Contains(linked, pid) || slices.Contains(through, pid) {
			out = append(out, e)
		}
	}
	return out
}

// DeleteEpic removes an epic (its issues stay, without it): for its
// creator and, for a group's, the group's owners.
func (m *Manager) DeleteEpic(a Actor, id string) error {
	e, err := m.visibleEpic(a, id)
	if err != nil {
		return err
	}
	if e.CreatedBy != a.ID && (e.OwnerGroup == "" || m.role(e.OwnerGroup, a.ID) != "owner") {
		return fmt.Errorf("%w: only whoever created the epic, or an owner of its group, deletes it", ErrForbidden)
	}
	m.issueMu.Lock()
	m.st.DeleteEpic(e.ID)
	var changed []model.Issue
	for _, x := range m.st.Issues() {
		if x.Epic != e.ID {
			continue
		}
		if nx, ok := m.st.UpdateIssue(x.ID, func(c *model.Issue) bool { c.Epic = ""; return true }); ok {
			changed = append(changed, nx)
		}
	}
	m.issueMu.Unlock()
	m.pushEpicDeleted(e)
	for _, x := range changed {
		m.pushIssue(x)
	}
	m.record(a, audit.Entry{Action: audit.EpicDelete, Scope: audit.ScopePersonal, Target: "epic:" + e.ID,
		Detail: map[string]any{"name": e.Name, "group": e.OwnerGroup}})
	return nil
}
