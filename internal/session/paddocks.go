package session

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/egress"
	"github.com/tattsun/collie/internal/model"
)

// Paddocks wall projects off from each other for Home agents. A user who
// works for several customers puts each customer's projects in a paddock
// of their own; every project is in exactly one, the default paddock
// (Paddock "") unless its owner moved it. Each user has a Home in each
// paddock they see, with its own container, workspace (and so memory),
// answer rules and schedules. The Home of paddock P
//
//   - sees and acts on P's projects only: its container mounts them alone,
//     and every Collie tool (projects, sessions, Home conversations,
//     diffs, attachments, files, issues and epics, schedules, answers)
//     finds nothing outside P; what would cross over (an epic linking
//     projects of two paddocks, files or instructions for a session of
//     another paddock) is refused;
//   - is told only of sessions in P ("[Collie]" notifications);
//   - in a paddock other than the default one, has no network of its own
//     (--network none): Collie's proxy lets it reach the agents' own
//     services (egress.AgentHosts) and the paddock's allowlist, nothing
//     else; it gets no GitHub connection, and its agents' tools that
//     reach out on the agent's own servers (web search, connectors) are
//     turned off.
//
// The default paddock's Home is every user's Home as it always was, less
// the projects of other paddocks. People see all their projects in
// Collie, whatever the paddock: the wall is for agents.
//
// A paddock is a user's or a group's, and holds that owner's projects
// only. Its owner (the user, or the group's owners) makes, renames and
// deletes it, edits its allowlist and moves projects in and out; moving a
// project takes a fresh passkey check (the server's), is audited, and
// shows which Home conversations of the paddock it leaves may have read it.

var (
	errPaddockName    = errors.New("a paddock needs a name")
	errPaddockOwner   = errors.New("a project goes only into its owner's paddocks: a group's project into one of that group's, your own into one of yours")
	errPaddockMakers  = errors.New("only the group's owners make, change and delete its paddocks")
	errPaddockHomes   = errors.New("paddocks need containers (Podman on the server): a paddock's Home runs in one, without a network of its own")
	errPaddockNotHere = errors.New("projects that run on another server stay in the default paddock")
)

const (
	maxPaddocks    = 30 // per owner
	maxPaddockName = 60 // characters
)

// PaddockChange is a change to paddocks about to be made, for
// PaddockPolicy.
type PaddockChange struct {
	// Op: "create", "change" (name or allowlist), "delete", "move" (a
	// project from one paddock to another), or "new" (a project about to
	// be made, into paddock To: "" the default one).
	Op string
	// Paddock: as it will be (create, change), as it is (delete), or the
	// one the project moves into (move; zero for the default paddock).
	Paddock model.Paddock
	// Project (move): the project, as it is; From and To its paddocks.
	// (new): the project as it will be, without its id.
	Project  model.Project
	From, To string
}

// ---- who sees what ----

// walled: a is a Home agent (its tools, or a schedule it made), which
// reaches only the projects of its paddock (a.Paddock).
func (a Actor) walled() bool { return a.Via == "home" }

// PaddockVisible: the paddock is the user's, or their group's.
func (m *Manager) PaddockVisible(uid string, pd model.Paddock) bool {
	if pd.OwnerUser != "" {
		return pd.OwnerUser == uid
	}
	return m.role(pd.OwnerGroup, uid) != ""
}

// PaddockManageable: the paddock is the user's, or they own its group.
func (m *Manager) PaddockManageable(uid string, pd model.Paddock) bool {
	if pd.OwnerUser != "" {
		return pd.OwnerUser == uid
	}
	return m.role(pd.OwnerGroup, uid) == "owner"
}

// paddockSeen: the user sees the paddock with this id ("" the default
// one, which everyone does).
func (m *Manager) paddockSeen(uid, id string) bool {
	if id == "" {
		return true
	}
	pd, ok := m.st.Paddock(id)
	return ok && m.PaddockVisible(uid, pd)
}

// PaddockSeen reports whether the user sees the paddock with this id ("" the
// default one, which everyone does).
func (m *Manager) PaddockSeen(uid, id string) bool { return m.paddockSeen(uid, id) }

// ClientPaddocks are the paddocks the user sees.
func (m *Manager) ClientPaddocks(uid string) []model.Paddock {
	out := []model.Paddock{}
	for _, pd := range m.st.Paddocks() {
		if m.PaddockVisible(uid, pd) {
			out = append(out, pd)
		}
	}
	return out
}

func (m *Manager) visiblePaddock(uid, id string) (model.Paddock, error) {
	pd, ok := m.st.Paddock(strings.TrimSpace(id))
	if !ok || !m.PaddockVisible(uid, pd) {
		return model.Paddock{}, ErrNotFound
	}
	return pd, nil
}

