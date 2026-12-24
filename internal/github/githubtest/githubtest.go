// Package githubtest is a stand-in for the parts of GitHub's API that say
// how pull requests stand (package github, pulls.go), for tests.
package githubtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GitHub is the stand-in. Change it only through Do.
type GitHub struct {
	mu sync.Mutex
	// Repos by owner/name.
	Repos map[string]*Repo
	// Tokens are those it takes; others get a 401.
	Tokens map[string]*Token
	// Runs are the workflow runs of a commit, Jobs those of a run, Logs
	// the logs of a job.
	Runs map[string][]Run
	Jobs map[int64][]Job
	Logs map[int64]string
	// Fail, if set, is the status every request gets.
	Fail int
	// Reset is when the hour of every token ends.
	Reset time.Time

	// What it was asked: GraphQL queries, REST requests, those of them it
	// answered with "not modified", and logs read from the store.
	Queries, Rest, NotModified, LogReads int
	// Finds counts the branches asked about, Reads the pull requests.
	Finds, Reads int
	// LogAuth is set if a token went to the logs' store.
	LogAuth bool
}

// Token is what a token may do.
type Token struct {
	Repos []string // those it reads (besides public ones)
	// NoChecks: it can't read checks (a fine-grained token); NoActions:
	// nor workflow runs.
	NoChecks, NoActions bool
	// GraphQL and Core are what is left of the hour of each API.
	GraphQL, Core int
	// Secondary: it asked too much at once (a 403 with Retry-After).
	Secondary int
}

// Repo is a repository.
type Repo struct {
	Public  bool
	Parent  string
	Default string // "main" if not set
	Pulls   []*Pull
}

// Pull is a pull request.
type Pull struct {
	Number              int
	Title, Branch, Head string
	From                string // the repository of its branch ("" the same)
	State               string // OPEN (if not set), MERGED or CLOSED
	Base                string // "main" if not set
	Draft               bool
	Mergeable, Decision string
	Reviews             []string
	Closed              time.Time
	Checks              []Check
	MoreChecks          int
}

// Check is a check run of GitHub Actions, or with Status "context", a
// commit status whose state is Conclusion.
type Check struct {
	ID, Run            int64
	Workflow, Name     string
	Status, Conclusion string
	App, URL           string
}

// Run is a workflow run, Job a job of one.
type Run struct {
	ID                       int64
	Workflow                 int64
	Attempt                  int
	Name, Status, Conclusion string
}

type Job struct {
	ID                       int64
	Name, Status, Conclusion string
}

// New is a stand-in with nothing in it.
func New() *GitHub {
	return &GitHub{Repos: map[string]*Repo{}, Tokens: map[string]*Token{}, Runs: map[string][]Run{}, Jobs: map[int64][]Job{}, Logs: map[int64]string{},
		Reset: time.Now().Add(time.Hour).Truncate(time.Second)}
}

// Do changes or reads the stand-in while it serves nobody.
func (g *GitHub) Do(f func(*GitHub)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f(g)
}

var (
	findRe = regexp.MustCompile(`(?m)^(a\d+): repository\(owner:\$(v\d+), name:\$(v\d+)\) .*headRefName:\$(v\d+)`)
	readRe = regexp.MustCompile(`(?m)^(a\d+): repository\(owner:\$(v\d+), name:\$(v\d+)\) \{ pullRequest\(number:(\d+)\)`)
	runsRe = regexp.MustCompile(`^/repos/([^/]+/[^/]+)/actions/runs$`)
	jobsRe = regexp.MustCompile(`^/repos/([^/]+/[^/]+)/actions/runs/(\d+)/jobs$`)
	logsRe = regexp.MustCompile(`^/repos/([^/]+/[^/]+)/actions/jobs/(\d+)/logs$`)
)

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": msg})
}

