package session

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
)

// When someone leaves:
//
//   - Deleting them removes what only they could see: their personal
//     projects (registrations, sessions, containers; the folders stay on
//     disk), their schedules, and their private sessions elsewhere. Their
//     shared sessions in group projects stay, read-only, as the group's
//     history: nobody can send to them any more, since their agents ran on
//     the deleted person's accounts.
//   - Before that, an admin can hand their personal projects and schedules
//     to someone else (TransferUser). A project keeps its folder; the
//     sessions the old owner started there stay theirs and private (they
//     go when the old owner is deleted), unless the admin shares them with
//     the group the project moves to. Moved schedules arrive paused: they
//     would run with the new owner's agent accounts, so the new owner turns
//     them on once they have read them.

// leavingSessions splits the sessions a user started into those deleting
// the user deletes and those that stay (shared sessions in group projects).
// Sessions in the user's personal projects are not included: they go with
// the projects.
func (m *Manager) leavingSessions(uid string) (del, keep []model.Session) {
	for _, s := range m.st.Sessions() {
		if s.Owner != uid {
			continue
		}
		p, ok := m.st.Project(s.ProjectID)
		switch {
		case ok && p.OwnerUser == uid:
			continue // goes with the project
		case ok && p.OwnerGroup != "" && s.Shared:
			keep = append(keep, s)
		default:
			del = append(del, s)
		}
	}
	return del, keep
}

