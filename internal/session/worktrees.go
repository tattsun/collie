package session

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/sandbox"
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

// wtLock holds the session's worktree. Removing it, making it again,
// delivering a message to its agent (see Runtime.deliver), opening a
// terminal in it and deleting the session take turns.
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

// dropWtLock forgets a deleted session's worktree lock.
func (m *Manager) dropWtLock(sid string) {
	m.wtMu.Lock()
	delete(m.wtLocks, sid)
	m.wtMu.Unlock()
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
	// Something only the worktree holds would be lost (Blocked says
	// what: gitutil.Block*): kept.
	WTBlocked = "blocked"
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
	Blocked     string   `json:"blocked,omitempty"`
	Detail      string   `json:"detail,omitempty"`
	Error       string   `json:"error,omitempty"`
}

// WorktreesQuery says which archived worktrees ArchivedWorktreesOf looks
// at: one session's, some sessions', one project's or all of the user's.
// Check starts an isolated project's container (the user's) to look,
// which the list doesn't otherwise do.
type WorktreesQuery struct {
	Session string
	IDs     []string
	Project string
	Check   bool
}

// ArchivedWorktrees is what ArchivedWorktreesOf found.
type ArchivedWorktrees struct {
	Worktrees []ArchivedWorktree `json:"worktrees"`
	Projects  []ProjectCheck     `json:"projects"`
}

