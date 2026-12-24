package gitutil

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestClosingRefs(t *testing.T) {
	for msg, want := range map[string][]string{
		"Fix the login\n\nCloses APP-47":                    {"APP-47"},
		"closes app-47":                                     {"APP-47"},
		"Fixes: API-1, API-2 and API-3":                     {"API-1", "API-2", "API-3"},
		"Resolves API-1 & API-2, and API-9":                 {"API-1", "API-2", "API-9"},
		"FIXED API-5\nresolved WEB-7\nClose API-5":          {"API-5", "WEB-7"},
		"fixes API-1 API-2":                                 {"API-1", "API-2"},
		"Fixes API-1 regression from API-2":                 {"API-1"},
		"prefixes API-1, unfixed API-2, reclosed API-3":     nil,
		"Fix API-12a, Fixes API-":                           nil,
		"Fixes #12":                                         nil,
		"Mentions API-1 but closes nothing":                 nil,
		"Closes\nAPI-1":                                     nil,
		"(closes API-8)":                                    {"API-8"},
		"Fixes: APP-28":                                     {"APP-28"},
		"Merge pull request #12 from x/y\n\nFixes A2-1 too": {"A2-1"},
	} {
		if got := ClosingRefs(msg); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", msg, got, want)
		}
	}
}

// landedRepo is a clone of a remote whose main gets, after the clone last
// fetched, a pull request merged with a merge commit (its own commit says
// it fixes API-1) and a squashed one (API-2 and API-3).
func landedRepo(t *testing.T) (remote, repo, before string) {
	t.Helper()
	remote = t.TempDir()
	git(t, remote, "init", "-q", "-b", "main")
	commitFile(t, remote, "a.txt")
	repo = filepath.Join(t.TempDir(), "repo")
	git(t, filepath.Dir(repo), "clone", "-q", remote, repo)
	before = strings.TrimSpace(gitOut(t, repo, "rev-parse", "HEAD"))
	git(t, remote, "checkout", "-q", "-b", "feature")
	write(t, remote, "b.txt", "b")
	git(t, remote, "add", ".")
	git(t, remote, "commit", "-qm", "Fix the login\n\nFixes API-1")
	git(t, remote, "checkout", "-q", "main")
	git(t, remote, "merge", "-q", "--no-ff", "-m", "Merge pull request #1 from x/feature", "feature")
	write(t, remote, "c.txt", "c")
	git(t, remote, "add", ".")
	git(t, remote, "commit", "-qm", "Two fixes (#2)\n\nCloses API-2, API-3")
	return remote, repo, before
}

func TestLandedCommits(t *testing.T) {
	_, repo, before := landedRepo(t)

	// Not fetched: nothing since.
	res, err := LandedCommits(repo, nil, LandedOpts{Since: before})
	if err != nil {
		t.Fatal(err)
	}
	if res.Default != "origin/main" || res.Tip != before || !res.FromSince || len(res.Commits) != 0 {
		t.Fatalf("before fetching: %+v", res)
	}

	res, err = LandedCommits(repo, nil, LandedOpts{Fetch: true, Since: before})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fetched || res.Tip == before || len(res.Commits) != 2 {
		t.Fatalf("after fetching: %+v", res)
	}
	squash, fix := res.Commits[0], res.Commits[1]
	if !slices.Equal(squash.Refs, []string{"API-2", "API-3"}) || squash.Subject != "Two fixes (#2)" || squash.Author != "t" || squash.Time == 0 ||
		!slices.Equal(fix.Refs, []string{"API-1"}) || fix.Subject != "Fix the login" {
		t.Errorf("commits %+v", res.Commits)
	}

	// From the tip on: nothing new.
	again, err := LandedCommits(repo, nil, LandedOpts{Since: res.Tip})
	if err != nil || len(again.Commits) != 0 || again.Tip != res.Tip {
		t.Errorf("again: %+v, %v", again, err)
	}

	// A commit that isn't there (gone after a force push, say): by time.
	gone := strings.Repeat("ab", 20)
	all, err := LandedCommits(repo, nil, LandedOpts{Since: gone, After: time.Now().Add(-time.Hour).Unix()})
	if err != nil || all.FromSince || len(all.Commits) != 2 {
		t.Errorf("unknown since: %+v, %v", all, err)
	}
	later, err := LandedCommits(repo, nil, LandedOpts{After: time.Now().Add(time.Hour).Unix()})
	if err != nil || len(later.Commits) != 0 {
		t.Errorf("after now: %+v, %v", later, err)
	}

	// Max bounds what is looked at, newest first.
	one, err := LandedCommits(repo, nil, LandedOpts{Since: before, Max: 1})
	if err != nil || !one.More || len(one.Commits) != 1 || one.Commits[0].Hash != squash.Hash {
		t.Errorf("max 1: %+v, %v", one, err)
	}
}

