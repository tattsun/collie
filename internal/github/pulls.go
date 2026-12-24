package github

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Pull requests: what GitHub says of the pull requests of sessions'
// branches (session/pulls.go says when it is asked, with whose token).
//
// GitHub's API takes 5,000 points an hour from a person, whatever they
// use it with, so Collie asks for many pull requests in one GraphQL
// query: finding those of 25 branches costs one point, and so does
// reading 25. A fine-grained token can't read checks at all, by GraphQL
// or otherwise: for those, the branch's GitHub Actions runs stand in,
// asked with the ETag of the last answer, as an answer that they haven't
// changed isn't counted.
//
// Everything here only reads. What it returns is other people's text
// (titles, check names, links): cleaned of what could disguise it, but
// not to be trusted.

const (
	// pullBatch is how many branches or pull requests one query asks for.
	pullBatch = 25
	// maxConditional is how many answers are kept with their ETag.
	maxConditional = 500
	// maxLog is how much of a job's log is read to find its end.
	maxLog = 64 << 20
	// maxLogLine is how much of each line of a log is kept.
	maxLogLine = 400
)

var (
	// ErrNoAccess: the token can't read this (or it isn't there: GitHub
	// doesn't say which).
	ErrNoAccess = errors.New("this GitHub connection can't read it")
	// ErrNoLog: GitHub has no log of the job (any more).
	ErrNoLog = errors.New("GitHub has no log of it")
)

// LimitError: GitHub takes no more requests with this token until then.
type LimitError struct{ Until time.Time }

func (e *LimitError) Error() string {
	return "GitHub's API limit is used up until " + e.Until.UTC().Format("15:04 UTC")
}

// APILimit is what is left of the hour's requests, as GitHub said with an
// answer (Known: it did).
type APILimit struct {
	Known     bool
	Remaining int
	Reset     time.Time
}

// PullFind asks for the pull requests from Branch of the repository Head
// to the repository Repo (both owner/name): Head's own, or when Head is a
// fork, those to the repository it was forked from.
type PullFind struct{ Repo, Head, Branch string }

// FoundPulls is the answer to a PullFind.
type FoundPulls struct {
	// Err is ErrNoAccess when the repository can't be read.
	Err error
	// Repo is the repository's name now (it may have been renamed),
	// Default its default branch, Parent what it was forked from ("" if
	// it wasn't).
	Repo, Default, Parent string
	// Pulls are the branch's pull requests, newest first. Those from
	// another fork's branch of the same name are left out: anybody can
	// open one.
	Pulls []FoundPull
}

// FoundPull is a pull request of a branch: enough to choose one.
type FoundPull struct {
	Number int
	State  string // PullOpen, PullMerged or PullClosed
	Closed time.Time
}

// PullRef names a pull request.
type PullRef struct {
	Repo   string
	Number int
}

// Pull request states.
const (
	PullOpen   = "open"
	PullMerged = "merged"
	PullClosed = "closed"
)

// Pull is a pull request as GitHub has it now.
type Pull struct {
	// Err is ErrNoAccess when it can't be read; the rest is empty then.
	Err    error
	Number int
	Title  string
	URL    string
	State  string
	Draft  bool
	Head   string // its latest commit
	Base   string // the branch it is to
	// Review is what the reviews of those who may write to the repository
	// come to: ReviewApproved, ReviewChanges, ReviewRequired or "".
	Review string
	// Conflict: it can't be merged as it is.
	Conflict bool
	// Checks are its latest commit's; MoreChecks counts those that are
	// not among them. NoChecks: the token can't read them.
	Checks     []PullCheck
	MoreChecks int
	NoChecks   bool
}

// Pull.Review values.
const (
	ReviewApproved = "approved"
	ReviewChanges  = "changes"
	ReviewRequired = "required"
)

