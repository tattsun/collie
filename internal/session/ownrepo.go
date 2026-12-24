package session

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// In a group project, a member's sessions get their worktrees from the
// member's own repository for the project (gitutil/ownrepo.go), in their
// folder of worktrees, which only their containers have: the sessions'
// branches and commits are not in the project's repository, which every
// member's container can read. Sessions from before keep theirs there
// (Session.OwnRepo is false).

// memberDirRe: the ids a member's folder of worktrees is named by.
var memberDirRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// fromMount is where the member's folder of worktrees that a session
// continues the work of is in the container that fetches from it.
const fromMount = "/mnt/collie-from"

// sessionRepo is the repository the session's worktree is from, as git in
// its owner's container has it.
func (m *Manager) sessionRepo(p model.Project, s model.Session) string {
	if s.OwnRepo && m.sb != nil {
		return m.sb.OwnRepo(p.ID)
	}
	return p.Path
}

// useOwnRepo says whether uid's new worktrees in the project come from
// their own repository: in a group project (with uid's container started,
// which then has only their worktrees).
func (m *Manager) useOwnRepo(p model.Project, uid string) (bool, error) {
	if !p.Isolated() || p.OwnerGroup == "" || p.Home {
		return false, nil
	}
	if m.ownWorktrees != nil {
		return m.ownWorktrees(p, uid), nil
	}
	if m.sb == nil {
		return false, nil
	}
	if err := m.ensureContainer(p, uid, nil); err != nil {
		return false, err
	}
	return m.sb.HasOwnWorktrees(p.ID, uid), nil
}

// newWorktree checks out branch in wt for a new session (sid) of a's: from
// a's own repository in a group project, else from the project's. own
// says which.
func (m *Manager) newWorktree(p model.Project, a Actor, sid, wt, branch string, req CreateSessionReq) (base string, own bool, err error) {
	own, err = m.useOwnRepo(p, a.ID)
	if err != nil {
		return "", false, err
	}
	ops := m.git(p, a.ID, true)
	if !own {
		switch {
		case req.fromOwner != "":
			return "", false, errors.New("that session's work is in its starter's own repository, which can't be continued here")
		case req.FromRev != "":
			base, err = ops.BranchWorktree(p.Path, wt, branch, req.FromRev)
		default:
			base, err = ops.NewWorktree(p.Path, wt, branch, m.initialAuthor(a, p))
		}
		return base, false, err
	}
	repo := m.sessionRepo(p, model.Session{OwnRepo: true})
	o := gitutil.OwnOpts{Author: m.initialAuthor(a, p)}
	switch {
	case req.fromOwner != "":
		// Another member's branch, in their own repository: copied into
		// a's first.
		if err := ops.EnsureOwnRepo(p.Path, repo); err != nil {
			return "", true, err
		}
		ref := gitutil.FromRef(sid)
		if err := m.fetchFromMember(p, req.fromOwner, a.ID, req.FromRev, ref); err != nil {
			return "", true, err
		}
		o.From, o.DropFrom = ref, true
	case req.FromRev != "":
		o.From, o.FromShared = req.FromRev, true
	}
	base, err = ops.OwnWorktree(p.Path, repo, wt, branch, o)
	return base, true, err
}

// fetchFromMember puts branch of owner's own repository at ref in uid's,
// in a throwaway container that has owner's folder of worktrees read-only
// (by its own path, which their agents can't swap for a link elsewhere),
// uid's own repository and the project's repository, whose objects both
// borrow.
func (m *Manager) fetchFromMember(p model.Project, owner, uid, branch, ref string) error {
	var ops gitutil.Ops
	if m.fetchHelper != nil {
		ops = m.fetchHelper(p, owner, uid)
	} else {
		if m.sb == nil || !m.sb.Available() {
			return errors.New("this project runs isolated, but podman is not installed on the server")
		}
		// Ids from Collie's own records, checked where they make paths.
		pid := p.ID
		if !memberDirRe.MatchString(pid) || !memberDirRe.MatchString(owner) || !memberDirRe.MatchString(uid) {
			return fmt.Errorf("bad ids %q, %q, %q", pid, owner, uid)
		}
		from, to := m.sb.MemberWorktrees(pid, owner), m.sb.OwnRepoOnServer(pid, uid)
		if !isDir(from) || !isDir(to) {
			return errors.New("a repository to continue the session's work from or in is missing")
		}
		mounts := []sandbox.Mount{{Src: p.Path, Dst: p.Path}, {Src: from, Dst: fromMount}, {Src: to, Dst: m.sb.OwnRepo(p.ID), Write: true}}
		ops = gitutil.Helper{Run: func(timeout time.Duration, _ bool, req []byte) ([]byte, error) {
			return m.runOnceGit(p, mounts, timeout, req)
		}}
	}
	return ops.FetchBranch(m.sessionRepo(p, model.Session{OwnRepo: true}), fromMount+"/"+sandbox.OwnRepoName, branch, ref)
}

// worktreeStates is ops.WorktreeStates on the sessions' worktrees (o's
// Worktrees, in order), each asked of the repository it is from. Default
// and the fetch are the project repository's, if any of them are from it.
func (m *Manager) worktreeStates(ops gitutil.Ops, p model.Project, ss []model.Session, o gitutil.StatesOpts) (gitutil.States, error) {
	type group struct {
		at   []int
		refs []gitutil.WorktreeRef
	}
	groups, order := map[string]*group{}, []string{}
	for i, s := range ss {
		repo := m.sessionRepo(p, s)
		g := groups[repo]
		if g == nil {
			g = &group{}
			groups[repo] = g
			order = append(order, repo)
		}
		g.at = append(g.at, i)
		g.refs = append(g.refs, o.Worktrees[i])
	}
	res := gitutil.States{Worktrees: make([]gitutil.WorktreeState, len(ss))}
	for n, repo := range order {
		g := groups[repo]
		q := o
		q.Worktrees = g.refs
		st, err := ops.WorktreeStates(repo, q)
		if err == nil && len(st.Worktrees) != len(g.refs) {
			err = errors.New("git reported on a different number of worktrees")
		}
		if err != nil {
			return gitutil.States{}, err
		}
		if n == 0 || repo == p.Path {
			res.Default, res.Fetched, res.FetchError = st.Default, st.Fetched, st.FetchError
		}
		for j, i := range g.at {
			res.Worktrees[i] = st.Worktrees[j]
		}
	}
	return res, nil
}

// isDir: path is a folder itself, not a link to one.
func isDir(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.IsDir()
}