// Commits on the repository's own main never count while it has a remote:
// an agent can move that branch anywhere.
func TestLandedCommitsGoByTheRemote(t *testing.T) {
	_, repo, before := landedRepo(t)
	git(t, repo, "fetch", "-q")
	tip := strings.TrimSpace(gitOut(t, repo, "rev-parse", "origin/main"))
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "Closes API-9")
	res, err := LandedCommits(repo, nil, LandedOpts{Since: before})
	if err != nil || res.Tip != tip || len(res.Commits) != 2 {
		t.Fatalf("%+v, %v", res, err)
	}

	// Without a remote, its main is the default branch.
	local := t.TempDir()
	git(t, local, "init", "-q", "-b", "main")
	commitFile(t, local, "a.txt")
	first := strings.TrimSpace(gitOut(t, local, "rev-parse", "HEAD"))
	git(t, local, "commit", "-q", "--allow-empty", "-m", "fixes LOC-1")
	res, err = LandedCommits(local, nil, LandedOpts{Since: first})
	if err != nil || res.Default != "main" || len(res.Commits) != 1 || res.Commits[0].Refs[0] != "LOC-1" {
		t.Errorf("without a remote: %+v, %v", res, err)
	}

	// No branch at all: nothing, and no error.
	empty := t.TempDir()
	git(t, empty, "init", "-q", "-b", "main")
	if res, err := LandedCommits(empty, nil, LandedOpts{}); err != nil || res.Tip != "" || len(res.Commits) != 0 {
		t.Errorf("empty: %+v, %v", res, err)
	}
	if _, err := LandedCommits(t.TempDir(), nil, LandedOpts{}); err != ErrNoRepo {
		t.Errorf("no repository: %v", err)
	}
}

func TestLandedThroughTheHelper(t *testing.T) {
	pathRemotes(t) // (its remote is a folder)
	_, repo, before := landedRepo(t)
	var creds []bool
	h := Helper{Run: func(_ time.Duration, c bool, req []byte) ([]byte, error) {
		creds = append(creds, c)
		var out bytes.Buffer
		ServeHelper(bytes.NewReader(req), &out)
		return out.Bytes(), nil
	}}
	res, err := h.Landed(repo, LandedOpts{Fetch: true, Since: before})
	if err != nil || len(res.Commits) != 2 || !slices.Equal(creds, []bool{true}) {
		t.Fatalf("%+v, %v, credentials %v", res, err, creds)
	}
	if _, err := h.Landed(repo, LandedOpts{Since: res.Tip}); err != nil || !slices.Equal(creds, []bool{true, false}) {
		t.Errorf("without fetching: %v, credentials %v", err, creds)
	}

	old := Helper{Run: func(time.Duration, bool, []byte) ([]byte, error) {
		return json.Marshal(helperResp{Error: `unknown operation "landed"`})
	}}
	if _, err := old.Landed(repo, LandedOpts{}); err == nil || !strings.Contains(err.Error(), "older Collie") {
		t.Errorf("old helper: %v", err)
	}
	rigged := Helper{Run: func(time.Duration, bool, []byte) ([]byte, error) {
		return json.Marshal(helperResp{Landed: &Landed{Tip: "--output=/etc/x"}})
	}}
	if _, err := rigged.Landed(repo, LandedOpts{}); err == nil {
		t.Error("a tip that isn't a commit id was taken")
	}
}