// PullCheck is a check of a commit: a check run, a commit status, or a
// workflow run (ActionsRuns).
type PullCheck struct {
	Name  string
	State string // CheckPassed, CheckFailed, CheckRunning, CheckStopped or CheckSkipped
	URL   string
	// Job is its job in GitHub Actions, whose log JobLog reads; Run the
	// workflow run, whose failed jobs FailedJobs lists (0: neither).
	Job, Run int64
	// Attempt counts the workflow run's attempts (ActionsRuns): run again,
	// it keeps its number.
	Attempt int
}

// PullCheck.State values.
const (
	CheckPassed  = "passed"
	CheckFailed  = "failed"
	CheckRunning = "running" // or waiting to run
	CheckStopped = "stopped" // cancelled, or waits for a person's approval
	CheckSkipped = "skipped"
)

// RepoOf is the repository (owner/name) at a git remote's URL, if it is
// on this GitHub (as OwnerOf); "" for anything else.
func (s *Service) RepoOf(remote string) string {
	owner := s.OwnerOf(remote)
	if owner == "" {
		return ""
	}
	name := strings.TrimRight(strings.TrimSpace(remote), "/")
	name = strings.TrimSuffix(name[strings.LastIndexAny(name, "/:")+1:], ".git")
	if !repoNameRe.MatchString(name) || name == "." || name == ".." {
		return ""
	}
	return owner + "/" + name
}

// FindPulls answers each of qs, in order.
func (s *Service) FindPulls(ctx context.Context, token string, qs []PullFind) ([]FoundPulls, APILimit, error) {
	out := make([]FoundPulls, 0, len(qs))
	var lim APILimit
	for part := range slices.Chunk(qs, pullBatch) {
		q := newQuery()
		for i, f := range part {
			owner, name, _ := strings.Cut(f.Repo, "/")
			fmt.Fprintf(&q.body, "a%d: repository(owner:%s, name:%s) { nameWithOwner parent { nameWithOwner } defaultBranchRef { name } "+
				"pullRequests(headRefName:%s, first:10, orderBy:{field:CREATED_AT, direction:DESC}) { nodes { number state closedAt headRepository { nameWithOwner } } } }\n",
				i, q.str(owner), q.str(name), q.str(f.Branch))
		}
		type node struct {
			Number         int
			State          string
			ClosedAt       time.Time
			HeadRepository *struct{ NameWithOwner string }
		}
		type repo struct {
			NameWithOwner    string
			Parent           *struct{ NameWithOwner string }
			DefaultBranchRef *struct{ Name string }
			PullRequests     struct{ Nodes []*node }
		}
		var data map[string]*repo
		_, l, err := s.graphQL(ctx, token, q, &data)
		lim = l
		if err != nil {
			return nil, lim, err
		}
		for i, f := range part {
			r := data[fmt.Sprintf("a%d", i)]
			if r == nil {
				out = append(out, FoundPulls{Err: ErrNoAccess})
				continue
			}
			fp := FoundPulls{Repo: r.NameWithOwner}
			if r.Parent != nil {
				fp.Parent = r.Parent.NameWithOwner
			}
			if r.DefaultBranchRef != nil {
				fp.Default = r.DefaultBranchRef.Name
			}
			// (The repository by its name now, should it have been renamed.)
			head := f.Head
			if strings.EqualFold(f.Head, f.Repo) {
				head = r.NameWithOwner
			}
			for _, n := range r.PullRequests.Nodes {
				if n == nil || n.HeadRepository == nil || !strings.EqualFold(n.HeadRepository.NameWithOwner, head) {
					continue
				}
				fp.Pulls = append(fp.Pulls, FoundPull{Number: n.Number, State: strings.ToLower(n.State), Closed: n.ClosedAt})
			}
			out = append(out, fp)
		}
	}
	return out, lim, nil
}

const pullFields = `fragment P on PullRequest {
  number title url state isDraft mergeable reviewDecision headRefOid baseRefName
  latestOpinionatedReviews(first:20, writersOnly:true) { nodes { state } }
  statusCheckRollup { contexts(first:100) { totalCount nodes { __typename
    ... on CheckRun { databaseId name status conclusion detailsUrl checkSuite { app { slug } workflowRun { databaseId event workflow { name } } } }
    ... on StatusContext { context state targetUrl }
  } } }
}`

