package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
)

// Freeing the disk an archived session's worktree takes: its owner can
// remove the worktree's folder, keeping the branch (with every commit,
// pushed or not) and the conversation, as long as nothing in it is
// uncommitted. Files git ignores (dependencies, build output, a local
// .env) go with the folder. The worktree is made again from the branch,
// at the same path, before the session's agent starts again (a message
// to it), or when its owner asks (Recreate worktree): the agent's
// conversation is kept by session id and folder, so it resumes as before.

// ErrWorktreeRemoved: what needs the worktree's files can't be had until
// it is made again.
var ErrWorktreeRemoved = errors.New("this session's worktree was removed to free disk; its branch and the conversation are kept. Sending the session a message makes the worktree again from its branch")

// wtLock holds the session's worktree for removing or making it again.
func (m *Manager) wtLock(sid string) func() {
	m.wtMu.Lock()
	if m.wtLocks == nil {
		m.wtLocks = map[string]*sync.Mutex{}
	}
	l := m.wtLocks[sid]
	if l == nil {
		l = &sync.Mutex{}
		m.wtLocks[sid] = l
	}
	m.wtMu.Unlock()
	l.Lock()
	return l.Unlock
}

// ownWorktree reports whether a session's worktree is one Collie made, in
// the project's worktree folder (older sessions may have one elsewhere).
func (m *Manager) ownWorktree(s model.Session) bool {
	if !s.Worktree || s.Cwd == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Join(m.st.WorktreesDir(), s.ProjectID), s.Cwd)
	return err == nil && rel == filepath.Base(s.Cwd) && rel != "." && rel != ".."
}

// Archived worktree states, for freeing disk.
const (
	WTRemovable  = "removable"   // nothing uncommitted
	WTDirty      = "uncommitted" // changes not committed: kept
	WTWorking    = "working"     // its agent is at work
	WTUnchecked  = "unchecked"   // its container isn't running: checked when removed
	WTUnknown    = "unknown"     // checking failed
	WTNotCollies = "elsewhere"   // a worktree from an older Collie, outside its folder
)

// ArchivedWorktree is one of the user's archived sessions with its
// worktree still there.
type ArchivedWorktree struct {
	ID    string `json:"id"`
	State string `json:"state"`
	// Size is what the folder takes on disk; Partial: some of it couldn't
	// be read, so it's more.
	Size        int64    `json:"size"`
	Partial     bool     `json:"partial,omitempty"`
	Uncommitted int      `json:"uncommitted,omitempty"`
	Commits     int      `json:"commits,omitempty"`
	Unpushed    int      `json:"unpushed,omitempty"`
	Ignored     []string `json:"ignored,omitempty"`
	MoreIgnored int      `json:"moreIgnored,omitempty"`
	Error       string   `json:"error,omitempty"`
}

// ArchivedWorktrees is what ArchivedWorktreesOf found.
type ArchivedWorktrees struct {
	Worktrees []ArchivedWorktree `json:"worktrees"`
	Projects  []ProjectCheck     `json:"projects"`
}

