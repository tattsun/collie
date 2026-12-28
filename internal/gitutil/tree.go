package gitutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// treeSettings are the settings that git takes from a repository's
// configuration to compare its files (see tree): how it reads files, and
// how it shows changes. None of them names a command.
var treeSettings = []string{
	"core.abbrev", "core.attributesfile", "core.autocrlf", "core.bigfilethreshold", "core.checkroundtripencoding",
	"core.checkstat", "core.eol", "core.excludesfile", "core.filemode", "core.ignorecase", "core.precomposeunicode",
	"core.protecthfs", "core.protectntfs", "core.quotepath", "core.safecrlf", "core.sparsecheckout",
	"core.sparsecheckoutcone", "core.symlinks", "core.trustctime", "core.whitespace", "index.sparse",
	"diff.algorithm", "diff.context", "diff.indentheuristic", "diff.interhunkcontext", "diff.mnemonicprefix",
	"diff.noprefix", "diff.orderfile", "diff.renamelimit", "diff.renames", "diff.suppressblankempty",
	"status.renamelimit", "status.renames",
}

// tree is git for what compares the files in dir (a worktree's, or a
// folder in it) with commits and the index: status and diff. It doesn't
// read the repository's configuration: it has a git folder of Collie's
// own, with treeSettings as the repository sets them, the commit checked
// out there (no branches), and the repository's index and objects. It
// writes to neither of those. The user's own configuration still applies,
// guarded.
//
// done removes that folder.
func tree(c context.Context, dir string) (g guarded, done func(), err error) {
	top, err := worktreeTop(dir)
	if err != nil {
		return guarded{}, nil, err
	}
	out, err := run(c, dir, "rev-parse", "--git-dir", "--git-common-dir", "--show-object-format")
	if err != nil {
		return guarded{}, nil, err
	}
	about := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(about) != 3 {
		return guarded{}, nil, errors.New("can't tell where the repository's git folder is")
	}
	for i, d := range about[:2] {
		if !filepath.IsAbs(d) {
			about[i] = filepath.Join(dir, d)
		}
	}
	gitDir, common := about[0], about[1]

	tmp, err := os.MkdirTemp("", "collie-tree-")
	if err != nil {
		return guarded{}, nil, err
	}
	done = func() { _ = os.RemoveAll(tmp) }
	defer func() {
		if err != nil {
			done()
		}
	}()
	head := "ref: refs/heads/none"
	if out, err := run(c, dir, "rev-parse", "--verify", "-q", "HEAD^{commit}"); err == nil {
		head = strings.TrimSpace(out)
	}
	config := "[core]\n\trepositoryformatversion = 0\n\tbare = false\n"
	if about[2] == "sha256" {
		config = "[core]\n\trepositoryformatversion = 1\n\tbare = false\n[extensions]\n\tobjectformat = sha256\n"
	}
	files := map[string]string{"HEAD": head + "\n", "config": config}
	for name, from := range map[string]string{"info/exclude": common, "info/attributes": common, "info/sparse-checkout": gitDir} {
		if root, err := os.OpenRoot(from); err == nil {
			if b, err := readRegular(root, name, 16<<20); err == nil {
				files[name] = string(b)
			}
			root.Close()
		}
	}
	for _, d := range []string{"refs", "info", "objects"} {
		if err := os.Mkdir(filepath.Join(tmp, d), 0o700); err != nil {
			return guarded{}, nil, err
		}
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(tmp, name), []byte(text), 0o600); err != nil {
			return guarded{}, nil, err
		}
	}
	// The other part of a split index is looked for next to the
	// configuration.
	shared, _ := filepath.Glob(filepath.Join(gitDir, "sharedindex.*"))
	for _, f := range shared {
		if err := os.Symlink(f, filepath.Join(tmp, filepath.Base(f))); err != nil {
			return guarded{}, nil, err
		}
	}

	g = guard(c, tmp, "GIT_DIR="+tmp, "GIT_WORK_TREE="+top, "GIT_INDEX_FILE="+filepath.Join(gitDir, "index"),
		"GIT_OBJECT_DIRECTORY="+filepath.Join(common, "objects"), "GIT_OPTIONAL_LOCKS=0")
	set, err := run(c, dir, "config", "-z", "--list")
	if err != nil {
		return guarded{}, nil, err
	}
	for _, e := range strings.Split(set, "\x00") {
		key, value, ok := strings.Cut(e, "\n")
		if !slices.Contains(treeSettings, key) {
			continue
		}
		if ok {
			key += "=" + value
		}
		g.args = append(g.args, "-c", key)
	}
	return g, done, nil
}

// changed is a git command that lists changed files (diff or status). It
// looks for renames in what the files had in them; where a partial clone
// left that out, the list goes without renames.
func (g guarded) changed(c context.Context, dir, command string, args ...string) (string, error) {
	out, err := g.run(c, dir, append([]string{command}, args...)...)
	if err != nil {
		if plain, perr := g.run(c, dir, append([]string{command, "--no-renames"}, args...)...); perr == nil {
			return plain, nil
		}
	}
	return out, err
}

// worktreeTop is the top folder of the worktree that dir is in: the one
// with .git, whatever the repository's configuration says.
func worktreeTop(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for at := dir; ; at = filepath.Dir(at) {
		if HasGitDir(at) {
			return at, nil
		}
		if at == filepath.Dir(at) {
			return "", fmt.Errorf("%s is in no git worktree", dir)
		}
	}
}

// treeStatus lists what differs in the worktree in path from the commit
// checked out there, as git status --porcelain does with args, a line
// each. A submodule with changes of its own counts as changed: each is
// looked at by itself, as path is.
func treeStatus(c context.Context, path string, args ...string) ([]string, error) {
	left := maxSubmodules
	return treeStatusIn(c, path, &left, args)
}

// maxSubmodules bounds the submodules one treeStatus looks at.
const maxSubmodules = 1000

func treeStatusIn(c context.Context, path string, left *int, args []string) ([]string, error) {
	g, done, err := tree(c, path)
	if err != nil {
		return nil, err
	}
	defer done()
	out, err := g.changed(c, path, "status", append([]string{"--porcelain", "--untracked-files=normal", "--ignore-submodules=dirty"}, args...)...)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	subs, err := g.submodules(c, path)
	if err != nil {
		return nil, err
	}
	for _, s := range subs {
		if *left--; *left < 0 {
			return nil, errors.New("too many submodules")
		}
		in, err := treeStatusIn(c, filepath.Join(path, s), left, nil)
		if err != nil {
			return nil, err
		}
		listed := slices.ContainsFunc(lines, func(l string) bool { return len(l) > 3 && unquotePath(l[3:]) == s })
		if len(in) > 0 && !listed {
			lines = append(lines, " M "+s)
		}
	}
	return lines, nil
}

// submodules lists the submodules checked out in the worktree in path,
// without looking into them.
func (g guarded) submodules(c context.Context, path string) ([]string, error) {
	out, err := g.run(c, path, "ls-files", "-s", "-z")
	if err != nil {
		return nil, err
	}
	var subs []string
	for _, e := range strings.Split(out, "\x00") {
		about, name, ok := strings.Cut(e, "\t")
		if !ok || !strings.HasPrefix(about, "160000 ") || slices.Contains(subs, name) {
			continue
		}
		at := filepath.Join(path, name)
		if fi, err := os.Lstat(at); err == nil && fi.IsDir() && HasGitDir(at) {
			subs = append(subs, name)
		}
	}
	return subs, nil
}