// ReadPulls reads each of refs, in order.
func (s *Service) ReadPulls(ctx context.Context, token string, refs []PullRef) ([]Pull, APILimit, error) {
	out := make([]Pull, 0, len(refs))
	var lim APILimit
	for part := range slices.Chunk(refs, pullBatch) {
		q := newQuery()
		q.tail = pullFields
		for i, r := range part {
			owner, name, _ := strings.Cut(r.Repo, "/")
			fmt.Fprintf(&q.body, "a%d: repository(owner:%s, name:%s) { pullRequest(number:%d) { ...P } }\n", i, q.str(owner), q.str(name), r.Number)
		}
		var data map[string]*struct{ PullRequest *pullNode }
		errs, l, err := s.graphQL(ctx, token, q, &data)
		lim = l
		if err != nil {
			return nil, lim, err
		}
		for i := range part {
			alias := fmt.Sprintf("a%d", i)
			r := data[alias]
			if r == nil || r.PullRequest == nil {
				out = append(out, Pull{Err: ErrNoAccess})
				continue
			}
			p := r.PullRequest.pull()
			if slices.ContainsFunc(errs, func(e graphQLError) bool { return e.at(alias, "statusCheckRollup") }) {
				p.Checks, p.MoreChecks, p.NoChecks = nil, 0, true
			}
			out = append(out, p)
		}
	}
	return out, lim, nil
}

// pullNode is a pull request in GraphQL's answer (pullFields).
type pullNode struct {
	Number                   int
	Title, URL, State        string
	IsDraft                  bool
	Mergeable                string
	ReviewDecision           string
	HeadRefOid, BaseRefName  string
	LatestOpinionatedReviews struct{ Nodes []*struct{ State string } }
	StatusCheckRollup        *struct {
		Contexts struct {
			TotalCount int
			Nodes      []*checkNode
		}
	}
}

type checkNode struct {
	Typename string `json:"__typename"`
	// A check run's.
	DatabaseID                           int64 `json:"databaseId"`
	Name, Status, Conclusion, DetailsURL string
	CheckSuite                           *struct {
		App         *struct{ Slug string }
		WorkflowRun *struct {
			DatabaseID int64 `json:"databaseId"`
			Event      string
			Workflow   *struct{ Name string }
		}
	}
	// A commit status's.
	Context, State, TargetURL string
}

func (n *pullNode) pull() Pull {
	p := Pull{Number: n.Number, Title: clean(n.Title, 200), URL: webURL(n.URL), State: strings.ToLower(n.State), Draft: n.IsDraft,
		Head: n.HeadRefOid, Base: n.BaseRefName, Conflict: n.Mergeable == "CONFLICTING"}
	switch n.ReviewDecision {
	case "APPROVED":
		p.Review = ReviewApproved
	case "CHANGES_REQUESTED":
		p.Review = ReviewChanges
	case "REVIEW_REQUIRED":
		p.Review = ReviewRequired
	default:
		// No review is required, so GitHub decides nothing: what the
		// reviewers who may write there last said.
		for _, r := range n.LatestOpinionatedReviews.Nodes {
			switch {
			case r == nil:
			case r.State == "CHANGES_REQUESTED":
				p.Review = ReviewChanges
			case r.State == "APPROVED" && p.Review == "":
				p.Review = ReviewApproved
			}
		}
	}
	if n.StatusCheckRollup == nil {
		return p
	}
	// A check run again is there again: the latest of each counts.
	latest := map[string]int{}
	seen := 0
	for _, c := range n.StatusCheckRollup.Contexts.Nodes {
		if c == nil {
			// (What GitHub leaves of a check the token can't read.)
			p.Checks, p.MoreChecks, p.NoChecks = nil, 0, true
			return p
		}
		seen++
		x, key := c.check()
		if i, ok := latest[key]; ok {
			if x.Job >= p.Checks[i].Job {
				p.Checks[i] = x
			}
			continue
		}
		latest[key] = len(p.Checks)
		p.Checks = append(p.Checks, x)
	}
	p.MoreChecks = max(n.StatusCheckRollup.Contexts.TotalCount-seen, 0)
	return p
}

