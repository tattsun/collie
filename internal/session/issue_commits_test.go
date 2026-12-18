package session

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
)

// gitAt runs git in dir, committing as Ann Author at the given time (Unix
// seconds; 0 for now).
func gitAt(t *testing.T, dir string, at int64, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Ann Author", "GIT_AUTHOR_EMAIL=ann@example.com", "GIT_COMMITTER_NAME=Ann Author", "GIT_COMMITTER_EMAIL=ann@example.com")
	if at != 0 {
		d := "@" + strconv.FormatInt(at, 10) + " +0000"
		cmd.Env = append(cmd.Env, "GIT_AUTHOR_DATE="+d, "GIT_COMMITTER_DATE="+d)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// closingFixture is issueSetup with alice's project my-app (key MA) in a
// git repository of its own, without a remote: its main is the default
// branch.
func closingFixture(t *testing.T) (*Manager, string) {
	t.Helper()
	m := issueSetup(t)
	repo := filepath.Join(t.TempDir(), "my-app")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitAt(t, repo, 0, "init", "-q", "-b", "main")
	gitAt(t, repo, time.Now().Add(-time.Hour).Unix(), "commit", "-q", "--allow-empty", "-m", "first\n\nFixes MA-1 (made before the issue)")
	p, _ := m.st.Project("mine")
	p.Path = repo
	m.st.PutProject(p)
	return m, repo
}

func TestCommitsCloseIssues(t *testing.T) {
	m, repo := closingFixture(t)
	withAudit(t, m)
	alice := Actor{ID: "alice"}
	x1 := mustIssue(t, m, alice, "mine", "one")
	x2 := mustIssue(t, m, alice, "mine", "two")
	x3 := mustIssue(t, m, alice, "mine", "three")
	x4 := mustIssue(t, m, alice, "mine", "four")
	if _, err := m.PatchIssue(alice, x4.ID, IssueReq{Status: ptr(model.IssueCanceled)}); err != nil {
		t.Fatal(err)
	}
	web := mustIssue(t, m, alice, "web", "screen") // WEB-1, another project's
	if x1.Key != "MA-1" || web.Key != "WEB-1" {
		t.Fatalf("keys %s %s", x1.Key, web.Key)
	}
	get := func(x model.Issue) model.Issue { return mustGet(t, m, x.ID) }

	// The first look: the commit from before MA-1 was made doesn't close it.
	m.checkLanded()
	if get(x1).Status != model.IssueTodo || m.st.LandedTip("mine") == "" {
		t.Fatalf("after the first look: %s, tip %q", get(x1).Status, m.st.LandedTip("mine"))
	}

	// A branch not merged yet closes nothing.
	gitAt(t, repo, 0, "checkout", "-q", "-b", "feature")
	gitAt(t, repo, 0, "commit", "-q", "--allow-empty", "-m", "Fix one and two\n\nfixes ma-1, MA-2 and WEB-1\nCloses MA-4\nResolves MA-99")
	m.checkLanded()
	if get(x1).Status != model.IssueTodo {
		t.Fatalf("closed from a branch: %s", get(x1).Status)
	}
	// Merged into main: MA-1 and MA-2 are done; WEB-1 isn't this project's,
	// MA-4 stays canceled, MA-99 isn't there.
	gitAt(t, repo, 0, "checkout", "-q", "main")
	gitAt(t, repo, 0, "merge", "-q", "--no-ff", "-m", "Merge branch feature", "feature")
	hash := gitAt(t, repo, 0, "rev-parse", "feature")
	m.checkLanded()
	for _, x := range []model.Issue{x1, x2} {
		got := get(x)
		ev := got.Events[len(got.Events)-1]
		if got.Status != model.IssueDone || got.DoneAt == 0 || ev.Via != "collie" || ev.Text != "commit" || ev.From != model.IssueTodo || ev.Commit == nil ||
			ev.Commit.Hash != hash || ev.Commit.Author != "Ann Author" || ev.Commit.Subject != "Fix one and two" {
			t.Errorf("%s: %s %+v %+v", got.Key, got.Status, ev, ev.Commit)
		}
	}
	if get(x3).Status != model.IssueTodo || get(x4).Status != model.IssueCanceled || get(web).Status != model.IssueTodo {
		t.Errorf("others: %s %s %s", get(x3).Status, get(x4).Status, get(web).Status)
	}
	if text := m.issueText(alice, get(x1), true); !strings.Contains(text, "commit "+hash[:10]+" by Ann Author") {
		t.Errorf("Home reads: %s", text)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.IssueDone}})
	if len(got) != 2 || got[0].Actor != "" || got[0].Detail["commit"] != hash || got[0].Detail["why"] != "commit" || got[0].User != "alice" {
		t.Errorf("audit: %+v", got)
	}

	// Opened again: the same commit doesn't close it again, even when
	// Collie looks at the whole time since (its note of the tip lost).
	if _, err := m.PatchIssue(alice, x1.ID, IssueReq{Status: ptr(model.IssueInProgress)}); err != nil {
		t.Fatal(err)
	}
	m.checkLanded()
	m.st.SetLandedTip("mine", "")
	m.checkLanded()
	if get(x1).Status != model.IssueInProgress {
		t.Fatalf("closed again by the same commit: %s", get(x1).Status)
	}
	// A new commit does, through a squash's message too.
	gitAt(t, repo, 0, "commit", "-q", "--allow-empty", "-m", "Squashed (#3)\n\n* wip\n\nCLOSED ma-1, ma-3")
	m.checkLanded()
	if get(x1).Status != model.IssueDone || get(x3).Status != model.IssueDone {
		t.Errorf("after the second commit: %s %s", get(x1).Status, get(x3).Status)
	}

	// Marked Done by hand, then opened again: a commit from before that
	// doesn't close it, even when Collie first sees the commit after.
	x5 := mustIssue(t, m, alice, "mine", "five")
	m.st.UpdateIssue(x5.ID, func(x *model.Issue) bool { x.CreatedAt -= time.Hour.Milliseconds(); return true })
	for _, st := range []string{model.IssueDone, model.IssueInProgress} {
		if _, err := m.PatchIssue(alice, x5.ID, IssueReq{Status: ptr(st)}); err != nil {
			t.Fatal(err)
		}
	}
	m.st.SetLandedTip("mine", "")
	gitAt(t, repo, time.Now().Add(-30*time.Minute).Unix(), "commit", "-q", "--allow-empty", "-m", "Fixes MA-5")
	m.checkLanded()
	if got := get(x5); got.Status != model.IssueInProgress {
		t.Errorf("a commit from before it was opened again closed it: %s", got.Status)
	}
}

