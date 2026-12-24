package github

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/github/githubtest"
)

func pullService(t *testing.T, g *githubtest.GitHub) *Service {
	t.Helper()
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	return New(Config{DataDir: t.TempDir(), UserDir: func(string) string { return t.TempDir() }, API: srv.URL, Client: srv.Client()})
}

func full(repos ...string) *githubtest.Token {
	return &githubtest.Token{Repos: repos, GraphQL: 5000, Core: 5000}
}

func TestRepoOf(t *testing.T) {
	s := New(Config{UserDir: func(string) string { return "" }})
	for remote, want := range map[string]string{
		"https://github.com/acme/api.git":               "acme/api",
		"https://github.com/acme/api":                   "acme/api",
		"https://github.com/acme/api/":                  "acme/api",
		"https://x-access-token:ghs_1@github.com/a/b.c": "a/b.c",
		"git@github.com:acme/api.git":                   "acme/api",
		"ssh://git@github.com:22/acme/api.git":          "acme/api",
		"https://gitlab.com/acme/api.git":               "",
		"https://github.com.evil.example/acme/api":      "",
		"https://github.com/acme/..":                    "",
		"https://github.com/acme/api/pulls":             "",
		"/srv/git/api.git":                              "",
		"":                                              "",
	} {
		if got := s.RepoOf(remote); got != want {
			t.Errorf("%s: %q, want %q", remote, got, want)
		}
	}
}

// Pull requests are found by branch, many branches a query, and a branch
// of the same name in someone else's fork isn't taken for ours.
func TestFindPulls(t *testing.T) {
	g := githubtest.New()
	g.Tokens["tok"] = full("acme/api", "me/lib")
	closed := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	g.Repos["acme/api"] = &githubtest.Repo{Pulls: []*githubtest.Pull{
		{Number: 1, Branch: "fix", State: "MERGED", Closed: closed},
		{Number: 2, Branch: "fix"},
		{Number: 3, Branch: "fix", From: "mallory/api"},
		{Number: 4, Branch: `we"ird`},
	}}
	g.Repos["up/lib"] = &githubtest.Repo{Public: true, Pulls: []*githubtest.Pull{{Number: 9, Branch: "fix", From: "me/lib"}, {Number: 10, Branch: "fix"}}}
	g.Repos["me/lib"] = &githubtest.Repo{Parent: "up/lib", Default: "trunk"}
	s := pullService(t, g)
	qs := []PullFind{
		{"acme/api", "acme/api", "fix"}, {"acme/api", "acme/api", `we"ird`}, {"acme/api", "acme/api", "none"},
		{"acme/secret", "acme/secret", "fix"}, {"me/lib", "me/lib", "fix"}, {"up/lib", "me/lib", "fix"},
	}
	res, lim, err := s.FindPulls(t.Context(), "tok", qs)
	if err != nil {
		t.Fatal(err)
	}
	if want := []FoundPull{{Number: 2, State: PullOpen}, {Number: 1, State: PullMerged, Closed: closed}}; !slices.Equal(res[0].Pulls, want) {
		t.Errorf("fix: %+v", res[0].Pulls)
	}
	if len(res[1].Pulls) != 1 || len(res[2].Pulls) != 0 || res[2].Err != nil {
		t.Errorf("odd name: %+v; no pull request: %+v", res[1], res[2])
	}
	if !errors.Is(res[3].Err, ErrNoAccess) {
		t.Errorf("a repository out of reach: %+v", res[3])
	}
	if res[4].Parent != "up/lib" || res[4].Default != "trunk" {
		t.Errorf("a fork: %+v", res[4])
	}
	if len(res[5].Pulls) != 1 || res[5].Pulls[0].Number != 9 {
		t.Errorf("a fork's pull request to where it came from: %+v", res[5].Pulls)
	}
	if !lim.Known || lim.Remaining != 4999 || !lim.Reset.Equal(g.Reset) {
		t.Errorf("limit: %+v", lim)
	}
	// 60 branches: three queries.
	var many []PullFind
	for i := range 60 {
		many = append(many, PullFind{"acme/api", "acme/api", fmt.Sprint("b", i)})
	}
	g.Do(func(g *githubtest.GitHub) { g.Queries = 0 })
	if res, _, err := s.FindPulls(t.Context(), "tok", many); err != nil || len(res) != 60 {
		t.Fatalf("%d answers, %v", len(res), err)
	}
	if g.Queries != 3 {
		t.Errorf("60 branches took %d queries", g.Queries)
	}
}

