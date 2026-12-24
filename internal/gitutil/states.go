package gitutil

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	// one entry), which removing it would delete too, and why removing
	// it would lose something else (WorktreeState.Blocked).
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
	// Unmerged are those of Tip and the branch's commit that the default
	// branch doesn't have: a pull request GitHub merged by squashing or
	// rebasing leaves its last commit here.
	Unmerged []string `json:"unmerged,omitempty"`
	// Unpushed counts the commits since Base that no remote branch has.
	Unpushed int `json:"unpushed,omitempty"`
	// Ignored (StatesOpts.Ignored) are the first of the files and folders
	// git ignores there; MoreIgnored counts the others.
	Ignored     []string `json:"ignored,omitempty"`
	MoreIgnored int      `json:"moreIgnored,omitempty"`
	// Blocked (StatesOpts.Ignored): why ParkWorktree would keep it,
	// besides uncommitted changes (Block*; Detail says more).
	Blocked string `json:"blocked,omitempty"`
	Detail  string `json:"detail,omitempty"`
	Error   string `json:"error,omitempty"`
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
	if !IsRepo(repo) && !isBare(repo) { // a member's own repository is bare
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
			// Guarded as the worktree's git sees it: its configuration
			// can add filter drivers the repository's doesn't have
			// (includeIf gitdir, config.worktree).
			out, err := guard(c, w.Path).run(c, w.Path, args...)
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
			if o.Ignored && validBranch(w.Branch) {
				var err error
				if st.Blocked, st.Detail, err = parkBlock(c, g, w.Path, w.Branch); err != nil {
					st.Error = err.Error()
				}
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
				if !in {
					st.Unmerged = append(st.Unmerged, t)
				}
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
		if err := fetchRemote(c, repo, r, env); err != nil {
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

// ParkOpts says how ParkWorktree removes a session's worktree.
type ParkOpts struct {
	// Branch is the session's branch. The worktree must have it checked
	// out: commits made on a detached HEAD or another branch would be
	// lost with the folder.
	Branch string `json:"branch"`
	// Base is where the branch began ("" if unknown), for counting what
	// isn't pushed.
	Base string `json:"base,omitempty"`
	// Keep is a ref (refs/collie/removed/<id>) set to the commit the
	// worktree had, until it is made again: its commits stay even if the
	// branch is deleted meanwhile.
	Keep string `json:"keep,omitempty"`
}

// Why ParkWorktree keeps a worktree (Parked.Blocked), besides
// uncommitted changes.
const (
	BlockDetached    = "detached"     // HEAD isn't on a branch
	BlockOtherBranch = "other-branch" // HEAD is on another branch (Detail)
	BlockRebase      = "rebase"       // a rebase is in progress
	BlockMerge       = "merge"
	BlockCherryPick  = "cherry-pick"
	BlockRevert      = "revert"
	BlockBisect      = "bisect"
	BlockSubmodules  = "submodules" // submodules are checked out (Detail: one)
	BlockLocked      = "locked"     // `git worktree lock` (Detail: why)
)

// Parked is what ParkWorktree did.
type Parked struct {
	// Removed: the folder is gone (or was already). Not when it had
	// uncommitted changes (Uncommitted) or something else would be lost
	// with it (Blocked).
	Removed     bool   `json:"removed"`
	Uncommitted int    `json:"uncommitted,omitempty"`
	Blocked     string `json:"blocked,omitempty"`
	Detail      string `json:"detail,omitempty"`
	// Tip is the commit that was checked out, to make the branch again
	// from if it is deleted meanwhile ("" if the folder was gone).
	Tip string `json:"tip,omitempty"`
	// Unpushed counts the commits since base that no remote branch has:
	// they stay on the branch, on this server only.
	Unpushed int `json:"unpushed,omitempty"`
	// Trash is where the folder was moved to: delete it at leisure.
	Trash string `json:"trash,omitempty"`
}

// The folders ParkWorktree and RestoreWorktree move worktrees through,
// next to them (so on the same file system): .collie-trash-<name>-<rand>
// is a removed one, to delete; .collie-new-<name>-<rand> one being made
// again.
const (
	TrashPrefix = ".collie-trash-"
	NewPrefix   = ".collie-new-"
)

// KeepRef is the ref that holds a removed worktree's commit for the
// session id.
func KeepRef(id string) string { return "refs/collie/removed/" + id }

func validKeepRef(ref string) bool {
	id, ok := strings.CutPrefix(ref, "refs/collie/removed/")
	if !ok || len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validBranch(b string) bool {
	return b != "" && validRev(b) && !strings.HasPrefix(b, "refs/") && !strings.HasPrefix(b, "-")
}

func randSuffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// parkBlock tells why removing the worktree in path would lose something
// that neither branch nor its status shows: "" if nothing does.
func parkBlock(c context.Context, g guarded, path, branch string) (block, detail string, err error) {
	names := []string{"locked", "rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer", "BISECT_LOG", "modules"}
	args := []string{"rev-parse"}
	for _, n := range names {
		args = append(args, "--git-path", n)
	}
	out, err := g.run(c, path, args...)
	if err != nil {
		return "", "", fmt.Errorf("can't read the worktree's git state: %w", err)
	}
	paths := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(paths) != len(names) {
		return "", "", errors.New("can't read the worktree's git state")
	}
	at := func(name string) string {
		p := paths[slices.Index(names, name)]
		if !filepath.IsAbs(p) {
			p = filepath.Join(path, p)
		}
		return p
	}
	there := func(name string) bool {
		_, err := os.Lstat(at(name))
		return err == nil
	}
	locked := ""
	if there("locked") {
		why, _ := os.ReadFile(at("locked"))
		locked = strings.TrimSpace(string(why))
	}
	switch {
	case there("locked") && locked != CollieLock: // Collie's own lock holds nothing
		return BlockLocked, locked, nil
	case there("rebase-merge"), there("rebase-apply"):
		return BlockRebase, "", nil
	case there("MERGE_HEAD"):
		return BlockMerge, "", nil
	case there("CHERRY_PICK_HEAD"):
		return BlockCherryPick, "", nil
	case there("REVERT_HEAD"):
		return BlockRevert, "", nil
	case there("sequencer"): // a cherry-pick or revert of several commits
		return BlockCherryPick, "", nil
	case there("BISECT_LOG"):
		return BlockBisect, "", nil
	}
	head, err := g.run(c, path, "symbolic-ref", "-q", "HEAD")
	head = strings.TrimSpace(head)
	if err != nil || head == "" {
		return BlockDetached, "", nil
	}
	if head != "refs/heads/"+branch {
		return BlockOtherBranch, strings.TrimPrefix(head, "refs/heads/"), nil
	}
	// A worktree's submodules keep their repositories in its git folder,
	// which goes with it.
	if ents, err := os.ReadDir(at("modules")); err == nil && len(ents) > 0 {
		return BlockSubmodules, ents[0].Name(), nil
	}
	out, err = g.run(c, path, "submodule", "status")
	if err != nil {
		return BlockSubmodules, "", nil // e.g. a repository added without .gitmodules
	}
	for _, line := range strings.Split(out, "\n") {
		if line != "" && line[0] != '-' { // "-": not checked out
			f := strings.Fields(line[1:])
			name := ""
			if len(f) > 1 {
				name = f[1]
			}
			return BlockSubmodules, name, nil
		}
	}
	return "", "", nil
}

// ParkWorktree removes a session's worktree folder to free disk, keeping
// its branch (and everything committed), unless that would lose
// something: uncommitted changes, commits off the branch, a rebase or
// merge in progress, checked out submodules, or a lock. Then nothing
// changes. Files git ignores go with the folder.
//
// The folder is first moved aside (Parked.Trash) and git forgets it, so
// that it is either still there, whole, or gone; the caller deletes the
// moved folder.
func ParkWorktree(repo, path string, o ParkOpts) (Parked, error) {
	var res Parked
	if !validBranch(o.Branch) {
		return res, fmt.Errorf("%q is not a branch name", o.Branch)
	}
	if o.Keep != "" && !validKeepRef(o.Keep) {
		return res, fmt.Errorf("%q is not a ref Collie keeps commits with", o.Keep)
	}
	c, cancel := ctx(2 * time.Minute)
	defer cancel()
	g := guard(c, repo)
	if !isWorktreeDir(path) {
		if _, err := os.Lstat(path); err == nil {
			return res, fmt.Errorf("%s is not a git worktree", path)
		}
		// Gone already: git forgets it.
		unlockWorktree(c, g, repo, path)
		_, _ = g.run(c, repo, "worktree", "prune")
		res.Removed = true
		return res, nil
	}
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
	if res.Blocked, res.Detail, err = parkBlock(c, g, path, o.Branch); err != nil || res.Blocked != "" {
		return res, err
	}
	tip, err := g.run(c, path, "rev-parse", "--verify", "-q", "HEAD^{commit}")
	if err != nil {
		return res, fmt.Errorf("the worktree has no commit checked out: %w", err)
	}
	res.Tip = strings.TrimSpace(tip)
	args := []string{"rev-list", "--count", res.Tip, "--not", "--remotes"}
	if o.Base != "" && isCommitID(o.Base) {
		if _, err := g.run(c, repo, "rev-parse", "--verify", "-q", o.Base+"^{commit}"); err == nil {
			args = []string{"rev-list", "--count", res.Tip, "^" + o.Base, "--not", "--remotes"}
		}
	}
	if out, err := g.run(c, repo, args...); err == nil {
		res.Unpushed, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	if o.Keep != "" {
		if _, err := g.run(c, repo, "update-ref", o.Keep, res.Tip); err != nil {
			return res, fmt.Errorf("can't keep the worktree's commit: %w", err)
		}
	}
	trash := filepath.Join(filepath.Dir(path), TrashPrefix+filepath.Base(path)+"-"+randSuffix())
	unlockWorktree(c, g, repo, path)
	if err := os.Rename(path, trash); err != nil {
		lockWorktree(c, repo, path)
		if o.Keep != "" {
			_, _ = g.run(c, repo, "update-ref", "-d", o.Keep)
		}
		return res, fmt.Errorf("can't move the worktree aside: %w", err)
	}
	res.Removed, res.Trash = true, trash
	// Its folder gone, git forgets the worktree (else the branch would
	// count as checked out). Making it again prunes too.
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
// again at tip (or the commit keep holds), as long as that commit is
// still there. The worktree is made next to path and moved there once
// whole, so path never holds half a checkout. It never writes over a
// folder that is there, and takes a worktree there already only if it is
// a clean one on branch. keep is dropped once the worktree is there.
func RestoreWorktree(repo, path, branch, tip, keep string) (Restored, error) {
	var res Restored
	if !validBranch(branch) {
		return res, fmt.Errorf("%q is not a branch name", branch)
	}
	if keep != "" && !validKeepRef(keep) {
		return res, fmt.Errorf("%q is not a ref Collie keeps commits with", keep)
	}
	c, cancel := ctx(4 * time.Minute)
	defer cancel()
	g := guard(c, repo)
	dropKeep := func() {
		if keep != "" {
			_, _ = g.run(c, repo, "update-ref", "-d", keep)
		}
	}
	if isWorktreeDir(path) {
		if why := wholeWorktree(c, g, repo, path, branch); why != "" {
			return res, fmt.Errorf("%s is there already but isn't a clean worktree on %s (%s), so Collie leaves it as it is", path, branch, why)
		}
		out, err := g.run(c, path, "rev-parse", "--verify", "-q", "HEAD^{commit}")
		if err != nil {
			return res, fmt.Errorf("%s is there but has no commit checked out: %w", path, err)
		}
		res.Tip, res.Already = strings.TrimSpace(out), true
		lockWorktree(c, repo, path)
		dropKeep()
		return res, nil
	}
	if ents, err := os.ReadDir(path); err == nil && len(ents) > 0 {
		return res, fmt.Errorf("%s is there already, and isn't a git worktree: move it away first", path)
	} else if err == nil {
		_ = os.Remove(path)
	}
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return res, err
	}
	// What a restore cut off before left behind; then git forgets the
	// removed worktree (Collie's lock off: its folder is gone), else it
	// says the branch is checked out there.
	if old, _ := filepath.Glob(filepath.Join(parent, NewPrefix+filepath.Base(path)+"-*")); len(old) > 0 {
		for _, o := range old {
			dropNew(c, g, repo, o)
		}
	}
	unlockWorktree(c, g, repo, path)
	_, _ = g.run(c, repo, "worktree", "prune")
	tmp := filepath.Join(parent, NewPrefix+filepath.Base(path)+"-"+randSuffix())
	// Hooks and filters run as for a new worktree (see AddWorktree).
	add := []string{"-c", "core.fsmonitor=false", "worktree", "add", "-q"}
	if out, err := g.run(c, repo, "rev-parse", "--verify", "-q", "refs/heads/"+branch+"^{commit}"); err == nil {
		res.Tip = strings.TrimSpace(out)
		add = append(add, tmp, branch)
	} else {
		if tip == "" || !isCommitID(tip) {
			tip = ""
			if keep != "" {
				if out, err := g.run(c, repo, "rev-parse", "--verify", "-q", keep+"^{commit}"); err == nil {
					tip = strings.TrimSpace(out)
				}
			}
		}
		if tip == "" {
			return res, ErrBranchGone
		}
		if _, err := g.run(c, repo, "cat-file", "-e", tip+"^{commit}"); err != nil {
			return res, ErrBranchGone
		}
		res.Tip, res.BranchMade = tip, true
		add = append(add, "--no-track", "-b", branch, tmp, tip)
	}
	if _, err := run(c, repo, add...); err != nil {
		dropNew(c, g, repo, tmp)
		return res, err
	}
	if _, err := g.run(c, repo, "worktree", "move", tmp, path); err != nil {
		dropNew(c, g, repo, tmp)
		return res, fmt.Errorf("can't move the new worktree into place: %w", err)
	}
	lockWorktree(c, repo, path)
	dropKeep()
	return res, nil
}

// dropNew removes a worktree RestoreWorktree was making (only ever a
// fresh checkout).
func dropNew(c context.Context, g guarded, repo, tmp string) {
	if !strings.HasPrefix(filepath.Base(tmp), NewPrefix) {
		return
	}
	_, _ = g.run(c, repo, "worktree", "remove", "--force", "--force", tmp)
	_ = os.RemoveAll(tmp)
	_, _ = g.run(c, repo, "worktree", "prune")
}

// wholeWorktree tells why the worktree in path isn't one to take as made
// again: "" if it is git's worktree of repo on branch, unlocked, with
// nothing that differs from the branch.
func wholeWorktree(c context.Context, g guarded, repo, path, branch string) string {
	if block, _, err := parkBlock(c, g, path, branch); err != nil {
		return err.Error()
	} else if block != "" && block != BlockSubmodules {
		return block
	}
	out, err := g.run(c, path, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return err.Error()
	}
	if strings.TrimSpace(out) != "" {
		return "files differ from the branch"
	}
	list, err := g.run(c, repo, "worktree", "list", "--porcelain")
	if err != nil {
		return err.Error()
	}
	want, _ := filepath.EvalSymlinks(path)
	for _, line := range strings.Split(list, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			if got, _ := filepath.EvalSymlinks(p); got != "" && got == want {
				return ""
			}
		}
	}
	return "git doesn't list it as a worktree"
}