// PaddockOf is the paddock project p is in ("" the default one); for a
// Home, the paddock it is a Home in. Builds that keep projects elsewhere
// (Project.Elsewhere) have them in the default paddock.
func (m *Manager) PaddockOf(p model.Project) string {
	if p.Elsewhere != nil {
		return ""
	}
	return p.Paddock
}

// SessionPaddock is the paddock of the session's project (a Home
// conversation's: its Home's); ok is false when the session or its
// project is gone. A tool added with AddTool that keeps to the paddock of
// the Home calling it (Tool.Paddocks) finds it here.
func (m *Manager) SessionPaddock(s model.Session) (string, bool) {
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return "", false
	}
	return m.PaddockOf(p), true
}

// reaches: a may see p, and if a is a Home agent, p is in its paddock (a
// Home in it).
func (m *Manager) reaches(a Actor, p model.Project) bool {
	if !m.ProjectVisible(a.ID, p) {
		return false
	}
	return !a.walled() || m.PaddockOf(p) == a.Paddock
}

// The agents' own tools that work from their makers' servers, past
// Collie's proxy, are off in Homes behind a paddock's wall: Claude Code's
// web search and fetch (and the claude.ai connectors: sandbox walledEnv),
// Codex's web search and apps. Antigravity's search can't be turned off:
// it doesn't run there. OpenCode's web tools fetch from the container,
// through the proxy.
var (
	walledClaudeArgs = []string{"--disallowedTools", "WebFetch,WebSearch"}
	walledCodexArgs  = []string{"-c", `web_search="disabled"`, "-c", "features.apps=false"}
	errPaddockAgent  = errors.New("Antigravity doesn't run in a paddock's Home: its web search works from Google's servers, past the paddock's wall. Use Claude Code, Codex or OpenCode there")
)

// paddockAgent: the agent may run in a Home behind a paddock's wall.
func paddockAgent(name string) bool { return name != "antigravity" }

// noPaddock is the paddock of a Home conversation whose Home is gone: no
// project is in it.
const noPaddock = "\x00gone"

// homeActor is the Home agent of the Home conversation h: its owner's, in
// the paddock of h's Home.
func (m *Manager) homeActor(h model.Session) Actor {
	pd, ok := m.SessionPaddock(h)
	if !ok {
		pd = noPaddock
	}
	return m.toolActor(h.Owner, pd)
}

// reachesSession: a may see s, in a project a reaches.
func (m *Manager) reachesSession(a Actor, s model.Session) bool {
	p, ok := m.st.Project(s.ProjectID)
	return ok && m.SessionVisible(a.ID, s) && m.reaches(a, p)
}

// homeProjects are the projects a Home agent (a) works on: those of its
// paddock, Homes left out.
func (m *Manager) homeProjects(a Actor) []model.Project {
	out := []model.Project{}
	for _, p := range m.VisibleProjects(a.ID) {
		if !p.Home && m.reaches(a, p) {
			out = append(out, p)
		}
	}
	return out
}

// homeSessions are the sessions of the projects a reaches (and of its
// Home), each as its user sees it.
func (m *Manager) homeSessions(a Actor) []model.Session {
	out := []model.Session{}
	for _, s := range m.VisibleSessions(a.ID) {
		if p, ok := m.st.Project(s.ProjectID); ok && m.reaches(a, p) {
			out = append(out, s)
		}
	}
	return out
}

// reachesFar: a may reach projects and sessions on other servers (a
// build's Remote): not a Home in a paddock other than the default one.
func (m *Manager) reachesFar(a Actor) bool { return !a.walled() || a.Paddock == "" }

// ---- paddocks themselves ----

// PaddockReq makes a paddock (Name required) or changes one (nil fields
// stay as they are).
type PaddockReq struct {
	Name *string `json:"name"`
	// Group, when making one: the group it is for (its owners make
	// them); "" or nil, the user's own.
	Group    *string   `json:"group"`
	NetAllow *[]string `json:"netAllow"`
}

func paddockName(s string) (string, error) {
	n := strings.TrimSpace(s)
	switch {
	case n == "":
		return "", errPaddockName
	case utf8.RuneCountInString(n) > maxPaddockName:
		return "", fmt.Errorf("a paddock's name has at most %d characters", maxPaddockName)
	case strings.ContainsAny(n, "\x00\r\n"):
		return "", errors.New("a paddock's name is one line")
	}
	return n, nil
}

// paddocksReady says why paddocks can't hold here, if they can't: a
// paddock's Home runs in a container with no network of its own.
func (m *Manager) paddocksReady() error {
	if m.sb == nil || !m.sb.Available() {
		return errPaddockHomes
	}
	return nil
}

func (m *Manager) policy(a Actor, c PaddockChange) error {
	if m.PaddockPolicy == nil {
		return nil
	}
	return m.PaddockPolicy(a, c)
}

