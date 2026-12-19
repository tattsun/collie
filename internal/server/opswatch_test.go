package server

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/term"
)

// newServer is New for a test: the server stops watching ops events when
// the test ends, before its folders go (cleanups run last registered
// first). The bus is the whole test binary's: a server left on it would
// write later tests' events into this test's folder.
func newServer(t *testing.T, mgr *session.Manager, users *auth.Store, opt Options) *Server {
	t.Helper()
	s := New(mgr, term.NewManager(), users, opt)
	t.Cleanup(s.unwatchOps)
	return s
}

// A server that stopped watching ops events writes none of them into its
// audit log any more.
func TestUnwatchOps(t *testing.T) {
	s := newAuditedServer(t, Options{})
	// (Kinds of this run's own: the bus keeps recent events, which a
	// server made later takes in.)
	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	before, after := "test.before-"+run, "test.after-"+run
	ops.Emit(ops.Event{Kind: before, Text: "before"})
	s.unwatchOps()
	ops.Emit(ops.Event{Kind: after, Text: "after", Alert: true})
	for kind, want := range map[string]int{before: 1, after: 0} {
		if got, _ := s.opt.Audit.Query(audit.Filter{Actions: []string{kind}}); len(got) != want {
			t.Errorf("%s in the audit log: %d, want %d", kind, len(got), want)
		}
	}
	for _, e := range s.alerts.current() {
		if e.Kind == after {
			t.Error("an alert after it stopped watching")
		}
	}
}

// A firewall check is done (no longer running) only once what it found is
// kept and on record, so that whoever waits for it to end, a test or the
// page, finds that written too.
func TestFirewallCheckEndsWhenRecorded(t *testing.T) {
	s := newAuditedServer(t, Options{})
	root := s.signIn(t, s.owner)
	var mu sync.Mutex
	var runningAtEvent []bool
	unsub := ops.Subscribe(func(e ops.Event) {
		if e.Kind == "firewall."+sandbox.FirewallUnverified {
			mu.Lock()
			runningAtEvent = append(runningAtEvent, s.firewall.Load().state().Running)
			mu.Unlock()
		}
	})
	defer unsub()
	s.StartFirewallCheckWith(FirewallEnforce, func(context.Context) sandbox.FirewallReport {
		return sandbox.FirewallReport{State: sandbox.FirewallUnverified, Problems: []string{"x wasn't turned away"}}
	})
	for range 200 {
		if fw := s.security(t, root).Firewall; fw != nil && fw.State == sandbox.FirewallUnverified && !fw.Running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	if len(runningAtEvent) != 1 || !runningAtEvent[0] {
		t.Errorf("running when it reported what it found: %v", runningAtEvent)
	}
	mu.Unlock()
	if got, _ := s.opt.Audit.Query(audit.Filter{Actions: []string{audit.Firewall}}); len(got) != 1 {
		t.Errorf("done, but %d entries in the audit log", len(got))
	}
	if _, err := os.Stat(filepath.Join(s.data, "firewall.json")); err != nil {
		t.Errorf("done, but not kept: %v", err)
	}
}
