// Package gitutil wraps the handful of git operations collie needs.
package gitutil

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

func run(ctx context.Context, dir string, args ...string) (string, error) {
	return runEnv(ctx, dir, nil, args...)
}

// runEnv runs git with gitSwitches and gitEnv, and env added to its
// environment.
func runEnv(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	return runGit(ctx, dir, slices.Concat(gitEnv, env), "", slices.Concat(gitSwitches, args))
}

// runAsConfigured runs git as the repository and the user set it up, with
// hooks and filters: only to check out a new worktree (Git LFS needs them,
// and the session's own agent works there next anyway) and to clone on the
// server.
func runAsConfigured(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	return runGit(ctx, dir, env, "", args)
}

func runGit(ctx context.Context, dir string, env []string, input string, args []string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C"), env...)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	// What git started may outlive it, with its output still open.
	cmd.WaitDelay = 5 * time.Second
	var out bytes.Buffer
	var errb tail
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		msg := strings.TrimSpace(string(errb.last))
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), fmt.Errorf("git %s: %s", command(args), msg)
	}
	return out.String(), nil
}

// tail keeps the end of what is written to it, at least maxTail of it:
// git says last what went wrong, however much it said before.
type tail struct{ last []byte }

const maxTail = 64 << 10

func (t *tail) Write(p []byte) (int, error) {
	t.last = append(t.last, p...)
	if n := len(t.last); n > 2*maxTail {
		t.last = append(t.last[:0], t.last[n-maxTail:]...)
	}
	return len(p), nil
}

// command is the git command in args, after any -c options.
func command(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" {
			i++
			continue
		}
		return args[i]
	}
	return ""
}