// CreatePaddock makes a paddock for the user, or for one of their groups
// (they must own it).
func (m *Manager) CreatePaddock(a Actor, req PaddockReq) (model.Paddock, error) {
	if err := m.paddocksReady(); err != nil {
		return model.Paddock{}, err
	}
	if req.Name == nil {
		return model.Paddock{}, errPaddockName
	}
	name, err := paddockName(*req.Name)
	if err != nil {
		return model.Paddock{}, err
	}
	now := model.NowMs()
	pd := model.Paddock{ID: model.NewID(), Name: name, OwnerUser: a.ID, CreatedBy: a.ID, CreatedAt: now, UpdatedAt: now}
	if req.Group != nil && strings.TrimSpace(*req.Group) != "" {
		g := strings.TrimSpace(*req.Group)
		switch m.role(g, a.ID) {
		case "owner":
		case "":
			return model.Paddock{}, ErrNotFound
		default:
			return model.Paddock{}, fmt.Errorf("%w: %v", ErrForbidden, errPaddockMakers)
		}
		pd.OwnerUser, pd.OwnerGroup = "", g
	}
	if req.NetAllow != nil {
		list, err := egress.NormalizeList(*req.NetAllow)
		if err != nil {
			return model.Paddock{}, err
		}
		pd.NetAllow = list
	}
	n := 0
	for _, o := range m.st.Paddocks() {
		if o.OwnerUser == pd.OwnerUser && o.OwnerGroup == pd.OwnerGroup {
			n++
		}
	}
	if n >= maxPaddocks {
		return model.Paddock{}, fmt.Errorf("at most %d paddocks each", maxPaddocks)
	}
	if err := m.policy(a, PaddockChange{Op: "create", Paddock: pd}); err != nil {
		return model.Paddock{}, err
	}
	m.st.PutPaddock(pd)
	m.pushPaddock(pd)
	m.record(a, m.paddockEntry(pd, audit.Entry{Action: audit.PaddockCreate, Detail: map[string]any{"name": pd.Name, "hosts": pd.NetAllow}}))
	return pd, nil
}

// PatchPaddock renames a paddock or replaces its allowlist, which applies
// at once (its Homes' proxies look it up for every connection, and end
// open ones it no longer allows).
func (m *Manager) PatchPaddock(a Actor, id string, req PaddockReq) (model.Paddock, error) {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return pd, err
	}
	if !m.PaddockManageable(a.ID, pd) {
		return pd, fmt.Errorf("%w: %v", ErrForbidden, errPaddockMakers)
	}
	if req.Group != nil {
		return pd, errors.New("a paddock stays with its owner")
	}
	next := pd
	var changed []string
	if req.Name != nil {
		n, err := paddockName(*req.Name)
		if err != nil {
			return pd, err
		}
		if n != pd.Name {
			next.Name = n
			changed = append(changed, "name")
		}
	}
	if req.NetAllow != nil {
		list, err := egress.NormalizeList(*req.NetAllow)
		if err != nil {
			return pd, err
		}
		if !slices.Equal(list, pd.NetAllow) {
			next.NetAllow = list
			changed = append(changed, "netAllow")
		}
	}
	if len(changed) == 0 {
		return pd, nil
	}
	if err := m.policy(a, PaddockChange{Op: "change", Paddock: next}); err != nil {
		return pd, err
	}
	np, ok := m.st.UpdatePaddock(pd.ID, func(x *model.Paddock) {
		x.Name, x.NetAllow, x.UpdatedAt = next.Name, next.NetAllow, model.NowMs()
	})
	if !ok {
		return pd, ErrNotFound
	}
	if slices.Contains(changed, "netAllow") && m.sb != nil {
		for _, h := range m.paddockHomes(pd.ID) {
			m.sb.Egress().Recheck(h.ID)
		}
	}
	m.pushPaddock(np)
	d := map[string]any{"changed": changed}
	if slices.Contains(changed, "netAllow") {
		d["hosts"] = np.NetAllow
	}
	if slices.Contains(changed, "name") {
		d["name"] = np.Name
	}
	m.record(a, m.paddockEntry(np, audit.Entry{Action: audit.PaddockChange, Detail: d}))
	return np, nil
}

// errPaddockInUse: a paddock with projects in it isn't deleted (they
// would have to land somewhere, and moving each one is a choice).
var errPaddockInUse = errors.New("move the paddock's projects out first")