func (g *GitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if id, ok := strings.CutPrefix(r.URL.Path, "/log-store/"); ok {
		g.LogReads++
		g.LogAuth = g.LogAuth || r.Header.Get("Authorization") != ""
		n, _ := strconv.ParseInt(id, 10, 64)
		_, _ = w.Write([]byte(g.Logs[n]))
		return
	}
	if g.Fail != 0 {
		fail(w, g.Fail, "Server Error")
		return
	}
	t := g.Tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	if t == nil {
		fail(w, 401, "Bad credentials")
		return
	}
	if t.Secondary > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(t.Secondary))
		fail(w, 403, "You have exceeded a secondary rate limit.")
		return
	}
	left := &t.Core
	if r.URL.Path == "/graphql" {
		left = &t.GraphQL
	}
	limit := func() {
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(max(*left, 0)))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(g.Reset.Unix(), 10))
	}
	if *left <= 0 {
		limit()
		fail(w, 403, "API rate limit exceeded for user ID 42.")
		return
	}
	if r.URL.Path == "/graphql" {
		*left--
		limit()
		g.graphQL(w, r, t)
		return
	}
	g.Rest++
	g.rest(w, r, t, left, limit)
}

func (g *GitHub) repo(t *Token, name string) *Repo {
	for n, r := range g.Repos {
		if strings.EqualFold(n, name) && (r.Public || slices.Contains(t.Repos, n)) {
			return r
		}
	}
	return nil
}

