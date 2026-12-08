package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

func TestChecks(t *testing.T) {
	m := newHomeTestManager(t)
	gitInProcess(m)
	m.SetAccess(fakeAccess{"team": {"bob": "owner", "alice": "member"}})
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	m.st.PutProject(model.Project{ID: "pt", Name: "team", Path: repo, OwnerGroup: "team", Runtime: "container", Git: true})
	bob, alice := Actor{ID: "bob", Name: "bob"}, Actor{ID: "alice", Name: "alice"}

	// What the fake runner was asked, and what it is to do.
	type run struct {
		spec sandbox.CheckSpec
		ctx  context.Context
	}
	runs := make(chan run, 1)
	results := make(chan func(io.Writer) (sandbox.CheckResult, error), 1)
	m.checkRunner = func(ctx context.Context, cs sandbox.CheckSpec) (sandbox.CheckResult, error) {
		runs <- run{cs, ctx}
		return (<-results)(cs.Log)
	}
	check := func(sid string) model.Check {
		s, _ := m.st.Session(sid)
		if len(s.Checks) == 0 {
			return model.Check{}
		}
		return s.Checks[0]
	}
	ended := func(sid string) model.Check {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if c := check(sid); c.Status != model.CheckRunning {
				return c
			}
		}
		t.Fatal("the check did not end")
		return model.Check{}
	}

	s, err := m.CreateSession(bob, CreateSessionReq{ProjectID: "pt", Agent: "codex", Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	m.updateSession(s.ID, func(x *model.Session) { x.Shared = true })
	if _, err := m.StartCheck(bob, s.ID); !errors.Is(err, errNoCheckCommand) {
		t.Errorf("without a command: %v", err)
	}
	cmd := "  make test  "
	if _, err := m.PatchProject(alice, "pt", PatchProjectReq{CheckCommand: &cmd}); !errors.Is(err, ErrForbidden) {
		t.Errorf("a member set the check command: %v", err)
	}
	if p, err := m.PatchProject(bob, "pt", PatchProjectReq{CheckCommand: &cmd}); err != nil || p.CheckCommand != "make test" {
		t.Fatalf("the project's owner sets the command: %q %v", p.CheckCommand, err)
	}
	long := strings.Repeat("x", maxCheckCommand+1)
	if _, err := m.PatchProject(bob, "pt", PatchProjectReq{CheckCommand: &long}); err == nil {
		t.Error("took a command that long")
	}

	if _, err := m.StartCheck(alice, s.ID); !errors.Is(err, ErrViewOnly) {
		t.Errorf("someone else's session: %v", err)
	}
	c, err := m.StartCheck(bob, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	r := <-runs
	if r.spec.Rev != s.Branch || r.spec.Command != "make test" || r.spec.Project.ID != "pt" || r.spec.Timeout != checkTimeout {
		t.Errorf("ran %+v, want branch %q", r.spec, s.Branch)
	}
	if got := check(s.ID); got.ID != c.ID || got.Status != model.CheckRunning {
		t.Errorf("while it runs: %+v", got)
	}
	if _, err := m.StartCheck(bob, s.ID); !errors.Is(err, errCheckRunning) {
		t.Errorf("a second one at once: %v", err)
	}
	if n := m.BusySessions(time.Hour); n != 1 {
		t.Errorf("a running check is %d busy sessions", n)
	}
	if !m.AtWork() {
		t.Error("a running check isn't work")
	}
	results <- func(w io.Writer) (sandbox.CheckResult, error) {
		fmt.Fprintln(w, "ok all tests")
		return sandbox.CheckResult{Commit: "abc", Exit: 0}, nil
	}
	if got := ended(s.ID); got.Status != model.CheckPassed || got.Commit != "abc" || got.EndedAt == 0 {
		t.Errorf("passed: %+v", got)
	}
	// At work: agents starting or on a turn, not those waiting for the user.
	cur, _ := m.st.Session(s.ID)
	status := cur.Status
	for st, want := range map[string]bool{status: false, model.StatusWaiting: false, model.StatusStarting: true, model.StatusRunning: true} {
		m.updateSession(s.ID, func(x *model.Session) { x.Status = st })
		if got := m.AtWork(); got != want {
			t.Errorf("%s: at work = %v", st, got)
		}
	}
	m.updateSession(s.ID, func(x *model.Session) { x.Status = status })
	// Whoever sees the session reads the log; only its owner starts checks.
	if out, err := m.CheckLog(alice, s.ID, c.ID); err != nil || out.Text != "ok all tests\n" {
		t.Errorf("log: %q %v", out.Text, err)
	}
	if _, err := m.CheckLog(alice, s.ID, "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown check's log: %v", err)
	}

	start := func(f func(io.Writer) (sandbox.CheckResult, error)) model.Check {
		t.Helper()
		if _, err := m.StartCheck(bob, s.ID); err != nil {
			t.Fatal(err)
		}
		<-runs
		results <- f
		return ended(s.ID)
	}
	if got := start(func(io.Writer) (sandbox.CheckResult, error) { return sandbox.CheckResult{Commit: "abc", Exit: 2}, nil }); got.Status != model.CheckFailed || got.Exit != 2 {
		t.Errorf("failed: %+v", got)
	}
	if got := start(func(io.Writer) (sandbox.CheckResult, error) {
		return sandbox.CheckResult{}, errors.New("branch x is not there")
	}); got.Status != model.CheckError || got.Error != "branch x is not there" {
		t.Errorf("could not run: %+v", got)
	}
	// Only the latest few are kept, with their logs.
	s, _ = m.st.Session(s.ID)
	if len(s.Checks) != maxChecks || s.Checks[maxChecks-1].ID != c.ID {
		t.Fatalf("checks: %+v", s.Checks)
	}
	first, _ := m.checkLogPath(s.ID, c.ID)
	start(func(io.Writer) (sandbox.CheckResult, error) { return sandbox.CheckResult{Commit: "abc"}, nil })
	if _, err := os.Stat(first); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the oldest check's log stayed: %v", err)
	}
	if s, _ = m.st.Session(s.ID); len(s.Checks) != maxChecks {
		t.Errorf("%d checks kept", len(s.Checks))
	}

	// What the run printed, in the error, is masked like the log.
	token := "ghp_" + strings.Repeat("a1B2", 9)
	if got := start(func(io.Writer) (sandbox.CheckResult, error) {
		return sandbox.CheckResult{}, errors.New("fatal: could not read from https://x:" + token + "@example.com/r.git")
	}); got.Status != model.CheckError || strings.Contains(got.Error, token) || !strings.Contains(got.Error, "fatal: could not read") {
		t.Errorf("the error kept a token: %+v", got)
	}

	// Stopping one.
	c, err = m.StartCheck(bob, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	r = <-runs
	if err := m.StopCheck(alice, s.ID, c.ID); !errors.Is(err, ErrViewOnly) {
		t.Errorf("someone else stopped it: %v", err)
	}
	if err := m.StopCheck(bob, s.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	<-r.ctx.Done()
	results <- func(io.Writer) (sandbox.CheckResult, error) { return sandbox.CheckResult{Exit: -1}, r.ctx.Err() }
	if got := ended(s.ID); got.Status != model.CheckError || got.Error != checkStopped {
		t.Errorf("stopped: %+v", got)
	}

	// Checks that ran when Collie stopped end with it.
	m.updateSession(s.ID, func(x *model.Session) {
		x.Checks = append([]model.Check{{ID: "0123", Status: model.CheckRunning}}, x.Checks...)
	})
	m.endInterruptedChecks()
	if got := check(s.ID); got.Status != model.CheckError || got.Error != checkInterrupted {
		t.Errorf("after a restart: %+v", got)
	}

	// Deleting the session deletes the logs, and stops a check under way.
	c, err = m.StartCheck(bob, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	r = <-runs
	if err := m.DeleteSession(bob, s.ID, true); err != nil {
		t.Fatal(err)
	}
	<-r.ctx.Done()
	results <- func(io.Writer) (sandbox.CheckResult, error) { return sandbox.CheckResult{}, r.ctx.Err() }
	dir := m.checksDir(s.ID)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		m.checkMu.Lock()
		n := len(m.checkStop)
		m.checkMu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the check went on")
		}
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the logs stayed: %v", err)
	}
	_ = os.MkdirAll(filepath.Join(m.st.Dir(), "checks", "gone"), 0o700)
	m.sweepChecks()
	if _, err := os.Stat(filepath.Join(m.st.Dir(), "checks", "gone")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the sweep left the logs of a deleted session: %v", err)
	}
}

func TestCheckProjectRules(t *testing.T) {
	m := newHomeTestManager(t)
	gitInProcess(m)
	m.checkRunner = func(context.Context, sandbox.CheckSpec) (sandbox.CheckResult, error) {
		return sandbox.CheckResult{}, nil
	}
	m.SetAccess(fakeAccess{})
	dir := t.TempDir()
	m.st.PutProject(model.Project{ID: "plain", Name: "plain", Path: dir, OwnerUser: "bob", Runtime: "container", CheckCommand: "make"})
	bob := Actor{ID: "bob", Name: "bob"}
	s, err := m.CreateSession(bob, CreateSessionReq{ProjectID: "plain", Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.StartCheck(bob, s.ID); !errors.Is(err, errCheckNoGit) {
		t.Errorf("a project without Git: %v", err)
	}
	cmd := "make"
	m.st.PutProject(model.Project{ID: "hb", Name: "Home", Path: t.TempDir(), OwnerUser: "bob", Home: true, Runtime: "container"})
	if _, err := m.PatchProject(bob, "hb", PatchProjectReq{CheckCommand: &cmd}); err == nil {
		t.Error("Home got a check command")
	}
}

func TestCheckLogKeepsStartAndEnd(t *testing.T) {
	var b strings.Builder
	l := &checkLog{w: &b, max: 10, tail: 6}
	for _, part := range []string{"0123456", "789abc", "defghijk", "lmn", "opqrstuvwxyz"} {
		_, _ = l.Write([]byte(part))
	}
	l.finish()
	if got, want := b.String(), "0123456789\n\n[… 20 bytes left out …]\n\nuvwxyz"; got != want {
		t.Errorf("log %q, want %q", got, want)
	}
	b.Reset()
	l = &checkLog{w: &b, max: 10, tail: 6}
	_, _ = l.Write([]byte("0123456789abc"))
	l.finish()
	if got, want := b.String(), "0123456789abc"; got != want {
		t.Errorf("short log %q, want %q", got, want)
	}
}