// DeletePaddock deletes an empty paddock, and with it every Home in it:
// its members' Home conversations there, workspaces and memories. Its
// epics stay, for people: no Home sees them any more.
func (m *Manager) DeletePaddock(a Actor, id string) error {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return err
	}
	if !m.PaddockManageable(a.ID, pd) {
		return fmt.Errorf("%w: %v", ErrForbidden, errPaddockMakers)
	}
	for _, p := range m.st.Projects() {
		if !p.Home && p.Paddock == pd.ID {
			return errPaddockInUse
		}
	}
	if err := m.policy(a, PaddockChange{Op: "delete", Paddock: pd}); err != nil {
		return err
	}
	m.removePaddock(pd)
	m.record(a, m.paddockEntry(pd, audit.Entry{Action: audit.PaddockDelete, Detail: map[string]any{"name": pd.Name}}))
	return nil
}

// removePaddock deletes a paddock and its Homes.
func (m *Manager) removePaddock(pd model.Paddock) {
	// Its schedules go with its Homes (deleteProject), and those Home
	// made in its projects can't run any more: they are deleted too.
	m.deleteSchedulesWhere(func(sc model.Schedule) bool { return sc.FromHome && sc.Paddock == pd.ID })
	m.st.DeletePaddock(pd.ID)
	for _, h := range m.paddockHomes(pd.ID) {
		m.deleteProject(h.ID)
		if dir := m.paddockHomeDir(h.OwnerUser, pd.ID); dir != "" && h.Path == dir {
			_ = os.RemoveAll(filepath.Dir(dir))
		}
	}
	// What its members set for it (their variables, its profile).
	if m.sb != nil {
		m.sb.RemovePaddock(pd.ID)
	}
	m.homeMu.Lock()
	for k, ln := range m.toolLn {
		if strings.HasPrefix(k, "paddock:"+pd.ID+"/") {
			_ = ln.Close()
			delete(m.toolLn, k)
		}
	}
	m.homeMu.Unlock()
	_ = os.RemoveAll(filepath.Dir(m.toolDir(toolScope{uid: "x", paddock: pd.ID})))
	m.pushPaddockDeleted(pd)
}

// GroupGone removes what Collie kept for a group that was deleted: its
// paddocks (a group is deleted once it has no projects).
func (m *Manager) GroupGone(gid string) {
	for _, pd := range m.st.Paddocks() {
		if pd.OwnerGroup == gid {
			m.removePaddock(pd)
		}
	}
}

// paddockHomes are every user's Homes in the paddock.
func (m *Manager) paddockHomes(id string) []model.Project {
	var out []model.Project
	for _, p := range m.st.Projects() {
		if p.Home && id != "" && p.Paddock == id {
			out = append(out, p)
		}
	}
	return out
}

// paddockEntry fills in an audit entry about a paddock, as projectEntry
// does for projects.
func (m *Manager) paddockEntry(pd model.Paddock, e audit.Entry) audit.Entry {
	e.Target = "paddock:" + pd.ID
	if pd.OwnerGroup != "" {
		e.Scope = audit.ScopeGroups
		e.Group = pd.OwnerGroup
		if m.acc != nil {
			e.GroupName = m.acc.GroupName(pd.OwnerGroup)
		}
	} else {
		e.Scope = audit.ScopePersonal
		e.User = pd.OwnerUser
	}
	e.TargetName = pd.Name
	return e
}

func (m *Manager) pushPaddock(pd model.Paddock) {
	upd := mustJSON(map[string]any{"t": "paddock", "paddock": pd})
	del := mustJSON(map[string]any{"t": "paddock_del", "id": pd.ID})
	m.hub.each(func(c *Client) {
		if m.PaddockVisible(c.UserID, pd) {
			c.know("d:" + pd.ID)
			c.enqueue(upd)
		} else if c.forget("d:" + pd.ID) {
			c.enqueue(del)
		}
	})
}

func (m *Manager) pushPaddockDeleted(pd model.Paddock) {
	del := mustJSON(map[string]any{"t": "paddock_del", "id": pd.ID})
	m.hub.each(func(c *Client) {
		if c.forget("d:"+pd.ID) || m.PaddockVisible(c.UserID, pd) {
			c.enqueue(del)
		}
	})
}

// ---- moving a project ----

// MoveConversation is one of the mover's Home conversations in the paddock
// a project leaves.
type MoveConversation struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UpdatedAt int64  `json:"updatedAt"`
}