func TestReadPulls(t *testing.T) {
	g := githubtest.New()
	g.Tokens["tok"], g.Tokens["fine"] = full("acme/api"), full("acme/api")
	g.Tokens["fine"].NoChecks = true
	g.Repos["acme/api"] = &githubtest.Repo{Pulls: []*githubtest.Pull{
		{Number: 1, Title: "Fix \u202ethe\x1b[31m API\n now", Head: "abc", Mergeable: "CONFLICTING", Decision: "REVIEW_REQUIRED", Draft: true, Checks: []githubtest.Check{
			{ID: 10, Run: 7, Workflow: "Test", Name: "go", Conclusion: "FAILURE"},
			{ID: 12, Run: 7, Workflow: "Test", Name: "go", Conclusion: "SUCCESS"}, // run again
			{ID: 13, Run: 7, Workflow: "Test", Name: "web", Conclusion: "TIMED_OUT"},
			{ID: 14, Run: 8, Workflow: "Lint", Name: "Lint", Status: "IN_PROGRESS"},
			{ID: 15, Run: 9, Workflow: "Deploy", Name: "prod", Conclusion: "ACTION_REQUIRED"},
			{ID: 16, Run: 9, Workflow: "Deploy", Name: "docs", Conclusion: "SKIPPED"},
			{ID: 17, Name: "scan", App: "scanner", Conclusion: "FAILURE", URL: "javascript:alert(1)"},
			{Status: "context", Name: "ci/ext", Conclusion: "ERROR", URL: "https://ci.example/1"},
			{Status: "context", Name: "ci/other", Conclusion: "PENDING"},
		}, MoreChecks: 5},
		{Number: 2, Reviews: []string{"APPROVED", "CHANGES_REQUESTED"}},
		{Number: 3, Reviews: []string{"APPROVED"}, State: "MERGED"},
	}}
	s := pullService(t, g)
	refs := []PullRef{{"acme/api", 1}, {"acme/api", 2}, {"acme/api", 3}, {"acme/api", 99}, {"acme/other", 1}}
	res, _, err := s.ReadPulls(t.Context(), "tok", refs)
	if err != nil {
		t.Fatal(err)
	}
	p := res[0]
	if p.Title != "Fix the[31m API now" || p.State != PullOpen || !p.Draft || !p.Conflict || p.Review != ReviewRequired || p.Head != "abc" || p.Base != "main" ||
		p.URL != "https://github.com/acme/api/pull/1" || p.MoreChecks != 5 || p.NoChecks {
		t.Errorf("pull request: %+v", p)
	}
	want := []PullCheck{
		{Name: "Test / go", State: CheckPassed, URL: "https://github.com/acme/api/actions/runs/7/job/12", Job: 12, Run: 7},
		{Name: "Test / web", State: CheckFailed, URL: "https://github.com/acme/api/actions/runs/7/job/13", Job: 13, Run: 7},
		{Name: "Lint", State: CheckRunning, URL: "https://github.com/acme/api/actions/runs/8/job/14", Job: 14, Run: 8},
		{Name: "Deploy / prod", State: CheckStopped, URL: "https://github.com/acme/api/actions/runs/9/job/15", Job: 15, Run: 9},
		{Name: "Deploy / docs", State: CheckSkipped, URL: "https://github.com/acme/api/actions/runs/9/job/16", Job: 16, Run: 9},
		{Name: "scan", State: CheckFailed},
		{Name: "ci/ext", State: CheckFailed, URL: "https://ci.example/1"},
		{Name: "ci/other", State: CheckRunning},
	}
	if !slices.Equal(p.Checks, want) {
		t.Errorf("checks:\n%+v\nwant\n%+v", p.Checks, want)
	}
	if res[1].Review != ReviewChanges || res[2].Review != ReviewApproved || res[2].State != PullMerged {
		t.Errorf("reviews: %q, %q (%s)", res[1].Review, res[2].Review, res[2].State)
	}
	if !errors.Is(res[3].Err, ErrNoAccess) || !errors.Is(res[4].Err, ErrNoAccess) {
		t.Errorf("not there: %v, %v", res[3].Err, res[4].Err)
	}
	// A token that can't read checks says so, rather than that there are
	// none; the rest is there.
	res, _, err = s.ReadPulls(t.Context(), "fine", refs[:2])
	if err != nil || !res[0].NoChecks || len(res[0].Checks) != 0 || res[0].Head != "abc" || res[1].NoChecks {
		t.Errorf("without checks: %+v, %v", res, err)
	}
}

