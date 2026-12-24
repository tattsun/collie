package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
)

// Tidying up: which of a user's sessions are finished, and archiving many
// at once (from Collie, or by Home).
//
// A session is finished when its agent is idle or stopped with nothing in
// the background, it has a worktree with at least one commit, the default
// branch has every commit of its branch, and nothing in the worktree is
// uncommitted. Squash and rebase merges copy the commits instead: those
// branches count as merged when GitHub says their pull request was, with
// the commit the branch is still at (mergedByPull).

// Session states for tidying up.
const (
	StateFinished    = "finished"    // see above
	StateUnmerged    = "unmerged"    // commits the default branch doesn't have
	StateUncommitted = "uncommitted" // changes not committed in its worktree
	StateEmpty       = "empty"       // no commits on its branch
	StateFolder      = "folder"      // works in the project folder, not on a branch of its own
	StateWorking     = "working"     // its agent is at work (or has work in the background)
	StateWaiting     = "waiting"     // waits for its owner
	StateFailed      = "failed"      // its agent stopped with an error
	StateUnchecked   = "unchecked"   // its container isn't running, so it wasn't looked at
	StateUnknown     = "unknown"     // looking failed (Error says why)
)

// SessionState is where one session stands, for tidying up.
type SessionState struct {
	ID    string `json:"id"`
	State string `json:"state"`
	// Commits counts its branch's commits; Ahead those the default branch
	// doesn't have; Uncommitted the files with changes not committed.
	Commits     int    `json:"commits,omitempty"`
	Ahead       int    `json:"ahead,omitempty"`
	Uncommitted int    `json:"uncommitted,omitempty"`
	Error       string `json:"error,omitempty"`
}

// ProjectCheck is how a project's sessions were checked.
type ProjectCheck struct {
	ID string `json:"id"`
	// Default is the branch the sessions' branches were compared with.
	Default    string `json:"default,omitempty"`
	Fetched    bool   `json:"fetched,omitempty"`
	FetchError string `json:"fetchError,omitempty"`
	// NotRunning: an isolated project whose container (the user's) isn't
	// running. It isn't started just for this, so its worktrees weren't
	// looked at.
	NotRunning bool   `json:"notRunning,omitempty"`
	Error      string `json:"error,omitempty"`
}

// FinishedReport is where each of a user's sessions stands.
type FinishedReport struct {
	Sessions []SessionState `json:"sessions"`
	Projects []ProjectCheck `json:"projects"`
}

// tidyCandidates are the user's sessions a tidy-up looks at: their own,
// not archived, in projects they see, Home conversations left out; in
// one project if projectID is set.
func (m *Manager) tidyCandidates(uid, projectID string) []model.Session {
	var out []model.Session
	for _, s := range m.VisibleSessions(uid) {
		if s.Owner != uid || s.Archived || (projectID != "" && s.ProjectID != projectID) {
			continue
		}
		if p, ok := m.st.Project(s.ProjectID); !ok || p.Home {
			continue
		}
		out = append(out, s)
	}
	return out
}

// containerRunning reports whether uid's container for the project is
// running. Without Podman (tests), git "in the container" runs here.
func (m *Manager) containerRunning(p model.Project, uid string) bool {
	if m.sb == nil || !m.sb.Available() {
		return m.gitHelper != nil
	}
	_, running := m.sb.State(p.ID, uid)
	return running
}

// tidyParallel bounds the projects checked at once.
const tidyParallel = 3

// FinishedSessions says where each of the user's sessions stands (in one
// project if projectID is set): which are finished, and why the others
// aren't. It fetches each project's default branch first, except in an
// isolated project whose container isn't running: that isn't started
// for this, and its sessions with worktrees come back unchecked.
func (m *Manager) FinishedSessions(a Actor, projectID string) (FinishedReport, error) {
	rep := FinishedReport{Sessions: []SessionState{}, Projects: []ProjectCheck{}}
	if projectID != "" {
		p, err := m.visibleProject(a.ID, projectID)
		if err != nil || !m.reaches(a, p) {
			return rep, ErrNotFound
		}
	}
	byProject := map[string][]model.Session{}
	var order []string
	states := map[string]*SessionState{}
	var ids []string
	for _, s := range m.tidyCandidates(a.ID, projectID) {
		if a.walled() && !m.reachesSession(a, s) {
			continue // (a Home agent's: another paddock's)
		}
		st := &SessionState{ID: s.ID}
		states[s.ID] = st
		ids = append(ids, s.ID)
		switch {
		case s.Status == model.StatusStarting || s.Status == model.StatusRunning || len(s.Tasks) > 0:
			st.State = StateWorking
		case s.Status == model.StatusWaiting:
			st.State = StateWaiting
		case s.Status == model.StatusError:
			st.State = StateFailed
		case !s.Worktree:
			st.State = StateFolder
		default:
			if _, ok := byProject[s.ProjectID]; !ok {
				order = append(order, s.ProjectID)
			}
			byProject[s.ProjectID] = append(byProject[s.ProjectID], s)
		}
	}
	checks := make([]ProjectCheck, len(order))
	var ask []model.Session // GitHub may have merged them
	found := map[string]gitutil.WorktreeState{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, tidyParallel)
	for i, pid := range order {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			p, _ := m.st.Project(pid)
			pc, res := m.checkWorktrees(p, a.ID, byProject[pid])
			checks[i] = pc
			mu.Lock()
			defer mu.Unlock()
			for j, s := range byProject[pid] {
				st := states[s.ID]
				switch {
				case pc.NotRunning:
					st.State = StateUnchecked
				case pc.Error != "":
					st.State, st.Error = StateUnknown, pc.Error
				default:
					judge(st, res[j], s.WorktreeRemoved)
					if st.State == StateUnmerged {
						ask, found[s.ID] = append(ask, s), res[j]
					}
				}
			}
		}()
	}
	wg.Wait()
	if len(ask) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		m.refreshPulls(ctx, ask)
		cancel()
		for _, s := range ask {
			now, ok := m.st.Session(s.ID)
			w := found[s.ID]
			if i := slices.Index(order, s.ProjectID); ok && mergedByPull(now, w, checks[i].Default) {
				w.Merged, w.Ahead = true, 0
				judge(states[s.ID], w, s.WorktreeRemoved)
			}
		}
	}
	for _, id := range ids {
		rep.Sessions = append(rep.Sessions, *states[id])
	}
	rep.Projects = append(rep.Projects, checks...)
	return rep, nil
}

