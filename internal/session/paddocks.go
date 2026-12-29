package session

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/egress"
	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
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
//   - in a paddock other than the default one, gets nothing the user set
//     for all of their projects: only the GitHub connection they chose
//     for the paddock (none until they do), no connectors, and none of
//     My environment but the agents' own sign-in and model settings.
//     Unless its owner puts its Homes on the whole internet (HomeNet), it
//     has no network of its own either (--network none): Collie's proxy
//     lets it reach the agents' own services (egress.AgentHosts) and the
//     paddock's allowlist, nothing else, and its agents' own web tools
//     (web search and fetch, on their makers' servers) are off
//     (homeShut).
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
	errPaddockHomeNet = errors.New(`a paddock's Home network is "" (its allowlist) or "internet"`)
)

// ErrFreshWiden: a change that lets more out of a paddock (its Homes on
// the whole internet, a host on its allowlist) takes a passkey check
// within the server's moveCheck (a window, not a check for this change).
var ErrFreshWiden = errors.New("this lets more out of the paddock: confirm it's you with your passkey")

const (
	maxPaddocks    = 30 // per owner
	maxPaddockName = 60 // characters
)

// PaddockChange is a change to paddocks about to be made, for
// PaddockPolicy.
type PaddockChange struct {
	// Op: "create", "change" (its name, allowlist or Home network),
	// "delete", "move" (a project from one paddock to another), "new"
	// (a project about to be made, into paddock To: "" the default one),
	// or "network" (the network of a project in paddock To: Changed has
	// "network" and/or "netAllow").
	Op string
	// Paddock: as it will be (create, change), as it is (delete), or the
	// one the project moves into (move; zero for the default paddock).
	Paddock model.Paddock
	// Changed (change): which of its settings change: "name",
	// "netAllow", "homeNet", "githubFitOnly", "secrets", "allowOwn",
	// "allowConnectors", "groupPlugins". Was: the paddock as it is.
	Changed []string
	Was     model.Paddock
	// Project (move): the project, as it is; From and To its paddocks.
	// (new): the project as it will be, without its id. (network): as it
	// will be, and WasProject as it is.
	Project    model.Project
	WasProject model.Project
	From, To   string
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
// Collie's proxy, are off in Homes behind a paddock's wall without the
// internet (homeShut): Claude Code's web search and fetch, Codex's web
// search; Antigravity's search can't be turned off: it doesn't run there.
// OpenCode's web tools fetch from the container, through the proxy. The
// connectors (claude.ai's: sandbox walledEnv; Codex's apps) are off in
// every walled Home, also on the whole internet, but for a member who
// turned them on in its paddock, as its owner allows (paddock_bring.go).
var (
	walledClaudeArgs = []string{"--disallowedTools", "WebFetch,WebSearch"}
	walledCodexArgs  = []string{"-c", `web_search="disabled"`}
	codexAppsOff     = []string{"-c", "features.apps=false"}
	errPaddockAgent  = errors.New("Antigravity doesn't run in a paddock's Home that is on its allowlist: its web search works from Google's servers, past the paddock's wall. Use Claude Code, Codex or OpenCode there, or ask the paddock's owner to put its Homes on the whole internet")
)

// codexWallArgs are Codex's options in a Home behind a paddock's wall
// (walled), without the internet (shut): conn, its member turned
// connectors on there.
func codexWallArgs(walled, shut, conn bool) []string {
	var out []string
	if shut {
		out = append(out, walledCodexArgs...)
	}
	if walled && !conn {
		out = append(out, codexAppsOff...)
	}
	return out
}

// paddockAgent: the agent may run in a Home behind a paddock's wall
// without the internet (homeShut).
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
	// HomeNet: "" its Homes reach only its allowlist, "internet" the
	// whole internet (model.Paddock.HomeNet).
	HomeNet *string `json:"homeNet"`
	// GitHubFitOnly: GitHub connections there only while they fit
	// (model.Paddock.GitHubFitOnly).
	GitHubFitOnly *bool `json:"githubFitOnly"`
	// AllowOwn, AllowConnectors, GroupPlugins: what members may bring in,
	// and which of its group's plugins its projects get (model.Paddock).
	AllowOwn        *bool     `json:"allowOwn"`
	AllowConnectors *bool     `json:"allowConnectors"`
	GroupPlugins    *[]string `json:"groupPlugins"`
	// Was (changing one) is what the page had when the user began to
	// change it, of what the request changes: anything else there now was
	// saved meanwhile, on another device or by another owner
	// (ErrPaddockChanged).
	Was *PaddockWas `json:"was"`
	// Fresh: the request's session made a passkey check within the
	// server's moveCheck, which a change that lets more out of the
	// paddock needs (ErrFreshWiden).
	Fresh bool `json:"-"`
}

