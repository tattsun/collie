package gitutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// A member's own repository, in a group project: their sessions' worktrees
// are made from it rather than from the project's repository, so their
// branches and commits are in it only, and it is only in their own
// containers. It is a bare repository that borrows the project
// repository's objects (objects/info/alternates) and has its remotes,
// URLs only; one without remotes is its origin. Nothing else of the
// project repository's configuration is taken: not its hooks, filters or
// settings, which any member can write.

// OwnOpts says what a worktree in a member's own repository starts from.
type OwnOpts struct {
	// From names the commit: "" is the project repository's freshest
	// base (FreshBase, after a fetch); else a revision of the project
	// repository if FromShared, or of the own repository.
	From       string `json:"from,omitempty"`
	FromShared bool   `json:"fromShared,omitempty"`
	// DropFrom deletes From, a FromRef, once the worktree is made.
	DropFrom bool   `json:"dropFrom,omitempty"`
	Author   Author `json:"author"`
}

const fromRefPrefix = "refs/collie/from/"

// FromRef is where FetchBranch puts another member's branch in the own
// repository, for the session (id) that continues its work.
func FromRef(id string) string { return fromRefPrefix + id }

func validFromRef(ref string) bool {
	id, ok := strings.CutPrefix(ref, fromRefPrefix)
	return ok && validKeepRef(KeepRef(id))
}

// isBare reports whether dir is a bare repository.
func isBare(dir string) bool {
	c, cancel := ctx(5 * time.Second)
	defer cancel()
	out, err := run(c, dir, "rev-parse", "--is-bare-repository")
	return err == nil && strings.TrimSpace(out) == "true"
}

// EnsureOwnRepo makes own, a member's own repository for the project
// repository in shared, unless it is there, and brings its remotes up to
// date with shared's.
func EnsureOwnRepo(shared, own string) error {
	if !filepath.IsAbs(shared) || !filepath.IsAbs(own) {
		return errors.New("the repositories' paths must be absolute")
	}
	if !IsRepo(shared) {
		return ErrNoRepo
	}
	c, cancel := ctx(time.Minute)
	defer cancel()
	g := guard(c, shared)
	if _, err := os.Lstat(filepath.Join(own, "HEAD")); err != nil {
		common, err := g.run(c, shared, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return err
		}
		tmp := own + ".new-" + randSuffix()
		// No template: no sample hooks, nothing but git's own files.
		if _, err := run(c, filepath.Dir(own), "init", "-q", "--bare", "--template=", tmp); err != nil {
			_ = os.RemoveAll(tmp)
			return err
		}
		info := filepath.Join(tmp, "objects", "info")
		objects := filepath.Join(strings.TrimSpace(common), "objects")
		if err := os.MkdirAll(info, 0o755); err != nil {
			_ = os.RemoveAll(tmp)
			return err
		}
		if err := os.WriteFile(filepath.Join(info, "alternates"), []byte(objects+"\n"), 0o644); err != nil {
			_ = os.RemoveAll(tmp)
			return err
		}
		if err := os.Rename(tmp, own); err != nil {
			_ = os.RemoveAll(tmp)
			if _, serr := os.Lstat(filepath.Join(own, "HEAD")); serr != nil {
				return err
			}
			// Made meanwhile by another call.
		}
	}
	return syncRemotes(c, g, shared, own)
}

// remoteKeys are the settings of a remote the own repository takes.
const remoteKeys = `^remote\..+\.(url|pushurl|fetch)$`

