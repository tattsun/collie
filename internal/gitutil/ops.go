package gitutil

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// Ops are the git operations Collie runs on a project's files for its
// sessions. Local runs git on this machine. Helper runs it in the
// project's container instead: an agent there can write everything in the
// repository, .git/config and .git/hooks included, and git runs what those
// name (hooks, core.fsmonitor, filters, diff drivers, ssh commands …), so
// git on the server must never touch a container's repositories.
type Ops interface {
	// CheckWorktrees says why sessions in the repository can't get a
	// worktree of their own (nil if they can).
	CheckWorktrees(repo string) error
	// NewWorktree checks out a new branch in path for a session, from
	// the freshest base (FreshBase). A repository without commits first
	// gets an empty one, authored by author. It returns the base.
	NewWorktree(repo, path, branch string, author Author) (base string, err error)
	// BranchWorktree checks out a new branch in path for a session that
	// continues another session's committed work: from the commit that
	// from (a revision of repo) names, nothing fetched. It returns that
	// commit.
	BranchWorktree(repo, path, branch, from string) (base string, err error)
	// OwnWorktree checks out a new branch in path for a session, in own,
	// the member's own repository for the project repository shared (see
	// ownrepo.go), made first if need be. It returns the base.
	OwnWorktree(shared, own, path, branch string, o OwnOpts) (base string, err error)
	// EnsureOwnRepo makes the member's own repository own, if it isn't
	// there yet.
	EnsureOwnRepo(shared, own string) error
	// FetchBranch puts branch of another member's own repository, src, at
	// ref (a FromRef) in own.
	FetchBranch(own, src, branch, ref string) error
	RemoveWorktree(repo, path string) error
	// RetireWorktree removes a worktree as Collie's clean-ups do: see
	// RetireOpts (it keeps uncommitted work if asked to, and deletes a
	// branch the default branch has).
	RetireWorktree(repo, path string, o RetireOpts) (Retired, error)
	// PruneWorktrees makes git forget worktrees whose folder is gone: of
	// those Collie locked, only the ones in gone.
	PruneWorktrees(repo string, gone ...string) error
	// LockWorktrees puts Collie's lock (CollieLock) on worktrees made
	// before Collie locked them.
	LockWorktrees(repo string, paths []string) error
	Diff(dir string, o DiffOpts) (*Changes, error)
	// WorktreeStates says, for each of some session worktrees, whether
	// the default branch has all its commits and whether anything is
	// uncommitted; see StatesOpts (it may fetch first).
	WorktreeStates(repo string, o StatesOpts) (States, error)
	// Landed lists the commits that came onto the default branch and say
	// they close issues; see LandedOpts (it may fetch first).
	Landed(repo string, o LandedOpts) (Landed, error)
	// ParkWorktree removes a session's worktree to free disk, keeping its
	// branch, unless that would lose something (see ParkWorktree).
	ParkWorktree(repo, path string, o ParkOpts) (Parked, error)
	// RestoreWorktree checks the branch out in path again (see
	// RestoreWorktree).
	RestoreWorktree(repo, path, branch, tip, keep string) (Restored, error)
}

// Author authors the empty initial commit of NewWorktree: git's own
// identity in the repository if it has one and PreferGit is set, else Name
// and Email (or what the repository's own configuration says instead, if
// the session works in it: git takes that over a user's).
type Author struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	PreferGit bool   `json:"preferGit,omitempty"`
}

var (
	ErrNoRepo    = errors.New("an isolated worktree needs a git repository")
	ErrNoCommits = errors.New("an isolated worktree starts from the latest commit, and this repository has files but no commits yet: commit them first")
)

// CheckWorktrees implements Ops.CheckWorktrees with git on this machine. A
// repository without commits (a new project, a clone of an empty
// repository) is fine while it holds no files: NewWorktree gives it an
// empty initial commit to branch off. With files, a worktree from that
// commit would leave them out.
func CheckWorktrees(repo string) error {
	if !IsRepo(repo) {
		return ErrNoRepo
	}
	if !HasCommits(repo) && HasFiles(repo) {
		return ErrNoCommits
	}
	return nil
}

// HasGitDir reports whether dir has a .git of its own, without running
// git: for repositories whose configuration can't be trusted.
func HasGitDir(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// HeadBranch reads the branch checked out in dir from its .git/HEAD,
// without running git (see HasGitDir): "HEAD" when detached, "" if dir
// has no .git directory.
func HeadBranch(dir string) string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ""
	}
	defer root.Close()
	f, err := root.OpenFile(filepath.Join(".git", "HEAD"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(f, 512))
	return branchIn(b)
}

// WorktreeBranch reads the branch checked out in repo's worktree at path,
// from what repo (a repository's folder, or a bare one) keeps of its
// worktrees, without running git or going by the worktree's own .git
// file: "HEAD" when detached, "" if it can't tell.
func WorktreeBranch(repo, path string) string {
	root, err := os.OpenRoot(repo)
	if err != nil {
		return ""
	}
	defer root.Close()
	at := filepath.Join("worktrees", filepath.Base(path), "HEAD")
	b, err := readGitFile(root, at, 512)
	if err != nil {
		b, err = readRegular(root, at, 512) // a bare repository
	}
	if err != nil {
		return ""
	}
	return branchIn(b)
}

