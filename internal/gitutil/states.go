package gitutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// StatesOpts asks WorktreeStates about some of a repository's session
// worktrees.
type StatesOpts struct {
	// Fetch updates the remote-tracking branches first (best effort), so
	// that a pull request merged a minute ago counts as merged. It only
	// writes refs/remotes: no local branch or checkout changes.
	Fetch bool `json:"fetch,omitempty"`
	// Ignored lists the files git ignores in each worktree (folders as
	// one entry), which removing it would delete too.
	Ignored   bool          `json:"ignored,omitempty"`
	Worktrees []WorktreeRef `json:"worktrees"`
}

// WorktreeRef is a session's worktree: its folder, its branch and the
// commit the branch was made from.
type WorktreeRef struct {
	Path   string `json:"path"`
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base,omitempty"`
}

// States is what WorktreeStates found.
type States struct {
	// Default is the default branch the worktrees were compared with
	// (origin/main, say; "main" for a repository without a remote, "" if
	// it has neither).
	Default    string          `json:"default,omitempty"`
	Fetched    bool            `json:"fetched,omitempty"`
	FetchError string          `json:"fetchError,omitempty"`
	Worktrees  []WorktreeState `json:"worktrees"`
}

// WorktreeState is one worktree's state, for tidying up: is its work all
// in the default branch, and is anything not committed.
type WorktreeState struct {
	Path string `json:"path"`
	// Exists: the folder is there. Without it, the branch alone is
	// looked at.
	Exists bool `json:"exists"`
	// Uncommitted counts files with changes not committed, untracked ones
	// included (files git ignores are not).
	Uncommitted int `json:"uncommitted,omitempty"`
	// Tip is the commit checked out in the worktree, or the branch's
	// when there is no worktree ("" if neither is there).
	Tip string `json:"tip,omitempty"`
	// Commits counts the commits since Base (-1: Base unknown).
	Commits int `json:"commits"`
	// Merged: the default branch has every commit of Tip and of the
	// branch.
	Merged bool `json:"merged,omitempty"`
	// Ahead counts the commits the default branch doesn't have.
	Ahead int `json:"ahead,omitempty"`
	// Unpushed counts the commits since Base that no remote branch has.
	Unpushed int `json:"unpushed,omitempty"`
	// Ignored (StatesOpts.Ignored) are the first of the files and folders
	// git ignores there; MoreIgnored counts the others.
	Ignored     []string `json:"ignored,omitempty"`
	MoreIgnored int      `json:"moreIgnored,omitempty"`
	Error       string   `json:"error,omitempty"`
}

// maxIgnoredListed bounds WorktreeState.Ignored.
const maxIgnoredListed = 8

// maxStates bounds the worktrees one WorktreeStates call looks at.
const maxStates = 500

