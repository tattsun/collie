package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/update"
)

// The supervisor's children are this test binary, as a stand-in server,
// started through a script that marks them (fakeEnv) and gives their
// version. A marked process only ever plays the server: it never runs the
// tests, so it can't start more of itself.
const fakeEnv = "COLLIE_DESKTOP_FAKE_SERVER"

func TestMain(m *testing.M) {
	if os.Getenv(fakeEnv) == "1" {
		os.Exit(fakeServer(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// fakeServer stands in for `collie --desktop --data DIR`: it reports in
// as COLLIE_FAKE_VERSION, logs its start and stop to DIR/log, exits 3 at
// once if DIR/fail exists, 0 if DIR/exit does, exits 1 after a moment once
// if DIR/crash does,
// asks for the update in DIR/request once, and stops on SIGTERM.
func fakeServer(args []string) int {
	if len(args) != 3 || args[0] != "--desktop" || args[1] != "--data" {
		return 2
	}
	data, v := args[2], os.Getenv("COLLIE_FAKE_VERSION")
	logf := func(f string, a ...any) {
		l, err := os.OpenFile(filepath.Join(data, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(l, f+"\n", a...)
			l.Close()
		}
	}
	if _, err := os.Stat(filepath.Join(data, "fail")); err == nil {
		logf("fail %s", v)
		return 3
	}
	if _, err := os.Stat(filepath.Join(data, "exit")); err == nil {
		logf("exit %s", v)
		return 0
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM)
	logf("start %s", v)
	if err := os.Remove(filepath.Join(data, "crash")); err == nil {
		time.Sleep(100 * time.Millisecond)
		logf("crash %s", v)
		return 1
	}
	if err := update.MarkRunning(data, v); err != nil {
		return 1
	}
	pipe := Pipe()
	if b, err := os.ReadFile(filepath.Join(data, "request")); err == nil && pipe != nil {
		os.Remove(filepath.Join(data, "request"))
		var req []string
		_ = json.Unmarshal(b, &req)
		if err := Request(pipe, req); err != nil {
			logf("request: %v", err)
		}
	}
	<-sig
	logf("stop %s", v)
	return 0
}

// fakeCollie writes a script that runs the stand-in server as version v.
func fakeCollie(t *testing.T, path, v string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\n%s=1 COLLIE_FAKE_VERSION=%s exec %q \"$@\"\n", fakeEnv, v, exe)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

var fastTiming = timing{stop: 5 * time.Second, settled: 2 * time.Second, tries: 3, backoff: 50 * time.Millisecond, maxWait: 200 * time.Millisecond}

type fixture struct {
	dir, data, exe string
	s              *supervisor
	quit           chan struct{}
	done           chan int

	stopOnce sync.Once
	code     int
}

func newFixture(t *testing.T) *fixture {
	dir := t.TempDir()
	f := &fixture{dir: dir, data: filepath.Join(dir, "data"), exe: filepath.Join(dir, "bin", "collie"), quit: make(chan struct{}), done: make(chan int, 1)}
	if err := os.MkdirAll(f.data, 0o700); err != nil {
		t.Fatal(err)
	}
	return f
}

// run starts the supervisor, which is stopped at the end of the test.
func (f *fixture) run(t *testing.T, apply func(*supervisor, []string) int) {
	t.Helper()
	f.s = newSupervisor(f.exe, []string{"--desktop", "--data", f.data}, fastTiming)
	go func() { f.done <- f.s.run(f.quit, func(req []string) int { return apply(f.s, req) }) }()
	t.Cleanup(func() { f.stop(t) })
}

// stop tells the supervisor to quit and returns its exit status.
func (f *fixture) stop(t *testing.T) int {
	t.Helper()
	f.stopOnce.Do(func() {
		close(f.quit)
		select {
		case f.code = <-f.done:
		case <-time.After(20 * time.Second):
			t.Error("the supervisor did not stop")
			f.code = -1
		}
	})
	return f.code
}

func (f *fixture) log() string {
	b, _ := os.ReadFile(filepath.Join(f.data, "log"))
	return string(b)
}

func (f *fixture) waitLog(t *testing.T, want string, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !strings.Contains(f.log(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("log never got %q:\n%s", want, f.log())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func noUpdates(*supervisor, []string) int { return 1 }

// Collie that stops on its own is started again; told to quit, the
// supervisor stops it with SIGTERM and returns.
func TestRestartsAndStops(t *testing.T) {
	f := newFixture(t)
	os.WriteFile(filepath.Join(f.data, "crash"), nil, 0o600)
	fakeCollie(t, f.exe, "1")
	f.run(t, noUpdates)
	f.waitLog(t, "start 1\ncrash 1\nstart 1\n", 5*time.Second)
	if active, restarts, _ := f.s.State(""); !active || restarts != 1 {
		t.Errorf("state: active %v, restarts %d", active, restarts)
	}
	if code := f.stop(t); code != 0 {
		t.Errorf("exit status %d", code)
	}
	if !strings.HasSuffix(f.log(), "stop 1\n") {
		t.Errorf("Collie was not stopped:\n%s", f.log())
	}
}

// A Collie that never gets going (wrong flags, the port is taken) ends
// the supervisor with its exit status, rather than being retried forever.
func TestGivesUpOnACollieThatCantStart(t *testing.T) {
	f := newFixture(t)
	os.WriteFile(filepath.Join(f.data, "fail"), nil, 0o600)
	fakeCollie(t, f.exe, "1")
	f.s = newSupervisor(f.exe, []string{"--desktop", "--data", f.data}, fastTiming)
	go func() { f.done <- f.s.run(f.quit, func([]string) int { return 1 }) }()
	select {
	case code := <-f.done:
		if code != 3 {
			t.Errorf("exit status %d, want Collie's 3", code)
		}
	case <-time.After(10 * time.Second):
		close(f.quit)
		<-f.done
		t.Fatal("the supervisor kept trying")
	}
	if n := strings.Count(f.log(), "fail 1"); n != fastTiming.tries {
		t.Errorf("tried %d times, want %d:\n%s", n, fastTiming.tries, f.log())
	}
}

// A Collie that ends fine on its own (--help, --version) is not started
// again: the supervisor ends too.
func TestEndsWithCollie(t *testing.T) {
	f := newFixture(t)
	os.WriteFile(filepath.Join(f.data, "exit"), nil, 0o600)
	fakeCollie(t, f.exe, "1")
	f.s = newSupervisor(f.exe, []string{"--desktop", "--data", f.data}, fastTiming)
	go func() { f.done <- f.s.run(f.quit, func([]string) int { return 1 }) }()
	select {
	case code := <-f.done:
		if code != 0 {
			t.Errorf("exit status %d", code)
		}
	case <-time.After(10 * time.Second):
		close(f.quit)
		<-f.done
		t.Fatal("the supervisor started Collie again")
	}
	if f.log() != "exit 1\n" {
		t.Errorf("log:\n%s", f.log())
	}
}

// An update the server asks for goes in through the apply step: Collie is
// stopped, the new binary takes the old one's place (which is kept), and
// the new version runs.
func TestInstallsAnUpdate(t *testing.T) {
	if testing.Short() {
		t.Skip("the apply step waits 10 s for the new version to stay up")
	}
	f := newFixture(t)
	data, exe := f.data, f.exe
	staged := filepath.Join(f.dir, "staged", "collie")
	fakeCollie(t, staged, "2")
	b, _ := os.ReadFile(staged)
	sum := sha256.Sum256(b)
	req, _ := json.Marshal([]string{exe, "update", "apply", "--data", data, "--exe", exe, "--unit", "desktop",
		"--staged", staged, "--sha256", hex.EncodeToString(sum[:]), "--from", "1", "--to", "2"})
	os.WriteFile(filepath.Join(data, "request"), req, 0o600)
	fakeCollie(t, exe, "1")
	applied := make(chan int, 1)
	f.run(t, func(s *supervisor, req []string) int {
		code := update.ApplyWith(req, s)
		applied <- code
		return code
	})
	select {
	case code := <-applied:
		if code != 0 {
			r, _ := os.ReadFile(filepath.Join(data, "update", "result.json"))
			t.Fatalf("apply step: %d %s\n%s", code, r, f.log())
		}
	case <-time.After(60 * time.Second):
		t.Fatalf("the update was not installed:\n%s", f.log())
	}
	if !strings.Contains(f.log(), "start 1\nstop 1\nstart 2\n") {
		t.Errorf("log:\n%s", f.log())
	}
	if b, _ := os.ReadFile(exe); !strings.Contains(string(b), "COLLIE_FAKE_VERSION=2") {
		t.Errorf("installed: %s", b)
	}
	if b, _ := os.ReadFile(exe + ".prev"); !strings.Contains(string(b), "COLLIE_FAKE_VERSION=1") {
		t.Errorf("kept: %s", b)
	}
	var res update.Result
	r, _ := os.ReadFile(filepath.Join(data, "update", "result.json"))
	if json.Unmarshal(r, &res) != nil || !res.OK || res.To != "2" {
		t.Errorf("result: %s", r)
	}
}

// Only well-formed requests for the apply step are passed on.
func TestReadsOnlyUpdateRequests(t *testing.T) {
	s := newSupervisor("", nil, fastTiming)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go s.read(r)
	fmt.Fprintln(w, `["/bin/sh", "-c", "echo hi"]`)
	fmt.Fprintln(w, `not json`)
	fmt.Fprintln(w, `["/x/collie", "update", "apply", "--data", "/d"]`)
	w.Close()
	select {
	case req := <-s.requests:
		if strings.Join(req, " ") != "--data /d" {
			t.Errorf("request: %q", req)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no request")
	}
}

// The app's stdin ends when the app goes away: a pipe from the Mac app, a
// socket from wsl.exe. A terminal or /dev/null says nothing about the app.
func TestStopsWhenTheAppGoes(t *testing.T) {
	for _, c := range []struct {
		name string
		mode os.FileMode
		want bool
	}{
		{"pipe", os.ModeNamedPipe | 0o600, true},
		{"socket", os.ModeSocket | 0o777, true},
		{"terminal", os.ModeDevice | os.ModeCharDevice | 0o620, false},
		{"/dev/null", os.ModeDevice | os.ModeCharDevice | 0o666, false},
		{"file", 0o644, false},
	} {
		if got := fromApp(c.mode); got != c.want {
			t.Errorf("%s: fromApp = %v, want %v", c.name, got, c.want)
		}
	}
}
