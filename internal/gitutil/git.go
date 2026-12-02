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
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

func run(ctx context.Context, dir string, args ...string) (string, error) {
	return runEnv(ctx, dir, nil, args...)
}

func runEnv(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C"), env...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), fmt.Errorf("git %s: %s", command(args), msg)
	}
	return out.String(), nil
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

// guarded is git that only reads the working tree (status, diff) or
// removes a worktree, kept from running what the repository's
// configuration names: an agent can write it, and in a group project
// another member's container runs this for the Changes tab. No fsmonitor,
// hooks or external diff (callers add --no-ext-diff --no-textconv to
// diffs, and keep out of submodules, whose configuration isn't looked at
// here), and every filter driver the configuration defines is emptied: git
// has no switch for them all. The emptied drivers go both as -c options
// and as GIT_CONFIG_KEY_n variables, which also take names with a "=" in
// them.
type guarded struct {
	args []string
	env  []string
}

func guard(c context.Context, dir string) guarded {
	g := guarded{args: []string{
		"-c", "core.fsmonitor=false",
		"-c", "core.hooksPath=/dev/null",
		"-c", "diff.external=",
		"-c", "submodule.recurse=false",
		// Showing signatures runs gpg.program (or its ssh/x509 variants).
		"-c", "log.showSignature=false",
	}}
	// Reading the configuration runs nothing.
	out, _ := run(c, dir, "config", "-z", "--name-only", "--get-regexp", `^filter\.`)
	seen := map[string]bool{}
	n := 0
	for _, key := range strings.Split(out, "\x00") {
		i := strings.LastIndexByte(key, '.')
		if i <= len("filter.") {
			continue
		}
		drv := key[:i]
		if seen[drv] {
			continue
		}
		seen[drv] = true
		for _, kv := range [][2]string{{".clean", ""}, {".smudge", ""}, {".process", ""}, {".required", "false"}} {
			if !strings.Contains(drv, "=") {
				g.args = append(g.args, "-c", drv+kv[0]+"="+kv[1])
			}
			g.env = append(g.env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s%s", n, drv, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, kv[1]))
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
	out, err := guard(c, dir).run(c, dir, "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=dirty")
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
	tree, err := run(c, dir, "mktree") // empty stdin: the empty tree
	if err != nil {
		return err
	}
	var env []string
	if name != "" && email != "" {
		env = []string{"GIT_AUTHOR_NAME=" + name, "GIT_AUTHOR_EMAIL=" + email, "GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + email}
	}
	commit, err := runEnv(c, dir, env, "commit-tree", strings.TrimSpace(tree), "-m", "Initial commit")
	if err != nil {
		return err
	}
	// The empty old value: only while the branch is still unborn.
	_, err = run(c, dir, "update-ref", "-m", "commit (initial): Initial commit", "HEAD", strings.TrimSpace(commit), "")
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
	_, err := runEnv(c, filepath.Dir(dest), env, args...)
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
			_, _ = runEnv(c, repo, env, "fetch", "-q", remote)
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

// AddWorktree creates a new branch at base (a commit; "" means HEAD) checked
// out in path.
func AddWorktree(repo, path, branch, base string) error {
	if base == "" {
		base = "HEAD"
	}
	c, cancel := ctx(2 * time.Minute)
	defer cancel()
	// Hooks and filters run as the repository wants (Git LFS needs them):
	// the session's own agent works there next anyway.
	_, err := run(c, repo, "-c", "core.fsmonitor=false", "worktree", "add", "-q", "--no-track", "-b", branch, path, base)
	return err
}

func RemoveWorktree(repo, path string) error {
	c, cancel := ctx(time.Minute)
	defer cancel()
	g := guard(c, repo)
	_, err := g.run(c, repo, "worktree", "remove", "--force", path)
	if err != nil {
		_ = os.RemoveAll(path)
		_, _ = g.run(c, repo, "worktree", "prune")
	}
	return err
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
	// Base is the commit compared with (NullCommit: none, the empty
	// tree), To the commit compared to ("": the working tree).
	Base string `json:"base,omitempty"`
	To   string `json:"to,omitempty"`
	// Since says, for a session's changes, what Base is: "branch" (where
	// its worktree branch was made) or "start" (HEAD when it started).
	Since string `json:"since,omitempty"`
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

	var status string
	if to != "" {
		out, err := g.run(c, dir, "diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", from, to)
		if err != nil {
			return nil, err
		}
		status = mergeCommitted("", out)
	} else {
		out, err := g.run(c, dir, "status", "--porcelain=v1", "-z", "-uall", "--ignore-submodules=dirty")
		if err != nil {
			return nil, err
		}
		status = out
		// Since a base: what was committed since, too.
		if from != "" && hasHead {
			if out, err := g.run(c, dir, "diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", from, "HEAD"); err == nil {
				status = mergeCommitted(status, out)
			}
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
			d, _ := g.run(c, dir, append(slices.Clone(diff), "--", path)...)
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
