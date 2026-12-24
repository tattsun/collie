package session

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
)

// Issues closed by commits. A commit that comes onto a project's default
// branch saying it closes one of the project's issues ("Closes API-41",
// or Fixes, Resolves: see gitutil.ClosingRefs) marks that issue Done, as
// GitHub's "Fixes #12" closes an issue. Only the project's own keys count:
// a commit never closes another project's issues.
//
// Collie looks along with the merges (watchMerges): every mergeEvery, and
// soon after a session of an issue ends its turn, in each project with
// open issues whose repository it can read now (an isolated project's only
// while a container of it runs: looking never starts one). It fetches the
// remote at most every landedFetchEvery (merges, starting sessions and
// archiving fetch it too), and goes by what came onto the default branch
// since it last looked (Store.LandedTip); the first time, by the commits
// of the last landedFirst.
//
// Whoever can put a commit on the default branch can so mark the project's
// issues Done: people who merge pull requests, and agents that push there
// (or, in an isolated project, rewrite what its container's repository
// says the remote has). The history and the audit log say which commit,
// by whom, did it.

const (
	// landedFirst: at the first look at a project, the commits of this
	// long before (and after its oldest open issue was made) count.
	landedFirst = 14 * 24 * time.Hour
	// landedSlack allows for clocks that differ: a commit made a little
	// before its issue (by the clock of whoever made it) still closes it.
	landedSlack = 10 * time.Minute
	// landedMax bounds the commits looked at in one go, the newest first.
	landedMax = 500
	// landedFetchEvery: how often checkLanded fetches a project's remote
	// itself. In between, it reads the remote-tracking branch as it is.
	landedFetchEvery = 10 * time.Minute
)

// IssueCommits is an IssueProjects that can also tell what came onto the
// default branch of its projects (see LandedHere on the server running
// them). Without it, commits close the issues of this server's projects
// only.
type IssueCommits interface {
	Landed(p model.Project, o gitutil.LandedOpts) (gitutil.Landed, error)
}

// errLandedNotNow: the project's repository can't be looked at now (no
// container of it runs).
var errLandedNotNow = errors.New("no container of the project runs now")

// checkLanded marks Done the open issues that commits on their project's
// default branch say they close.
func (m *Manager) checkLanded() {
	oldest := map[string]int64{} // project -> when its oldest open issue was made
	for _, x := range m.st.Issues() {
		if issueOpen(x) {
			if at, ok := oldest[x.ProjectID]; !ok || x.CreatedAt < at {
				oldest[x.ProjectID] = x.CreatedAt
			}
		}
	}
	for pid, first := range oldest {
		key := m.st.IssueKey(pid)
		p, ok := m.issueProject(pid)
		if key == "" || !ok || p.Home {
			continue
		}
		after := max(first, time.Now().Add(-landedFirst).UnixMilli()) - landedSlack.Milliseconds()
		fetch := m.landedFetchDue(pid)
		res, err := m.landed(p, gitutil.LandedOpts{Fetch: fetch, Since: m.st.LandedTip(pid), After: after / 1000, Max: landedMax})
		if err != nil || res.Tip == "" {
			continue // (looked at again next time)
		}
		if fetch {
			m.landedMu.Lock()
			m.landedFetched[pid] = time.Now()
			m.landedMu.Unlock()
		}
		m.closeLanded(p, key, res.Commits)
		m.st.SetLandedTip(pid, res.Tip)
	}
}

// landedFetchDue says whether checkLanded should fetch the project's
// remote this time.
func (m *Manager) landedFetchDue(pid string) bool {
	m.landedMu.Lock()
	defer m.landedMu.Unlock()
	if m.landedFetched == nil {
		m.landedFetched = map[string]time.Time{}
	}
	return time.Since(m.landedFetched[pid]) >= landedFetchEvery
}

// landed asks git what came onto the default branch of p: here, or where
// p runs.
func (m *Manager) landed(p model.Project, o gitutil.LandedOpts) (gitutil.Landed, error) {
	if m.landedFor != nil {
		return m.landedFor(p, o)
	}
	if _, here := m.st.Project(p.ID); !here {
		ic, ok := m.issueProjects.(IssueCommits)
		if !ok {
			return gitutil.Landed{}, errLandedNotNow
		}
		return ic.Landed(p, o)
	}
	return m.landedHere(p, o)
}

func (m *Manager) landedHere(p model.Project, o gitutil.LandedOpts) (gitutil.Landed, error) {
	uid, ok := m.landedRunner(p)
	if !ok {
		return gitutil.Landed{}, errLandedNotNow
	}
	return m.git(p, uid, false).Landed(p.Path, o)
}

// LandedHere tells the server that keeps the issues of a project here what
// came onto the project's default branch (see IssueCommits).
func (m *Manager) LandedHere(pid string, o gitutil.LandedOpts) (gitutil.Landed, error) {
	p, ok := m.st.Project(pid)
	if !ok || p.Home {
		return gitutil.Landed{}, ErrNotFound
	}
	return m.landedHere(p, o)
}