// PaddockMove is what moving a project to another paddock does (and,
// once done, did).
type PaddockMove struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Conversations are the mover's Home conversations in the paddock the
	// project leaves that may have read it: those active since it went
	// in. Memory: that Home has a workspace, whose notes and memory may
	// hold what it read. Others: how many other members have a Home
	// there that may have read it (a group project).
	Conversations []MoveConversation `json:"conversations"`
	Memory        bool               `json:"memory,omitempty"`
	Others        int                `json:"others,omitempty"`
	// Schedules: those Home made in the project, which can't run in it
	// any more (its runs start only in its own paddock): they are paused.
	Schedules []string `json:"schedules,omitempty"`
	// Rules: the answer rules for the project in the paddock it leaves,
	// which are deleted.
	Rules int `json:"rules,omitempty"`
	// Epics move along: they hold no other project.
	Epics []string `json:"epics,omitempty"`
	// GitHubOwners: whose repositories its remotes are now, which the
	// paddock it goes into notes as its own with the move (what GitHub
	// connections there should reach).
	GitHubOwners []string `json:"githubOwners,omitempty"`
	// GitHubChoices: how many people chose a GitHub connection for the
	// project itself. The move drops those choices: in the paddock it
	// goes to, it uses the one each chose for that paddock (in the
	// default one, their default).
	GitHubChoices int `json:"githubChoices,omitempty"`
	// Running: how many people's containers for it run now. The move
	// stops them, and what was at work in them.
	Running int `json:"running,omitempty"`
	// Blocked says why it can't move, if it can't.
	Blocked []string `json:"blocked,omitempty"`
	// Archived and Deleted: how many conversations were archived or
	// deleted (after the move). Archived, the Home still reads them.
	Archived int `json:"archived,omitempty"`
	Deleted  int `json:"deleted,omitempty"`

	epics []string // the ids of Epics
}

// movable checks that a may move p into paddock to (zero for the
// default paddock): p is theirs to manage, to has its owner.
func (m *Manager) movable(a Actor, pid, to string) (model.Project, model.Paddock, error) {
	p, err := m.visibleProject(a.ID, pid)
	if err != nil {
		return p, model.Paddock{}, err
	}
	if p.Home {
		return p, model.Paddock{}, errHomeFixed
	}
	if p.Elsewhere != nil {
		return p, model.Paddock{}, errPaddockNotHere
	}
	if !m.ProjectManageable(a.ID, p) {
		return p, model.Paddock{}, fmt.Errorf("%w: only the project's owner (a group's owners, for a group's project) moves it to another paddock", ErrForbidden)
	}
	to = strings.TrimSpace(to)
	if to == "" {
		return p, model.Paddock{}, nil
	}
	pd, err := m.visiblePaddock(a.ID, to)
	if err != nil {
		return p, pd, fmt.Errorf("no paddock %q", to)
	}
	if pd.OwnerUser != p.OwnerUser || pd.OwnerGroup != p.OwnerGroup {
		return p, pd, errPaddockOwner
	}
	if err := m.paddocksReady(); err != nil {
		return p, pd, err
	}
	return p, pd, nil
}

// PaddockMovePreview says what moving the project into paddock to ("" the
// default one) would do, and what keeps it from moving.
func (m *Manager) PaddockMovePreview(a Actor, pid, to string) (PaddockMove, error) {
	p, pd, err := m.movable(a, pid, to)
	if err != nil {
		return PaddockMove{}, err
	}
	return m.movePlan(a, p, pd.ID), nil
}