// A proposal still in Triage is closed too, and leaves Triage behind.
func TestCommitClosesAProposal(t *testing.T) {
	m, repo := closingFixture(t)
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "mine", Owner: "alice"})
	x, err := m.createIssue(issueActor{Actor: Actor{ID: "alice"}, via: "agent", session: "s1"}, IssueReq{ProjectID: ptr("mine"), Title: ptr("found"), Suggested: ptr(model.IssueBacklog)})
	if err != nil || x.Status != model.IssueTriage {
		t.Fatalf("%+v %v", x, err)
	}
	m.checkLanded()
	gitAt(t, repo, 0, "commit", "-q", "--allow-empty", "-m", "Fixes "+x.Key)
	m.checkLanded()
	if x = mustGet(t, m, x.ID); x.Status != model.IssueDone || x.Suggested != "" {
		t.Errorf("%s %q", x.Status, x.Suggested)
	}
}

// checkLanded fetches a project's remote only now and then; in between,
// it reads what the remote-tracking branch says.
func TestLandedFetchesNowAndThen(t *testing.T) {
	m := issueSetup(t)
	mustIssue(t, m, Actor{ID: "alice"}, "mine", "one")
	var fetched []bool
	m.landedFor = func(p model.Project, o gitutil.LandedOpts) (gitutil.Landed, error) {
		fetched = append(fetched, o.Fetch)
		return gitutil.Landed{Tip: strings.Repeat("a", 40)}, nil
	}
	m.checkLanded()
	m.checkLanded()
	m.landedMu.Lock()
	m.landedFetched["mine"] = time.Now().Add(-landedFetchEvery)
	m.landedMu.Unlock()
	m.checkLanded()
	if !slices.Equal(fetched, []bool{true, false, true}) {
		t.Errorf("fetched %v", fetched)
	}
}