// landedRunner is whose git looks at the project's default branch (with
// their credentials, to fetch): its owner's, or in a group's project that
// of the member whose session in it changed last. In an isolated project,
// only someone whose container of it runs.
func (m *Manager) landedRunner(p model.Project) (string, bool) {
	var who []string
	if p.OwnerUser != "" {
		who = append(who, p.OwnerUser)
	} else {
		ss := m.st.Sessions()
		slices.SortFunc(ss, func(a, b model.Session) int { return cmp.Compare(b.UpdatedAt, a.UpdatedAt) })
		for _, s := range ss {
			if s.ProjectID == p.ID && s.Owner != "" && !slices.Contains(who, s.Owner) && m.ProjectVisible(s.Owner, p) && m.userActive(s.Owner) {
				who = append(who, s.Owner)
			}
		}
	}
	for _, uid := range who {
		if !p.Isolated() || m.containerRunning(p, uid) {
			return uid, true
		}
	}
	return "", false
}

// closeLanded marks Done the issues of p (whose key is key) that the
// commits say they close, the oldest commit first.
func (m *Manager) closeLanded(p model.Project, key string, commits []gitutil.LandedCommit) {
	for i := len(commits) - 1; i >= 0; i-- {
		c := commits[i]
		// From git in a container, maybe rigged: only ever data.
		if !commitID(c.Hash) {
			continue
		}
		ic := model.IssueCommit{Hash: c.Hash, Author: oneLine(c.Author, 100), Subject: oneLine(c.Subject, 200)}
		var done []int
		for _, ref := range c.Refs {
			prefix, num, ok := strings.Cut(ref, "-")
			n, err := strconv.Atoi(num)
			if !ok || err != nil || n < 1 || !strings.EqualFold(prefix, key) || slices.Contains(done, n) {
				continue
			}
			done = append(done, n)
			if x, ok := m.st.IssueByNumber(p.ID, n); ok {
				m.closeByCommit(p, x.ID, ic, c.Time*1000)
			}
		}
	}
}

// closeByCommit marks the issue Done for the commit c, made at (Unix ms),
// if closableBy says it may.
func (m *Manager) closeByCommit(p model.Project, id string, c model.IssueCommit, at int64) {
	m.issueMu.Lock()
	defer m.issueMu.Unlock()
	before, ok := m.st.Issue(id)
	if !ok || before.ProjectID != p.ID {
		return
	}
	x, changed := m.st.UpdateIssue(id, func(cur *model.Issue) bool {
		if !closableBy(*cur, c.Hash, at) {
			return false
		}
		now := model.NowMs()
		addEvent(cur, model.IssueEvent{At: now, Via: "collie", Kind: "status", From: cur.Status, To: model.IssueDone, Text: "commit", Commit: &c})
		if cur.Status == model.IssueTriage {
			cur.Suggested = ""
		}
		cur.Status, cur.DoneAt, cur.UpdatedAt = model.IssueDone, now, now
		return true
	})
	if !changed {
		return
	}
	x = m.withKey(x)
	m.pushIssue(x)
	m.issueChanged(before, x)
	m.record(Actor{}, m.issueEntry(p, x, audit.Entry{Action: audit.IssueDone,
		Detail: map[string]any{"from": before.Status, "why": "commit", "commit": c.Hash, "author": c.Author}}))
}

// closableBy: a commit made at (Unix ms) marks the issue Done if it is open
// (not done or canceled), was there when the commit was made, wasn't
// taken out of Done after it (someone found it wasn't), each give or take
// landedSlack, and wasn't marked Done for this commit before.
func closableBy(x model.Issue, hash string, at int64) bool {
	slack := landedSlack.Milliseconds()
	if !issueOpen(x) || at < x.CreatedAt-slack {
		return false
	}
	for _, ev := range x.Events {
		if ev.Commit != nil && ev.Commit.Hash == hash {
			return false
		}
		if ev.Kind == "status" && ev.From == model.IssueDone && ev.At > at+slack {
			return false
		}
	}
	return true
}

// issueEntry fills in an audit entry about an issue of p (see
// projectEntry).
func (m *Manager) issueEntry(p model.Project, x model.Issue, e audit.Entry) audit.Entry {
	e = m.projectEntry(p, e)
	e.Target = "issue:" + x.ID
	if e.Detail == nil {
		e.Detail = map[string]any{}
	}
	e.Detail["project"], e.Detail["key"] = p.ID, x.Key
	return e
}

// commitID: a full commit id, as git prints it.
func commitID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	return strings.Trim(s, "0123456789abcdef") == ""
}

// oneLine is s on one line, without control characters, at most n
// characters long.
func oneLine(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD"))
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n])
	}
	return s
}