// branchIn is the branch a HEAD file names ("HEAD" for a commit, "" for
// anything else).
func branchIn(b []byte) string {
	head := strings.TrimSpace(string(b))
	if isCommitID(head) {
		return "HEAD"
	}
	branch, ok := strings.CutPrefix(head, "ref: refs/heads/")
	if !ok || len(branch) > 255 || !utf8.ValidString(branch) || strings.ContainsAny(branch, " \t\n\r") {
		return ""
	}
	return branch
}

// readGitFile reads a regular file under dir's .git, at most limit bytes,
// without following a symlink or waiting on a FIFO.
func readGitFile(root *os.Root, name string, limit int64) ([]byte, error) {
	return readRegular(root, filepath.Join(".git", name), limit)
}

// readRegular is readGitFile for a file anywhere in root.
func readRegular(root *os.Root, name string, limit int64) ([]byte, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > limit {
		return nil, errors.New("not a file git would write")
	}
	return io.ReadAll(io.LimitReader(f, limit))
}

// branchRefRe is the branch ref HeadCommitFile follows.
var branchRefRe = regexp.MustCompile(`^refs/heads/[^\x00-\x20\x7f~^:?*\[\\]+$`)

// HeadCommitFile reads the commit checked out in dir from its .git,
// without running git (see HasGitDir): the commit id, NullCommit if the
// branch has no commits yet, "" if it can't tell (no .git directory, a
// ref store it doesn't read, something odd).
func HeadCommitFile(dir string) string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ""
	}
	defer root.Close()
	b, err := readGitFile(root, "HEAD", 512)
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(b))
	if isCommitID(head) {
		return head
	}
	ref, ok := strings.CutPrefix(head, "ref: ")
	if !ok || !branchRefRe.MatchString(ref) || strings.Contains(ref, "..") || strings.Contains(ref, "/.") {
		return ""
	}
	if _, err := root.Lstat(filepath.Join(".git", "reftable")); err == nil {
		return "" // refs in reftable files
	}
	if b, err := readGitFile(root, ref, 128); err == nil {
		if id := strings.TrimSpace(string(b)); isCommitID(id) {
			return id
		}
		return ""
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	b, err = readGitFile(root, "packed-refs", 64<<20)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return ""
	default:
		for _, l := range strings.Split(string(b), "\n") {
			if id, name, ok := strings.Cut(strings.TrimSpace(l), " "); ok && name == ref {
				if isCommitID(id) {
					return id
				}
				return ""
			}
		}
	}
	return NullCommit // an unborn branch
}

// StartCommit is what a session starting in dir records to show its
// changes from later (see DiffOpts.Base): HEAD's commit, NullCommit if
// there is none yet, "" if dir is no git repository.
func StartCommit(dir string) string {
	switch {
	case !IsRepo(dir):
		return ""
	case !HasCommits(dir):
		return NullCommit
	}
	return HeadCommit(dir)
}

// Local runs Ops with git on this machine. Env is added to the environment
// of what reaches the network (NewWorktree's fetch): the credentials of
// whoever the worktree is for.
type Local struct{ Env []string }

func (Local) CheckWorktrees(repo string) error { return CheckWorktrees(repo) }

func (l Local) NewWorktree(repo, path, branch string, author Author) (string, error) {
	if err := CheckWorktrees(repo); err != nil {
		return "", err
	}
	if !HasCommits(repo) {
		name, email := repoIdentity(repo, author.Name, author.Email)
		if author.PreferGit && HasIdentity(repo) {
			name, email = "", ""
		}
		if err := InitialCommit(repo, name, email); err != nil {
			return "", err
		}
	}
	base := FreshBase(repo, l.Env)
	return base, AddWorktree(repo, path, branch, base)
}

func (Local) BranchWorktree(repo, path, branch, from string) (string, error) {
	if !IsRepo(repo) {
		return "", ErrNoRepo
	}
	c, cancel := ctx(time.Minute)
	defer cancel()
	base, err := guard(c, repo).resolve(c, repo, from)
	if err != nil {
		return "", err
	}
	return base, AddWorktree(repo, path, branch, base)
}

func (Local) EnsureOwnRepo(shared, own string) error { return EnsureOwnRepo(shared, own) }
func (Local) RemoveWorktree(repo, path string) error { return RemoveWorktree(repo, path) }
func (Local) RetireWorktree(repo, path string, o RetireOpts) (Retired, error) {
	return RetireWorktree(repo, path, o)
}
func (Local) PruneWorktrees(repo string, gone ...string) error {
	return PruneWorktrees(repo, gone...)
}
func (Local) LockWorktrees(repo string, paths []string) error { return LockWorktrees(repo, paths) }
func (Local) Diff(dir string, o DiffOpts) (*Changes, error)   { return Diff(dir, o) }
func (l Local) WorktreeStates(repo string, o StatesOpts) (States, error) {
	return WorktreeStates(repo, l.Env, o)
}
func (l Local) Landed(repo string, o LandedOpts) (Landed, error) {
	return LandedCommits(repo, l.Env, o)
}
func (Local) ParkWorktree(repo, path string, o ParkOpts) (Parked, error) {
	return ParkWorktree(repo, path, o)
}
func (Local) RestoreWorktree(repo, path, branch, tip, keep string) (Restored, error) {
	return RestoreWorktree(repo, path, branch, tip, keep)
}