func ctx(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

// Every git here but runAsConfigured's runs with these, so that it runs no
// command that a repository's configuration names.
// TestGitRunsNoConfiguredCommand holds them against the settings the
// installed git knows. What has no switch is looked up (guard), or kept
// out altogether (tree).
var (
	gitSwitches = func() []string {
		var args []string
		for _, kv := range []string{
			"core.hooksPath=/dev/null",
			"core.fsmonitor=false",
			"core.alternateRefsCommand=true", // the command that says there are none
			"diff.external=",
			"diff.submodule=short",
			"submodule.recurse=false",
			// Showing signatures runs gpg.program (or its ssh/x509 variants).
			"log.showSignature=false",
			"gc.auto=0",
			"maintenance.auto=false",
		} {
			args = append(args, "-c", kv)
		}
		// Hooks that the configuration defines (git 2.54), which
		// core.hooksPath leaves on.
		for _, event := range hookEvents {
			args = append(args, "-c", "hook."+event+".enabled=false")
		}
		return args
	}()
	gitEnv = []string{
		// A partial clone's missing objects aren't fetched.
		"GIT_NO_LAZY_FETCH=1",
		// Nor is anything else (Collie's fetch says what it needs).
		"GIT_ALLOW_PROTOCOL=none",
	}
)

// hookEvents are git's hooks (githooks(5)), but for those of git p4 and
// git send-email.
var hookEvents = []string{
	"applypatch-msg", "pre-applypatch", "post-applypatch",
	"pre-commit", "pre-merge-commit", "prepare-commit-msg", "commit-msg", "post-commit",
	"pre-rebase", "post-checkout", "post-merge", "pre-push",
	"pre-receive", "update", "proc-receive", "post-receive", "post-update", "push-to-checkout",
	"reference-transaction", "pre-auto-gc", "post-rewrite", "post-index-change", "fsmonitor-watchman",
}

// guarded is git with what the repository's configuration defines by name
// turned off too, as git has no switch for all of them: filter drivers and
// (in git 2.54, which can't turn off an event's) hooks. They go both as -c
// options and as GIT_CONFIG_KEY_n variables, which also take names with a
// "=" in them. (Callers add --no-ext-diff --no-textconv to diffs.)
type guarded struct {
	args []string
	env  []string
}

// guard is git for dir, with env added to its environment.
func guard(c context.Context, dir string, env ...string) guarded {
	g := guarded{env: env}
	// Reading the configuration runs nothing.
	out, _ := runEnv(c, dir, env, "config", "-z", "--name-only", "--get-regexp", `^(filter|hook)\.`)
	seen := map[string]bool{}
	n := 0
	for _, key := range strings.Split(out, "\x00") {
		kind, rest, _ := strings.Cut(key, ".")
		i := strings.LastIndexByte(rest, '.')
		if i < 0 {
			continue // not a driver's, or a hook's
		}
		name := kind + "." + rest[:i] // (rest[:i] may be empty)
		if seen[name] {
			continue
		}
		seen[name] = true
		off := [][2]string{{".clean", ""}, {".smudge", ""}, {".process", ""}, {".required", "false"}}
		if kind == "hook" {
			off = [][2]string{{".enabled", "false"}}
		}
		for _, kv := range off {
			if !strings.Contains(name, "=") {
				g.args = append(g.args, "-c", name+kv[0]+"="+kv[1])
			}
			g.env = append(g.env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s%s", n, name, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, kv[1]))
			n++
		}
	}
	if n > 0 {
		g.env = append(g.env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", n))
	}
	return g
}

func (g guarded) run(c context.Context, dir string, args ...string) (string, error) {
	return runEnv(c, dir, g.env, append(slices.Clone(g.args), args...)...)
}

// runInput is run with input on git's stdin.
func (g guarded) runInput(c context.Context, dir, input string, args ...string) error {
	return runInputEnv(c, dir, g.env, input, append(slices.Clone(g.args), args...)...)
}

func IsRepo(dir string) bool {
	c, cancel := ctx(5 * time.Second)
	defer cancel()
	out, err := run(c, dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

func HasCommits(dir string) bool {
	c, cancel := ctx(5 * time.Second)
	defer cancel()
	_, err := run(c, dir, "rev-parse", "--verify", "-q", "HEAD")
	return err == nil
}

// HasFiles reports whether the working tree holds anything git would track:
// files that are committed, staged or untracked (ignored ones don't count).
// It errs on the side of true.
func HasFiles(dir string) bool {
	c, cancel := ctx(30 * time.Second)
	defer cancel()
	g, done, err := tree(c, dir)
	if err != nil {
		return true
	}
	defer done()
	out, err := g.changed(c, dir, "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=dirty")
	return err != nil || strings.TrimSpace(out) != ""
}

// HasIdentity reports whether git knows who to commit as in dir.
func HasIdentity(dir string) bool {
	c, cancel := ctx(5 * time.Second)
	defer cancel()
	_, err := run(c, dir, "var", "GIT_COMMITTER_IDENT")
	return err == nil
}

// ConfigValue reads key from a git config file ("" if unset).
func ConfigValue(file, key string) string {
	c, cancel := ctx(5 * time.Second)
	defer cancel()
	out, err := run(c, filepath.Dir(file), "config", "--file", file, "--get", key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// InitialCommit gives a repository with no commits an empty root commit on
// its current branch, so there is something to branch off. The index and
// working tree are left alone. name and email author it if given (else
// git's configured identity does). Losing a race to another caller is fine.
func InitialCommit(dir, name, email string) error {
	c, cancel := ctx(30 * time.Second)
	defer cancel()
	g := guard(c, dir)
	tree, err := g.run(c, dir, "mktree") // empty stdin: the empty tree
	if err != nil {
		return err
	}
	var env []string
	if name != "" && email != "" {
		env = []string{"GIT_AUTHOR_NAME=" + name, "GIT_AUTHOR_EMAIL=" + email, "GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + email}
	}
	commit, err := runEnv(c, dir, append(slices.Clone(g.env), env...), append(slices.Clone(g.args), "commit-tree", strings.TrimSpace(tree), "-m", "Initial commit")...)
	if err != nil {
		return err
	}
	// The empty old value: only while the branch is still unborn.
	_, err = g.run(c, dir, "update-ref", "-m", "commit (initial): Initial commit", "HEAD", strings.TrimSpace(commit), "")
	if err != nil && HasCommits(dir) {
		return nil
	}
	return err
}

func Init(dir string) error {
	c, cancel := ctx(30 * time.Second)
	defer cancel()
	_, err := run(c, dir, "init", "-q")
	return err
}

// Clone clones url into dest on the server, with the server user's git
// configuration and credentials (admins only; members clone inside their
// container).
func Clone(url, dest string, env []string) error {
	c, cancel := ctx(30 * time.Minute)
	defer cancel()
	// After "--", neither can be taken for an option (--upload-pack=…).
	args := []string{"clone", "--quiet", "--", url, dest}
	_, err := runAsConfigured(c, filepath.Dir(dest), env, args...)
	return err
}

func CurrentBranch(dir string) string {
	c, cancel := ctx(5 * time.Second)
	defer cancel()
	out, err := run(c, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// FreshBase returns the commit a new worktree should start from: local HEAD,
// unless HEAD is strictly behind the current branch's upstream or, failing
// that, the remote's default branch (e.g. the project sits on an old feature
// branch with no usable upstream). In that case the newer tip is used so
// agents don't start from stale code. It fetches first, best effort: offline,
// no credentials or no remote just fall back to the refs already known.
// Unpushed or diverged local commits keep HEAD, and neither the local branch
// nor its checkout is ever modified. env is added to the fetch's
// environment (its credentials).
func FreshBase(repo string, env []string) string {
	head := HeadCommit(repo)
	c, cancel := ctx(20 * time.Second)
	defer cancel()
	var refs []string
	if up, err := run(c, repo, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); err == nil {
		refs = append(refs, strings.TrimSpace(up))
	}
	if def, err := run(c, repo, "symbolic-ref", "-q", "--short", "refs/remotes/origin/HEAD"); err == nil {
		refs = append(refs, strings.TrimSpace(def))
	}
	fetched := map[string]bool{}
	for _, ref := range refs {
		if remote, _, ok := strings.Cut(ref, "/"); ok && remote != "" && !fetched[remote] {
			fetched[remote] = true
			_ = fetchRemote(c, repo, remote, env)
		}
		tip, err := run(c, repo, "rev-parse", "--verify", "-q", ref+"^{commit}")
		if err != nil {
			continue
		}
		tip = strings.TrimSpace(tip)
		if tip == head {
			return head
		}
		// Strictly ahead of HEAD: head is an ancestor of tip.
		if _, err := run(c, repo, "merge-base", "--is-ancestor", head, tip); err == nil {
			return tip
		}
	}
	return head
}

// CollieLock is the reason Collie locks the worktrees it makes with (`git
// worktree lock`). Each member's containers for a group project see only
// that member's own worktrees, so git there takes the others' for gone,
// and `git worktree prune` (an agent's, Collie's own, or git gc's) would
// make the repository forget them. Git never prunes a locked worktree.
// Collie takes its own lock off before it removes a worktree; a lock with
// any other reason is someone else's, and stays.
const CollieLock = "collie: a session's worktree, which other members' containers don't see"

// lockWorktree puts Collie's lock on the worktree in path (which needn't
// be there in this container), unless it has a lock already.
func lockWorktree(c context.Context, repo, path string) {
	_, _ = run(c, repo, "worktree", "lock", "--reason", CollieLock, path)
}

// unlockWorktree takes Collie's lock off the worktree in path, and no
// other lock.
func unlockWorktree(c context.Context, g guarded, repo, path string) {
	out, err := g.run(c, repo, "worktree", "list", "--porcelain")
	if err != nil {
		return
	}
	want, cur := filepath.Clean(path), ""
	for _, line := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			cur = filepath.Clean(p)
		} else if cur == want && line == "locked "+CollieLock {
			_, _ = g.run(c, repo, "worktree", "unlock", path)
			return
		}
	}
}

// AddWorktree creates a new branch at base (a commit; "" means HEAD) checked
// out in path, with Collie's lock.
func AddWorktree(repo, path, branch, base string) error {
	if base == "" {
		base = "HEAD"
	}
	c, cancel := ctx(2 * time.Minute)
	defer cancel()
	_, err := runAsConfigured(c, repo, nil, "-c", "core.fsmonitor=false", "worktree", "add", "-q", "--no-track", "-b", branch, path, base)
	if err == nil {
		lockWorktree(c, repo, path)
	}
	return err
}

// LockWorktrees puts Collie's lock on the worktrees in paths that have
// none (for those made before Collie locked them). They needn't be in this
// container; ones git doesn't know are left out.
func LockWorktrees(repo string, paths []string) error {
	c, cancel := ctx(time.Minute)
	defer cancel()
	for _, p := range paths {
		if filepath.IsAbs(p) {
			lockWorktree(c, repo, p)
		}
	}
	return c.Err()
}

func RemoveWorktree(repo, path string) error {
	c, cancel := ctx(time.Minute)
	defer cancel()
	g := guard(c, repo)
	unlockWorktree(c, g, repo, path)
	_, err := g.run(c, repo, "worktree", "remove", "--force", path)
	if err != nil {
		_ = os.RemoveAll(path)
		_, _ = g.run(c, repo, "worktree", "prune")
	}
	return err
}

// PruneWorktrees makes git forget worktrees whose folder is gone (`git
// worktree prune`): of those Collie locked, only the ones in gone (whose
// folders Collie deleted).
func PruneWorktrees(repo string, gone ...string) error {
	c, cancel := ctx(time.Minute)
	defer cancel()
	g := guard(c, repo)
	for _, p := range gone {
		if filepath.IsAbs(p) && !isWorktreeDir(p) {
			unlockWorktree(c, g, repo, p)
		}
	}
	_, err := g.run(c, repo, "worktree", "prune")
	return err
}

// RetireOpts says how RetireWorktree treats a session's work.
type RetireOpts struct {
	// KeepWork leaves a worktree with uncommitted changes (untracked files
	// too) where it is.
	KeepWork bool `json:"keepWork,omitempty"`
	// Branch is the session's branch, deleted after its worktree when the
	// default branch has all its commits. Only collie/ branches are.
	Branch string `json:"branch,omitempty"`
	// DropRef is the ref that held the commit of a removed worktree
	// (KeepRef), deleted with it.
	DropRef string `json:"dropRef,omitempty"`
}

// Retired is what RetireWorktree did.
type Retired struct {
	Removed bool `json:"removed"` // the worktree is gone (or was already)
	// Dirty: it had uncommitted changes, so it was kept (KeepWork).
	Dirty bool `json:"dirty,omitempty"`
	// Unpushed: the branch has commits no remote branch has.
	Unpushed      bool `json:"unpushed,omitempty"`
	BranchDeleted bool `json:"branchDeleted,omitempty"`
}

// RetireWorktree removes a session's worktree (see RetireOpts) and has git
// forget it. The branch stays unless the default branch has all of it.
func RetireWorktree(repo, path string, o RetireOpts) (Retired, error) {
	c, cancel := ctx(2 * time.Minute)
	defer cancel()
	g := guard(c, repo)
	var res Retired
	if fi, err := os.Lstat(path); err == nil && fi.IsDir() {
		defer func() {
			if !res.Removed {
				lockWorktree(c, repo, path) // kept, with its work
			}
		}()
		if o.KeepWork {
			changed, err := treeStatus(c, path)
			if err != nil {
				return res, fmt.Errorf("can't tell whether %s has uncommitted changes: %w", path, err)
			}
			if len(changed) > 0 {
				res.Dirty = true
				return res, nil
			}
		}
		unlockWorktree(c, g, repo, path)
		if _, err := g.run(c, repo, "worktree", "remove", "--force", path); err != nil {
			if err := os.RemoveAll(path); err != nil {
				return res, err
			}
		}
	}
	res.Removed = true
	unlockWorktree(c, g, repo, path) // gone already, or removed by hand
	_, _ = g.run(c, repo, "worktree", "prune")
	if o.DropRef != "" && validKeepRef(o.DropRef) {
		_, _ = g.run(c, repo, "update-ref", "-d", o.DropRef)
	}
	if o.Branch == "" || !strings.HasPrefix(o.Branch, "collie/") || !validRev(o.Branch) {
		return res, nil
	}
	ref := "refs/heads/" + o.Branch
	out, err := g.run(c, repo, "rev-parse", "--verify", "-q", ref+"^{commit}")
	if err != nil {
		return res, nil // no such branch (any more)
	}
	tip := strings.TrimSpace(out)
	if out, err := g.run(c, repo, "rev-list", "-n1", tip, "--not", "--remotes"); err == nil && strings.TrimSpace(out) != "" {
		res.Unpushed = true
	}
	for _, def := range g.defaultBranches(c, repo) {
		if g.isAncestor(c, repo, tip, def) {
			if _, err := g.run(c, repo, "branch", "-D", "-q", o.Branch); err == nil {
				res.BranchDeleted = true
			}
			break
		}
	}
	return res, nil
}

// defaultBranches are the commits of the default branch: the remote's
// (origin/HEAD, else origin/main or origin/master) and the local branch of
// the same name, as far as they exist.
func (g guarded) defaultBranches(c context.Context, repo string) []string {
	var out []string
	name, tip := g.upstream(c, repo)
	if tip != "" {
		out = append(out, tip)
	}
	locals := []string{"main", "master"}
	if _, short, ok := strings.Cut(name, "/"); ok {
		locals = []string{short}
	}
	for _, b := range locals {
		if !validRev(b) {
			continue
		}
		if t, err := g.run(c, repo, "rev-parse", "--verify", "-q", "refs/heads/"+b+"^{commit}"); err == nil {
			out = append(out, strings.TrimSpace(t))
		}
	}
	return out
}

type FileChange struct {
	Path   string `json:"path"`
	Status string `json:"status"` // M, A, D, R, ?, ...
	Diff   string `json:"diff"`
	Binary bool   `json:"binary,omitempty"`
}

type Changes struct {
	Repo    bool         `json:"repo"`
	Branch  string       `json:"branch,omitempty"`
	Files   []FileChange `json:"files"`
	Commits []string     `json:"commits,omitempty"`
	// MoreCommits: there were more commits than Commits lists.
	MoreCommits bool `json:"moreCommits,omitempty"`
	// Unpushed counts the commits since Base (up to HEAD) that are on no
	// remote.
	Unpushed int `json:"unpushed,omitempty"`
	// Base is the commit compared with (NullCommit: none, the empty
	// tree), To the commit compared to ("": the working tree).
	Base string `json:"base,omitempty"`
	To   string `json:"to,omitempty"`
	// Since says, for a session's changes, what Base is: "branch" (where
	// its worktree branch was made) or "start" (HEAD when it started).
	Since string `json:"since,omitempty"`
	// With DiffOpts.Upstream: Upstream is the remote's default branch
	// (origin/main), and MovedFrom the Base asked for when Base was moved
	// up to where HEAD meets Upstream. InUpstream is where they meet when
	// Base was not moved because the work is on that branch itself.
	Upstream   string `json:"upstream,omitempty"`
	MovedFrom  string `json:"movedFrom,omitempty"`
	InUpstream string `json:"inUpstream,omitempty"`
}

// DiffOpts says what Diff compares.
type DiffOpts struct {
	// Base: show what changed since this commit (a commit id, or a
	// revision such as main or HEAD~3): its diff against the working tree,
	// untracked files included, and the commits from it to HEAD.
	// NullCommit means since there were no commits. "" compares with HEAD:
	// the uncommitted changes only.
	Base string `json:"base,omitempty"`
	// To compares with this commit instead of the working tree, leaving
	// uncommitted work out. Without a Base, To is compared with its
	// (first) parent: that commit's own changes.
	To string `json:"to,omitempty"`
	// Upstream leaves out what the remote's default branch (origin/HEAD,
	// else origin/main or origin/master) already has: when Base is behind
	// it, the comparison starts where HEAD meets it, as a pull request's
	// would (see Diff). Not with To.
	Upstream bool `json:"upstream,omitempty"`
}

// NullCommit stands for "no commit": a repository's state before its
// first commit (the empty tree).
const NullCommit = "0000000000000000000000000000000000000000"

// ErrUnknownCommit: a DiffOpts revision git doesn't know.
var ErrUnknownCommit = errors.New("unknown commit")

func isNull(s string) bool { return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0") == "" }

// What Diff shows of one file, of all of them, and of the commits.
const (
	maxDiff      = 256 << 10
	maxDiffTotal = 8 << 20
	maxCommits   = 500
)

// validRev reports whether s may name a revision for Diff: not an option,
// not a range, nothing git would read otherwise.
func validRev(s string) bool {
	if s == "" || len(s) > 256 || strings.HasPrefix(s, "-") || strings.Contains(s, "..") || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

// resolve turns a revision into the commit id it names.
func (g guarded) resolve(c context.Context, dir, rev string) (string, error) {
	if validRev(rev) {
		if out, err := g.run(c, dir, "rev-parse", "--verify", "-q", rev+"^{commit}"); err == nil {
			return strings.TrimSpace(out), nil
		}
	}
	return "", fmt.Errorf("%w: %q", ErrUnknownCommit, rev)
}

// upstream finds the remote's default branch: where origin/HEAD points,
// else origin/main or origin/master. It returns its short name
// (origin/main) and its tip, or "" when there is none. Nothing is
// fetched: this is the branch as the repository last saw it.
func (g guarded) upstream(c context.Context, dir string) (name, tip string) {
	var refs []string
	if out, err := g.run(c, dir, "symbolic-ref", "-q", "refs/remotes/origin/HEAD"); err == nil {
		refs = append(refs, strings.TrimSpace(out))
	}
	refs = append(refs, "refs/remotes/origin/main", "refs/remotes/origin/master")
	for _, ref := range refs {
		if !strings.HasPrefix(ref, "refs/remotes/") || !validRev(ref) {
			continue
		}
		if out, err := g.run(c, dir, "rev-parse", "--verify", "-q", ref+"^{commit}"); err == nil {
			return strings.TrimPrefix(ref, "refs/remotes/"), strings.TrimSpace(out)
		}
	}
	return "", ""
}

func (g guarded) isAncestor(c context.Context, dir, a, b string) bool {
	_, err := g.run(c, dir, "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// meetsUpstream is where head meets up, the remote's default branch, as a
// pull request from head would be compared: their merge base. When up
// has merged head already, it is the merge base from before that merge
// ("" when that can't be told, as for commits pushed onto up itself).
func (g guarded) meetsUpstream(c context.Context, dir, head, up string) string {
	out, err := g.run(c, dir, "merge-base", head, up)
	if err != nil {
		return ""
	}
	if mb := strings.TrimSpace(out); mb != head {
		return mb
	}
	// The oldest commit on up's first-parent line that has head in it.
	line, err := g.run(c, dir, "rev-list", "--first-parent", head+".."+up)
	if err != nil {
		return ""
	}
	desc, err := g.run(c, dir, "rev-list", "--ancestry-path", head+".."+up)
	if err != nil {
		return ""
	}
	after := map[string]bool{}
	for _, id := range strings.Fields(desc) {
		after[id] = true
	}
	ids := strings.Fields(line)
	merge := ""
	for i := len(ids) - 1; i >= 0 && merge == ""; i-- {
		if after[ids[i]] {
			merge = ids[i]
		}
	}
	if merge == "" {
		return ""
	}
	p, err := g.run(c, dir, "rev-parse", "--verify", "-q", merge+"^1")
	if p = strings.TrimSpace(p); err != nil || p == head {
		return "" // head is on up's own line: pushed there, not merged
	}
	out, err = g.run(c, dir, "merge-base", head, p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// sinceUpstream moves res.Base up to where HEAD meets the remote's default
// branch, when that is past res.Base and res.Base is on that branch: the
// commits between are the branch's, not the session's (a worktree made
// from an old checkout, upstream merged in). It returns the new base, or
// "". On the default branch itself, where those commits may be the
// session's own pushes, it only notes where they meet (res.InUpstream).
func (g guarded) sinceUpstream(c context.Context, dir string, res *Changes) string {
	name, up := g.upstream(c, dir)
	if up == "" {
		return ""
	}
	base, head := res.Base, ""
	if out, err := g.run(c, dir, "rev-parse", "--verify", "-q", "HEAD^{commit}"); err == nil {
		head = strings.TrimSpace(out)
	}
	if head == "" || (!isNull(base) && !g.isAncestor(c, dir, base, up)) {
		return ""
	}
	mb := g.meetsUpstream(c, dir, head, up)
	if mb == "" || mb == base || (!isNull(base) && !g.isAncestor(c, dir, base, mb)) {
		return ""
	}
	res.Upstream = name
	// The default branch checked out (main for origin/main). Which branch
	// another one tracks says nothing: a session's branch made from
	// origin/main tracks it, and is pushed elsewhere.
	if _, short, _ := strings.Cut(name, "/"); res.Branch == short {
		res.InUpstream = mb
		return ""
	}
	res.MovedFrom, res.Base = base, mb
	return mb
}

// emptyTree is the id of the empty tree in the repository's hash.
func (g guarded) emptyTree(c context.Context, dir string) (string, error) {
	out, err := g.run(c, dir, "hash-object", "-t", "tree", "--no-filters", os.DevNull)
	return strings.TrimSpace(out), err
}

// Diff returns what changed in dir as o says: by default the working-tree
// changes against HEAD, untracked files included; with a Base, also what
// was committed since, and those commits.
func Diff(dir string, o DiffOpts) (*Changes, error) {
	res := &Changes{Files: []FileChange{}}
	if !IsRepo(dir) {
		return res, nil
	}
	res.Repo = true
	res.Branch = CurrentBranch(dir)
	c, cancel := ctx(30 * time.Second)
	defer cancel()

	g := guard(c, dir)
	hasHead := HasCommits(dir)
	// from is what is compared with (a commit, the empty tree, or "" for
	// HEAD), to what with ("" for the working tree); the commits listed
	// are those after logFrom ("" for all) up to to (or HEAD).
	var from, to, logFrom string
	if o.To != "" {
		t, err := g.resolve(c, dir, o.To)
		if err != nil {
			return nil, err
		}
		to, res.To = t, t
	}
	switch {
	case isNull(o.Base):
		res.Base = NullCommit
		if hasHead || to != "" {
			var err error
			if from, err = g.emptyTree(c, dir); err != nil {
				return nil, err
			}
		}
	case o.Base != "":
		b, err := g.resolve(c, dir, o.Base)
		if err != nil {
			return nil, err
		}
		from, logFrom, res.Base = b, b, b
	case to != "":
		// The commit's own changes; a first commit's are all it has.
		if p, err := g.run(c, dir, "rev-parse", "--verify", "-q", to+"^1"); err == nil {
			from = strings.TrimSpace(p)
			logFrom, res.Base = from, from
		} else {
			res.Base = NullCommit
			if from, err = g.emptyTree(c, dir); err != nil {
				return nil, err
			}
		}
	}

	if o.Upstream && to == "" && hasHead && res.Base != "" {
		if mb := g.sinceUpstream(c, dir, res); mb != "" {
			from, logFrom = mb, mb
		}
	}

	// What looks at files has settings of its own.
	files, done, err := tree(c, dir)
	if err != nil {
		return nil, err
	}
	defer done()
	var status string
	if to != "" {
		out, err := files.changed(c, dir, "diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", from, to)
		if err != nil {
			return nil, err
		}
		status = mergeCommitted("", out)
	} else {
		out, err := files.changed(c, dir, "status", "--porcelain=v1", "-z", "-uall", "--ignore-submodules=dirty")
		if err != nil {
			return nil, err
		}
		status = out
		// Since a base: what was committed since, too.
		if from != "" && hasHead {
			out, err := files.changed(c, dir, "diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", from, "HEAD")
			if err != nil {
				return nil, err
			}
			status = mergeCommitted(status, out)
		}
	}
	// Untracked files are read through root: an agent may have swapped
	// one for a symlink (or a FIFO) since git listed it.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	diff := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty"}
	switch {
	case to != "":
		diff = append(diff, from, to)
	case from != "":
		diff = append(diff, from)
	case hasHead:
		diff = append(diff, "HEAD")
	default:
		diff = append(diff, "--cached")
	}
	total := 0
	entries := strings.Split(status, "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		code, path := e[:2], e[3:]
		if code[0] == 'R' || code[0] == 'C' {
			i++ // skip the source path
		}
		fc := FileChange{Path: path, Status: strings.TrimSpace(code)}
		if code == "??" {
			fc.Status = "?"
			fc.Diff, fc.Binary = untrackedDiff(root, path)
		} else {
			d, _ := files.run(c, dir, append(slices.Clone(diff), "--", path)...)
			fc.Diff = d
			fc.Binary = strings.Contains(d, "Binary files")
		}
		if len(fc.Diff) > maxDiff {
			fc.Diff = fc.Diff[:maxDiff] + "\n… diff truncated …\n"
		}
		if total += len(fc.Diff); total > maxDiffTotal {
			fc.Diff = "… diff left out: too many changes to show …\n"
		}
		res.Files = append(res.Files, fc)
	}
	if (from != "" || to != "") && hasHead {
		rng := cmp.Or(to, "HEAD")
		if logFrom != "" {
			rng = logFrom + ".." + rng
		}
		if out, err := g.run(c, dir, "log", "--oneline", "--no-decorate", "--no-show-signature", fmt.Sprintf("--max-count=%d", maxCommits+1), rng); err == nil {
			for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
				if l != "" {
					res.Commits = append(res.Commits, l)
				}
			}
		}
		if len(res.Commits) > maxCommits {
			res.Commits, res.MoreCommits = res.Commits[:maxCommits], true
		}
		// Since a base, up to HEAD: how many of those commits are on no
		// remote (not pushed anywhere).
		if to == "" && len(res.Commits) > 0 {
			args := []string{"rev-list", "--count", "HEAD"}
			if logFrom != "" {
				args[2] = logFrom + "..HEAD"
			}
			if out, err := g.run(c, dir, append(args, "--not", "--remotes")...); err == nil {
				res.Unpushed, _ = strconv.Atoi(strings.TrimSpace(out))
			}
		}
	}
	return res, nil
}

// mergeCommitted adds files changed by commits (git diff --name-status -z
// output) to a porcelain -z status listing, skipping ones already present,
// in the listing's format (a rename's source after its path).
func mergeCommitted(status, nameStatus string) string {
	seen := map[string]bool{}
	entries := strings.Split(status, "\x00")
	for i := 0; i < len(entries); i++ {
		if e := entries[i]; len(e) > 3 {
			seen[e[3:]] = true
			if e[0] == 'R' || e[0] == 'C' {
				i++ // the source path
			}
		}
	}
	f := strings.Split(nameStatus, "\x00")
	for i := 0; i+1 < len(f); i += 2 {
		code := f[i]
		path := f[i+1]
		if code != "" && (code[0] == 'R' || code[0] == 'C') && i+2 < len(f) {
			path = f[i+2]
			i++
		}
		if code == "" || seen[path] {
			continue
		}
		seen[path] = true
		status += code[:1] + "  " + path + "\x00"
		if code[0] == 'R' || code[0] == 'C' {
			status += f[i] + "\x00" // the source, as status -z gives it
		}
	}
	return status
}

// untrackedDiff shows an untracked file as added. A symlink shows as its
// target, as git shows committed ones.
func untrackedDiff(root *os.Root, path string) (string, bool) {
	st, err := root.Lstat(path)
	if err != nil {
		return "", false
	}
	var b []byte
	switch {
	case st.Mode()&fs.ModeSymlink != 0:
		target, err := root.Readlink(path)
		if err != nil {
			return "", false
		}
		b = []byte(target + "\n")
	case st.Mode().IsRegular():
		if st.Size() > maxDiff {
			return fmt.Sprintf("new file, %d bytes (too large to show)\n", st.Size()), false
		}
		// Not following a symlink, and not waiting on a FIFO, in case it
		// was swapped for one since the Lstat.
		f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return "", false
		}
		defer f.Close()
		if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
			return "", false
		}
		if b, err = io.ReadAll(io.LimitReader(f, maxDiff)); err != nil {
			return "", false
		}
	default:
		return "", false
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return "", true
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "--- /dev/null\n+++ b/%s\n", path)
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	fmt.Fprintf(&sb, "@@ -0,0 +1,%d @@\n", len(lines))
	for _, l := range lines {
		sb.WriteString("+" + l + "\n")
	}
	return sb.String(), false
}

// CommonDir returns the absolute path of the repository's shared .git
// directory (for a linked worktree this lives in the main checkout).
func CommonDir(dir string) string {
	c, cancel := ctx(5 * time.Second)
	defer cancel()
	out, err := run(c, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// HeadCommit returns the full sha of HEAD.
func HeadCommit(dir string) string {
	c, cancel := ctx(5 * time.Second)
	defer cancel()
	out, err := run(c, dir, "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}