// Who looks: in an isolated project, only someone whose container of it
// runs, and in a group's project the member who worked in it last.
func TestLandedRunner(t *testing.T) {
	m := issueSetup(t)
	m.st.PutProject(model.Project{ID: "iso", Name: "iso", OwnerGroup: "team", Runtime: "container"})
	if _, ok := m.landedRunner(mustProject(t, m, "iso")); ok {
		t.Error("a group's project without sessions has someone to look")
	}
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "iso", Owner: "bob", UpdatedAt: 1})
	m.st.PutSession(model.Session{ID: "s2", ProjectID: "iso", Owner: "alice", UpdatedAt: 2})
	m.st.PutSession(model.Session{ID: "s3", ProjectID: "iso", Owner: "mallory", UpdatedAt: 3}) // not in the team
	// (Without podman, a container counts as running only with a git helper.)
	if _, ok := m.landedRunner(mustProject(t, m, "iso")); ok {
		t.Error("looked without a container")
	}
	var asked, logs []string
	var mu sync.Mutex
	m.gitHelper = func(_ model.Project, uid string) gitutil.Ops {
		asked = append(asked, uid)
		return fakeContainerGit{uid, &mu, &logs}
	}
	if uid, ok := m.landedRunner(mustProject(t, m, "iso")); !ok || uid != "alice" {
		t.Errorf("runner %q %v", uid, ok)
	}
	if uid, ok := m.landedRunner(mustProject(t, m, "mine")); !ok || uid != "alice" {
		t.Errorf("personal project: %q %v", uid, ok)
	}
	if _, err := m.LandedHere("iso", gitutil.LandedOpts{}); err != nil || !slices.Equal(asked, []string{"alice"}) {
		t.Errorf("LandedHere: %v, asked %v", err, asked)
	}
	if _, err := m.LandedHere("nope", gitutil.LandedOpts{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("LandedHere of no project: %v", err)
	}
}

// Projects elsewhere: their issues are closed by what their server says
// came onto their default branch (IssueCommits).
func TestCommitsCloseIssuesElsewhere(t *testing.T) {
	m, _ := newTestManager(t)
	far := farIssueProjects{p: model.Project{ID: "fp", Name: "far-app", OwnerUser: "alice"}}
	m.SetIssueProjects(&far)
	x := mustIssue(t, m, Actor{ID: "alice"}, "fp", "far work")
	m.checkLanded() // (it has no IssueCommits: nothing asked)
	lc := &landedFar{farIssueProjects: far, commits: []gitutil.LandedCommit{{Hash: strings.Repeat("a", 40), Author: "Bo", Time: time.Now().Unix(), Subject: "fix", Refs: []string{x.Key}}}}
	m.SetIssueProjects(lc)
	m.checkLanded()
	if x = mustGet(t, m, x.ID); x.Status != model.IssueDone || lc.asked != 1 || m.st.LandedTip("fp") != strings.Repeat("b", 40) {
		t.Errorf("%s, asked %d, tip %q", x.Status, lc.asked, m.st.LandedTip("fp"))
	}
	// What a rigged server says isn't taken as is.
	y := mustIssue(t, m, Actor{ID: "alice"}, "fp", "more")
	lc.commits = []gitutil.LandedCommit{{Hash: "--not-a-commit", Refs: []string{y.Key}}}
	m.checkLanded()
	if y = mustGet(t, m, y.ID); y.Status == model.IssueDone {
		t.Error("closed by a commit that isn't one")
	}
}

type farIssueProjects struct{ p model.Project }

func (f *farIssueProjects) IssueProject(id string) (model.Project, bool) { return f.p, id == f.p.ID }
func (f *farIssueProjects) IssueProjects() []model.Project               { return []model.Project{f.p} }
func (f *farIssueProjects) MergeState(model.Project, []string) (MergeState, error) {
	return MergeState{}, nil
}

type landedFar struct {
	farIssueProjects
	commits []gitutil.LandedCommit
	asked   int
}

func (f *landedFar) Landed(p model.Project, o gitutil.LandedOpts) (gitutil.Landed, error) {
	f.asked++
	if p.ID != f.p.ID || !o.Fetch {
		return gitutil.Landed{}, errors.New("unexpected")
	}
	return gitutil.Landed{Tip: strings.Repeat("b", 40), Commits: f.commits}, nil
}