func (m *Manager) movePlan(a Actor, p model.Project, to string) PaddockMove {
	from := p.Paddock
	mv := PaddockMove{From: from, To: to, Conversations: []MoveConversation{}}
	if from == to {
		return mv
	}
	if g, ok := m.ghPaddocks(); ok {
		if to != "" {
			mv.GitHubOwners = projectOwnersNow(g, p)
		}
		mv.GitHubChoices = g.ProjectChoices(p.ID)
	}
	since := p.PaddockAt
	if since == 0 {
		since = p.CreatedAt
	}
	if h, ok := m.homeOf(a.ID, from); ok {
		for _, s := range m.st.Sessions() {
			if s.ProjectID == h.ID && s.Owner == a.ID && !s.Archived && s.UpdatedAt >= since {
				mv.Conversations = append(mv.Conversations, MoveConversation{ID: s.ID, Title: s.Title, UpdatedAt: s.UpdatedAt})
			}
		}
		// Its workspace, and the agents' own memory in its container's
		// home folder.
		dirs := []string{h.Path}
		if m.sb != nil {
			dirs = append(dirs, m.sb.HomeDir(h.ID, a.ID))
		}
		for _, d := range dirs {
			if entries, err := os.ReadDir(d); err == nil && len(entries) > 0 {
				mv.Memory = true
			}
		}
	}
	sort.Slice(mv.Conversations, func(i, j int) bool { return mv.Conversations[i].UpdatedAt > mv.Conversations[j].UpdatedAt })
	for _, h := range m.st.Projects() {
		if h.Home && h.Paddock == from && h.OwnerUser != a.ID && m.ProjectVisible(h.OwnerUser, p) {
			mv.Others++
		}
	}
	for _, sc := range m.st.Schedules() {
		if sc.ProjectID == p.ID && sc.FromHome && sc.Paddock == from && !sc.Paused {
			mv.Schedules = append(mv.Schedules, scheduleName(sc))
		}
	}
	for _, r := range m.ownAnswerRules(a.ID) {
		if r.Project == p.ID && r.Paddock == from {
			mv.Rules++
		}
	}
	// An epic stays within one paddock: one that holds other projects
	// keeps this one from moving; one that holds only it moves along.
	issues := m.st.Issues()
	for _, e := range m.st.Epics() {
		linked := slices.Contains(e.Projects, p.ID)
		others := map[string]bool{}
		for _, id := range e.Projects {
			if id != p.ID {
				others[id] = true
			}
		}
		for _, x := range issues {
			if x.Epic != e.ID {
				continue
			}
			if x.ProjectID == p.ID {
				linked = true
			} else {
				others[x.ProjectID] = true
			}
		}
		switch {
		case !linked:
		case len(others) > 0:
			mv.Blocked = append(mv.Blocked, fmt.Sprintf("it is in the epic %q with other projects: take it out of the epic first (an epic stays within one paddock)", e.Name))
		default:
			mv.Epics = append(mv.Epics, e.Name)
			mv.epics = append(mv.epics, e.ID)
		}
	}
	// Issues waiting for each other across projects would be links
	// between paddocks.
	mine := map[string]bool{}
	for _, x := range issues {
		if x.ProjectID == p.ID {
			mine[x.ID] = true
		}
	}
	for _, x := range issues {
		for _, b := range x.BlockedBy {
			if mine[x.ID] != mine[b] {
				o, _ := m.st.Issue(b)
				if mine[b] {
					o = x
				}
				if op, ok := m.issueProject(o.ProjectID); ok && m.PaddockOf(op) == to {
					continue // already on the side it goes to
				}
				mv.Blocked = append(mv.Blocked, fmt.Sprintf("its issues wait for, or hold up, issues of other projects (%s): remove those links first", m.withKey(o).Key))
				return mv
			}
		}
	}
	// A project that runs on the server itself gets what the server has:
	// no paddock holds it.
	if to != "" && !p.Isolated() {
		mv.Blocked = append(mv.Blocked, errPaddockHost)
	}
	// Its agents and terminals at work stop, to start again with what
	// the paddock it goes to lets in.
	if m.sb != nil && p.Isolated() {
		for _, c := range m.sb.List() {
			if c.ProjectID == p.ID && c.Running {
				mv.Running++
			}
		}
	}
	// A Home that runs on the server itself reads every folder there.
	if to != "" {
		for _, h := range m.st.Projects() {
			if h.Home && !h.Isolated() && m.ProjectVisible(h.OwnerUser, p) {
				mv.Blocked = append(mv.Blocked, errHostHome)
				break
			}
		}
	}
	return mv
}

const errHostHome = "a Home of someone who sees the project runs directly on the server, not in a container, and reads every folder there"

// errPaddockHost: a host-run project gets the server's own environment and
// credentials, which no paddock can hold.
const errPaddockHost = "it runs directly on the server, not in a container, and gets everything the server has: make it run in a container first"

// hostHome: a Home that runs on the server itself (and reads every folder
// there) is of someone who would see a new project of group gid ("" one
// of uid's own).
func (m *Manager) hostHome(gid, uid string) bool {
	for _, h := range m.st.Projects() {
		if h.Home && !h.Isolated() && (gid == "" && h.OwnerUser == uid || gid != "" && m.role(gid, h.OwnerUser) != "") {
			return true
		}
	}
	return false
}