// personalProjects lists the user's own projects, Home included.
func (m *Manager) personalProjects(uid string) []model.Project {
	var out []model.Project
	for _, p := range m.st.Projects() {
		if p.OwnerUser == uid {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// PurgeUser removes a deleted user's personal projects, schedules and the
// sessions nobody else can see. Their shared sessions in group projects
// stay as read-only history; their agents are stopped.
func (m *Manager) PurgeUser(uid string) {
	for _, p := range m.personalProjects(uid) {
		m.deleteProject(p.ID)
	}
	m.paddockMu.Lock()
	for _, pd := range m.st.Paddocks() {
		if pd.OwnerUser == uid {
			m.removePaddock(pd)
		}
	}
	m.paddockMu.Unlock()
	del, keep := m.leavingSessions(uid)
	for _, s := range del {
		_ = m.deleteSession(s.ID, true)
	}
	for _, s := range keep {
		m.mu.Lock()
		r := m.rts[s.ID]
		m.mu.Unlock()
		if r != nil && r.driver() != nil {
			r.interrupt(whyAccess, "")
		}
	}
	m.deleteSchedulesWhere(func(sc model.Schedule) bool { return sc.Owner == uid })
	if m.sb != nil {
		m.sb.RemoveUser(uid)
	}
	m.forgetUsage(uid)
	m.forgetCaps(uid)
}

// ---- what deleting a user would do ----

// OffboardProject is one of the user's personal projects.
type OffboardProject struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Host     bool   `json:"host,omitempty"` // runs on the server itself
	Sessions int    `json:"sessions"`
}

// OffboardSchedule is one of the user's schedules.
type OffboardSchedule struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Project string `json:"project"`
	Paused  bool   `json:"paused,omitempty"`
}

// OffboardWorktree is a session worktree deleting the user would remove.
type OffboardWorktree struct {
	Project string `json:"project"`
	Branch  string `json:"branch,omitempty"`
}

// Offboarding is what deleting a user removes and keeps. It names
// projects, schedules and branches, never what was said in a session.
type Offboarding struct {
	Projects  []OffboardProject  `json:"projects"`
	Schedules []OffboardSchedule `json:"schedules"`
	// GroupShared are their shared sessions in group projects (kept,
	// read-only); GroupPrivate their private ones there and their sessions
	// in other people's projects (deleted).
	GroupShared  int `json:"groupShared"`
	GroupPrivate int `json:"groupPrivate"`
	// Worktrees of the sessions that go: Uncommitted have uncommitted
	// changes (deleted with them; their branches' commits stay), Unchecked
	// could not be looked at in time (or at all: the container is gone).
	Uncommitted []OffboardWorktree `json:"uncommitted"`
	Unchecked   []OffboardWorktree `json:"unchecked"`
	// HeldHomes are their Homes Collie holds for the admins since they
	// left a group (paddock_leave.go): deleted with them, unless an admin
	// downloads them first.
	HeldHomes int `json:"heldHomes,omitempty"`
}

// offboardCheckTime bounds how long the preview waits for git.
var offboardCheckTime = 25 * time.Second

// OffboardingPreview says what deleting the user would remove and keep.
// It looks for uncommitted work in the worktrees that would go, with git
// where it may run for them (in the user's container for an isolated
// project, which may have to start for it), giving up after a while.
func (m *Manager) OffboardingPreview(uid string) Offboarding {
	out := Offboarding{Projects: []OffboardProject{}, Schedules: []OffboardSchedule{},
		Uncommitted: []OffboardWorktree{}, Unchecked: []OffboardWorktree{}}
	projectName := func(id string) string {
		p, _ := m.st.Project(id)
		return p.Name
	}
	gone := map[string]bool{}
	var worktrees []model.Session
	for _, p := range m.personalProjects(uid) {
		if p.Home {
			if p.Left != nil {
				out.HeldHomes++
			}
			continue // Home goes too, but it is no project of theirs to list
		}
		op := OffboardProject{ID: p.ID, Name: p.Name, Host: !p.Isolated()}
		for _, s := range m.st.Sessions() {
			if s.ProjectID == p.ID {
				op.Sessions++
				if s.Worktree {
					worktrees = append(worktrees, s)
				}
			}
		}
		gone[p.ID] = true
		out.Projects = append(out.Projects, op)
	}
	del, keep := m.leavingSessions(uid)
	out.GroupShared = len(keep)
	for _, s := range del {
		out.GroupPrivate++
		if s.Worktree {
			worktrees = append(worktrees, s)
		}
	}
	for _, sc := range m.st.Schedules() {
		if sc.Owner == uid && !ranOnce(sc) {
			out.Schedules = append(out.Schedules, OffboardSchedule{ID: sc.ID, Title: sc.Title, Project: projectName(sc.ProjectID), Paused: sc.Paused})
		}
	}
	type result struct {
		wt    OffboardWorktree
		dirty bool
		err   error
	}
	results := make(chan result, len(worktrees))
	sem := make(chan struct{}, 2)
	for _, s := range worktrees {
		m.goBg(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			wt := OffboardWorktree{Project: projectName(s.ProjectID), Branch: s.Branch}
			p, ok := m.st.Project(s.ProjectID)
			if !ok {
				results <- result{wt: wt, err: ErrNotFound}
				return
			}
			if s.WorktreeRemoved {
				results <- result{wt: wt} // removed with nothing uncommitted
				return
			}
			ch, err := m.git(p, s.Owner, false).Diff(s.Cwd, gitutil.DiffOpts{})
			results <- result{wt: wt, dirty: err == nil && len(ch.Files) > 0, err: err}
		})
	}
	deadline := time.After(offboardCheckTime)
	got := 0
wait:
	for got < len(worktrees) {
		select {
		case r := <-results:
			got++
			switch {
			case r.err != nil:
				out.Unchecked = append(out.Unchecked, r.wt)
			case r.dirty:
				out.Uncommitted = append(out.Uncommitted, r.wt)
			}
		case <-deadline:
			break wait
		}
	}
	if late := len(worktrees) - got; late > 0 {
		// Not answered in time: listed by project, without knowing which.
		done := map[OffboardWorktree]int{}
		for _, w := range append(append([]OffboardWorktree(nil), out.Uncommitted...), out.Unchecked...) {
			done[w]++
		}
		for _, s := range worktrees {
			w := OffboardWorktree{Project: projectName(s.ProjectID), Branch: s.Branch}
			if done[w] > 0 {
				done[w]--
				continue
			}
			out.Unchecked = append(out.Unchecked, w)
		}
	}
	sortWT := func(l []OffboardWorktree) {
		sort.Slice(l, func(i, j int) bool {
			return l[i].Project < l[j].Project || l[i].Project == l[j].Project && l[i].Branch < l[j].Branch
		})
	}
	sortWT(out.Uncommitted)
	sortWT(out.Unchecked)
	return out
}

// ---- handing projects and schedules to someone else ----