// WorktreeStates reports the state of each of o.Worktrees of repo, after
// fetching if asked (env goes to the fetch: the user's credentials). Only
// reads, besides the fetch: guarded as Diff is.
func WorktreeStates(repo string, env []string, o StatesOpts) (States, error) {
	res := States{Worktrees: []WorktreeState{}}
	if !IsRepo(repo) {
		return res, ErrNoRepo
	}
	if len(o.Worktrees) > maxStates {
		o.Worktrees = o.Worktrees[:maxStates]
	}
	if o.Fetch {
		res.Fetched, res.FetchError = fetchDefault(repo, env)
	}
	c, cancel := ctx(2 * time.Minute)
	defer cancel()
	g := guard(c, repo)
	defs := g.defaultBranches(c, repo)
	if name, _ := g.upstream(c, repo); name != "" {
		res.Default = name
	} else {
		for _, b := range []string{"main", "master"} {
			if _, err := g.run(c, repo, "rev-parse", "--verify", "-q", "refs/heads/"+b); err == nil {
				res.Default = b
				break
			}
		}
	}
	count := func(dir string, args ...string) int {
		out, err := g.run(c, dir, append([]string{"rev-list", "--count"}, args...)...)
		if err != nil {
			return 0
		}
		n, _ := strconv.Atoi(strings.TrimSpace(out))
		return n
	}
	for _, w := range o.Worktrees {
		st := WorktreeState{Path: w.Path, Commits: -1}
		var tips []string
		if isWorktreeDir(w.Path) {
			st.Exists = true
			args := []string{"status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none"}
			if o.Ignored {
				args = append(args, "--ignored")
			}
			out, err := g.run(c, w.Path, args...)
			if err != nil {
				st.Error = "can't tell whether its worktree has uncommitted changes: " + err.Error()
				res.Worktrees = append(res.Worktrees, st)
				continue
			}
			for _, line := range strings.Split(out, "\n") {
				switch {
				case strings.HasPrefix(line, "!! "):
					if len(st.Ignored) < maxIgnoredListed {
						st.Ignored = append(st.Ignored, unquotePath(line[3:]))
					} else {
						st.MoreIgnored++
					}
				case strings.TrimSpace(line) != "":
					st.Uncommitted++
				}
			}
			if out, err := g.run(c, w.Path, "rev-parse", "--verify", "-q", "HEAD^{commit}"); err == nil {
				tips = append(tips, strings.TrimSpace(out))
			}
		}
		if w.Branch != "" && validRev(w.Branch) {
			if out, err := g.run(c, repo, "rev-parse", "--verify", "-q", "refs/heads/"+w.Branch+"^{commit}"); err == nil {
				if t := strings.TrimSpace(out); len(tips) == 0 || tips[0] != t {
					tips = append(tips, t)
				}
			}
		}
		if len(tips) == 0 {
			if st.Exists {
				st.Error = "its worktree has no commit checked out"
			} else {
				st.Error = "neither its worktree nor its branch is there"
			}
			res.Worktrees = append(res.Worktrees, st)
			continue
		}
		st.Tip = tips[0]
		var since []string // the commits before Base aren't the session's
		if w.Base != "" && isCommitID(w.Base) {
			if _, err := g.run(c, repo, "rev-parse", "--verify", "-q", w.Base+"^{commit}"); err == nil {
				since = []string{"^" + w.Base}
				st.Commits = 0
				for _, t := range tips {
					st.Commits = max(st.Commits, count(repo, w.Base+".."+t))
				}
			}
		}
		if len(defs) > 0 {
			st.Merged = true
			for _, t := range tips {
				in := false
				for _, d := range defs {
					if g.isAncestor(c, repo, t, d) {
						in = true
						break
					}
				}
				st.Merged = st.Merged && in
				st.Ahead = max(st.Ahead, count(repo, append([]string{t, "--not"}, defs...)...))
			}
		}
		for _, t := range tips {
			st.Unpushed = max(st.Unpushed, count(repo, append(append([]string{t}, since...), "--not", "--remotes")...))
		}
		res.Worktrees = append(res.Worktrees, st)
	}
	return res, nil
}

// unquotePath undoes git's quoting of a path with unusual characters.
func unquotePath(p string) string {
	if len(p) >= 2 && p[0] == '"' && p[len(p)-1] == '"' {
		if u, err := strconv.Unquote(p); err == nil {
			return u
		}
	}
	return p
}

// isWorktreeDir reports whether path is a folder git can work in (a
// worktree's has a .git file).
func isWorktreeDir(path string) bool {
	return path != "" && HasGitDir(path)
}

// fetchDefault fetches the remote of the default branch (and of the
// current branch's upstream), as FreshBase does: best effort, offline or
// without credentials it just says why.
func fetchDefault(repo string, env []string) (bool, string) {
	c, cancel := ctx(30 * time.Second)
	defer cancel()
	remotes := []string{}
	for _, args := range [][]string{
		{"symbolic-ref", "-q", "--short", "refs/remotes/origin/HEAD"},
		{"rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"},
	} {
		if out, err := run(c, repo, args...); err == nil {
			if remote, _, ok := strings.Cut(strings.TrimSpace(out), "/"); ok && remote != "" && validRev(remote) {
				remotes = append(remotes, remote)
			}
		}
	}
	if len(remotes) == 0 {
		// No origin/HEAD (a clone made before it was set): origin, if
		// there is one.
		if out, err := run(c, repo, "remote"); err == nil && strings.Contains("\n"+out, "\norigin\n") {
			remotes = append(remotes, "origin")
		}
	}
	if len(remotes) == 0 {
		return false, ""
	}
	fetched, why := false, ""
	seen := map[string]bool{}
	for _, r := range remotes {
		if seen[r] {
			continue
		}
		seen[r] = true
		if _, err := runEnv(c, repo, env, "fetch", "-q", r); err != nil {
			why = err.Error()
			continue
		}
		fetched = true
	}
	if fetched {
		why = ""
	}
	return fetched, why
}

// Parked is what ParkWorktree did.
type Parked struct {
	// Removed: the folder is gone (or was already). Not when it had
	// uncommitted changes (Uncommitted).
	Removed     bool `json:"removed"`
	Uncommitted int  `json:"uncommitted,omitempty"`
	// Tip is the commit that was checked out, to make the branch again
	// from if it is deleted meanwhile ("" if the folder was gone).
	Tip string `json:"tip,omitempty"`
	// Unpushed counts the commits since base that no remote branch has:
	// they stay on the branch, on this server only.
	Unpushed int `json:"unpushed,omitempty"`
}