// MoveToPaddock moves a project into paddock to ("" the default one). The
// server has checked a fresh passkey. archive and del list the mover's
// Home conversations (from PaddockMovePreview) to archive or delete once
// it moved; one in both is deleted. Only deleting takes what a
// conversation read away from its Home: Home reads archived ones too.
func (m *Manager) MoveToPaddock(a Actor, pid, to string, archive, del []string) (PaddockMove, error) {
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	p, pd, err := m.movable(a, pid, to)
	if err != nil {
		return PaddockMove{}, err
	}
	to = pd.ID
	from := p.Paddock
	mv := m.movePlan(a, p, to)
	if from == to {
		return mv, nil
	}
	if len(mv.Blocked) > 0 {
		return mv, errors.New(strings.Join(mv.Blocked, "; "))
	}
	if err := m.policy(a, PaddockChange{Op: "move", Paddock: pd, Project: p, From: from, To: to}); err != nil {
		return mv, err
	}
	// Planned again with the issues held still, the project and its
	// epics with no other project move together.
	m.issueMu.Lock()
	mv = m.movePlan(a, p, to)
	if len(mv.Blocked) > 0 {
		m.issueMu.Unlock()
		return mv, errors.New(strings.Join(mv.Blocked, "; "))
	}
	np, ok := m.st.UpdateProject(p.ID, func(x *model.Project) {
		x.Paddock, x.PaddockAt = to, model.NowMs()
	})
	if !ok {
		m.issueMu.Unlock()
		return mv, ErrNotFound
	}
	var epics []model.Epic
	for _, id := range mv.epics {
		if ne, ok := m.st.UpdateEpic(id, func(c *model.Epic) bool { c.Paddock = to; return true }); ok {
			epics = append(epics, ne)
		}
	}
	m.issueMu.Unlock()
	m.pushProject(np)
	for _, e := range epics {
		m.pushEpic(e)
	}
	m.wallMoved(np, from)
	// What runs in its containers has what reached in where it was (My
	// environment, the profile, connectors): it stops, and starts again in
	// a container made for the paddock it went to (sandbox: Ensure).
	if np.Isolated() && m.sb != nil {
		if err := m.stopProject(np.ID, "", false, whyPaddock, a.ID); err != nil {
			// Not left running with it, whatever held it up.
			log.Printf("paddock move %s: stop its containers: %v; killing them", np.ID, err)
			if err := m.sb.Stop(np.ID, "", true); err != nil {
				log.Printf("paddock move %s: kill its containers: %v", np.ID, err)
			}
		}
		// What its agents left in their homes, Collie would take for the
		// sign-ins of the paddock it went to (sandbox/signins.go).
		m.sb.DropSignIns(np.ID)
	}
	// Its agents' GitHub token now: the connection chosen for the paddock
	// it went to, not one chosen for it in the paddock it left (everyone's
	// own choices for it are dropped).
	if g, ok := m.ghPaddocks(); ok {
		mv.GitHubChoices = g.DropProject(np.ID)
	}
	if m.sb != nil {
		m.sb.SyncGitHubProject(np.ID)
	}
	m.noteOwners(from)
	m.noteProjectOwners(np.ID)
	// Home's schedules there pause: their instructions were written in
	// the paddock it left.
	for _, sc := range m.st.Schedules() {
		if sc.ProjectID == p.ID && sc.FromHome && sc.Paddock == from && !sc.Paused {
			if nsc, ok := m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool {
				x.Paused, x.PausedWhy, x.NextAt, x.UpdatedAt = true, pausedMoved, 0, model.NowMs()
				return true
			}); ok {
				m.pushSchedule(nsc)
			}
		}
	}
	// The rules for it there don't apply any more.
	if mv.Rules > 0 {
		if err := m.dropProjectRules(a.ID, p.ID, from); err != nil {
			log.Printf("paddock move %s: answer rules: %v", p.ID, err)
		}
	}
	listed := func(id string) bool {
		return slices.ContainsFunc(mv.Conversations, func(c MoveConversation) bool { return c.ID == id })
	}
	for _, id := range slices.Compact(slices.Sorted(slices.Values(del))) {
		if listed(id) && m.DeleteSession(a, id, false) == nil {
			mv.Deleted++
		}
	}
	for _, id := range archive {
		if !listed(id) || slices.Contains(del, id) {
			continue
		}
		yes := true
		if _, err := m.Patch(a, id, PatchSessionReq{Archived: &yes}); err == nil {
			mv.Archived++
		}
	}
	fromName, toName := m.paddockName(from), m.paddockName(to)
	m.record(a, m.projectEntry(np, audit.Entry{Action: audit.PaddockMove, Detail: map[string]any{
		"from": from, "to": to, "fromName": fromName, "toName": toName, "archived": mv.Archived, "deleted": mv.Deleted, "conversations": len(mv.Conversations),
		"githubChoicesDropped": mv.GitHubChoices}}))
	return mv, nil
}

// pausedMoved is why a schedule Home made paused (Schedule.PausedWhy).
const pausedMoved = "Paused: its project moved to another paddock, and a Home made this schedule in the paddock it left. Check its instructions, then turn it on or make a new one."

// PaddockName names a paddock for the audit log ("" the default one, and
// one that is gone).
func (m *Manager) PaddockName(id string) string { return m.paddockName(id) }

// paddockName names a paddock for the audit log ("" the default one).
func (m *Manager) paddockName(id string) string {
	if id == "" {
		return ""
	}
	pd, _ := m.st.Paddock(id)
	return pd.Name
}

// wallMoved puts the wall where it now is, after project p moved out of
// paddock from: Home conversations there stop watching its sessions, and
// Home containers that can read it but no longer may are stopped (the
// next start mounts what they may see); the Homes of its new paddock
// mount it once nothing is at work in them.
func (m *Manager) wallMoved(p model.Project, from string) {
	// (unwatch's drop runs under the store's lock: no lookups in it.)
	its := map[string]bool{}
	for _, s := range m.st.Sessions() {
		if s.ProjectID == p.ID {
			its[s.ID] = true
		}
	}
	for _, h := range m.st.Sessions() {
		if len(h.Watching) == 0 {
			continue
		}
		hp, ok := m.st.Project(h.ProjectID)
		if !ok || !hp.Home || hp.Paddock == p.Paddock {
			continue
		}
		m.unwatch(h.ID, func(id string) bool { return its[id] })
	}
	m.enforceHomes()
	m.homeMountsChanged(p)
}