// TransferReq says who gets a user's personal projects and schedules.
type TransferReq struct {
	// To is "user:<id>" or "group:<id>".
	To string `json:"to"`
	// ScheduleOwner (to a group) is the member who gets the schedules: a
	// schedule runs on its owner's agent accounts.
	ScheduleOwner string `json:"scheduleOwner"`
	// ShareSessions (to a group) shares the sessions the old owner started
	// in the moved projects with the group. Otherwise they stay private
	// to the old owner (and are deleted with them).
	ShareSessions bool `json:"shareSessions"`
}

// TransferSkip is something that was not moved, and why.
type TransferSkip struct {
	Kind    string `json:"kind"` // project | schedule
	Name    string `json:"name"` // the project's name, or the schedule's title ("" if untitled)
	Project string `json:"project"`
	Why     string `json:"why"`
}

// TransferResult is what TransferUser moved.
type TransferResult struct {
	Projects  []string       `json:"projects"`
	Paddocks  []string       `json:"paddocks,omitempty"`
	HomesShut []string       `json:"homesShut,omitempty"` // of Paddocks, those whose Homes went back on the allowlist
	BringOff  []string       `json:"bringOff,omitempty"`  // of Paddocks, those that let members bring their own in, and no longer do
	Schedules int            `json:"schedules"`
	Shared    int            `json:"shared"` // sessions shared with the group
	Skipped   []TransferSkip `json:"skipped"`
}

var (
	errTransferTarget   = errors.New("choose a user or a group to move them to")
	errTransferSelf     = errors.New("choose someone other than the person leaving")
	errTransferInactive = errors.New("that user is disabled or gone")
	errScheduleOwner    = errors.New("choose a member of the group to get the schedules (they run on their owner's agent accounts)")
)

// Why things are not moved.
const (
	skipHostRun     = "it runs directly on the server, and group projects always run isolated"
	skipNotVisible  = "the new owner can't see its project"
	skipTooMany     = "the new owner has too many schedules"
	movedScheduleBy = "Paused: an admin moved this schedule to you. Check it, then turn it on."
)

// parseOwner reads "user:<id>" / "group:<id>".
func parseOwner(s string) (kind, id string, err error) {
	kind, id, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok || id == "" || (kind != "user" && kind != "group") {
		return "", "", errTransferTarget
	}
	return kind, id, nil
}