// syncRemotes gives own the remotes shared has (their URLs and what they
// fetch), or shared itself as origin if it has none. Remotes of own's
// that shared hasn't are left alone.
func syncRemotes(c context.Context, g guarded, shared, own string) error {
	want := configEntries(c, g, shared)
	if len(want) == 0 {
		want = [][2]string{{"remote.origin.url", shared}, {"remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*"}}
	}
	have := configEntries(c, guard(c, own), own)
	if slices.Equal(want, have) {
		return nil
	}
	names := map[string]bool{}
	for _, kv := range want {
		names[remoteName(kv[0])] = true
	}
	for n := range names {
		for _, k := range []string{"url", "pushurl", "fetch"} {
			_, _ = run(c, own, "config", "--unset-all", "remote."+n+"."+k)
		}
	}
	for _, kv := range want {
		if _, err := run(c, own, "config", "--add", kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

// configEntries lists dir's remote settings (remoteKeys), in order.
func configEntries(c context.Context, g guarded, dir string) [][2]string {
	out, err := g.run(c, dir, "config", "-z", "--get-regexp", remoteKeys)
	if err != nil {
		return nil
	}
	var res [][2]string
	for _, e := range strings.Split(out, "\x00") {
		k, v, ok := strings.Cut(e, "\n")
		if ok && remoteName(k) != "" && !strings.ContainsAny(v, "\x00") {
			res = append(res, [2]string{k, v})
		}
	}
	return res
}

// remoteName is the remote's name in one of its settings' keys.
func remoteName(key string) string {
	rest, ok := strings.CutPrefix(key, "remote.")
	if !ok {
		return ""
	}
	i := strings.LastIndexByte(rest, '.')
	if i <= 0 {
		return ""
	}
	return rest[:i]
}

// copyRefs gives own the project repository's remote-tracking branches
// (or, without remotes, its branches as origin's) and tags, as shared has
// them now: the default branch that sessions are compared with, without a
// fetch of their own. Their objects are shared's. Refs own has that
// shared hasn't are left alone.
func copyRefs(c context.Context, shared, own string) error {
	gs, gw := guard(c, shared), guard(c, own)
	want, wantSym := map[string]string{}, map[string]string{}
	if len(configEntries(c, gs, shared)) == 0 {
		heads, _ := listRefs(c, gs, shared, "refs/heads/")
		for ref, id := range heads {
			want["refs/remotes/origin/"+strings.TrimPrefix(ref, "refs/heads/")] = id
		}
		if out, err := gs.run(c, shared, "symbolic-ref", "-q", "HEAD"); err == nil {
			if b, ok := strings.CutPrefix(strings.TrimSpace(out), "refs/heads/"); ok {
				wantSym["refs/remotes/origin/HEAD"] = "refs/remotes/origin/" + b
			}
		}
	} else {
		want, wantSym = listRefs(c, gs, shared, "refs/remotes/")
	}
	tags, _ := listRefs(c, gs, shared, "refs/tags/")
	for ref, id := range tags {
		want[ref] = id
	}
	have, haveSym := listRefs(c, gw, own, "refs/remotes/", "refs/tags/")
	var in strings.Builder
	for ref, id := range want {
		if have[ref] != id && validRev(ref) {
			fmt.Fprintf(&in, "update %s %s\n", ref, id)
		}
	}
	var err error
	if in.Len() > 0 {
		err = runInput(c, own, in.String(), "update-ref", "--stdin")
	}
	for ref, target := range wantSym {
		if haveSym[ref] != target && validRev(ref) && validRev(target) && strings.HasPrefix(target, "refs/remotes/") {
			_, _ = gw.run(c, own, "symbolic-ref", ref, target)
		}
	}
	return err
}

// listRefs reads dir's refs under the patterns: the commits (or tags)
// they are at, and the targets of the symbolic ones.
func listRefs(c context.Context, g guarded, dir string, patterns ...string) (refs, symbolic map[string]string) {
	refs, symbolic = map[string]string{}, map[string]string{}
	out, err := g.run(c, dir, append([]string{"for-each-ref", "--format=%(objectname) %(refname) %(symref)"}, patterns...)...)
	if err != nil {
		return refs, symbolic
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, " ")
		if len(f) != 3 || !isCommitID(f[0]) {
			continue
		}
		if f[2] != "" {
			symbolic[f[1]] = f[2]
		} else {
			refs[f[1]] = f[0]
		}
	}
	return refs, symbolic
}

// runInput runs git in dir with input on its stdin.
func runInput(c context.Context, dir, input string, args ...string) error {
	return runInputEnv(c, dir, nil, input, args...)
}

// runInputEnv is runInput with env added to git's environment.
func runInputEnv(c context.Context, dir string, env []string, input string, args ...string) error {
	cmd := exec.CommandContext(c, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C"), env...)
	cmd.Stdin = strings.NewReader(input)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("git %s: %s", command(args), msg)
	}
	return nil
}

// OwnWorktree implements Ops.OwnWorktree with git on this machine.
func (l Local) OwnWorktree(shared, own, path, branch string, o OwnOpts) (string, error) {
	if err := CheckWorktrees(shared); err != nil {
		return "", err
	}
	if o.From == "" && !HasCommits(shared) {
		name, email := o.Author.Name, o.Author.Email
		if o.Author.PreferGit && HasIdentity(shared) {
			name, email = "", ""
		}
		if err := InitialCommit(shared, name, email); err != nil {
			return "", err
		}
	}
	if err := EnsureOwnRepo(shared, own); err != nil {
		return "", err
	}
	var base string
	if o.From == "" {
		base = FreshBase(shared, l.Env) // fetches first
	}
	c, cancel := ctx(time.Minute)
	defer cancel()
	var err error
	switch {
	case o.From == "":
		if base == "" {
			err = ErrNoCommits
		}
	case o.FromShared:
		base, err = guard(c, shared).resolve(c, shared, o.From)
	default:
		base, err = guard(c, own).resolve(c, own, o.From)
	}
	if err != nil {
		return "", err
	}
	// Best effort: without them, the default branch is just not known
	// until the session's first fetch.
	_ = copyRefs(c, shared, own)
	if err := AddWorktree(own, path, branch, base); err != nil {
		return "", err
	}
	if o.DropFrom && !o.FromShared && validFromRef(o.From) {
		_, _ = run(c, own, "update-ref", "-d", o.From)
	}
	return base, nil
}

// FetchBranch implements Ops.FetchBranch with git on this machine.
func (Local) FetchBranch(own, src, branch, ref string) error {
	if !validBranch(branch) || !validFromRef(ref) || !filepath.IsAbs(src) {
		return fmt.Errorf("can't fetch %q into %q", branch, ref)
	}
	if !isBare(own) {
		return ErrNoRepo
	}
	c, cancel := ctx(5 * time.Minute)
	defer cancel()
	// git upload-pack runs in src, with its configuration: nothing there
	// that runs a command applies to it (the hook only from options).
	_, err := guard(c, own).run(c, own, "-c", "uploadpack.packObjectsHook=", "-c", "protocol.file.allow=always",
		"fetch", "-q", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules", "--", src, "+refs/heads/"+branch+":"+ref)
	if err != nil && strings.Contains(err.Error(), "couldn't find remote ref") {
		return fmt.Errorf("%w: %s", ErrUnknownCommit, branch)
	}
	return err
}

// RemoteURLs lists the URLs of the remotes (fetch and push) that dir's
// own repository sets: only its .git/config, in dir (not through a link
// out of it, nor a .git file pointing elsewhere), without the files it
// includes, the user's or the system's settings, and running nothing. So
// what is in it is what was written into dir. The file is read once,
// as it is then, and git reads that copy: swapping it for a link while
// Collie reads gets nothing else.
func RemoteURLs(dir string) []string {
	var urls []string
	for _, e := range ownConfigEntries(dir, `^remote\..+\.(url|pushurl)$`) {
		if remoteName(e[0]) != "" {
			urls = append(urls, e[1])
		}
	}
	return urls
}

// OriginURL is the URL of the remote "origin" that dir's own repository
// sets, read as RemoteURLs reads them ("" if there is none).
func OriginURL(dir string) string {
	if es := ownConfigEntries(dir, `^remote\.origin\.url$`); len(es) > 0 {
		return es[0][1] // (the first is what git fetches from)
	}
	return ""
}

// ownConfigEntries lists the settings (name, value) in dir's own
// .git/config whose names match pattern, read as RemoteURLs says.
func ownConfigEntries(dir, pattern string) [][2]string {
	b, err := readOwnConfig(dir)
	if err != nil {
		return nil
	}
	tmp, err := os.CreateTemp("", "collie-gitconfig-")
	if err != nil {
		return nil
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(b)
	if cerr := tmp.Close(); werr != nil || cerr != nil {
		return nil
	}
	c, cancel := ctx(5 * time.Second)
	defer cancel()
	out, err := runEnv(c, os.TempDir(), []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"},
		"config", "--file", tmp.Name(), "--no-includes", "-z", "--get-regexp", pattern)
	if err != nil {
		return nil
	}
	var es [][2]string
	for _, e := range strings.Split(out, "\x00") {
		if k, v, ok := strings.Cut(e, "\n"); ok {
			es = append(es, [2]string{k, v})
		}
	}
	return es
}

// maxOwnConfig is the most of a repository's configuration RemoteURLs
// reads.
const maxOwnConfig = 1 << 20

// readOwnConfig reads dir's .git/config: .git a folder of dir's and config
// a file in it, opened through dir (so no link leads out of it) and
// without waiting (a FIFO there is no file).
func readOwnConfig(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if fi, err := root.Lstat(".git"); err != nil || !fi.IsDir() {
		return nil, errors.New("no repository folder")
	}
	if fi, err := root.Lstat(filepath.Join(".git", "config")); err != nil || !fi.Mode().IsRegular() {
		return nil, errors.New("no configuration file")
	}
	f, err := root.OpenFile(filepath.Join(".git", "config"), os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, errors.New("not a file")
	}
	return io.ReadAll(io.LimitReader(f, maxOwnConfig))
}
