package gitutil

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What looks at a worktree's files reads them as the repository sets it,
// and leaves its index as it was.
func TestDiffReadsFilesAsTheRepositorySets(t *testing.T) {
	isolatedGit(t)
	for name, c := range map[string]struct {
		init  []string // arguments of git init
		set   func(t *testing.T, repo string)
		files map[string]string // changed after the commit
		want  map[string]string
	}{
		"line ends": {
			set: func(t *testing.T, repo string) {
				git(t, repo, "config", "core.autocrlf", "true")
				write(t, repo, "a.txt", "one\r\ntwo\r\n")
				write(t, repo, "b.txt", "one\r\ntwo\r\n")
				git(t, repo, "add", ".")
			},
			files: map[string]string{"a.txt": "one\r\ntwo\r\n", "b.txt": "one\r\nthree\r\n"},
			want:  map[string]string{"b.txt": "M"},
		},
		"file modes": {
			set: func(t *testing.T, repo string) {
				git(t, repo, "config", "core.fileMode", "false")
				if err := os.Chmod(filepath.Join(repo, "a.txt"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			files: map[string]string{"b.txt": "x\n"},
			want:  map[string]string{"b.txt": "M"},
		},
		"ignored files": {
			set: func(t *testing.T, repo string) {
				write(t, repo, ".git/info/exclude", "*.log\n")
				write(t, repo, "more", "*.tmp\n")
				git(t, repo, "config", "core.excludesFile", filepath.Join(repo, "more"))
			},
			files: map[string]string{"x.log": "x\n", "x.tmp": "x\n", "new.txt": "x\n"},
			want:  map[string]string{"new.txt": "?", "more": "?"},
		},
		"a split index": {
			set:   func(t *testing.T, repo string) { git(t, repo, "update-index", "--split-index") },
			files: map[string]string{"b.txt": "x\n"},
			want:  map[string]string{"b.txt": "M"},
		},
		"SHA-256": {
			init:  []string{"--object-format=sha256"},
			files: map[string]string{"b.txt": "x\n"},
			want:  map[string]string{"b.txt": "M"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			top := t.TempDir()
			repo, wt := filepath.Join(top, "repo"), filepath.Join(top, "wt")
			git(t, top, append(append([]string{"init", "-q", "-b", "main"}, c.init...), "repo")...)
			write(t, repo, "a.txt", "one\ntwo\n")
			write(t, repo, "b.txt", "one\ntwo\n")
			git(t, repo, "add", ".")
			git(t, repo, "commit", "-qm", "init")
			if c.set != nil {
				c.set(t, repo)
			}
			for f, text := range c.files {
				write(t, repo, f, text)
			}
			index, err := os.ReadFile(filepath.Join(repo, ".git", "index"))
			if err != nil {
				t.Fatal(err)
			}
			ch, err := Diff(repo, DiffOpts{})
			if err != nil {
				t.Fatal(err)
			}
			if got := statuses(ch); !maps.Equal(got, c.want) {
				t.Errorf("changes: %v, want %v", got, c.want)
			}
			if now, err := os.ReadFile(filepath.Join(repo, ".git", "index")); err != nil || !slices.Equal(now, index) {
				t.Errorf("the index changed (%v)", err)
			}
			if !HasFiles(repo) {
				t.Error("no files, it says")
			}

			// A worktree has its own index and commit.
			if err := AddWorktree(repo, wt, "b", ""); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(wt, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, wt, "sub/c.txt", "c\n")
			git(t, wt, "add", ".")
			git(t, wt, "commit", "-qm", "two")
			if HasFiles(wt) {
				t.Error("changes in a worktree without any")
			}
			write(t, wt, "sub/c.txt", "changed\n")
			ch, err = Diff(wt, DiffOpts{})
			if err != nil {
				t.Fatal(err)
			}
			if len(ch.Files) != 1 || ch.Files[0].Status != "M" || !strings.Contains(ch.Files[0].Diff, "+changed") {
				t.Errorf("the worktree's changes: %+v", ch.Files)
			}
		})
	}
}

// A file that .git/info/attributes says is binary shows as one.
func TestDiffReadsTheRepositorysAttributes(t *testing.T) {
	isolatedGit(t)
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	commitFile(t, repo, "a.txt")
	write(t, repo, ".git/info/attributes", "*.txt binary\n")
	write(t, repo, "a.txt", "changed\n")
	ch, err := Diff(repo, DiffOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Files) != 1 || !ch.Files[0].Binary {
		t.Errorf("changes: %+v", ch.Files)
	}
}

// Work in a submodule is work in the worktree: one that has some, however
// deep, isn't deleted.
func TestWorkInSubmodulesCounts(t *testing.T) {
	isolatedGit(t)
	top := t.TempDir()
	at := func(name string) string { return filepath.Join(top, name) }
	allow := []string{"-c", "protocol.file.allow=always"}
	git(t, top, "init", "-q", "-b", "main", "inner")
	commitFile(t, at("inner"), "i.txt")
	git(t, top, "init", "-q", "-b", "main", "lib")
	commitFile(t, at("lib"), "l.txt")
	git(t, at("lib"), append(allow, "submodule", "add", "-q", at("inner"), "in ner")...)
	git(t, at("lib"), "commit", "-qm", "inner")
	git(t, top, "init", "-q", "-b", "main", "repo")
	repo := at("repo")
	git(t, repo, append(allow, "submodule", "add", "-q", at("lib"), "lib")...)
	git(t, repo, "commit", "-qm", "lib")
	for name, change := range map[string]func(wt string){
		"nothing":            func(string) {},
		"a file":             func(wt string) { write(t, wt, "lib/l.txt", "changed\n") },
		"a new file":         func(wt string) { write(t, wt, "lib/new.txt", "new\n") },
		"a file deeper down": func(wt string) { write(t, wt, "lib/in ner/i.txt", "changed\n") },
		"a commit": func(wt string) {
			write(t, wt, "lib/l.txt", "changed\n")
			git(t, filepath.Join(wt, "lib"), "commit", "-qam", "changed")
		},
	} {
		t.Run(name, func(t *testing.T) {
			wt := filepath.Join(t.TempDir(), "wt")
			if err := AddWorktree(repo, wt, "b"+filepath.Base(filepath.Dir(filepath.Dir(wt))), ""); err != nil {
				t.Fatal(err)
			}
			git(t, wt, append(allow, "submodule", "update", "-q", "--init", "--recursive")...)
			change(wt)
			res, err := RetireWorktree(repo, wt, RetireOpts{KeepWork: true})
			if err != nil {
				t.Fatal(err)
			}
			if want := name != "nothing"; res.Dirty != want {
				t.Errorf("changes: %v, want %v", res.Dirty, want)
			}
		})
	}
}

// A branch is fetched from the folder it says, whatever either repository
// is set up to do instead.
func TestFetchBranchFromThatFolderOnly(t *testing.T) {
	isolatedGit(t)
	top := t.TempDir()
	at := func(name string) string { return filepath.Join(top, name) }
	git(t, top, "init", "-q", "-b", "main", "shared")
	commitFile(t, at("shared"), "a.txt")
	for _, n := range []string{"alices", "bobs", "another"} {
		if err := EnsureOwnRepo(at("shared"), at(n)); err != nil {
			t.Fatal(err)
		}
	}
	tip := HeadCommit(at("shared"))
	git(t, at("alices"), "update-ref", "refs/heads/work", tip)
	git(t, at("another"), "update-ref", "refs/heads/work", commitAs(t, at("shared"), "b.txt"))
	for _, n := range []string{"alices", "bobs"} {
		git(t, at(n), "config", "url."+at("another")+".insteadOf", at("alices"))
		git(t, at(n), "config", "protocol.file.allow", "never")
	}
	ref := FromRef(strings.Repeat("a", 16))
	if err := (Local{}).FetchBranch(at("bobs"), at("alices"), "work", ref); err != nil {
		t.Fatal(err)
	}
	if got := revParse(t, at("bobs"), ref); got != tip {
		t.Errorf("fetched %s, want %s", got, tip)
	}
}

// Of a partial clone, the changes to a file whose earlier version it hasn't
// fetched are listed without their lines, and the others with them.
func TestDiffOfAPartialClone(t *testing.T) {
	isolatedGit(t)
	top := t.TempDir()
	git(t, top, "init", "-q", "-b", "main", "up")
	up, repo := filepath.Join(top, "up"), filepath.Join(top, "repo")
	git(t, up, "config", "uploadpack.allowFilter", "true")
	long := strings.Repeat("a line\n", 50)
	write(t, up, "old.txt", long+"first\n")
	write(t, up, "gone.txt", long+"to be renamed\n")
	write(t, up, "same.txt", "one\n")
	git(t, up, "add", ".")
	git(t, up, "commit", "-qm", "one")
	base := HeadCommit(up)
	write(t, up, "old.txt", long+"second\n")
	git(t, up, "rm", "-q", "gone.txt")
	write(t, up, "new.txt", long+"renamed\n")
	git(t, up, "add", ".")
	git(t, up, "commit", "-qm", "two")
	git(t, top, "clone", "-q", "--filter=blob:none", "file://"+up, "repo")
	write(t, repo, "same.txt", "two\n")
	for name, o := range map[string]DiffOpts{"since then": {Base: base}, "of a commit": {Base: base, To: HeadCommit(repo)}} {
		ch, err := Diff(repo, o)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		lines := map[string]bool{}
		for _, f := range ch.Files {
			lines[f.Path] = f.Diff != ""
		}
		want := map[string]bool{"old.txt": false, "gone.txt": false, "new.txt": true}
		if o.To == "" {
			want["same.txt"] = true
		}
		if !maps.Equal(lines, want) {
			t.Errorf("%s: lines shown %v, want %v", name, lines, want)
		}
	}
}