// check is the check, and what tells it from the others of its commit.
func (c *checkNode) check() (PullCheck, string) {
	if c.Typename == "StatusContext" {
		x := PullCheck{Name: clean(c.Context, 100), URL: webURL(c.TargetURL), State: CheckRunning}
		switch c.State {
		case "SUCCESS":
			x.State = CheckPassed
		case "FAILURE", "ERROR":
			x.State = CheckFailed
		}
		return x, "status\x00" + c.Context
	}
	x := PullCheck{Name: clean(c.Name, 100), URL: webURL(c.DetailsURL), State: checkState(c.Status, c.Conclusion)}
	key := "run\x00" + c.Name
	if cs := c.CheckSuite; cs != nil {
		if cs.App != nil {
			key += "\x00" + cs.App.Slug
			if cs.App.Slug == "github-actions" {
				x.Job = c.DatabaseID // (a job's check run has the job's id)
			}
		}
		if wr := cs.WorkflowRun; wr != nil {
			x.Run = wr.DatabaseID
			key += "\x00" + wr.Event
			if wr.Workflow != nil {
				key += "\x00" + wr.Workflow.Name
				if wr.Workflow.Name != "" && wr.Workflow.Name != c.Name {
					x.Name = clean(wr.Workflow.Name+" / "+c.Name, 140)
				}
			}
		}
	}
	return x, key
}

// checkState is a check or workflow run's state, from GitHub's status and
// conclusion (in either case: GraphQL shouts them, REST doesn't).
func checkState(status, conclusion string) string {
	if !strings.EqualFold(status, "completed") {
		return CheckRunning
	}
	switch strings.ToLower(conclusion) {
	case "success":
		return CheckPassed
	case "failure", "timed_out", "startup_failure":
		return CheckFailed
	case "neutral", "skipped":
		return CheckSkipped
	}
	return CheckStopped // cancelled, action_required, stale
}

