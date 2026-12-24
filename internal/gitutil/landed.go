package gitutil

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Commits that came onto a repository's default branch, for the issues
// they say they close ("Closes API-41", as GitHub's "Fixes #12").

// LandedOpts asks Landed about the commits on the default branch.
type LandedOpts struct {
	// Fetch updates the remote-tracking branches first (best effort), as
	// for WorktreeStates.
	Fetch bool `json:"fetch,omitempty"`
	// Since is the default branch's tip when it was last looked at: only
	// the commits since then count. Without it, or when the repository no
	// longer has that commit, those committed after After (Unix seconds).
	Since string `json:"since,omitempty"`
	After int64  `json:"after,omitempty"`
	// Max bounds the commits looked at, the newest first (maxLanded at
	// most).
	Max int `json:"max,omitempty"`
}

// Landed is what came onto the default branch.
type Landed struct {
	// Default is the default branch: the remote's (origin/main) when the
	// repository has one, else its own main or master ("" for neither).
	// Tip is its commit now.
	Default    string `json:"default,omitempty"`
	Tip        string `json:"tip,omitempty"`
	Fetched    bool   `json:"fetched,omitempty"`
	FetchError string `json:"fetchError,omitempty"`
	// FromSince: the commits are those since LandedOpts.Since (else since
	// After).
	FromSince bool `json:"fromSince,omitempty"`
	// Commits are those of them that say they close something, newest
	// first.
	Commits []LandedCommit `json:"commits"`
	// More: there were more commits than Max; the older ones weren't
	// looked at.
	More bool `json:"more,omitempty"`
}

// LandedCommit is a commit that says it closes issues.
type LandedCommit struct {
	Hash   string `json:"hash"`
	Author string `json:"author,omitempty"`
	// Time is when it was committed (Unix seconds).
	Time    int64  `json:"time"`
	Subject string `json:"subject,omitempty"`
	// Refs are the keys it closes (ClosingRefs).
	Refs []string `json:"refs"`
}

const (
	maxLanded        = 1000
	maxLandedMessage = 64 << 10 // of a message, what is read for keys
	maxLandedSubject = 200
	maxClosingRefs   = 100
)

// closingRe finds "Closes API-41", "fixes: api-41, API-42 and API-43",
// "Resolved API-41" (any case): a keyword, then one key or a list of them
// on the same line.
var (
	closingRe = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\b(?::[ \t]*|[ \t]+)(` + landedKey + `(?:` + landedSep + landedKey + `)*)`)
	keyRe     = regexp.MustCompile(`(?i)` + landedKey)
)

const (
	landedKey = `\b[a-z][a-z0-9]*-[0-9]+\b`
	landedSep = `(?:[ \t]*,[ \t]*(?:and[ \t]+)?|[ \t]*&[ \t]*|[ \t]+and[ \t]+|[ \t]+)`
)

// ClosingRefs are the issue keys a commit message says it closes, upper
// case, each once, in the order written: after Close, Closes, Closed, Fix,
// Fixes, Fixed, Resolve, Resolves or Resolved (any case, an optional
// colon), one key or a list of them (commas, "and", "&").
func ClosingRefs(msg string) []string {
	if len(msg) > maxLandedMessage {
		msg = msg[:maxLandedMessage]
	}
	var out []string
	for _, m := range closingRe.FindAllStringSubmatch(msg, -1) {
		for _, k := range keyRe.FindAllString(m[1], -1) {
			k = strings.ToUpper(k)
			if !slices.Contains(out, k) && len(out) < maxClosingRefs {
				out = append(out, k)
			}
		}
	}
	return out
}

// LandedCommits lists the commits that came onto repo's default branch
// (see LandedOpts) and say they close issues, after fetching if asked (env
// goes to the fetch). Only reads, besides the fetch: guarded as Diff is.
func LandedCommits(repo string, env []string, o LandedOpts) (Landed, error) {
	res := Landed{Commits: []LandedCommit{}}
	if !IsRepo(repo) && !isBare(repo) {
		return res, ErrNoRepo
	}
	if o.Max <= 0 || o.Max > maxLanded {
		o.Max = maxLanded
	}
	if o.Fetch {
		res.Fetched, res.FetchError = fetchDefault(repo, env)
	}
	c, cancel := ctx(2 * time.Minute)
	defer cancel()
	g := guard(c, repo)
	// The remote's branch when there is one: the repository's own main
	// may hold what was never pushed (an agent can move it).
	res.Default, res.Tip = g.upstream(c, repo)
	if res.Tip == "" {
		for _, b := range []string{"main", "master"} {
			if out, err := g.run(c, repo, "rev-parse", "--verify", "-q", "refs/heads/"+b+"^{commit}"); err == nil {
				res.Default, res.Tip = b, strings.TrimSpace(out)
				break
			}
		}
	}
	if res.Tip == "" {
		return res, nil
	}
	args := []string{"log", "-z", "--no-color", "--encoding=UTF-8", "--format=%H%x1f%an%x1f%ct%x1f%B", "--max-count=" + strconv.Itoa(o.Max+1), res.Tip}
	if o.Since != "" && isCommitID(o.Since) {
		if _, err := g.run(c, repo, "rev-parse", "--verify", "-q", o.Since+"^{commit}"); err == nil {
			res.FromSince = true
			args = append(args, "^"+o.Since)
		}
	}
	if !res.FromSince {
		args = append(args, "--since=@"+strconv.FormatInt(max(o.After, 0), 10))
	}
	out, err := g.run(c, repo, append(args, "--")...)
	if err != nil {
		return res, err
	}
	n := 0
	for _, rec := range strings.Split(out, "\x00") {
		f := strings.SplitN(strings.TrimLeft(rec, "\n"), "\x1f", 4)
		if len(f) < 4 || !isCommitID(f[0]) {
			continue
		}
		if n++; n > o.Max {
			res.More = true
			break
		}
		refs := ClosingRefs(f[3])
		if len(refs) == 0 {
			continue
		}
		at, _ := strconv.ParseInt(f[2], 10, 64)
		subject, _, _ := strings.Cut(strings.TrimSpace(f[3]), "\n")
		res.Commits = append(res.Commits, LandedCommit{Hash: f[0], Author: clipRunes(f[1], 100), Time: at, Subject: clipRunes(strings.TrimSpace(subject), maxLandedSubject), Refs: refs})
	}
	return res, nil
}

// clipRunes cuts s to at most n characters, as valid UTF-8.
func clipRunes(s string, n int) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
