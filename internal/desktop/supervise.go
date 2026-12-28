// Package desktop runs Collie for the desktop app: `collie desktop` is a
// small supervisor that the app starts and stops. It runs the server
// (`collie --desktop …`) as its child, starts it again if it stops, and
// installs updates the way systemd and the apply step do on a server:
// stop Collie, put the new binary in place, start it, and go back to the
// old one if it doesn't come up and stay up (update.ApplyWith).
//
// The server asks for an update by writing the apply step's arguments, as
// a JSON array on a line of its own, to a pipe only it has (FDEnv). The
// supervisor runs the step itself: it is the binary that is installed now,
// known to work, and it outlives the server it replaces.
package desktop

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/tattsun/collie/internal/update"
)

// FDEnv names the file descriptor of the server's pipe to its supervisor.
const FDEnv = "COLLIE_SUPERVISOR_FD"

// Command is the subcommand that runs the supervisor.
const Command = "desktop"

// How the supervisor waits and gives up.
type timing struct {
	stop    time.Duration // for the server to stop after SIGTERM, before SIGKILL
	settled time.Duration // a server that ran this long started fine
	tries   int           // quick failures in a row, before it ever started fine, that end the supervisor
	backoff time.Duration // the first wait before a restart, doubled up to maxWait
	maxWait time.Duration
}

var defaultTiming = timing{stop: 20 * time.Second, settled: 10 * time.Second, tries: 5, backoff: time.Second, maxWait: 30 * time.Second}

// Supervise is `collie desktop [server flags]`. It returns when it is told
// to stop (SIGINT, SIGTERM, SIGHUP, or its stdin closing when that is a
// pipe or a socket: the app went away), when the server ends on its own
// with status 0, or when the server can't start at all.
func Supervise(args []string) int {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		log.Printf("collie desktop: %v", err)
		return 1
	}
	quit := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(quit) }) }
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() { <-sig; stop() }()
	if fi, err := os.Stdin.Stat(); err == nil && fromApp(fi.Mode()) {
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); stop() }()
	}
	s := newSupervisor(exe, append([]string{"--desktop"}, args...), defaultTiming)
	return s.run(quit, func(req []string) int { return update.ApplyWith(req, s) })
}

// fromApp reports whether stdin of this mode comes from the app, which
// closes it when it goes away: a pipe (the Mac app), or a socket (what a
// Windows app pipes into wsl.exe reaches Linux in WSL through a relay,
// over sockets). Not a terminal, nor /dev/null, which ends at once.
func fromApp(m os.FileMode) bool {
	return m&(os.ModeNamedPipe|os.ModeSocket) != 0
}

type supervisor struct {
	exe  string
	args []string
	t    timing

	requests chan []string // update requests from the server
	exits    chan *child

	mu       sync.Mutex
	cur      *child
	held     bool // stopped on purpose: not started again until Start
	closing  bool
	restarts int  // since the last Start
	settled  bool // the server once ran long enough to have started fine
}

type child struct {
	cmd     *exec.Cmd
	started time.Time
	done    chan struct{}
	err     error
}

func newSupervisor(exe string, args []string, t timing) *supervisor {
	return &supervisor{exe: exe, args: args, t: t, requests: make(chan []string, 1), exits: make(chan *child, 1)}
}

// run starts the server and looks after it until quit is closed. apply
// installs an update the server asked for.
func (s *supervisor) run(quit <-chan struct{}, apply func(req []string) int) int {
	if err := s.start(); err != nil {
		log.Printf("collie desktop: %v", err)
		return 1
	}
	var (
		quick   int
		wait    = s.t.backoff
		restart <-chan time.Time
		applied chan int
	)
	for {
		select {
		case <-quit:
			s.shutdown()
			if applied != nil {
				<-applied
			}
			return 0
		case req := <-s.requests:
			if applied != nil {
				continue // (one at a time; the step refuses a second anyway)
			}
			applied = make(chan int, 1)
			go func() { applied <- apply(req) }()
		case code := <-applied:
			applied = nil
			if code != 0 {
				log.Printf("collie desktop: the update did not go ahead (see Settings → Updates)")
			}
		case c := <-s.exits:
			s.mu.Lock()
			ran := time.Since(c.started)
			if ran >= s.t.settled {
				s.settled = true
			}
			restartNow := !s.held && !s.closing && s.cur == nil
			settled := s.settled
			s.mu.Unlock()
			if !restartNow {
				continue
			}
			if c.err == nil {
				// It ended on its own and fine (--help, --version, or it
				// was told to): like systemd's Restart=on-failure, the
				// supervisor ends too.
				return 0
			}
			if ran >= s.t.settled {
				quick, wait = 0, s.t.backoff
			} else {
				quick++
			}
			if !settled && quick >= s.t.tries {
				// It never got going: wrong flags, the port is taken…
				log.Printf("collie desktop: Collie stopped %d times right after starting (%v); giving up", quick, c.err)
				return exitStatus(c.err)
			}
			log.Printf("collie desktop: Collie stopped (%v); starting it again in %s", c.err, wait)
			restart = time.After(wait)
			wait = min(wait*2, s.t.maxWait)
		case <-restart:
			restart = nil
			s.mu.Lock()
			again := !s.held && !s.closing && s.cur == nil
			if again {
				s.restarts++
			}
			s.mu.Unlock()
			if again {
				if err := s.start(); err != nil {
					log.Printf("collie desktop: %v", err)
					restart = time.After(wait)
				}
			}
		}
	}
}