// ActionsRuns are the latest GitHub Actions runs of a commit, as checks:
// for a token that can't read checks. An answer that hasn't changed since
// the last isn't counted by GitHub.
func (s *Service) ActionsRuns(ctx context.Context, token, repo, commit string) ([]PullCheck, APILimit, error) {
	q := url.Values{"head_sha": {commit}, "per_page": {"50"}, "exclude_pull_requests": {"true"}}
	return s.conditional(ctx, token, repoPath(repo)+"/actions/runs?"+q.Encode(), func(b []byte) ([]PullCheck, error) {
		var r struct {
			WorkflowRuns []struct {
				ID         int64  `json:"id"`
				WorkflowID int64  `json:"workflow_id"`
				Attempt    int    `json:"run_attempt"`
				Name       string `json:"name"`
				Event      string `json:"event"`
				Status     string `json:"status"`
				Conclusion string `json:"conclusion"`
				HTMLURL    string `json:"html_url"`
			} `json:"workflow_runs"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		out := []PullCheck{}
		seen := map[string]bool{}
		for _, w := range r.WorkflowRuns { // (newest first)
			key := fmt.Sprint(w.WorkflowID, w.Event)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, PullCheck{Name: clean(w.Name, 100), State: checkState(w.Status, w.Conclusion), URL: webURL(w.HTMLURL), Run: w.ID, Attempt: w.Attempt})
		}
		return out, nil
	})
}

// FailedJobs are the failed jobs of a workflow run's latest attempt.
func (s *Service) FailedJobs(ctx context.Context, token, repo string, run int64) ([]PullCheck, error) {
	var r struct {
		Jobs []struct {
			ID           int64  `json:"id"`
			Name         string `json:"name"`
			WorkflowName string `json:"workflow_name"`
			Status       string `json:"status"`
			Conclusion   string `json:"conclusion"`
			HTMLURL      string `json:"html_url"`
		} `json:"jobs"`
	}
	resp, err := s.get(ctx, token, fmt.Sprintf("%s/actions/runs/%d/jobs?filter=latest&per_page=100", repoPath(repo), run), "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&r); err != nil {
		return nil, err
	}
	var out []PullCheck
	for _, j := range r.Jobs {
		if checkState(j.Status, j.Conclusion) != CheckFailed {
			continue
		}
		name := j.Name
		if j.WorkflowName != "" && j.WorkflowName != j.Name {
			name = j.WorkflowName + " / " + j.Name
		}
		out = append(out, PullCheck{Name: clean(name, 140), State: CheckFailed, URL: webURL(j.HTMLURL), Job: j.ID, Run: run})
	}
	return out, nil
}

// JobLog is the last lines (at most n) of what a failed job of GitHub
// Actions printed, up to its last error: what follows that is the runner
// tidying up. Times and colors are taken out of them.
func (s *Service) JobLog(ctx context.Context, token, repo string, job int64, n int) (string, error) {
	resp, err := s.get(ctx, token, fmt.Sprintf("%s/actions/jobs/%d/logs", repoPath(repo), job), "")
	if errors.Is(err, ErrNoAccess) {
		return "", ErrNoLog
	}
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 == 3 {
		// The log is in a store elsewhere, whose link says all it needs:
		// the token stays with GitHub.
		at, err := s.logURL(resp.Header.Get("Location"))
		if err != nil {
			return "", err
		}
		req, err := http.NewRequestWithContext(ctx, "GET", at, nil)
		if err != nil {
			return "", ErrNoLog
		}
		req.Header.Set("User-Agent", "Collie")
		lr, err := s.noRedirects().Do(req)
		if err != nil {
			return "", fmt.Errorf("couldn't read the log: %w", withoutURL(err))
		}
		defer lr.Body.Close()
		if lr.StatusCode != http.StatusOK {
			return "", ErrNoLog
		}
		return logTail(io.LimitReader(lr.Body, maxLog), n)
	}
	return logTail(io.LimitReader(resp.Body, maxLog), n)
}

// logURL checks where GitHub says a log is: over https, as GitHub itself
// is (a stand-in for it in tests may not be).
func (s *Service) logURL(loc string) (string, error) {
	u, err := url.Parse(loc)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && !strings.HasPrefix(s.cfg.API, "http://")) {
		return "", ErrNoLog
	}
	return u.String(), nil
}

// withoutURL is a failed request's error without its URL, which for a log
// is all it takes to read it.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func logTail(r io.Reader, n int) (string, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	var last, atError []string
	for {
		line, err := br.ReadSlice('\n')
		if len(line) > 0 {
			long := errors.Is(err, bufio.ErrBufferFull)
			text, isError := logLine(line)
			last = append(last, text)
			if len(last) > n {
				last = last[1:]
			}
			if isError {
				atError = slices.Clone(last)
			}
			for long { // the rest of a very long line
				_, err = br.ReadSlice('\n')
				long = errors.Is(err, bufio.ErrBufferFull)
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("couldn't read the log: %w", withoutURL(err))
		}
	}
	if atError != nil {
		last = atError
	}
	return strings.Trim(strings.Join(last, "\n"), "\n"), nil
}

// logLine is a line of a job's log as people read it, and whether it is
// one of its errors.
func logLine(b []byte) (string, bool) {
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	if t, rest, ok := bytes.Cut(b, []byte(" ")); ok && len(t) > 20 && t[len(t)-1] == 'Z' && t[10] == 'T' {
		b = rest // 2026-12-23T19:20:56.0103647Z
	}
	s := ansiRe.ReplaceAllString(strings.ToValidUTF8(string(b), "�"), "")
	_, isError := strings.CutPrefix(s, "##[error]")
	s = strings.TrimRight(strings.Map(func(r rune) rune {
		if r == '\t' {
			return r
		}
		return visible(r)
	}, s), " \t")
	if r := []rune(s); len(r) > maxLogLine {
		s = string(r[:maxLogLine]) + "…"
	}
	return s, isError
}

// ansiRe matches the terminal's color and cursor codes.
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

// ---- asking ----

func repoPath(repo string) string {
	owner, name, _ := strings.Cut(repo, "/")
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

// noRedirects is the client without following redirects: where GitHub
// sends a request on to is looked at first.
func (s *Service) noRedirects() *http.Client {
	c := *s.cfg.Client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// get asks for path, with the ETag of the last answer if etag is set. The
// answer is a success, "not modified" or a redirect; anything else is an
// error (ErrNoAccess, ErrBadToken, a LimitError or another).
func (s *Service) get(ctx context.Context, token, path, etag string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", s.cfg.API+path, nil)
	if err != nil {
		return nil, err
	}
	setHeaders(req)
	req.Header.Set("Authorization", "Bearer "+token)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := s.noRedirects().Do(req)
	if err != nil {
		return nil, err
	}
	if c := resp.StatusCode; c/100 == 2 || c == http.StatusNotModified || c == http.StatusFound || c == http.StatusTemporaryRedirect {
		return resp, nil
	}
	defer resp.Body.Close()
	return nil, s.refused(resp)
}

// refused is why GitHub refused a request.
func (s *Service) refused(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var e struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(b, &e)
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return ErrBadToken
	case http.StatusForbidden, http.StatusTooManyRequests:
		if until, ok := s.limitedUntil(resp, e.Message); ok {
			return &LimitError{until}
		}
		return ErrNoAccess
	case http.StatusNotFound, http.StatusGone, http.StatusUnavailableForLegalReasons:
		return ErrNoAccess
	}
	return &apiError{resp.StatusCode, e.Message}
}

// limitedUntil tells a refusal for asking too much from one for asking
// what the token may not read: both can be a 403.
func (s *Service) limitedUntil(resp *http.Response, msg string) (time.Time, bool) {
	now := s.cfg.Now()
	if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n >= 0 {
		return now.Add(time.Duration(max(n, 1)) * time.Second), true
	}
	if l := limitOf(resp); l.Known && l.Remaining == 0 {
		return l.Reset, true
	}
	if resp.StatusCode == http.StatusTooManyRequests || strings.Contains(strings.ToLower(msg), "rate limit") {
		return now.Add(time.Minute), true // as GitHub asks when it doesn't say
	}
	return time.Time{}, false
}

func limitOf(resp *http.Response) APILimit {
	n, err := strconv.Atoi(resp.Header.Get("X-RateLimit-Remaining"))
	at, err2 := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64)
	if err != nil || err2 != nil {
		return APILimit{}
	}
	return APILimit{Known: true, Remaining: n, Reset: time.Unix(at, 0)}
}

// condAnswer is an answer kept with its ETag.
type condAnswer struct {
	etag   string
	checks []PullCheck
	at     time.Time
}

// conditional asks for path with the ETag of its last answer, and gives
// that answer again while GitHub says it holds.
func (s *Service) conditional(ctx context.Context, token, path string, read func([]byte) ([]PullCheck, error)) ([]PullCheck, APILimit, error) {
	// (By token: what one may read, another may not.)
	sum := sha256.Sum256([]byte(token + "\x00" + path))
	key := hex.EncodeToString(sum[:])
	s.mu.Lock()
	old, had := s.cond[key]
	s.mu.Unlock()
	resp, err := s.get(ctx, token, path, old.etag)
	if err != nil {
		return nil, APILimit{}, err
	}
	defer resp.Body.Close()
	lim := limitOf(resp)
	switch {
	case resp.StatusCode == http.StatusNotModified && had:
		old.at = s.cfg.Now()
	case resp.StatusCode == http.StatusOK:
		b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return nil, lim, err
		}
		checks, err := read(b)
		if err != nil {
			return nil, lim, fmt.Errorf("GitHub's answer: %w", err)
		}
		old = condAnswer{etag: resp.Header.Get("ETag"), checks: checks, at: s.cfg.Now()}
	default:
		return nil, lim, &apiError{status: resp.StatusCode}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cond == nil {
		s.cond = map[string]condAnswer{}
	}
	s.cond[key] = old
	if len(s.cond) > maxConditional {
		oldest := key
		for k, a := range s.cond {
			if a.at.Before(s.cond[oldest].at) {
				oldest = k
			}
		}
		delete(s.cond, oldest)
	}
	return slices.Clone(old.checks), lim, nil
}

// query is a GraphQL query being put together. Names and branches go in
// as variables, never into its text.
type query struct {
	body strings.Builder
	tail string
	vars map[string]string
}

func newQuery() *query { return &query{vars: map[string]string{}} }

// str is a variable with the value v.
func (q *query) str(v string) string {
	k := fmt.Sprintf("v%d", len(q.vars))
	q.vars[k] = v
	return "$" + k
}

func (q *query) text() string {
	decl := make([]string, len(q.vars))
	for i := range decl {
		decl[i] = fmt.Sprintf("$v%d:String!", i)
	}
	return "query(" + strings.Join(decl, ",") + ") {\n" + q.body.String() + "}\n" + q.tail
}

type graphQLError struct {
	Type    string `json:"type"`
	Path    []any  `json:"path"`
	Message string `json:"message"`
}

// at reports whether the error is about field, somewhere in what was
// asked for as alias.
func (e graphQLError) at(alias, field string) bool {
	return len(e.Path) > 0 && e.Path[0] == any(alias) && slices.Contains(e.Path, any(field))
}

// graphQL asks q and reads its data into out. What GitHub couldn't answer
// of it is null there, and in the errors.
func (s *Service) graphQL(ctx context.Context, token string, q *query, out any) ([]graphQLError, APILimit, error) {
	b, _ := json.Marshal(map[string]any{"query": q.text(), "variables": q.vars})
	req, err := http.NewRequestWithContext(ctx, "POST", s.cfg.API+"/graphql", bytes.NewReader(b))
	if err != nil {
		return nil, APILimit{}, err
	}
	setHeaders(req)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.noRedirects().Do(req)
	if err != nil {
		return nil, APILimit{}, err
	}
	defer resp.Body.Close()
	lim := limitOf(resp)
	if resp.StatusCode != http.StatusOK {
		return nil, lim, s.refused(resp)
	}
	var r struct {
		Data   json.RawMessage `json:"data"`
		Errors []graphQLError  `json:"errors"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&r); err != nil {
		return nil, lim, fmt.Errorf("GitHub's answer: %w", err)
	}
	for _, e := range r.Errors {
		if e.Type == "RATE_LIMITED" || e.Type == "RATE_LIMIT" {
			until := s.cfg.Now().Add(time.Minute)
			if lim.Known && lim.Remaining == 0 {
				until = lim.Reset
			}
			return nil, lim, &LimitError{until}
		}
	}
	if len(r.Data) == 0 || string(r.Data) == "null" {
		msg := "no data"
		if len(r.Errors) > 0 {
			msg = r.Errors[0].Message
		}
		return nil, lim, &apiError{resp.StatusCode, clean(msg, 200)}
	}
	if err := json.Unmarshal(r.Data, out); err != nil {
		return nil, lim, fmt.Errorf("GitHub's answer: %w", err)
	}
	return r.Errors, lim, nil
}

// ---- other people's text ----

// visible drops the characters that would disguise text: controls, and
// those that turn its direction or don't show.
func visible(r rune) rune {
	switch {
	case unicode.IsControl(r), r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2060 && r <= 0x206f, r == 0xfeff, r >= 0xe0000 && r <= 0xe007f:
		return -1
	}
	return r
}

// clean is s on one line, without what would disguise it, at most n
// characters long.
func clean(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Map(visible, strings.ToValidUTF8(s, "�"))
	if r := []rune(s); len(r) > n {
		s = string(r[:n-1]) + "…"
	}
	return s
}

// webURL is raw if it is a web address (a check's link is whatever the
// one who reported it wrote), "" if not.
func webURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 500 || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return ""
	}
	return clean(u.String(), 500)
}
