package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/sandbox"
)

// The firewall check (see sandbox.CheckFirewall) runs at start-up and every
// hour. When it fails, admins see a warning until it passes, get a
// notification, and the log says why. When it proves that an agent can
// reach a place it must not (it got a connection through), isolated
// projects don't start, unless Collie runs with --firewall-check warn:
// on a cloud server that would hand any agent the server's cloud
// credentials. A check that only couldn't prove the firewall is there
// (nothing answered, the unit isn't running) warns without stopping
// anyone's work.

// Firewall check modes (--firewall-check).
const (
	FirewallEnforce = "enforce"
	FirewallWarn    = "warn"
	FirewallOff     = "off"
)

// Right after the server boots, it is no news that containers have no
// resolver of their own: setup-host.sh's firewall loads before the network
// is up and finds none, and collie-firewall-onlink.timer fills them in 30
// to 90 seconds after the boot, or some 2 minutes later when the network is
// slow. While that is all that is wrong, the check is made again every
// firewallRecheck, and says so only once the server has been up for
// firewallSettles.
const (
	firewallSettles = 10 * time.Minute
	firewallRecheck = 2 * time.Minute
)

type firewallState struct {
	Checked  bool     `json:"checked"`
	State    string   `json:"state"`
	At       int64    `json:"at"`
	Problems []string `json:"problems,omitempty"`
	Error    string   `json:"error,omitempty"`
	// Blocking: isolated projects don't start until it passes.
	Blocking bool `json:"blocking,omitempty"`
	Direct   bool `json:"direct,omitempty"`
	Running  bool `json:"running,omitempty"`
}

type firewallCheck struct {
	mu      sync.Mutex
	st      firewallState
	mode    string
	running bool
	kick    chan struct{}
	check   func(context.Context) sandbox.FirewallReport
	uptime  func() (time.Duration, error) // nil: the server's (tests have their own)
}

// justBooted reports whether the server started only a moment ago (not when
// that can't be told).
func (f *firewallCheck) justBooted() bool {
	uptime := f.uptime
	if uptime == nil {
		uptime = serverUptime
	}
	up, err := uptime()
	return err == nil && up < firewallSettles
}

// serverUptime is how long ago the server booted.
func serverUptime() (time.Duration, error) {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, err
	}
	secs, _, _ := strings.Cut(string(b), " ")
	return time.ParseDuration(secs + "s")
}