// PaddockWas is some of a paddock's settings as a page had them (see
// PaddockReq.Was).
type PaddockWas struct {
	Name            *string   `json:"name"`
	NetAllow        *[]string `json:"netAllow"`
	HomeNet         *string   `json:"homeNet"`
	GitHubFitOnly   *bool     `json:"githubFitOnly"`
	AllowOwn        *bool     `json:"allowOwn"`
	AllowConnectors *bool     `json:"allowConnectors"`
	GroupPlugins    *[]string `json:"groupPlugins"`
}

// ErrPaddockChanged: what the user changed of a paddock, or of their own
// there, isn't any more what they changed it from. Nothing is saved.
var ErrPaddockChanged = errors.New("this was changed on another device meanwhile")

// meanwhile reports whether now is neither what the page had (was, nil: it
// doesn't say) nor what it is to be (to): what is there already as it is to
// be is no loss.
func meanwhile[T comparable](was, to *T, now T) bool {
	return was != nil && *was != now && (to == nil || *to != now)
}

// meanwhileList is meanwhile for lists, whatever their order.
func meanwhileList(was, to *[]string, now []string) bool {
	same := func(l *[]string) bool {
		return slices.Equal(slices.Sorted(slices.Values(*l)), slices.Sorted(slices.Values(now)))
	}
	return was != nil && !same(was) && (to == nil || !same(to))
}

// overwrites reports whether the request would take the place of something
// in pd that its page hadn't seen.
func (req PaddockReq) overwrites(pd model.Paddock) bool {
	w := req.Was
	return w != nil && (meanwhile(w.Name, req.Name, pd.Name) ||
		meanwhileList(w.NetAllow, req.NetAllow, pd.NetAllow) ||
		meanwhile(w.HomeNet, req.HomeNet, pd.HomeNet) ||
		meanwhile(w.GitHubFitOnly, req.GitHubFitOnly, pd.GitHubFitOnly) ||
		meanwhile(w.AllowOwn, req.AllowOwn, pd.AllowOwn) ||
		meanwhile(w.AllowConnectors, req.AllowConnectors, pd.AllowConnectors) ||
		meanwhileList(w.GroupPlugins, req.GroupPlugins, pd.GroupPlugins))
}

func homeNetOf(s string) (string, error) {
	switch s {
	case "", model.PaddockInternet:
		return s, nil
	}
	return "", errPaddockHomeNet
}

