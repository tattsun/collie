package gitutil

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// marks makes commands that only note, by name, that they ran.
type marks struct{ dir string }

func (m marks) command(t *testing.T, name string) string {
	t.Helper()
	id := regexp.MustCompile(`[^A-Za-z0-9._-]`).ReplaceAllString(name, "_")
	path := filepath.Join(m.dir, "commands", id)
	m.script(t, path, name)
	return path
}

func (m marks) script(t *testing.T, path, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(m.dir, "ran"), 0o755); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(m.dir, "ran", strings.ReplaceAll(name, "/", "_"))
	if err := os.WriteFile(path, []byte("#!/bin/sh\n: > '"+ran+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// ran lists the commands that ran since it was last asked.
func (m marks) ran() []string {
	var out []string
	ents, _ := os.ReadDir(filepath.Join(m.dir, "ran"))
	for _, e := range ents {
		out = append(out, e.Name())
		_ = os.Remove(filepath.Join(m.dir, "ran", e.Name()))
	}
	return out
}

// limitGit bounds every git this test runs, and every git those run: a few
// seconds of work each, and a few of them one inside another. What a git
// makes of settings that it can't read mustn't take up the machine. One
// that is inside too many is noted as a command that ran.
func (m marks) limitGit(t *testing.T) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	out, err := exec.Command(git, "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	own := strings.TrimSpace(string(out))
	ents, err := os.ReadDir(own)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, e := range ents {
		if e.Name() != "git" {
			if err := os.Symlink(filepath.Join(own, e.Name()), filepath.Join(dir, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.MkdirAll(filepath.Join(m.dir, "ran"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\nn=$((${COLLIE_TEST_GITS:-0} + 1))\nif [ $n -gt 8 ]; then : > '%s'; echo 'too many gits inside another' >&2; exit 125; fi\n"+
		"ulimit -t 5\nCOLLIE_TEST_GITS=$n exec '%s' \"$@\"\n", filepath.Join(m.dir, "ran", "git inside git"), git)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_EXEC_PATH", dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// gitSettings are the settings the installed git knows, with "x" for the
// names in them (a driver's, a remote's), and those its own list leaves
// out.
func gitSettings(t *testing.T) []string {
	t.Helper()
	out, err := exec.Command("git", "help", "--config").Output()
	if err != nil {
		t.Skipf("this git doesn't list its settings: %v", err)
	}
	names := map[string]bool{
		"filter.x.clean": true, "filter.x.smudge": true, "filter.x.process": true, "filter..clean": true, "filter.a=b.clean": true,
		"gpg.openpgp.program": true, "gpg.ssh.program": true, "remote.origin.uploadpack": true,
	}
	name := regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*\.(.+\.)?[A-Za-z][A-Za-z0-9-]*$`)
	inName := regexp.MustCompile(`<[^>]*>|\*`)
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); name.MatchString(l) {
			names[inName.ReplaceAllString(l, "x")] = true
		}
	}
	if len(names) < 300 {
		t.Fatalf("git listed only %d settings", len(names))
	}
	return slices.Sorted(maps.Keys(names))
}

// Nothing that a repository's configuration can name runs in what Collie
// does with git there: every setting the installed git knows names a
// command, in the project's repository, the members' own ones and a
// submodule. A new git with a new setting for a command that git runs
// here fails this test: it needs a switch in gitSwitches (or guard).
func TestGitRunsNoConfiguredCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("tries every setting git has")
	}
	m := marks{t.TempDir()}
	m.limitGit(t)
	top := t.TempDir()
	at := func(name string) string { return filepath.Join(top, name) }

	// A project with a remote, a submodule, a signed commit, two worktrees
	// of its own, and two members' own repositories with one each.
	git(t, top, "init", "-q", "-b", "main", "lib")
	commitFile(t, at("lib"), "lib.txt")
	git(t, top, "init", "-q", "-b", "main", "up")
	commitFile(t, at("up"), "a.txt")
	git(t, top, "clone", "-q", "up", "repo")
	repo := at("repo")
	git(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", at("lib"), "lib")
	write(t, repo, "x.txt", "x\n")
	write(t, repo, "gone.txt", "a blob that isn't there later\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-qm", "two")
	base := HeadCommit(repo)
	gone := strings.TrimSpace(gitOut(t, repo, "rev-parse", "HEAD:gone.txt"))
	write(t, repo, "gone.txt", "another\n")
	git(t, repo, "commit", "-qam", "three")
	signed := strings.TrimSpace(gitIn(t, repo, "tree "+strings.TrimSpace(gitOut(t, repo, "rev-parse", "HEAD^{tree}"))+"\nparent "+HeadCommit(repo)+
		"\nauthor a <a@b> 0 +0000\ncommitter a <a@b> 0 +0000\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n iQEzBAABCAAdFiEE\n -----END PGP SIGNATURE-----\n\nsigned\n",
		"hash-object", "-t", "commit", "-w", "--stdin"))
	git(t, repo, "update-ref", "HEAD", signed)
	ops := Local{}
	var refs []WorktreeRef
	for _, n := range []string{"w1", "w2", "w3"} {
		if err := AddWorktree(repo, at(n), "collie/"+n, ""); err != nil {
			t.Fatal(err)
		}
		git(t, at(n), "-c", "protocol.file.allow=always", "submodule", "update", "-q", "--init")
		refs = append(refs, WorktreeRef{Path: at(n), Branch: "collie/" + n, Base: base})
	}
	for _, n := range []string{"own1", "own2"} {
		if _, err := ops.OwnWorktree(repo, at(n), at(n+"w"), "collie/"+n, OwnOpts{}); err != nil {
			t.Fatal(err)
		}
		commitFile(t, at(n+"w"), n+".txt")
	}
	git(t, top, "init", "-q", "-b", "main", "empty")
	commitFile(t, at("up"), "new-upstream.txt") // something to fetch
	if err := os.Remove(filepath.Join(repo, ".git", "objects", gone[:2], gone[2:])); err != nil {
		t.Fatal(err)
	}

	// What the settings need to take effect.
	var gitDirs []string
	err := filepath.WalkDir(top, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == "objects" {
			if _, err := os.Stat(filepath.Join(filepath.Dir(p), "config")); err == nil {
				gitDirs = append(gitDirs, filepath.Dir(p))
			}
		}
		return err
	})
	if err != nil || len(gitDirs) < 6 {
		t.Fatalf("git folders %v, %v", gitDirs, err)
	}
	add := func(dir, text string) {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(dir, "config"), os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString(text)
		if cerr := f.Close(); err != nil || cerr != nil {
			t.Fatal(err, cerr)
		}
	}
	for _, d := range gitDirs {
		if err := os.MkdirAll(filepath.Join(d, "info"), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, d, "info/attributes", "* filter=x diff=x merge=x\na.txt filter=wt\ngone.txt filter=\nlib.txt filter=a=b\n")
		add(d, "[log]\n\tshowSignature = true\n[diff]\n\tsubmodule = diff\n[status]\n\tsubmoduleSummary = true\n[submodule]\n\trecurse = true\n"+
			"[remote \"origin\"]\n\tpromisor = true\n[extensions]\n\tpartialClone = origin\n\tworktreeConfig = true\n[core]\n\trepositoryformatversion = 1\n")
	}
	for _, n := range []string{"w1", "w2", "w3"} {
		// A driver only the worktree has, and a submodule moved on.
		d := strings.TrimSpace(gitOut(t, at(n), "rev-parse", "--absolute-git-dir"))
		write(t, d, "config.worktree", fmt.Sprintf("[filter \"wt\"]\n\tclean = %q\n", m.command(t, "filter.wt.clean")))
		commitFile(t, at(n+"/lib"), "more.txt")
	}
	for _, d := range []string{repo, at("repo/lib"), at("w1"), at("w1/lib"), at("w2"), at("w2/lib"), at("w3"), at("own1w"), at("own2w")} {
		for _, f := range []string{"gone.txt", "lib.txt", "a.txt", "x.txt"} {
			// (Of the same size, so that git has to read them.)
			if b, err := os.ReadFile(filepath.Join(d, f)); err == nil {
				write(t, d, f, strings.ToUpper(string(b)))
			}
		}
	}

	hooks := filepath.Join(m.dir, "hooks")
	for _, e := range hookEvents {
		m.script(t, filepath.Join(hooks, e), "core.hooksPath")
	}
	values := map[string]string{"core.hooksPath": hooks}
	value := func(name string) string {
		if values[name] == "" {
			values[name] = m.command(t, name)
		}
		return values[name]
	}

	asItIs := func(env []string, args ...string) error {
		c, cancel := ctx(20 * time.Second)
		defer cancel()
		_, err := runAsConfigured(c, repo, env, args...)
		return err
	}
	// Git as it is runs these: the marks and the project above work.
	for name, args := range map[string][]string{
		"core.fsmonitor": {"status"}, "core.hooksPath": {"update-ref", "refs/try", "HEAD"}, "diff.external": {"diff"}, "diff.x.textconv": {"diff"},
		"filter.x.clean": {"diff"}, "filter.x.process": {"diff"}, "filter..clean": {"diff"}, "filter.a=b.clean": {"-C", "lib", "diff"},
		"filter.wt.clean": {"-C", at("w1"), "diff"}, "gpg.program": {"log", "-1"}, "remote.origin.uploadpack": {"cat-file", "-e", gone},
	} {
		_ = asItIs([]string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=" + name, "GIT_CONFIG_VALUE_0=" + value(name)}, args...)
		if ran := m.ran(); !slices.Contains(ran, name) {
			t.Errorf("git %v as it is ran %v, not %s", args, ran, name)
		}
	}

	// Every setting at once, and hooks both ways. What makes a folder a
	// repository, or is set above, stays as it is.
	settings := gitSettings(t)
	left := map[string]bool{"core.repositoryformatversion": true, "core.bare": true, "core.worktree": true, "log.showsignature": true,
		"diff.submodule": true, "status.submodulesummary": true, "submodule.recurse": true,
		// (git 2.56 says without end that it can't read this one.)
		"sideband.allowcontrolcharacters": true}
	before := map[string]string{}
	for _, d := range gitDirs {
		b, err := os.ReadFile(filepath.Join(d, "config"))
		if err != nil {
			t.Fatal(err)
		}
		before[d] = string(b)
		for _, e := range hookEvents {
			m.script(t, filepath.Join(d, "hooks", e), "hook file")
		}
	}
	set := func() {
		var all strings.Builder
		for _, name := range settings {
			if left[strings.ToLower(name)] || strings.HasPrefix(name, "extensions.") {
				continue
			}
			section, rest, _ := strings.Cut(name, ".")
			if j := strings.LastIndexByte(rest, '.'); j >= 0 {
				section, rest = fmt.Sprintf("%s %q", section, rest[:j]), rest[j+1:]
			}
			fmt.Fprintf(&all, "[%s]\n\t%s = %q\n", section, rest, value(name))
		}
		fmt.Fprintf(&all, "[hook \"by=name\"]\n\tcommand = %q\n", value("hook.x.command"))
		for _, e := range hookEvents {
			fmt.Fprintf(&all, "\tevent = %s\n", e)
		}
		for d, text := range before {
			write(t, d, "config", text+all.String())
		}
	}
	// A setting that isn't text refuses the value: it is left out.
	refused := regexp.MustCompile(`'([^'/]+\.[^'/]+)'|/commands/([A-Za-z0-9._-]+)`)
	without := func(do func() error) error {
		for {
			err := do()
			if err == nil {
				return nil
			}
			found := false
			_, why, _ := strings.Cut(err.Error(), "fatal: ")
			for _, n := range refused.FindAllStringSubmatch(why, -1) {
				if name := strings.ToLower(n[1] + n[2]); !left[name] {
					left[name], found = true, true
				}
			}
			if !found {
				return err
			}
			set()
		}
	}
	set()
	for _, args := range [][]string{{"log", "-1", "--oneline"}, {"worktree", "list"}, {"for-each-ref"}, {"ls-files"}, {"status"}, {"diff", "--no-ext-diff", "--no-textconv", "HEAD"}, {"branch", "--list"}, {"var", "GIT_COMMITTER_IDENT"}} {
		if err := without(func() error {
			_, err := guard(context.Background(), repo).run(context.Background(), repo, args...)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := without(func() error {
		// (What fetches a missing object, as it is.)
		m.ran()
		if err := asItIs(nil, "cat-file", "-e", gone); err != nil && len(m.ran()) == 0 {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// (What git upload-pack runs, whose words can get lost on the way.)
	if err := without(func() error {
		return runInputEnv(context.Background(), at("own2"), nil, "collie/own2\n^collie/own2~1\n", "pack-objects", "--revs", "--stdout", "-q")
	}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{repo, at("empty")} {
		if err := without(func() error { _, err := treeStatus(context.Background(), d); return err }); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d settings, %d don't take a command", len(settings), len(left))
	if n := len(settings) - len(left); n < 300 {
		t.Errorf("only %d settings left", n)
	}
	m.ran()

	ref := FromRef("0123456789abcdef")
	for _, op := range []struct {
		name string
		do   func() error
	}{
		{"CheckWorktrees", func() error { return ops.CheckWorktrees(repo) }},
		{"CheckWorktrees, no commits", func() error { return ops.CheckWorktrees(at("empty")) }},
		{"HasFiles", func() error { HasFiles(repo); return nil }},
		{"HasIdentity", func() error { HasIdentity(repo); return nil }},
		{"CurrentBranch, StartCommit", func() error { CurrentBranch(repo); StartCommit(repo); return nil }},
		{"RemoteURLs", func() error { RemoteURLs(repo); return nil }},
		{"Diff", func() error { _, err := ops.Diff(repo, DiffOpts{}); return err }},
		{"Diff, base", func() error { _, err := ops.Diff(at("w1"), DiffOpts{Base: base, Upstream: true}); return err }},
		{"Diff, commits", func() error { _, err := ops.Diff(at("w1"), DiffOpts{Base: base, To: signed}); return err }},
		{"Diff, own", func() error { _, err := ops.Diff(at("own1w"), DiffOpts{Base: signed, Upstream: true}); return err }},
		{"Diff, no commits", func() error { _, err := ops.Diff(at("empty"), DiffOpts{Base: NullCommit}); return err }},
		{"InitialCommit", func() error { return InitialCommit(at("empty"), "a", "a@example.com") }},
		{"FreshBase", func() error { FreshBase(repo, nil); return nil }},
		{"WorktreeStates", func() error {
			st, err := ops.WorktreeStates(repo, StatesOpts{Fetch: true, Ignored: true, Worktrees: refs})
			if err == nil && (len(st.Worktrees) != 3 || st.Worktrees[0].Uncommitted == 0) {
				err = fmt.Errorf("%+v", st)
			}
			return err
		}},
		{"WorktreeStates, own", func() error {
			_, err := ops.WorktreeStates(at("own1"), StatesOpts{Fetch: true, Ignored: true, Worktrees: []WorktreeRef{{Path: at("own1w"), Branch: "collie/own1", Base: signed}}})
			return err
		}},
		{"Landed", func() error { _, err := ops.Landed(repo, LandedOpts{Fetch: true}); return err }},
		{"EnsureOwnRepo", func() error { return ops.EnsureOwnRepo(repo, at("own1")) }},
		{"EnsureOwnRepo, new", func() error { return ops.EnsureOwnRepo(repo, at("own3")) }},
		{"copyRefs", func() error { return copyRefs(context.Background(), repo, at("own1")) }},
		{"FetchBranch", func() error { return ops.FetchBranch(at("own1"), at("own2"), "collie/own2", ref) }},
		{"LockWorktrees", func() error { return ops.LockWorktrees(repo, []string{at("w1")}) }},
		{"ParkWorktree", func() error { _, err := ops.ParkWorktree(repo, at("w1"), ParkOpts{Branch: "collie/w1"}); return err }},
		{"RetireWorktree, kept", func() error {
			r, err := ops.RetireWorktree(repo, at("w1"), RetireOpts{KeepWork: true, Branch: "collie/w1"})
			if err == nil && !r.Dirty {
				err = fmt.Errorf("%+v", r)
			}
			return err
		}},
		{"RetireWorktree", func() error {
			_, err := ops.RetireWorktree(repo, at("w2"), RetireOpts{Branch: "collie/w2"})
			return err
		}},
		{"RemoveWorktree", func() error { return ops.RemoveWorktree(repo, at("w3")) }},
		{"PruneWorktrees", func() error { return ops.PruneWorktrees(repo, at("w3")) }},
	} {
		if err := without(op.do); err != nil {
			t.Errorf("%s: %v", op.name, err)
		}
		if ran := m.ran(); len(ran) > 0 {
			t.Errorf("%s ran the commands of %v", op.name, ran)
		}
	}
}

// Of a git that says a lot, its last words are kept, and one that left
// something running is done when it says so.
func TestGitThatGoesOn(t *testing.T) {
	isolatedGit(t)
	dir := t.TempDir()
	c, cancel := ctx(time.Minute)
	defer cancel()
	_, err := runAsConfigured(c, dir, nil, "-c", "alias.x=!yes line | head -c 3000000 >&2; echo the reason >&2; exit 1", "x")
	if err == nil || !strings.HasSuffix(err.Error(), "the reason") || len(err.Error()) > 3*maxTail {
		t.Errorf("an error of %d bytes", len(fmt.Sprint(err)))
	}
	began := time.Now()
	if out, err := runAsConfigured(c, dir, nil, "-c", "alias.x=!echo done; sleep 40 &", "x"); err != nil || out != "done\n" {
		t.Errorf("%q, %v", out, err)
	}
	if d := time.Since(began); d > 30*time.Second {
		t.Errorf("it took %s", d)
	}
}