func or(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func (g *GitHub) graphQL(w http.ResponseWriter, r *http.Request, t *Token) {
	g.Queries++
	var q struct {
		Query     string            `json:"query"`
		Variables map[string]string `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
		fail(w, 400, "Problems parsing JSON")
		return
	}
	data := map[string]any{}
	errs := []any{}
	missing := func(alias, name string) {
		data[alias] = nil
		errs = append(errs, map[string]any{"type": "NOT_FOUND", "path": []any{alias}, "message": "Could not resolve to a Repository with the name '" + name + "'."})
	}
	for _, m := range findRe.FindAllStringSubmatch(q.Query, -1) {
		g.Finds++
		name := q.Variables[m[2]] + "/" + q.Variables[m[3]]
		rp := g.repo(t, name)
		if rp == nil {
			missing(m[1], name)
			continue
		}
		nodes := []any{}
		for i := len(rp.Pulls) - 1; i >= 0; i-- { // newest first
			p := rp.Pulls[i]
			if p.Branch != q.Variables[m[4]] {
				continue
			}
			n := map[string]any{"number": p.Number, "state": or(p.State, "OPEN"), "closedAt": nil, "headRepository": map[string]any{"nameWithOwner": or(p.From, name)}}
			if !p.Closed.IsZero() {
				n["closedAt"] = p.Closed.UTC().Format(time.RFC3339)
			}
			nodes = append(nodes, n)
		}
		a := map[string]any{"nameWithOwner": name, "parent": nil, "defaultBranchRef": map[string]any{"name": or(rp.Default, "main")}, "pullRequests": map[string]any{"nodes": nodes}}
		if rp.Parent != "" {
			a["parent"] = map[string]any{"nameWithOwner": rp.Parent}
		}
		data[m[1]] = a
	}
	for _, m := range readRe.FindAllStringSubmatch(q.Query, -1) {
		g.Reads++
		name := q.Variables[m[2]] + "/" + q.Variables[m[3]]
		num, _ := strconv.Atoi(m[4])
		rp := g.repo(t, name)
		if rp == nil {
			missing(m[1], name)
			continue
		}
		i := slices.IndexFunc(rp.Pulls, func(p *Pull) bool { return p.Number == num })
		if i < 0 {
			data[m[1]] = map[string]any{"pullRequest": nil}
			errs = append(errs, map[string]any{"type": "NOT_FOUND", "path": []any{m[1], "pullRequest"}, "message": "Could not resolve to a PullRequest."})
			continue
		}
		p := rp.Pulls[i]
		reviews := []any{}
		for _, x := range p.Reviews {
			reviews = append(reviews, map[string]any{"state": x})
		}
		var decision any
		if p.Decision != "" {
			decision = p.Decision
		}
		n := map[string]any{"number": p.Number, "title": p.Title, "url": fmt.Sprintf("https://github.com/%s/pull/%d", name, p.Number), "state": or(p.State, "OPEN"),
			"isDraft": p.Draft, "mergeable": or(p.Mergeable, "MERGEABLE"), "reviewDecision": decision, "headRefOid": p.Head, "baseRefName": or(p.Base, "main"),
			"latestOpinionatedReviews": map[string]any{"nodes": reviews}, "statusCheckRollup": nil}
		if len(p.Checks) > 0 {
			nodes := []any{}
			for i, c := range p.Checks {
				if t.NoChecks {
					nodes = append(nodes, nil)
					errs = append(errs, map[string]any{"type": "FORBIDDEN", "path": []any{m[1], "pullRequest", "statusCheckRollup", "contexts", "nodes", i},
						"message": "Resource not accessible by personal access token"})
					continue
				}
				nodes = append(nodes, c.node(name))
			}
			n["statusCheckRollup"] = map[string]any{"contexts": map[string]any{"totalCount": len(p.Checks) + p.MoreChecks, "nodes": nodes}}
		}
		data[m[1]] = map[string]any{"pullRequest": n}
	}
	out := map[string]any{"data": data}
	if len(errs) > 0 {
		out["errors"] = errs
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (c Check) node(repo string) map[string]any {
	if c.Status == "context" {
		return map[string]any{"__typename": "StatusContext", "context": c.Name, "state": c.Conclusion, "targetUrl": c.URL}
	}
	var conclusion any
	if c.Conclusion != "" {
		conclusion = c.Conclusion
	}
	suite := map[string]any{"app": map[string]any{"slug": or(c.App, "github-actions")}, "workflowRun": nil}
	if c.Run != 0 {
		suite["workflowRun"] = map[string]any{"databaseId": c.Run, "event": "pull_request", "workflow": map[string]any{"name": c.Workflow}}
	}
	return map[string]any{"__typename": "CheckRun", "databaseId": c.ID, "name": c.Name, "status": or(c.Status, "COMPLETED"), "conclusion": conclusion,
		"detailsUrl": or(c.URL, fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", repo, c.Run, c.ID)), "checkSuite": suite}
}

func (g *GitHub) rest(w http.ResponseWriter, r *http.Request, t *Token, left *int, limit func()) {
	send := func(v any) {
		b, _ := json.Marshal(v)
		etag := fmt.Sprintf(`W/"%x"`, len(b)*31+int(sum(b)))
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			g.NotModified++
			limit()
			w.WriteHeader(http.StatusNotModified)
			return
		}
		*left--
		limit()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	}
	at := func(re *regexp.Regexp) ([]string, bool) {
		m := re.FindStringSubmatch(r.URL.Path)
		return m, m != nil && !t.NoActions && g.repo(t, m[1]) != nil
	}
	if m, ok := at(runsRe); ok {
		runs := []any{}
		for _, x := range g.Runs[r.URL.Query().Get("head_sha")] {
			runs = append(runs, map[string]any{"id": x.ID, "workflow_id": x.Workflow, "run_attempt": max(x.Attempt, 1), "name": x.Name, "event": "pull_request",
				"status": x.Status, "conclusion": x.Conclusion, "html_url": fmt.Sprintf("https://github.com/%s/actions/runs/%d", m[1], x.ID)})
		}
		send(map[string]any{"total_count": len(runs), "workflow_runs": runs})
		return
	}
	if m, ok := at(jobsRe); ok {
		id, _ := strconv.ParseInt(m[2], 10, 64)
		jobs := []any{}
		for _, x := range g.Jobs[id] {
			jobs = append(jobs, map[string]any{"id": x.ID, "name": x.Name, "status": x.Status, "conclusion": x.Conclusion,
				"html_url": fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", m[1], id, x.ID)})
		}
		send(map[string]any{"total_count": len(jobs), "jobs": jobs})
		return
	}
	if m, ok := at(logsRe); ok {
		id, _ := strconv.ParseInt(m[2], 10, 64)
		if _, ok := g.Logs[id]; ok {
			*left--
			limit()
			http.Redirect(w, r, fmt.Sprintf("http://%s/log-store/%d", r.Host, id), http.StatusFound)
			return
		}
	}
	*left--
	limit()
	if t.NoActions {
		fail(w, 403, "Resource not accessible by personal access token")
		return
	}
	fail(w, 404, "Not Found")
}

func sum(b []byte) (n uint32) {
	for _, x := range b {
		n = n*16777619 ^ uint32(x)
	}
	return n
}