// enforceHomes stops the Home containers (and agents) that read a folder
// their Home may not.
func (m *Manager) enforceHomes() {
	if m.sb == nil || !m.sb.Available() {
		return
	}
	for _, c := range m.sb.List() {
		if !c.Running || c.UserID == "" {
			continue
		}
		if h, ok := m.st.Project(c.ProjectID); ok && h.Home && m.homeReadsLost(c.UserID, h) {
			m.dropContainer(h, c.UserID)
		}
	}
}

// walledHome: the project is a Home behind a wall (homeWalled), whose
// container is walled off (sandbox.SetWalled).
func (m *Manager) walledHome(projectID string) bool {
	p, ok := m.st.Project(projectID)
	return ok && m.homeWalled(p)
}

// homeWalled: h is a Home walled off from the internet, its GitHub
// connection and its agents' own web tools: in a paddock other than the
// default one, or in the default one when the build says so
// (DefaultHomeWall).
func (m *Manager) homeWalled(h model.Project) bool {
	if !h.Home {
		return false
	}
	if h.Paddock != "" {
		return true
	}
	walled, _ := m.defaultHomeWall()
	return walled
}

func (m *Manager) defaultHomeWall() (bool, []string) {
	if m.DefaultHomeWall == nil {
		return false, nil
	}
	return m.DefaultHomeWall()
}

// errPaddockHostRun: a project in a paddock runs only in a container (one
// that ran on the server from before is refused until it does again).
var errPaddockHostRun = errors.New("this project is in a paddock, and a project there runs only in a container: on the server it would get everything the server has. Make it run in a container (Settings), or move it to the default paddock")

// PaddockHostRun reports whether p is in a paddock but runs on the server,
// where nothing of the paddock holds: nothing of it starts there.
func (m *Manager) PaddockHostRun(p model.Project) bool {
	return !p.Isolated() && m.PaddockOf(p) != ""
}

// errWalledHost: a walled Home can't run on the server itself.
var errWalledHost = errors.New("this Home runs directly on the server, and a Home walled off from the internet runs only in a container: ask an admin")

// DefaultHomeWallChanged applies what DefaultHomeWall says now. When the
// wall went up or came down, the default paddock's Home containers that
// run stop (with their agents): the next start makes them anew, on the
// network they now get. When only its hosts changed, the proxy ends the
// connections they no longer allow.
func (m *Manager) DefaultHomeWallChanged() {
	walled, _ := m.defaultHomeWall()
	m.homeMu.Lock()
	moved := walled != m.wallUp
	m.wallUp = walled
	m.homeMu.Unlock()
	if m.sb == nil || !m.sb.Available() {
		return
	}
	for _, c := range m.sb.List() {
		if !c.Running || c.UserID == "" {
			continue
		}
		h, ok := m.st.Project(c.ProjectID)
		if !ok || !h.Home || h.Paddock != "" {
			continue
		}
		if !moved {
			m.sb.Egress().Recheck(h.ID)
			continue
		}
		m.stopAgents(h.ID, c.UserID, whyNetwork, "")
		_ = m.sb.Stop(h.ID, c.UserID, true)
		m.forgetContainer(h.ID, c.UserID)
	}
}

// ---- folders left by projects of a paddock ----

// noteWalled keeps the folder of a project deleted while in a paddock
// other than the default one: its files stay on the server, and no Home
// of another paddock may read them (see homeFolderOK).
func (m *Manager) noteWalled(p model.Project) {
	if p.Home || p.Paddock == "" || p.Path == "" {
		return
	}
	list := m.st.Walled()
	if !slices.Contains(list, p.Path) {
		m.st.SetWalled(append(list, p.Path))
	}
}

// walledIn lists the folders left by projects of other paddocks that lie
// in dir (or around it); folders gone since are forgotten.
func (m *Manager) walledIn(dir string) []string {
	list := m.st.Walled()
	var keep, in []string
	for _, w := range list {
		if _, err := os.Lstat(w); err != nil {
			continue
		}
		keep = append(keep, w)
		if within(w, dir) || within(dir, w) {
			in = append(in, w)
		}
	}
	if len(keep) != len(list) {
		m.st.SetWalled(keep)
	}
	return in
}

// paddockHomeDir is where the user's Home in a paddock keeps its
// workspace: next to their default Home's, never inside it (that one's
// container mounts it).
func (m *Manager) paddockHomeDir(uid, paddock string) string {
	return filepath.Join(m.st.Dir(), "users", uid, "paddocks", paddock, "home")
}