// ParkWorktree removes a session's worktree folder to free disk, keeping
// its branch (and everything committed), unless anything in it is
// uncommitted: then nothing changes. Files git ignores go with the
// folder. base is where the session's branch began ("" if unknown), for
// counting what isn't pushed.
func ParkWorktree(repo, path, base string) (Parked, error) {
	c, cancel := ctx(2 * time.Minute)
	defer cancel()
	g := guard(c, repo)
	var res Parked
	if isWorktreeDir(path) {
		out, err := g.run(c, path, "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none")
		if err != nil {
			return res, fmt.Errorf("can't tell whether the worktree has uncommitted changes: %w", err)
		}
		for _, line := range strings.Split(out, "\n") {
			if strings.TrimSpace(line) != "" {
				res.Uncommitted++
			}
		}
		if res.Uncommitted > 0 {
			return res, nil
		}
		tip, err := g.run(c, path, "rev-parse", "--verify", "-q", "HEAD^{commit}")
		if err != nil {
			return res, fmt.Errorf("the worktree has no commit checked out: %w", err)
		}
		res.Tip = strings.TrimSpace(tip)
		args := []string{"rev-list", "--count", res.Tip, "--not", "--remotes"}
		if base != "" && isCommitID(base) {
			if _, err := g.run(c, repo, "rev-parse", "--verify", "-q", base+"^{commit}"); err == nil {
				args = []string{"rev-list", "--count", res.Tip, "^" + base, "--not", "--remotes"}
			}
		}
		if out, err := g.run(c, repo, args...); err == nil {
			res.Unpushed, _ = strconv.Atoi(strings.TrimSpace(out))
		}
		if _, err := g.run(c, repo, "worktree", "remove", "--force", path); err != nil {
			if err := os.RemoveAll(path); err != nil {
				return res, err
			}
		}
	} else if _, err := os.Lstat(path); err == nil {
		return res, fmt.Errorf("%s is not a git worktree", path)
	}
	res.Removed = true
	_, _ = g.run(c, repo, "worktree", "prune")
	return res, nil
}

// Restored is what RestoreWorktree did.
type Restored struct {
	Tip string `json:"tip"` // the commit checked out
	// BranchMade: the branch was gone, so it was made again at the tip
	// the worktree had.
	BranchMade bool `json:"branchMade,omitempty"`
	// Already: the worktree was there already.
	Already bool `json:"already,omitempty"`
}

// ErrBranchGone: a worktree can't be made again, its branch and the commit
// it was at being gone.
var ErrBranchGone = errors.New("its branch is gone, and so is the commit it was at")

// RestoreWorktree checks branch out in path again, where a session's
// worktree was removed (ParkWorktree). If the branch is gone, it is made
// again at tip, as long as that commit is still there. It never writes
// over a folder that is there.
func RestoreWorktree(repo, path, branch, tip string) (Restored, error) {
	var res Restored
	if !validRev(branch) || strings.HasPrefix(branch, "refs/") {
		return res, fmt.Errorf("%q is not a branch name", branch)
	}
	c, cancel := ctx(2 * time.Minute)
	defer cancel()
	g := guard(c, repo)
	if isWorktreeDir(path) {
		out, err := g.run(c, path, "rev-parse", "--verify", "-q", "HEAD^{commit}")
		if err != nil {
			return res, fmt.Errorf("%s is there but has no commit checked out: %w", path, err)
		}
		res.Tip, res.Already = strings.TrimSpace(out), true
		return res, nil
	}
	if ents, err := os.ReadDir(path); err == nil && len(ents) > 0 {
		return res, fmt.Errorf("%s is there already, and isn't a git worktree: move it away first", path)
	} else if err == nil {
		_ = os.Remove(path)
	}
	// Forget the removed worktree, else git says the branch is checked
	// out there still.
	_, _ = g.run(c, repo, "worktree", "prune")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return res, err
	}
	if out, err := g.run(c, repo, "rev-parse", "--verify", "-q", "refs/heads/"+branch+"^{commit}"); err == nil {
		res.Tip = strings.TrimSpace(out)
		// Hooks and filters run as for a new worktree (see AddWorktree).
		_, err := run(c, repo, "-c", "core.fsmonitor=false", "worktree", "add", "-q", path, branch)
		return res, err
	}
	if tip == "" || !isCommitID(tip) {
		return res, ErrBranchGone
	}
	if _, err := g.run(c, repo, "cat-file", "-e", tip+"^{commit}"); err != nil {
		return res, ErrBranchGone
	}
	res.Tip, res.BranchMade = tip, true
	_, err := run(c, repo, "-c", "core.fsmonitor=false", "worktree", "add", "-q", "--no-track", "-b", branch, path, tip)
	return res, err
}