// checkWorktrees looks at the sessions' worktrees in the project, after a
// fetch, with git as the project runs it (see git); one answer per
// session, in order.
func (m *Manager) checkWorktrees(p model.Project, uid string, ss []model.Session) (ProjectCheck, []gitutil.WorktreeState) {
	pc := ProjectCheck{ID: p.ID}
	if p.Isolated() && !m.containerRunning(p, uid) {
		pc.NotRunning = true
		return pc, nil
	}
	o := gitutil.StatesOpts{Fetch: true}
	for _, s := range ss {
		o.Worktrees = append(o.Worktrees, gitutil.WorktreeRef{Path: s.Cwd, Branch: s.Branch, Base: s.Base})
	}
	res, err := m.worktreeStates(m.git(p, uid, false), p, ss, o)
	if err != nil {
		pc.Error = err.Error()
		return pc, nil
	}
	pc.Default, pc.Fetched, pc.FetchError = res.Default, res.Fetched, res.FetchError
	for i, s := range ss {
		if w := &res.Worktrees[i]; !w.Merged && mergedByPull(s, *w, pc.Default) {
			w.Merged, w.Ahead = true, 0
		}
	}
	return pc, res.Worktrees
}

// judge sets a worktree session's state from what git found. A worktree
// its owner removed (removed) is judged by its branch.
func judge(st *SessionState, w gitutil.WorktreeState, removed bool) {
	st.Commits, st.Ahead, st.Uncommitted = max(w.Commits, 0), w.Ahead, w.Uncommitted
	switch {
	case w.Error != "":
		st.State, st.Error = StateUnknown, w.Error
	case !w.Exists && !removed:
		st.State, st.Error = StateUnknown, "its worktree folder is missing"
	case w.Uncommitted > 0:
		st.State = StateUncommitted
	case !w.Merged:
		st.State = StateUnmerged
	case w.Commits == 0:
		st.State = StateEmpty
	case w.Commits < 0:
		// A session from before Collie recorded where its branch began:
		// merged, but whether any commits are its own can't be told.
		st.State, st.Error = StateUnknown, "merged, but where its branch began is unknown"
	default:
		st.State = StateFinished
	}
}

// ArchiveResult is what ArchiveSessions did.
type ArchiveResult struct {
	Done   []string        `json:"done"`
	Failed []ArchiveFailed `json:"failed,omitempty"`
}

type ArchiveFailed struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

// maxArchiveAtOnce bounds the sessions one ArchiveSessions call takes.
const maxArchiveAtOnce = 500

// ArchiveSessions archives (or brings back) each of the sessions, as
// archiving one does: only the user's own. Those it can't are reported
// with why; the others are done anyway.
func (m *Manager) ArchiveSessions(a Actor, ids []string, archived bool) (ArchiveResult, error) {
	ids = uniqueIDs(ids)
	res := ArchiveResult{Done: []string{}}
	if len(ids) == 0 {
		return res, errors.New("no sessions given")
	}
	if len(ids) > maxArchiveAtOnce {
		return res, fmt.Errorf("at most %d sessions at once", maxArchiveAtOnce)
	}
	for _, id := range ids {
		s, err := m.ownSession(a.ID, id)
		if err == nil && s.Archived != archived {
			_, err = m.Patch(a, id, PatchSessionReq{Archived: &archived})
		}
		if err != nil {
			res.Failed = append(res.Failed, ArchiveFailed{ID: id, Error: err.Error()})
			continue
		}
		res.Done = append(res.Done, id)
	}
	return res, nil
}

// uniqueIDs: ids trimmed, without blanks or repeats, in order.
func uniqueIDs(ids []string) []string {
	var out []string
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