// start runs the server, with the write end of a pipe as FDEnv for it to
// ask for updates on.
func (s *supervisor) start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return errors.New("shutting down")
	}
	if s.cur != nil {
		return nil
	}
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd := exec.Command(s.exe, s.args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.ExtraFiles = []*os.File{w} // fd 3
	cmd.Env = append(os.Environ(), FDEnv+"=3")
	if err := cmd.Start(); err != nil {
		r.Close()
		w.Close()
		return fmt.Errorf("start Collie: %w", err)
	}
	w.Close()
	c := &child{cmd: cmd, started: time.Now(), done: make(chan struct{})}
	s.cur = c
	go s.read(r)
	go func() {
		err := cmd.Wait()
		s.mu.Lock()
		c.err = err
		if s.cur == c {
			s.cur = nil // (before done: Start may come right after Stop)
		}
		s.mu.Unlock()
		close(c.done)
		s.exits <- c
	}()
	return nil
}

// read passes on the update requests a server writes to its pipe.
func (s *supervisor) read(r *os.File) {
	defer r.Close()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 64<<10)
	for sc.Scan() {
		var args []string
		if err := json.Unmarshal(sc.Bytes(), &args); err != nil || len(args) < 3 || args[1] != "update" || args[2] != "apply" {
			log.Printf("collie desktop: not an update request: %.200q", sc.Text())
			continue
		}
		select {
		case s.requests <- args[3:]:
		default: // one is waiting already
		}
	}
}

// stopCur stops the server, if it runs: SIGTERM, then SIGKILL.
func (s *supervisor) stopCur() {
	s.mu.Lock()
	c := s.cur
	s.mu.Unlock()
	if c == nil {
		return
	}
	_ = c.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-c.done:
	case <-time.After(s.t.stop):
		log.Printf("collie desktop: Collie did not stop within %s; killing it", s.t.stop)
		_ = c.cmd.Process.Kill()
		<-c.done
	}
}

func (s *supervisor) shutdown() {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	s.stopCur()
}

// Stop, Start and State are update.Service, for the apply step: unit is
// the server.

func (s *supervisor) Stop(string) error {
	s.mu.Lock()
	s.held = true
	s.mu.Unlock()
	s.stopCur()
	return nil
}

func (s *supervisor) Start(string) error {
	s.mu.Lock()
	s.held, s.restarts = false, 0
	s.mu.Unlock()
	return s.start()
}

func (s *supervisor) State(string) (bool, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur != nil, s.restarts, nil
}

func exitStatus(err error) int {
	var xe *exec.ExitError
	if errors.As(err, &xe) && xe.ExitCode() > 0 {
		return xe.ExitCode()
	}
	return 1
}

// Pipe is the server's end of its pipe to the supervisor (FDEnv), or nil
// when no supervisor runs it. It is closed on exec, so that nothing the
// server starts (agents, terminals) gets it.
func Pipe() *os.File {
	v := os.Getenv(FDEnv)
	if v == "" {
		return nil
	}
	_ = os.Unsetenv(FDEnv)
	fd, err := strconv.Atoi(v)
	if err != nil || fd < 3 {
		return nil
	}
	syscall.CloseOnExec(fd)
	return os.NewFile(uintptr(fd), "supervisor")
}

// Request asks the supervisor on pipe to run the apply step with args
// (Config.Launch for the updater).
func Request(pipe *os.File, args []string) error {
	b, err := json.Marshal(args)
	if err != nil {
		return err
	}
	_, err = pipe.Write(append(b, '\n'))
	return err
}