// widens reports whether the paddock next lets more out than was does:
// its Homes on the whole internet, a host was's allowlist hasn't, GitHub
// connections that don't fit, members' own MCP servers and plugins or
// connectors, or a plugin of its group's.
func widens(was, next model.Paddock) bool {
	if next.HomeNet == model.PaddockInternet && was.HomeNet != model.PaddockInternet {
		return true
	}
	if was.GitHubFitOnly && !next.GitHubFitOnly {
		return true
	}
	if (next.AllowOwn && !was.AllowOwn) || (next.AllowConnectors && !was.AllowConnectors) {
		return true
	}
	for _, id := range next.GroupPlugins {
		if !slices.Contains(was.GroupPlugins, id) {
			return true
		}
	}
	for _, h := range next.NetAllow {
		if !slices.Contains(was.NetAllow, h) {
			return true
		}
	}
	return false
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
	if req.HomeNet != nil {
		if pd.HomeNet, err = homeNetOf(*req.HomeNet); err != nil {
			return model.Paddock{}, err
		}
	}
	if req.GitHubFitOnly != nil {
		pd.GitHubFitOnly = *req.GitHubFitOnly
	}
	if req.AllowOwn != nil {
		pd.AllowOwn = *req.AllowOwn
	}
	if req.AllowConnectors != nil {
		pd.AllowConnectors = *req.AllowConnectors
	}
	if req.GroupPlugins != nil {
		if pd.GroupPlugins, err = m.groupPluginsFor(pd, *req.GroupPlugins); err != nil {
			return model.Paddock{}, err
		}
	}
	if widens(model.Paddock{}, pd) && !req.Fresh {
		return model.Paddock{}, ErrFreshWiden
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
	if len(pd.GroupPlugins) > 0 {
		ctx, cancel := pinCtx()
		pins, err := m.sb.PinGroupPlugins(ctx, pd.OwnerGroup, pd.GroupPlugins)
		cancel()
		if err != nil {
			return model.Paddock{}, err
		}
		if err := m.sb.SetGroupPins(pd.ID, pd.GroupPlugins, pins); err != nil {
			return model.Paddock{}, err
		}
	}
	m.st.PutPaddock(pd)
	m.pushPaddock(pd)
	d := map[string]any{"name": pd.Name, "hosts": pd.NetAllow}
	if pd.HomeNet != "" {
		d["homeNet"] = pd.HomeNet
	}
	if pd.GitHubFitOnly {
		d["githubFitOnly"] = true
	}
	bringDetail(d, pd, nil)
	m.record(a, m.paddockEntry(pd, audit.Entry{Action: audit.PaddockCreate, Detail: d}))
	return pd, nil
}

// PatchPaddock renames a paddock, replaces its allowlist or changes its
// Homes' network. They apply at once: its Homes' proxies look the list up
// for every connection (and end open ones it no longer allows), and on a
// change of network its Homes' containers stop, to start again on the
// new one. What lets more out takes a fresh passkey check (req.Fresh).
//
// One change at a time (paddockMu, which moves hold as well), each made
// from the paddock as it is then and writing only what it changes: one
// made from a paddock read before another change landed would otherwise
// put back what that change took away (a rename from before the Homes
// came off the whole internet would put them back on it, with no
// passkey). With req.Was, what another device saved meanwhile stays
// (ErrPaddockChanged, with the paddock as it is).
func (m *Manager) PatchPaddock(a Actor, id string, req PaddockReq) (model.Paddock, error) {
	// The group's plugins it adds are pinned first: that takes a while.
	pins, err := m.prePinGroup(a, id, req)
	if err != nil {
		pd, _ := m.visiblePaddock(a.ID, id)
		return pd, err
	}
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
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
	if req.overwrites(pd) {
		return pd, ErrPaddockChanged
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
	if req.HomeNet != nil {
		hn, err := homeNetOf(*req.HomeNet)
		if err != nil {
			return pd, err
		}
		if hn != pd.HomeNet {
			next.HomeNet = hn
			changed = append(changed, "homeNet")
		}
	}
	if req.GitHubFitOnly != nil && *req.GitHubFitOnly != pd.GitHubFitOnly {
		next.GitHubFitOnly = *req.GitHubFitOnly
		changed = append(changed, "githubFitOnly")
	}
	if req.AllowOwn != nil && *req.AllowOwn != pd.AllowOwn {
		next.AllowOwn = *req.AllowOwn
		changed = append(changed, "allowOwn")
	}
	if req.AllowConnectors != nil && *req.AllowConnectors != pd.AllowConnectors {
		next.AllowConnectors = *req.AllowConnectors
		changed = append(changed, "allowConnectors")
	}
	if req.GroupPlugins != nil {
		list, err := m.groupPluginsFor(pd, *req.GroupPlugins)
		if err != nil {
			return pd, err
		}
		if !slices.Equal(list, pd.GroupPlugins) {
			next.GroupPlugins = list
			changed = append(changed, "groupPlugins")
		}
		for _, id := range list {
			if _, ok := pins[id]; !ok && !slices.Contains(pd.GroupPlugins, id) {
				return pd, errPinMeanwhile
			}
		}
	}
	if len(changed) == 0 {
		return pd, nil
	}
	if widens(pd, next) && !req.Fresh {
		return pd, ErrFreshWiden
	}
	if err := m.policy(a, PaddockChange{Op: "change", Paddock: next, Changed: changed, Was: pd}); err != nil {
		return pd, err
	}
	if len(pins) > 0 {
		// (Of what is chosen until the change lands too: bringChanged
		// keeps only the new choice's.)
		if err := m.sb.SetGroupPins(pd.ID, append(slices.Clone(pd.GroupPlugins), next.GroupPlugins...), pins); err != nil {
			return pd, err
		}
	}
	np, ok := m.st.UpdatePaddock(pd.ID, func(x *model.Paddock) {
		for _, f := range changed {
			switch f {
			case "name":
				x.Name = next.Name
			case "netAllow":
				x.NetAllow = next.NetAllow
			case "homeNet":
				x.HomeNet = next.HomeNet
			case "githubFitOnly":
				x.GitHubFitOnly = next.GitHubFitOnly
			case "allowOwn":
				x.AllowOwn = next.AllowOwn
			case "allowConnectors":
				x.AllowConnectors = next.AllowConnectors
			case "groupPlugins":
				x.GroupPlugins = next.GroupPlugins
			}
		}
		x.UpdatedAt = model.NowMs()
	})
	if !ok {
		return pd, ErrNotFound
	}
	if slices.Contains(changed, "homeNet") {
		m.homesNetChanged(np.ID)
	} else if slices.Contains(changed, "netAllow") && m.sb != nil {
		for _, h := range m.paddockHomes(pd.ID) {
			m.sb.Egress().Recheck(h.ID)
		}
	}
	if slices.Contains(changed, "githubFitOnly") {
		// The tokens each member's agents there get, at once.
		m.paddockGitHubChanged(np.ID)
	}
	dropped := m.bringChanged(pd, np, a.ID)
	m.pushPaddock(np)
	d := map[string]any{"changed": changed}
	if slices.Contains(changed, "netAllow") {
		d["hosts"] = np.NetAllow
	}
	if slices.Contains(changed, "homeNet") {
		d["homeNet"] = cmp.Or(np.HomeNet, "allowlist")
	}
	if slices.Contains(changed, "name") {
		d["name"] = np.Name
	}
	if slices.Contains(changed, "githubFitOnly") {
		d["githubFitOnly"] = np.GitHubFitOnly
	}
	bringDetail(d, np, changed)
	if dropped > 0 {
		d["membersOff"] = dropped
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
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	if _, ok := m.st.Paddock(pd.ID); !ok {
		return ErrNotFound
	}
	for _, p := range m.st.Projects() {
		if !p.Home && p.Paddock == pd.ID {
			return errPaddockInUse // (one moved in meanwhile)
		}
	}
	m.removePaddock(pd)
	m.record(a, m.paddockEntry(pd, audit.Entry{Action: audit.PaddockDelete, Detail: map[string]any{"name": pd.Name}}))
	return nil
}

// removePaddock deletes a paddock and its Homes. paddockMu is held (one
// held meanwhile stays: SettleLeavers).
func (m *Manager) removePaddock(pd model.Paddock) {
	// Its schedules go with its Homes (deleteProject), and those Home
	// made in its projects can't run any more: they are deleted too.
	m.deleteSchedulesWhere(func(sc model.Schedule) bool { return sc.FromHome && sc.Paddock == pd.ID })
	for _, uid := range m.paddockPeople(pd) {
		m.dropUsage(uid, UsageKey("codex", pd.ID))
	}
	m.st.DeletePaddock(pd.ID)
	var keep []string
	for _, h := range m.paddockHomes(pd.ID) {
		if h.Left != nil {
			// Held for the admins (paddock_leave.go): it stays, its
			// workspace away from what goes with the paddock, or, where
			// Collie couldn't move it, where it is.
			if h = m.keepHeld(h); !m.kept(h) {
				keep = append(keep, h.OwnerUser)
			}
			continue
		}
		m.deleteProject(h.ID)
		if dir := m.paddockHomeDir(h.OwnerUser, pd.ID); dir != "" && h.Path == dir && !slices.Contains(keep, h.OwnerUser) {
			if err := fsutil.RemoveAll(filepath.Dir(dir)); err != nil {
				log.Printf("delete paddock %s: %v", pd.ID, err)
			}
		}
	}
	// What its members set for it (their variables, its profile).
	if m.sb != nil {
		m.sb.RemovePaddock(pd.ID, keep...)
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
// paddocks (a group is deleted once it has no projects). DeleteGroup does
// both.
func (m *Manager) GroupGone(gid string) {
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	m.groupGoneLocked(gid)
}

// groupGoneLocked is GroupGone, with paddockMu held.
func (m *Manager) groupGoneLocked(gid string) {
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
	// Archived: out of the mover's list, but its Home still reads it.
	Archived bool `json:"archived,omitempty"`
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
	// Network: what its containers reach in the paddock it goes into (not
	// the default one): only an allowlist, which starts as that paddock's
	// hosts, whatever it had. Nil when that doesn't change.
	Network *MoveNetwork `json:"network,omitempty"`
	// Homes: how many people have a container home for it, which the move
	// makes anew: of each, only the agents' conversations come along
	// (sandbox/renew.go). After the move: how many it made anew.
	Homes int `json:"homes,omitempty"`
	// Mine is what changes for the mover's own agents in it, in the
	// paddock it goes into (each member chooses theirs for a paddock).
	Mine *MoveMine `json:"mine,omitempty"`
	// GroupPluginsLeft: the group's plugins turned on for its projects
	// that don't come in there: not chosen for the paddock (a group's
	// project).
	GroupPluginsLeft []string `json:"groupPluginsLeft,omitempty"`
	// OwnersLeftOut: owners its remotes had at the move that the preview
	// didn't show (a remote added since): the paddock didn't note them
	// (the move's result only).
	OwnersLeftOut []string `json:"ownersLeftOut,omitempty"`
	// Blocked says why it can't move, if it can't.
	Blocked []string `json:"blocked,omitempty"`
	// Archived and Deleted: how many conversations were archived or
	// deleted (after the move). Archived, the Home still reads them.
	Archived int `json:"archived,omitempty"`
	Deleted  int `json:"deleted,omitempty"`

	epics []string // the ids of Epics
}

// MoveMine is what a move changes for the mover's own agents in the
// project: in the paddock it goes into, those of their variables, MCP
// servers and plugins that reach its agents now and won't there.
type MoveMine struct {
	// EnvLeft: the names of their variables that don't reach in there:
	// of My environment (EnvFrom ""), or of theirs for the paddock it
	// leaves (EnvFrom). They may copy them into theirs for the paddock it
	// goes into (CopyPaddockEnv).
	EnvLeft []string `json:"envLeft,omitempty"`
	EnvFrom string   `json:"envFrom,omitempty"`
	// Left: their own MCP servers and plugins that don't come in there:
	// not turned on for it, or not allowed in it.
	Left []MoveItem `json:"left,omitempty"`
	// Connectors: claude.ai's connectors and Codex's apps reach their
	// agents there (allowed, and turned on for it).
	Connectors bool `json:"connectors,omitempty"`
}

// MoveItem is one of a user's own MCP servers ("mcp") or plugins
// ("plugin": name@marketplace).
type MoveItem struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// MoveReq is what the mover saw in the preview of a move
// (PaddockMovePreview) and chose.
type MoveReq struct {
	// Archive and Delete list the mover's Home conversations to archive
	// or delete once it moved; one in both is deleted.
	Archive, Delete []string
	// GitHubOwners are the owners of its remotes the preview showed. The
	// paddock it goes into notes only those its remotes still have:
	// one a remote got since (an agent's doing, say) isn't, until the
	// paddock's owner notes them again and sees it (NotePaddockOwners).
	GitHubOwners []string
}

// MoveNetwork is a project's network as a move changes it: from the whole
// internet (FromInternet) or an allowlist of FromHosts, to an allowlist of
// Hosts.
type MoveNetwork struct {
	FromInternet bool     `json:"fromInternet,omitempty"`
	FromHosts    []string `json:"fromHosts,omitempty"`
	Hosts        []string `json:"hosts"`
}

// paddockNet is the allowlist a project starts on in paddock pd: its
// hosts, and the host the project is cloned from (cloneURL, if any), for
// the clone runs in its container. Cloned from github.com, GitHub's API
// too, which GitHub CLI uses with the same connection.
func paddockNet(pd model.Paddock, cloneURL string) []string {
	hosts := append([]string{}, pd.NetAllow...)
	// (Not what the list lets through already, a wildcard of it say.)
	add := func(entry, host string, port int) {
		if !egress.Allowed(hosts, host, port) && !slices.Contains(hosts, entry) {
			hosts = append(hosts, entry)
		}
	}
	if h, host, port, ok := cloneHost(cloneURL); ok {
		add(h, host, port)
		if strings.EqualFold(host, "github.com") {
			add("api.github.com", "api.github.com", 443)
		}
	}
	return hosts
}

// cloneHost is the host a clone URL reaches, as an allowlist entry and as
// the host and port connected to: not a wildcard or a range.
func cloneHost(cloneURL string) (entry, host string, port int, ok bool) {
	u, err := url.Parse(strings.TrimSpace(cloneURL))
	if err != nil || u.Host == "" {
		return "", "", 0, false
	}
	entry, err = egress.Normalize(u.Host)
	if err != nil || strings.ContainsAny(entry, "*/") {
		return "", "", 0, false
	}
	port = 443
	if u.Scheme == "http" {
		port = 80
	}
	if n, err := strconv.Atoi(u.Port()); err == nil {
		port = n
	}
	return entry, strings.ToLower(u.Hostname()), port, true
}

// errCloneHostOwners: in a group's paddock, a host its list hasn't comes
// onto a new project's allowlist only by one of the group's owners.
func errCloneHostOwners(pd model.Paddock, host string) error {
	return fmt.Errorf("%w: only the group's owners can clone into %s from a host its list doesn't have (%s would go on the project's allowlist). "+
		"Ask an owner to add %s to the paddock first, or clone from a host the paddock lists", ErrForbidden, pd.Name, host, host)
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
	if pd, ok := m.st.Paddock(to); ok && to != "" && p.Isolated() {
		hosts := paddockNet(pd, "")
		if !p.Allowlisted() || !slices.Equal(p.NetAllow, hosts) {
			mv.Network = &MoveNetwork{FromInternet: !p.Allowlisted(), Hosts: hosts}
			if p.Allowlisted() {
				mv.Network.FromHosts = slices.Clone(p.NetAllow)
			}
		}
	}
	if g, ok := m.ghPaddocks(); ok {
		if to != "" {
			mv.GitHubOwners = projectOwnersNow(g, p)
		}
		mv.GitHubChoices = g.ProjectChoices(p.ID)
	}
	if m.sb != nil && p.Isolated() {
		mv.Homes = m.sb.Homes(p.ID)
		if pd, ok := m.st.Paddock(to); ok && to != "" {
			mv.Mine = m.moveMine(a.ID, from, pd)
			mv.GroupPluginsLeft = m.groupPluginsLeft(p, pd)
		}
	}
	since := p.PaddockAt
	if since == 0 {
		since = p.CreatedAt
	}
	if h, ok := m.homeOf(a.ID, from); ok {
		// Archived ones too: Home still reads them.
		for _, s := range m.st.Sessions() {
			if s.ProjectID == h.ID && s.Owner == a.ID && s.UpdatedAt >= since {
				mv.Conversations = append(mv.Conversations, MoveConversation{ID: s.ID, Title: s.Title, UpdatedAt: s.UpdatedAt, Archived: s.Archived})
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
		if sc.ProjectID == p.ID && sc.FromHome && sc.Paddock == from && !sc.Paused && !onceOver(sc) {
			mv.Schedules = append(mv.Schedules, scheduleName(sc))
		}
	}
	for _, r := range m.ownAnswerRules(a.ID) {
		if r.Project == p.ID && r.Paddock == from {
			mv.Rules++
		}
	}
	// An epic stays within one paddock: one that holds other projects, or
	// notes on the work of other projects' issues, keeps this one from
	// moving; one that holds only it moves along.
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
		case m.notesElsewhere(e, p.ID):
			mv.Blocked = append(mv.Blocked, fmt.Sprintf("the epic %q has notes from Home, or on the work of other projects: take it out of the epic first (an epic stays within one paddock, and the notes would go along)", e.Name))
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

// notesElsewhere: the epic has a note that may be about other projects
// than pid: one a Home wrote (it sees all of its paddock's projects), or
// one on the issue of another project (or on an issue that is gone, which
// may have been one).
func (m *Manager) notesElsewhere(e model.Epic, pid string) bool {
	for _, n := range e.Notes {
		if n.Via == "home" {
			return true
		}
		if n.Issue == "" {
			continue
		}
		if x, ok := m.st.Issue(n.Issue); !ok || x.ProjectID != pid {
			return true
		}
	}
	return false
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
func (m *Manager) MoveToPaddock(a Actor, pid, to string, req MoveReq) (PaddockMove, error) {
	archive, del := req.Archive, req.Delete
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
		// It starts on the paddock's allowlist (movePlan).
		if mv.Network != nil {
			x.Network, x.NetAllow = model.NetAllowlist, slices.Clone(mv.Network.Hosts)
		}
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
		// What its agents and terminals left in their homes would run in
		// the paddock it went to: each is made anew, with only the
		// agents' conversations (sandbox/renew.go). One that can't be
		// now is before anything starts in it again.
		n, err := m.sb.RenewHomes(np.ID)
		if err != nil {
			log.Printf("paddock move %s: make its container homes anew: %v", np.ID, err)
		}
		mv.Homes = n
		m.goBg(m.sb.EmptyHomeTrash) // (the old ones: not while the move waits)
		// And what's left of sign-ins and of copies for the paddock it
		// left goes (sandbox/signins.go).
		m.sb.DropSignIns(np.ID)
		// Codex starts with the sign-in for the paddock it went to: its
		// sessions' meters show that one's plan.
		for _, s := range m.st.Sessions() {
			if s.ProjectID == np.ID && s.Agent == "codex" && s.UsageKey != "" {
				key := m.usageKeyFor(np, s.Owner, s.Agent)
				m.updateSession(s.ID, func(x *model.Session) { x.UsageKey = key })
			}
		}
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
	m.noteOwners(from, nil)
	mv.OwnersLeftOut = m.noteSeenOwners(np.ID, a.ID, req.GitHubOwners)
	// Home's schedules there pause: their instructions were written in
	// the paddock it left.
	for _, sc := range m.st.Schedules() {
		if sc.ProjectID == p.ID && sc.FromHome && sc.Paddock == from && !sc.Paused && !onceOver(sc) {
			if nsc, ok := m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool {
				x.Paused, x.PausedWhy, x.NextAt, x.Waits, x.UpdatedAt = true, pausedMoved, 0, false, model.NowMs()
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
	archived := func(id string) bool {
		return slices.ContainsFunc(mv.Conversations, func(c MoveConversation) bool { return c.ID == id && c.Archived })
	}
	for _, id := range slices.Compact(slices.Sorted(slices.Values(del))) {
		if listed(id) && m.DeleteSession(a, id, false) == nil {
			mv.Deleted++
		}
	}
	for _, id := range archive {
		if !listed(id) || archived(id) || slices.Contains(del, id) {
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
		"githubChoicesDropped": mv.GitHubChoices, "homesRenewed": mv.Homes, "githubOwnersLeftOut": mv.OwnersLeftOut}}))
	if mv.Network != nil {
		m.record(a, m.projectEntry(np, audit.Entry{Action: audit.ProjectNetwork, Detail: map[string]any{"mode": model.NetAllowlist, "hosts": np.NetAllow, "paddock": to}}))
	}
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

// openHome: the project is a walled Home on the whole internet (walled
// but not homeShut): its agents' own web tools work
// (sandbox.SetWalledOpen).
func (m *Manager) openHome(projectID string) bool {
	p, ok := m.st.Project(projectID)
	return ok && m.homeWalled(p) && !m.homeShut(p)
}

// homeWalled: h is a Home walled off from the user's GitHub connections
// (but the one chosen for its paddock) and from connectors: in a paddock
// other than the default one, or in the default one when the build says
// so (DefaultHomeWall).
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

// homeShut: h is a walled Home (homeWalled) without the internet: it
// reaches only the agents' services and its allowlist, and its agents'
// own web tools, which work from their makers' servers, past the proxy,
// are off (Antigravity's can't be: it doesn't run there). All are but
// those of a paddock whose owner put its Homes on the whole internet
// (Paddock.HomeNet); one Collie can't find is shut.
func (m *Manager) homeShut(h model.Project) bool {
	if !m.homeWalled(h) {
		return false
	}
	if h.Paddock == "" {
		return true
	}
	pd, ok := m.st.Paddock(h.Paddock)
	return !ok || pd.HomeNet != model.PaddockInternet
}

// homeWall is what of the wall stands around h, to tell a change.
func (m *Manager) homeWall(h model.Project) [2]bool {
	return [2]bool{m.homeWalled(h), m.homeShut(h)}
}

// homesNetChanged applies a paddock's new Home network: its Homes'
// containers that run stop, with their agents (the next start makes them
// anew, on the network they now get).
func (m *Manager) homesNetChanged(paddock string) {
	if m.sb == nil || !m.sb.Available() {
		return
	}
	for _, r := range m.runningHomes("paddock "+paddock, func(h model.Project) bool { return h.Paddock == paddock }) {
		m.stopHomeContainer(r.home, r.uid)
	}
}

// homeRun is a user's Home container that runs.
type homeRun struct {
	home model.Project
	uid  string
}

// runningHomes lists the Home containers that run, of the Homes sel picks.
// When Podman can't say which run, it is every one of those Homes' (each
// user's Home is their own): one stopped for nothing beats one left on a
// network it no longer gets.
func (m *Manager) runningHomes(what string, sel func(model.Project) bool) []homeRun {
	var out []homeRun
	list, err := m.sb.RunningList()
	if err != nil {
		log.Printf("%s: the Homes' network changed, and Podman can't list what runs (%v): stopping each Home's container", what, err)
		for _, h := range m.st.Projects() {
			if h.Home && h.OwnerUser != "" && sel(h) {
				out = append(out, homeRun{h, h.OwnerUser})
			}
		}
		return out
	}
	for _, c := range list {
		if c.UserID == "" {
			continue
		}
		if h, ok := m.st.Project(c.ProjectID); ok && h.Home && sel(h) {
			out = append(out, homeRun{h, c.UserID})
		}
	}
	return out
}

// stopHomeContainer stops the user's Home container h and its agents, for
// a change of network. (Should Podman fail to, the container is made anew
// all the same before an agent starts in it again, its network being
// another: sandbox Ensure.)
func (m *Manager) stopHomeContainer(h model.Project, uid string) {
	m.stopAgents(h.ID, uid, whyNetwork, "")
	if err := m.sb.Stop(h.ID, uid, true); err != nil {
		log.Printf("home %s of %s: stop its container for its new network: %v", h.ID, uid, err)
	}
	m.forgetContainer(h.ID, uid)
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
	if !moved {
		for _, h := range m.st.Projects() {
			if h.Home && h.Paddock == "" {
				m.sb.Egress().Recheck(h.ID)
			}
		}
		return
	}
	for _, r := range m.runningHomes("the default paddock", func(h model.Project) bool { return h.Paddock == "" }) {
		m.stopHomeContainer(r.home, r.uid)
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
	return filepath.Join(m.st.Dir(), "users", uid, "paddocks", paddock, sandbox.PaddockHomeName)
}