// ArchivedWorktreesOf lists the user's archived sessions whose worktree is
// still there (those q asks for), with what each takes on disk, the files
// git ignores in it and whether it can be removed. Like FinishedSessions,
// it doesn't start an isolated project's container to look unless
// q.Check; removing checks again anyway.
func (m *Manager) ArchivedWorktreesOf(a Actor, q WorktreesQuery) (ArchivedWorktrees, error) {
	rep := ArchivedWorktrees{Worktrees: []ArchivedWorktree{}, Projects: []ProjectCheck{}}
	var list []model.Session
	ids := q.IDs
	if q.Session != "" {
		ids = []string{q.Session}
	}
	if len(ids) > maxRemoveAtOnce {
		return rep, fmt.Errorf("at most %d worktrees at once", maxRemoveAtOnce)
	}
	if len(ids) > 0 {
		for _, id := range uniqueIDs(ids) {
			s, err := m.ownSession(a.ID, id)
			if err != nil {
				if q.Session != "" {
					return rep, err
				}
				continue
			}
			if s.Archived && s.Worktree && !s.WorktreeRemoved {
				list = append(list, s)
			}
		}
	} else {
		for _, s := range m.VisibleSessions(a.ID) {
			if s.Owner == a.ID && s.Archived && s.Worktree && !s.WorktreeRemoved && (q.Project == "" || s.ProjectID == q.Project) {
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
			if p.Isolated() && !q.Check && !m.containerRunning(p, a.ID) {
				pc.NotRunning = true
			} else {
				o := gitutil.StatesOpts{Ignored: true}
				for _, s := range ss {
					o.Worktrees = append(o.Worktrees, gitutil.WorktreeRef{Path: s.Cwd, Branch: s.Branch, Base: s.Base})
				}
				st, err := m.git(p, a.ID, q.Check).WorktreeStates(p.Path, o)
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
					w.Blocked, w.Detail = g.Blocked, g.Detail
					switch {
					case g.Uncommitted > 0:
						w.State = WTDirty
					case g.Blocked != "":
						w.State = WTBlocked
					default:
						w.State = WTRemovable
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
	Uncommitted int `json:"uncommitted,omitempty"`
	Unpushed    int `json:"unpushed,omitempty"`
	// Blocked: something else only the worktree holds kept it (see
	// gitutil.Block*), with Detail.
	Blocked string `json:"blocked,omitempty"`
	Detail  string `json:"detail,omitempty"`
	Error   string `json:"error,omitempty"`
}

// maxRemoveAtOnce bounds the worktrees one RemoveWorktrees call removes.
const maxRemoveAtOnce = 200

// RemoveWorktrees removes the worktree folders of the user's archived
// sessions, keeping their branches and conversations, each unless that
// would lose something only the worktree holds (see gitutil.ParkWorktree),
// its agent is at work or a terminal is open in it.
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
		r.Uncommitted, r.Unpushed, r.Blocked, r.Detail = res.Uncommitted, res.Unpushed, res.Blocked, res.Detail
		switch {
		case err != nil:
			r.Error = err.Error()
		case res.Blocked != "":
			r.Error = blockedText(res.Blocked, res.Detail)
		default:
			r.Removed = res.Removed
		}
		out = append(out, r)
	}
	return out, nil
}

// blockedText says why a worktree was kept (block: gitutil.Block*).
func blockedText(block, detail string) string {
	switch block {
	case gitutil.BlockDetached:
		return "it isn't on its branch (detached HEAD): commits made there would be lost"
	case gitutil.BlockOtherBranch:
		return fmt.Sprintf("it is on another branch, %s, not its own", detail)
	case gitutil.BlockRebase:
		return "a rebase is in progress in it"
	case gitutil.BlockMerge:
		return "a merge is in progress in it"
	case gitutil.BlockCherryPick:
		return "a cherry-pick is in progress in it"
	case gitutil.BlockRevert:
		return "a revert is in progress in it"
	case gitutil.BlockBisect:
		return "a bisect is in progress in it"
	case gitutil.BlockSubmodules:
		return "it has submodules, whose repositories would go with it"
	case gitutil.BlockLocked:
		if detail != "" {
			return fmt.Sprintf("it is locked (git worktree lock): %s", detail)
		}
		return "it is locked (git worktree lock)"
	}
	return "git keeps something in it that only the worktree has"
}

// removable refuses removing a session's worktree, and says why.
func (m *Manager) removable(s model.Session) error {
	switch {
	case !s.Archived:
		// Sending a message brings a session back from the archive, and
		// its agent then works in the worktree.
		return errors.New("only archived sessions' worktrees are removed")
	case sessionBusy(s):
		return errors.New("its agent is at work")
	case m.TermOpenIn != nil && m.TermOpenIn(s.ID):
		// It would be left in a folder that is gone.
		return errors.New("a terminal is open in it: close it first")
	}
	return nil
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
	case !m.ownWorktree(s):
		return res, errors.New("this worktree is outside Collie's worktree folder (made by an older Collie), so Collie leaves it alone")
	}
	if err := m.removable(s); err != nil {
		return res, err
	}
	if r := m.loadedRuntime(sid); r != nil && r.driver() != nil {
		r.stop() // an idle agent works in the folder
		// A message sent meanwhile waits for the lock (and brought the
		// session back from the archive); no terminal opens without it.
		if s, err = m.ownSession(a.ID, sid); err != nil {
			return res, err
		}
		if err := m.removable(s); err != nil {
			return res, err
		}
	}
	res, err = m.git(p, s.Owner, true).ParkWorktree(p.Path, s.Cwd, gitutil.ParkOpts{Branch: s.Branch, Base: s.Base, Keep: gitutil.KeepRef(s.ID)})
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
	if t := res.Trash; t != "" && filepath.Dir(t) == filepath.Dir(s.Cwd) && strings.HasPrefix(filepath.Base(t), gitutil.TrashPrefix) {
		if p.Isolated() && m.sb != nil {
			t = m.sb.RealWorktree(p.ID, s.Owner, t) // a path in the container
		}
		m.goBg(func() { m.dropTrash(p, t) })
	}
	m.record(a, m.sessionEntry(s, audit.Entry{Action: audit.SessionWorktreeRemove, Detail: map[string]any{"branch": s.Branch, "tip": tip, "unpushed": res.Unpushed}}))
	return res, nil
}

// dropTrash deletes a worktree folder ParkWorktree moved aside (files an
// agent wrote in a container may be its own).
func (m *Manager) dropTrash(p model.Project, dir string) {
	var err error
	if p.Isolated() && m.sb != nil {
		err = m.sb.RemoveAll(dir)
	} else {
		err = os.RemoveAll(dir)
	}
	if err != nil {
		log.Printf("delete removed worktree %s: %v", dir, err)
	}
}

// leftoverWorktrees are the folders a removal or a making again left
// behind when Collie stopped midway (see gitutil.TrashPrefix, NewPrefix),
// by project. Read before anything can remove or make worktrees again.
func (m *Manager) leftoverWorktrees() map[string][]string {
	out := map[string][]string{}
	root := m.st.WorktreesDir()
	projects, _ := os.ReadDir(root)
	for _, pd := range projects {
		if !pd.IsDir() {
			continue
		}
		// In the project's worktree folder (from before), and in each
		// member's folder of worktrees in it.
		dirs := []string{filepath.Join(root, pd.Name())}
		members := filepath.Join(root, pd.Name(), sandbox.MembersDir)
		for _, u := range subdirs(members) {
			dirs = append(dirs, filepath.Join(members, u))
		}
		for _, dir := range dirs {
			ents, _ := os.ReadDir(dir)
			for _, e := range ents {
				if n := e.Name(); e.IsDir() && (strings.HasPrefix(n, gitutil.TrashPrefix) || strings.HasPrefix(n, gitutil.NewPrefix)) {
					out[pd.Name()] = append(out[pd.Name()], filepath.Join(dir, n))
				}
			}
		}
	}
	return out
}

// dropLeftoverWorktrees deletes what leftoverWorktrees found; git forgets
// a half-made worktree with the project's next prune.
func (m *Manager) dropLeftoverWorktrees(left map[string][]string) {
	for pid, dirs := range left {
		p, ok := m.st.Project(pid)
		if !ok {
			p = model.Project{ID: pid, Runtime: "container"}
		}
		for _, d := range dirs {
			m.dropTrash(p, d)
		}
		m.markPrune(pid) // a host-run project's next: pruneAtStart
	}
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
	unlock := m.wtLock(sid)
	defer unlock()
	return m.restoreWorktreeLocked(sid, a, func(text string) {
		r.sinkPut(&model.Item{ID: model.NewID(), Kind: model.KindNotice, Done: true, Text: text})
	})
}

// HoldWorktree keeps a session's worktree from being removed until done
// is called (while a terminal opens in it), or says it is removed.
func (m *Manager) HoldWorktree(sid string) (done func(), err error) {
	s, ok := m.st.Session(sid)
	if !ok || !s.Worktree {
		return func() {}, nil
	}
	unlock := m.wtLock(sid)
	if s, ok = m.st.Session(sid); ok {
		if err := worktreeThere(s); err != nil {
			unlock()
			return nil, err
		}
	}
	return unlock, nil
}

// restoreWorktreeLocked makes the session's worktree again if it was
// removed, as a, and says so with notice. Its agent starts only once this
// is done. The session's worktree lock is held.
func (m *Manager) restoreWorktreeLocked(sid string, a Actor, notice func(string)) (model.Session, error) {
	s, ok := m.st.Session(sid)
	if !ok {
		return s, errSessionGone
	}
	if !s.WorktreeRemoved && !m.worktreeFolderGone(s) {
		return s, nil
	}
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return s, ErrNotFound
	}
	if err := m.diskFull(); err != nil {
		return s, err
	}
	res, err := m.git(p, s.Owner, true).RestoreWorktree(p.Path, s.Cwd, s.Branch, s.WorktreeTip, gitutil.KeepRef(s.ID))
	if err != nil {
		if !s.WorktreeRemoved {
			return s, fmt.Errorf("its worktree folder is missing, and making it again from the branch %s failed: %w", s.Branch, err)
		}
		return s, fmt.Errorf("its worktree was removed to free disk, and making it again from the branch %s failed: %w", s.Branch, err)
	}
	m.linkWorktree(p, s.Owner, s.Cwd)
	m.lockAgain(p.ID, s.Cwd)
	was := s.WorktreeTip
	s, _ = m.updateSession(sid, func(x *model.Session) { x.WorktreeRemoved, x.WorktreeTip = false, "" })
	if res.Already {
		return s, nil // made again before Collie could note it
	}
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
	m.record(a, m.sessionEntry(s, audit.Entry{Action: audit.SessionWorktreeRestore, Detail: map[string]any{"branchMade": res.BranchMade, "tip": res.Tip}}))
	return s, nil
}

// worktreeFolderGone: the folder of a worktree Collie made isn't there.
// If the session doesn't say it was removed (Collie stopped right after
// moving it aside), it is made again like a removed one.
func (m *Manager) worktreeFolderGone(s model.Session) bool {
	if !m.ownWorktree(s) {
		return false
	}
	_, err := os.Lstat(s.Cwd)
	return errors.Is(err, fs.ErrNotExist)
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