// ArchivedWorktreesOf lists the user's archived sessions whose worktree is
// still there (only sid, or those in projectID, if set), with what each
// takes on disk and whether it can be removed. Like FinishedSessions, it
// doesn't start an isolated project's container to look; removing checks
// again anyway.
func (m *Manager) ArchivedWorktreesOf(a Actor, sid, projectID string) (ArchivedWorktrees, error) {
	rep := ArchivedWorktrees{Worktrees: []ArchivedWorktree{}, Projects: []ProjectCheck{}}
	var list []model.Session
	if sid != "" {
		s, err := m.ownSession(a.ID, sid)
		if err != nil {
			return rep, err
		}
		if !s.Archived || !s.Worktree || s.WorktreeRemoved {
			return rep, nil
		}
		list = append(list, s)
	} else {
		for _, s := range m.VisibleSessions(a.ID) {
			if s.Owner == a.ID && s.Archived && s.Worktree && !s.WorktreeRemoved && (projectID == "" || s.ProjectID == projectID) {
				list = append(list, s)
			}
		}
	}
	byProject := map[string][]model.Session{}
	var order []string
	out := map[string]*ArchivedWorktree{}
	for _, s := range list {
		p, ok := m.st.Project(s.ProjectID)
		if !ok || p.Home {
			continue
		}
		w := &ArchivedWorktree{ID: s.ID}
		out[s.ID] = w
		switch {
		case !m.ownWorktree(s):
			w.State = WTNotCollies
			continue
		case sessionBusy(s):
			w.State = WTWorking
		}
		if _, ok := byProject[s.ProjectID]; !ok {
			order = append(order, s.ProjectID)
		}
		byProject[s.ProjectID] = append(byProject[s.ProjectID], s)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, tidyParallel)
	checks := make([]ProjectCheck, len(order))
	for i, pid := range order {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			p, _ := m.st.Project(pid)
			ss := byProject[pid]
			pc := ProjectCheck{ID: pid}
			var res []gitutil.WorktreeState
			if p.Isolated() && !m.containerRunning(p, a.ID) {
				pc.NotRunning = true
			} else {
				o := gitutil.StatesOpts{Ignored: true}
				for _, s := range ss {
					o.Worktrees = append(o.Worktrees, gitutil.WorktreeRef{Path: s.Cwd, Branch: s.Branch, Base: s.Base})
				}
				st, err := m.git(p, a.ID, false).WorktreeStates(p.Path, o)
				if err == nil && len(st.Worktrees) != len(ss) {
					err = errors.New("git reported on a different number of worktrees")
				}
				if err != nil {
					pc.Error = err.Error()
				} else {
					pc.Default, res = st.Default, st.Worktrees
				}
			}
			checks[i] = pc
			for j, s := range ss {
				size, partial := m.dirSize(s.Cwd)
				mu.Lock()
				w := out[s.ID]
				w.Size, w.Partial = size, partial
				switch {
				case w.State == WTWorking:
				case pc.NotRunning:
					w.State = WTUnchecked
				case pc.Error != "":
					w.State, w.Error = WTUnknown, pc.Error
				case res[j].Error != "":
					w.State, w.Error = WTUnknown, res[j].Error
				default:
					g := res[j]
					w.Uncommitted, w.Commits, w.Unpushed, w.Ignored, w.MoreIgnored = g.Uncommitted, max(g.Commits, 0), g.Unpushed, g.Ignored, g.MoreIgnored
					w.State = WTRemovable
					if g.Uncommitted > 0 {
						w.State = WTDirty
					}
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	for _, s := range list {
		if w := out[s.ID]; w != nil {
			rep.Worktrees = append(rep.Worktrees, *w)
		}
	}
	rep.Projects = append(rep.Projects, checks...)
	return rep, nil
}

// dirSize is what a folder takes on disk, and whether some of it couldn't
// be read (files an agent wrote in a container may be its own).
func (m *Manager) dirSize(path string) (int64, bool) {
	var sz ops.Sizer
	n := sz.Size(path)
	if len(sz.Partial) > 0 && m.sb != nil && m.sb.Available() {
		if u, err := m.sb.SizeAsContainers(path); err == nil {
			return u, false
		}
	}
	return n, len(sz.Partial) > 0
}

// RemovedWorktree is what RemoveWorktrees did with one session's.
type RemovedWorktree struct {
	ID      string `json:"id"`
	Removed bool   `json:"removed"`
	// Uncommitted: it had changes not committed, so it was kept.
	Uncommitted int    `json:"uncommitted,omitempty"`
	Unpushed    int    `json:"unpushed,omitempty"`
	Error       string `json:"error,omitempty"`
}

// maxRemoveAtOnce bounds the worktrees one RemoveWorktrees call removes.
const maxRemoveAtOnce = 200

// RemoveWorktrees removes the worktree folders of the user's archived
// sessions, keeping their branches and conversations, each unless
// something in it is uncommitted or its agent is at work.
func (m *Manager) RemoveWorktrees(a Actor, ids []string) ([]RemovedWorktree, error) {
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return nil, errors.New("no sessions given")
	}
	if len(ids) > maxRemoveAtOnce {
		return nil, fmt.Errorf("at most %d worktrees at once", maxRemoveAtOnce)
	}
	out := make([]RemovedWorktree, 0, len(ids))
	for _, id := range ids {
		r := RemovedWorktree{ID: id}
		res, err := m.removeWorktreeOf(a, id)
		if err != nil {
			r.Error = err.Error()
		} else {
			r.Removed, r.Uncommitted, r.Unpushed = res.Removed, res.Uncommitted, res.Unpushed
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *Manager) removeWorktreeOf(a Actor, sid string) (gitutil.Parked, error) {
	var res gitutil.Parked
	unlock := m.wtLock(sid)
	defer unlock()
	s, err := m.ownSession(a.ID, sid)
	if err != nil {
		return res, err
	}
	p, ok := m.st.Project(s.ProjectID)
	switch {
	case !ok || p.Home || !s.Worktree:
		return res, errors.New("this session has no worktree of its own")
	case s.WorktreeRemoved:
		res.Removed = true
		return res, nil
	case !s.Archived:
		// Sending a message brings a session back from the archive, and
		// its agent then works in the worktree.
		return res, errors.New("only archived sessions' worktrees are removed")
	case !m.ownWorktree(s):
		return res, errors.New("this worktree is outside Collie's worktree folder (made by an older Collie), so Collie leaves it alone")
	case sessionBusy(s):
		return res, errors.New("its agent is at work")
	}
	if r := m.loadedRuntime(sid); r != nil && r.driver() != nil {
		r.stop() // an idle agent works in the folder
	}
	res, err = m.git(p, s.Owner, true).ParkWorktree(p.Path, s.Cwd, s.Base)
	if err != nil || !res.Removed {
		return res, err
	}
	tip := res.Tip
	if !isCommitIDish(tip) {
		tip = "" // from the container: only ever a commit id
	}
	m.updateSession(sid, func(x *model.Session) {
		x.WorktreeRemoved, x.WorktreeTip = true, tip
	})
	m.record(a, m.sessionEntry(s, audit.Entry{Action: audit.SessionWorktreeRemove, Detail: map[string]any{"branch": s.Branch}}))
	return res, nil
}

// isCommitIDish: a full commit id, as git prints them.
func isCommitIDish(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// RestoreWorktree makes a session's removed worktree again, from its
// branch (its owner's Recreate worktree).
func (m *Manager) RestoreWorktree(a Actor, sid string) (model.Session, error) {
	s, err := m.ownSession(a.ID, sid)
	if err != nil {
		return s, err
	}
	if !m.sessionDrivable(s) {
		return s, errOwnerGone
	}
	if err := m.hostCheck(a, s); err != nil {
		return s, err
	}
	r, err := m.runtime(sid)
	if err != nil {
		return s, err
	}
	return m.restoreWorktree(sid, a, func(text string) {
		r.sinkPut(&model.Item{ID: model.NewID(), Kind: model.KindNotice, Done: true, Text: text})
	})
}

// restoreWorktree makes the session's worktree again if it was removed,
// as a, and says so with notice. Its agent starts only once this is done.
func (m *Manager) restoreWorktree(sid string, a Actor, notice func(string)) (model.Session, error) {
	unlock := m.wtLock(sid)
	defer unlock()
	s, ok := m.st.Session(sid)
	if !ok {
		return s, errSessionGone
	}
	if !s.WorktreeRemoved {
		return s, nil
	}
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return s, ErrNotFound
	}
	if err := m.diskFull(); err != nil {
		return s, err
	}
	res, err := m.git(p, s.Owner, true).RestoreWorktree(p.Path, s.Cwd, s.Branch, s.WorktreeTip)
	if err != nil {
		return s, fmt.Errorf("its worktree was removed to free disk, and making it again from the branch %s failed: %w", s.Branch, err)
	}
	was := s.WorktreeTip
	s, _ = m.updateSession(sid, func(x *model.Session) { x.WorktreeRemoved, x.WorktreeTip = false, "" })
	text := fmt.Sprintf("Made the worktree again from the branch %s (at %s).", s.Branch, short(res.Tip))
	switch {
	case res.BranchMade:
		text = fmt.Sprintf("Made the worktree again. The branch %s was gone, so it was made again at %s, the commit the worktree had.", s.Branch, short(res.Tip))
	case was != "" && res.Tip != was:
		text += fmt.Sprintf(" The branch moved while the worktree was gone: it was at %s.", short(was))
	}
	if notice != nil {
		notice(text + " Files git ignores (dependencies, build output) aren't in it.")
	}
	m.record(a, m.sessionEntry(s, audit.Entry{Action: audit.SessionWorktreeRestore, Detail: map[string]any{"branchMade": res.BranchMade}}))
	return s, nil
}

// worktreeThere refuses what needs a session's worktree while it is
// removed.
func worktreeThere(s model.Session) error {
	if s.Worktree && s.WorktreeRemoved {
		return ErrWorktreeRemoved
	}
	return nil
}

// workDirMissing: a host-run agent would otherwise start in Collie's own
// folder.
func workDirMissing(s model.Session) error {
	if _, err := os.Stat(s.Cwd); err != nil {
		return fmt.Errorf("the session's folder %s isn't there", s.Cwd)
	}
	return nil
}