// Workflow runs are asked for with the last answer's ETag: unchanged, they
// cost nothing and are given again; changed, the new ones count.
func TestActionsRuns(t *testing.T) {
	g := githubtest.New()
	g.Tokens["tok"], g.Tokens["other"], g.Tokens["none"] = full("acme/api"), full("acme/api"), full("acme/api")
	g.Tokens["none"].NoActions = true
	g.Repos["acme/api"] = &githubtest.Repo{}
	g.Runs["abc"] = []githubtest.Run{{ID: 3, Workflow: 1, Name: "Test", Status: "in_progress"}, {ID: 2, Workflow: 2, Name: "Lint", Status: "completed", Conclusion: "success"},
		{ID: 1, Workflow: 1, Name: "Test", Status: "completed", Conclusion: "failure"}}
	s := pullService(t, g)
	states := func(cs []PullCheck) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.Name+" "+c.State)
		}
		return strings.Join(out, ", ")
	}
	ask := func(tok string) string {
		t.Helper()
		cs, _, err := s.ActionsRuns(t.Context(), tok, "acme/api", "abc")
		if err != nil {
			t.Fatal(err)
		}
		return states(cs)
	}
	for range 3 {
		if got := ask("tok"); got != "Test running, Lint passed" {
			t.Errorf("runs: %s", got)
		}
	}
	if g.NotModified != 2 || g.Tokens["tok"].Core != 4999 {
		t.Errorf("%d not modified, %d left", g.NotModified, g.Tokens["tok"].Core)
	}
	// Another token's answer isn't this one's to reuse.
	ask("other")
	if g.NotModified != 2 {
		t.Error("another token was answered from what the first may read")
	}
	// The ETag is of an old answer now.
	g.Do(func(g *githubtest.GitHub) {
		g.Runs["abc"][0].Status, g.Runs["abc"][0].Conclusion = "completed", "failure"
	})
	if got := ask("tok"); got != "Test failed, Lint passed" || g.NotModified != 2 {
		t.Errorf("after they ended: %s (%d not modified)", got, g.NotModified)
	}
	if got := ask("tok"); got != "Test failed, Lint passed" || g.NotModified != 3 {
		t.Errorf("again: %s (%d not modified)", got, g.NotModified)
	}
	if _, _, err := s.ActionsRuns(t.Context(), "none", "acme/api", "abc"); !errors.Is(err, ErrNoAccess) {
		t.Errorf("a token without Actions: %v", err)
	}
	if _, _, err := s.ActionsRuns(t.Context(), "tok", "acme/gone", "abc"); !errors.Is(err, ErrNoAccess) {
		t.Errorf("a repository that isn't there: %v", err)
	}
}