// TransferUser gives a user's personal projects (not their Home) and their
// schedules to another user or to a group. Projects keep their folders
// and settings, project secrets included. The caller has checked that the
// target exists.
func (m *Manager) TransferUser(from string, req TransferReq) (TransferResult, error) {
	res := TransferResult{Projects: []string{}, Skipped: []TransferSkip{}}
	kind, to, err := parseOwner(req.To)
	if err != nil {
		return res, err
	}
	schedOwner := to
	if kind == "user" {
		switch {
		case to == from:
			return res, errTransferSelf
		case !m.userActive(to) || (m.acc != nil && m.acc.UserName(to) == ""):
			return res, errTransferInactive
		}
	} else {
		schedOwner = strings.TrimSpace(req.ScheduleOwner)
	}
	var schedules []model.Schedule
	for _, sc := range m.st.Schedules() {
		if sc.Owner == from && !ranOnce(sc) {
			schedules = append(schedules, sc)
		}
	}
	if len(schedules) > 0 && kind == "group" {
		if schedOwner == "" || schedOwner == from || m.role(to, schedOwner) == "" || !m.userActive(schedOwner) {
			return res, errScheduleOwner
		}
	}

	// paddockMu before schedMu, as everywhere (PatchProject).
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	m.schedMu.Lock()
	defer m.schedMu.Unlock()
	var moved []model.Project
	for _, p := range m.personalProjects(from) {
		if p.Home {
			continue
		}
		if kind == "group" && !p.Isolated() {
			res.Skipped = append(res.Skipped, TransferSkip{Kind: "project", Name: p.Name, Project: p.Name, Why: skipHostRun})
			continue
		}
		np, ok := m.st.UpdateProject(p.ID, func(x *model.Project) {
			x.OwnerUser, x.OwnerGroup = "", ""
			if kind == "group" {
				x.OwnerGroup = to
			} else {
				x.OwnerUser = to
			}
		})
		if !ok {
			continue
		}
		m.pushProject(np)
		moved = append(moved, np)
		res.Projects = append(res.Projects, np.Name)
		for _, s := range m.st.Sessions() {
			if s.ProjectID != np.ID {
				continue
			}
			if kind == "group" && req.ShareSessions && s.Owner == from && !s.Shared {
				m.updateSession(s.ID, func(x *model.Session) { x.Shared = true })
				res.Shared++
			} else {
				m.pushSession(s) // who sees it changed with the project
			}
		}
	}

	// Their paddocks go along, as a project is only ever in one of its
	// owner's. Their own Homes in them are left outside (deleted with
	// them); a project left behind keeps its paddock, which no Home of
	// theirs reaches any more. Their Homes there go back on the allowlist,
	// and nobody brings their own in (members' MCP servers, plugins,
	// connectors): those are for the paddock's new owner to choose, with a
	// passkey check of theirs (PatchPaddock, which paddockMu keeps out).
	for _, pd := range m.st.Paddocks() {
		if pd.OwnerUser != from {
			continue
		}
		npd, ok := m.st.UpdatePaddock(pd.ID, func(x *model.Paddock) {
			x.OwnerUser, x.OwnerGroup = "", ""
			if kind == "group" {
				x.OwnerGroup = to
			} else {
				x.OwnerUser = to
			}
			x.HomeNet = ""
			x.AllowOwn, x.AllowConnectors, x.GroupPlugins = false, false, nil
			x.UpdatedAt = model.NowMs()
		})
		if !ok {
			continue
		}
		if pd.HomeNet != "" {
			m.homesNetChanged(pd.ID)
			res.HomesShut = append(res.HomesShut, npd.Name)
		}
		if pd.AllowOwn || pd.AllowConnectors {
			m.bringChanged(pd, npd, "")
			res.BringOff = append(res.BringOff, npd.Name)
		}
		del := mustJSON(map[string]any{"t": "paddock_del", "id": pd.ID})
		m.hub.each(func(c *Client) {
			if c.UserID == from {
				c.forget("d:" + pd.ID)
				c.enqueue(del)
			}
		})
		m.pushPaddock(npd)
		res.Paddocks = append(res.Paddocks, npd.Name)
	}

	now := m.now().UnixMilli()
	count := m.liveSchedules(schedOwner)
	for _, sc := range schedules {
		p, ok := m.st.Project(sc.ProjectID)
		switch {
		case !ok || !m.ProjectVisible(schedOwner, p) || p.Home:
			res.Skipped = append(res.Skipped, TransferSkip{Kind: "schedule", Name: sc.Title, Project: p.Name, Why: skipNotVisible})
			continue
		case count >= maxSchedules:
			res.Skipped = append(res.Skipped, TransferSkip{Kind: "schedule", Name: sc.Title, Project: p.Name, Why: skipTooMany})
			continue
		}
		count++
		nsc, _ := m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool {
			x.Owner, x.Paused, x.NextAt, x.UpdatedAt = schedOwner, true, 0, now
			x.Waits, x.NotRun = false, "" // (resumed with a new time, if its own has passed)
			x.Tell = ""                   // (the old owner's Home)
			noteTell(x, false)
			if p.OwnerGroup == "" {
				x.Shared = false
			}
			return true
		})
		// Gone from the old owner's list, on the new owner's.
		b := mustJSON(map[string]any{"t": "schedule_del", "id": sc.ID})
		m.hub.each(func(c *Client) {
			if c.UserID == from {
				c.enqueue(b)
			}
		})
		m.pushSchedule(nsc)
		m.addRun(sc.ID, model.ScheduleRun{Trigger: model.RunScheduled, At: now, Status: model.RunSkipped, Error: movedScheduleBy})
		res.Schedules++
	}
	// The old owner's agents and containers in what moved stop, unless they
	// may still use it (a member of the group it went to), and Homes pick
	// up what their users now see, or no longer do.
	m.goBg(func() {
		m.EnforceAccess()
		for _, p := range moved {
			m.homeMountsChanged(p)
		}
	})
	return res, nil
}
