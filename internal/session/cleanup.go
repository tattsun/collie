package session

import (
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
)

// What Collie deletes by itself, so that the disk doesn't fill up with
// sessions nobody looks at again:
//
//   - the sessions of a schedule's older runs, beyond the latest
//     Settings.KeepScheduleRuns (unless someone continued them: sent a
//     message there themselves);
//   - archived sessions without activity for Settings.ArchiveDays (off
//     unless an admin turns it on).
//
// Neither ever loses work: a session whose agent is at work stays, and so
// does one whose worktree has uncommitted changes (or whose worktree can't
// be checked). Its branch is deleted with it only when the default branch
// has all of its commits; otherwise the commits stay on the branch.

// errWorktreeDirty: a clean-up keeps a session whose worktree has
// uncommitted changes.
var errWorktreeDirty = errors.New("its worktree has uncommitted changes")

// retireSession deletes a session for a clean-up (see above), unless that
// could lose work; it says why it kept it.
func (m *Manager) retireSession(sid string) error {
	// Not while its worktree is removed or made again, or a message
	// gets to its agent.
	unlock := m.wtLock(sid)
	defer unlock()
	s, ok := m.st.Session(sid)
	if !ok {
		return nil
	}
	if sessionBusy(s) {
		return errors.New("its agent is at work")
	}
	if r := m.loadedRuntime(sid); r != nil && r.driver() != nil {
		r.stop()
	}
	if s.Worktree {
		p, ok := m.st.Project(s.ProjectID)
		if ok {
			res, err := m.git(p, s.Owner, false).RetireWorktree(m.sessionRepo(p, s), s.Cwd, gitutil.RetireOpts{KeepWork: true, Branch: s.Branch, DropRef: gitutil.KeepRef(s.ID)})
			switch {
			case err != nil:
				return fmt.Errorf("its worktree couldn't be checked: %w", err)
			case res.Dirty:
				return errWorktreeDirty
			}
		}
	}
	return m.deleteSessionLocked(sid, false)
}

// loadedRuntime is the session's runtime if one exists (without making
// one).
func (m *Manager) loadedRuntime(sid string) *Runtime {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rts[sid]
}

// continued reports whether someone sent a message in a scheduled run's
// session themselves (or had Home do it): then it is theirs to keep. What
// Collie wrote on its own (autosend.go) only finishes the run.
func (m *Manager) continued(sid string) bool {
	items, _, err := m.st.LoadItems(sid)
	if err != nil {
		return true // can't tell: keep it
	}
	for _, it := range items {
		if it.Kind == model.KindUser && it.Via != "schedule" && it.Via != "collie" {
			return true
		}
	}
	return false
}

// trimScheduleRuns deletes the sessions of the schedule's runs beyond the
// latest ones the settings keep.
func (m *Manager) trimScheduleRuns(scheduleID string) {
	m.cleanMu.Lock()
	defer m.cleanMu.Unlock()
	keep := m.st.Settings().ScheduleRunsKept()
	if keep <= 0 {
		return
	}
	var runs []model.Session
	for _, s := range m.st.Sessions() {
		if s.Schedule == scheduleID {
			runs = append(runs, s)
		}
	}
	if len(runs) <= keep {
		return
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].CreatedAt > runs[j].CreatedAt })
	var deleted, kept int
	var why []string
	for _, s := range runs[keep:] {
		if m.continued(s.ID) {
			continue
		}
		if err := m.retireSession(s.ID); err != nil {
			kept++
			why = append(why, s.ID+": "+err.Error())
			continue
		}
		deleted++
	}
	if deleted > 0 || kept > 0 {
		e := ops.Event{Kind: "cleanup.schedule_runs", Attrs: map[string]any{"schedule": scheduleID, "deleted": deleted, "kept": kept},
			Text: fmt.Sprintf("Deleted the sessions of %d older runs of schedule %s (keeping the latest %d)", deleted, scheduleID, keep)}
		if kept > 0 {
			e.Text += fmt.Sprintf("; kept %d that could have lost work (%s)", kept, strings.Join(why, "; "))
		}
		ops.Emit(e)
	}
}

// expireArchived deletes archived sessions without activity for the
// settings' ArchiveDays.
func (m *Manager) expireArchived(now time.Time) {
	days := m.st.Settings().ArchiveDays
	if days <= 0 {
		return
	}
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	var deleted, kept int
	var why []string
	for _, s := range m.st.Sessions() {
		if !s.Archived || s.UpdatedAt > cutoff {
			continue
		}
		if p, ok := m.st.Project(s.ProjectID); ok && p.Home {
			continue // Home conversations are archived and deleted by their owner
		}
		if err := m.retireSession(s.ID); err != nil {
			kept++
			why = append(why, s.ID+": "+err.Error())
			continue
		}
		deleted++
	}
	if deleted > 0 || kept > 0 {
		e := ops.Event{Kind: "cleanup.archived", Attrs: map[string]any{"days": days, "deleted": deleted, "kept": kept},
			Text: fmt.Sprintf("Deleted %d sessions archived for over %d days", deleted, days)}
		if kept > 0 {
			e.Text += fmt.Sprintf("; kept %d that could have lost work (%s)", kept, strings.Join(why, "; "))
		}
		ops.Emit(e)
	}
}

// ---- git worktree prune ----

// Git keeps a record of each worktree in the repository. When Collie
// deletes a worktree's folder without git (its container wasn't there),
// git keeps listing it as "prunable" until `git worktree prune`. Host-run
// projects are pruned when Collie starts; an isolated project's
// repository only by git in its containers, so it is pruned the next time
// one of them starts.

// markPrune notes that the project's worktrees need a prune. gone are
// worktrees whose folders Collie deleted without git: git forgets them
// despite Collie's lock (gitutil.CollieLock).
func (m *Manager) markPrune(projectID string, gone ...string) {
	m.pruneMu.Lock()
	if m.needPrune == nil {
		m.needPrune = map[string][]string{}
	}
	m.needPrune[projectID] = append(m.needPrune[projectID], gone...)
	m.pruneMu.Unlock()
}

// pruneSoon prunes the project's worktrees if they need it, as uid (whose
// container for it, in an isolated project, is running).
func (m *Manager) pruneSoon(p model.Project, uid string) {
	m.pruneMu.Lock()
	gone, need := m.needPrune[p.ID]
	delete(m.needPrune, p.ID)
	m.pruneMu.Unlock()
	if !need || !p.Git {
		return
	}
	if err := m.git(p, uid, false).PruneWorktrees(p.Path, gone...); err != nil {
		log.Printf("project %s: git worktree prune: %v", p.ID, err)
	}
}

// pruneAtStart prunes host-run projects (NewManager marked every project;
// isolated ones are pruned when a container of theirs starts).
func (m *Manager) pruneAtStart() {
	for _, p := range m.st.Projects() {
		if p.Git && p.Status == "" && !p.Isolated() {
			m.pruneSoon(p, m.hostOwner)
		}
	}
}