// What GitHub refuses says whether to come back later, or not at all.
func TestPullRefusals(t *testing.T) {
	g := githubtest.New()
	g.Tokens["out"], g.Tokens["fast"] = &githubtest.Token{}, full()
	g.Tokens["fast"].Secondary = 90
	s := pullService(t, g)
	now := time.Now()
	s.cfg.Now = func() time.Time { return now }
	read := func(tok string) error {
		_, _, err := s.ReadPulls(t.Context(), tok, []PullRef{{"acme/api", 1}})
		return err
	}
	var limit *LimitError
	if err := read("out"); !errors.As(err, &limit) || !limit.Until.Equal(g.Reset) {
		t.Errorf("no requests left: %v", err)
	}
	if err := read("fast"); !errors.As(err, &limit) || !limit.Until.Equal(now.Add(90*time.Second)) {
		t.Errorf("too many at once: %v", err)
	}
	if err := read("bad"); !errors.Is(err, ErrBadToken) {
		t.Errorf("a token GitHub doesn't know: %v", err)
	}
	g.Do(func(g *githubtest.GitHub) { g.Fail = 502 })
	if err := read("fast"); err == nil || errors.Is(err, ErrNoAccess) || errors.As(err, &limit) {
		t.Errorf("GitHub is down: %v", err)
	}
}

func TestJobLog(t *testing.T) {
	g := githubtest.New()
	g.Tokens["tok"] = full("acme/api")
	g.Repos["acme/api"] = &githubtest.Repo{}
	g.Jobs[7] = []githubtest.Job{{ID: 1, Name: "go", Status: "completed", Conclusion: "failure"}, {ID: 2, Name: "web", Status: "completed", Conclusion: "success"}}
	var b strings.Builder
	b.WriteString("\ufeff")
	at := func(line string) { fmt.Fprintf(&b, "2026-12-23T19:20:56.0103647Z %s\n", line) }
	for i := range 40 {
		at(fmt.Sprintf("line %d", i))
	}
	at("\x1b[31m--- FAIL: TestX\x1b[0m\r")
	at(strings.Repeat("x", 100_000))
	at("##[error]Process completed with exit code 1.")
	at("Post job cleanup.")
	at("[command]/usr/bin/git version")
	g.Logs[1], g.Logs[2] = b.String(), "one\ntwo\nthree\n"
	s := pullService(t, g)
	jobs, err := s.FailedJobs(t.Context(), "tok", "acme/api", 7)
	if err != nil || len(jobs) != 1 || jobs[0].Job != 1 || jobs[0].Name != "go" {
		t.Fatalf("failed jobs: %+v, %v", jobs, err)
	}
	log, err := s.JobLog(t.Context(), "tok", "acme/api", 1, 5)
	want := "line 38\nline 39\n--- FAIL: TestX\n" + strings.Repeat("x", maxLogLine) + "…\n##[error]Process completed with exit code 1."
	if err != nil || log != want {
		t.Errorf("log: %q, %v", log, err)
	}
	if log, err := s.JobLog(t.Context(), "tok", "acme/api", 2, 2); err != nil || log != "two\nthree" {
		t.Errorf("a log without an error: %q, %v", log, err)
	}
	if g.LogAuth {
		t.Error("the token went to where GitHub keeps its logs")
	}
	if _, err := s.JobLog(t.Context(), "tok", "acme/api", 3, 5); !errors.Is(err, ErrNoLog) {
		t.Errorf("no log: %v", err)
	}
	// Only over https, but for a stand-in GitHub.
	real := New(Config{UserDir: func(string) string { return "" }})
	for _, u := range []string{"http://logs.example/1", "file:///etc/passwd", "https://u:p@logs.example/1", ""} {
		if _, err := real.logURL(u); err == nil {
			t.Errorf("took a log from %q", u)
		}
	}
}