func (f *firewallCheck) state() firewallState {
	if f == nil {
		return firewallState{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.st
	st.Running = f.running
	return st
}

// StartFirewallCheck checks the agents' firewall now and every hour (mode:
// enforce, warn or off). Call it before serving. Until the first check is
// done, what the last one before a restart found still holds (a block
// too).
func (s *Server) StartFirewallCheck(mode string) {
	if mode == FirewallOff || !sandbox.Supported() {
		return
	}
	s.StartFirewallCheckWith(mode, s.m.Sandbox().CheckFirewall)
	// /healthz fails while an agent is known to get through (package ops
	// tells admins, and an uptime monitor sees it).
	ops.RegisterCheck("firewall", func(context.Context) error {
		if st := s.firewall.Load().state(); st.State == sandbox.FirewallExposed {
			return errors.New("agents can get through the firewall: " + strings.Join(st.Problems, "; "))
		}
		return nil
	})
}

// StartFirewallCheckWith is StartFirewallCheck with a check of its own
// (tests).
func (s *Server) StartFirewallCheckWith(mode string, check func(context.Context) sandbox.FirewallReport) {
	f := &firewallCheck{mode: mode, kick: make(chan struct{}, 1), check: check}
	if st, ok := s.loadFirewallState(); ok {
		f.st = st
	} else if last, _ := s.opt.Audit.Query(audit.Filter{Actions: []string{audit.Firewall}, Limit: 1}); len(last) == 1 {
		// (from before the state had a file of its own)
		d := last[0].Detail
		st, _ := d["state"].(string)
		f.st = firewallState{Checked: st != "", State: st, At: last[0].Time}
		if ps, ok := d["problems"].([]any); ok {
			for _, p := range ps {
				if p, ok := p.(string); ok {
					f.st.Problems = append(f.st.Problems, p)
				}
			}
		}
	}
	// (A test starts it again to play a restart: the loop before keeps
	// to its own check.)
	s.firewall.Store(f)
	s.applyFirewallBlock(f)
	go s.firewallLoop(f)
}

// applyFirewallBlock keeps isolated projects from starting while the check
// says an agent could get through (in enforce mode).
func (s *Server) applyFirewallBlock(f *firewallCheck) {
	f.mu.Lock()
	f.st.Blocking = f.st.State == sandbox.FirewallExposed && f.mode == FirewallEnforce
	st := f.st
	f.mu.Unlock()
	if sb := s.m.Sandbox(); sb != nil {
		var err error
		if st.Blocking {
			err = errors.New("isolated projects don't start: Collie's firewall for agents isn't working on this server (" +
				strings.Join(st.Problems, "; ") + "). An admin can see what to do in Collie")
		}
		sb.BlockStarts(err)
	}
}

func (s *Server) firewallLoop(f *firewallCheck) {
	next := time.Duration(0)
	for {
		select {
		case <-time.After(next):
		case <-f.kick:
		}
		next = s.runFirewallCheck(f)
	}
}

// runFirewallCheck runs one check and says when to make the next one.
func (s *Server) runFirewallCheck(f *firewallCheck) time.Duration {
	f.mu.Lock()
	f.running = true
	prev := f.st
	f.mu.Unlock()
	s.pushSecurity()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	rep := f.check(ctx)
	cancel()
	st := firewallState{Checked: rep.State != "", State: rep.State, At: time.Now().UnixMilli(), Problems: rep.Problems,
		Error: rep.Error, Direct: rep.Direct}
	checked, next := st.Checked, time.Hour
	switch {
	case !checked:
		st = prev              // not checked yet: keep what was known
		next = 5 * time.Minute // e.g. the agent image is still being built
	case rep.NoResolver && f.justBooted():
		next = firewallRecheck
		// (After a check that found a way out, that this one didn't counts
		// at once: it lets isolated projects start again.)
		if prev.State != sandbox.FirewallExposed {
			log.Printf("firewall check: no resolver for containers yet, and the server has just started: checking again in %s", next)
			checked, st, st.Error = false, prev, ""
		}
	case st.State == sandbox.FirewallError && prev.Checked && prev.State != sandbox.FirewallError:
		// The check itself failed: what the last one found still holds, a
		// block included (a broken check must not let projects start).
		failed := st.Error
		st = prev
		st.Error, st.At = failed, time.Now().UnixMilli()
	}
	f.mu.Lock()
	f.st = st
	f.mu.Unlock()
	s.applyFirewallBlock(f)
	st = f.state()
	if checked {
		s.saveFirewallState(st)
	}
	if checked && st.State != prev.State {
		e := ops.Event{Kind: "firewall." + st.State, Level: ops.Warn, Text: "firewall check: " + strings.Join(st.Problems, "; ")}
		if st.State == sandbox.FirewallOK {
			e.Level, e.Text = ops.Info, "firewall check: agents are kept off the instance metadata, the LAN, the tailnet and this server"
		}
		ops.Emit(e) // (the log line; the banner and push are the firewall's own, below)
		// (prev is the last recorded state, also after a restart: only a
		// change is news.)
		if st.State != sandbox.FirewallOK && (st.State != sandbox.FirewallError || prev.State != "") {
			s.pushAdmins("firewall")
		}
		s.opt.Audit.Record(audit.Entry{Action: audit.Firewall, Scope: audit.ScopeSystem,
			Detail: map[string]any{"state": st.State, "problems": st.Problems, "blocking": st.Blocking}})
	} else if checked && st.Error != "" && st.Error != prev.Error {
		log.Printf("firewall check failed: %s", st.Error)
	}
	// Done only now, with what it found kept and on record: whoever waits
	// for the check to end finds that written too.
	f.mu.Lock()
	f.running = false
	f.mu.Unlock()
	s.pushSecurity()
	return next
}

// The last check's findings are kept in a file of their own, so that a
// restart keeps a block in force until the next check is done, however
// long ago the state last changed (the audit log, which has the changes,
// lets its oldest entries go).
func (s *Server) firewallStatePath() string {
	if s.m == nil || s.m.Store() == nil {
		return ""
	}
	return filepath.Join(s.m.Store().Dir(), "firewall.json")
}

func (s *Server) loadFirewallState() (firewallState, bool) {
	var st firewallState
	path := s.firewallStatePath()
	if path == "" {
		return st, false
	}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &st)
	}
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("firewall check: the last state: %v", err)
		}
		return firewallState{}, false
	}
	// What a check found, not what was going on then.
	st.Error, st.Blocking, st.Running = "", false, false
	return st, st.Checked
}

func (s *Server) saveFirewallState(st firewallState) {
	path := s.firewallStatePath()
	if path == "" {
		return
	}
	st.Error, st.Blocking, st.Running = "", false, false
	b, _ := json.Marshal(st)
	if err := fsutil.WriteFile(path, b, 0o600); err != nil {
		log.Printf("firewall check: keeping the state: %v", err)
	}
}

// checkFirewallNow runs the check again (an admin's "Check again").
func (s *Server) checkFirewallNow(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	f := s.firewall.Load()
	if f == nil {
		httpError(w, http.StatusBadRequest, "the firewall check is off on this server")
		return
	}
	select {
	case f.kick <- struct{}{}:
	default:
	}
	ok(w)
}
