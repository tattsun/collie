// Package healthcheck runs the health checks of the containers that
// Podman runs inside a project's container (Allow containers inside).
// Podman leaves their schedule to systemd timers, and there is no systemd
// in there: without this, a container's health stays "starting" for good,
// and `depends_on: condition: service_healthy` or `compose up --wait`
// never get going.
//
// It runs as the container's main process, as the container's user, so
// it sees the same containers as the agents' `podman`.
package healthcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	// tick is how often the containers are looked at.
	tick = time.Second
	// relist is how often Podman is asked which containers run, while any
	// do (a podman ps costs some 40 ms of CPU).
	relist = 5 * time.Second
	// grace is how long a check may take beyond its own timeout, which
	// podman enforces, before it is killed.
	grace = 30 * time.Second
)

// Config is a container's health check, as podman inspect reports it.
type Config struct {
	Test          []string      `json:"Test"`
	Interval      time.Duration `json:"Interval"`
	StartPeriod   time.Duration `json:"StartPeriod"`
	StartInterval time.Duration `json:"StartInterval"`
	Timeout       time.Duration `json:"Timeout"`
}

// scheduled tells whether the check runs on a schedule: an interval of
// "disable" (0) means only by hand, as with Podman.
func (c *Config) scheduled() bool {
	return c != nil && len(c.Test) > 0 && c.Test[0] != "NONE" && c.Interval > 0
}

// every is the time between checks at now, for a container started at
// started: StartInterval during the start period, if set (as in Docker).
func (c *Config) every(started, now time.Time) time.Duration {
	d := c.Interval
	if c.StartInterval > 0 && now.Before(started.Add(c.StartPeriod)) {
		d = c.StartInterval
	}
	return max(d, time.Second)
}

// Running is a running container as podman ps lists it. StartedAt tells a
// restarted container from the one before.
type Running struct {
	ID        string `json:"Id"`
	StartedAt int64  `json:"StartedAt"`
}

// Info is what podman inspect tells about a container.
type Info struct {
	Started time.Time
	Check   *Config
}

// Podman is what the runner needs of podman.
type Podman interface {
	List(ctx context.Context) ([]Running, error)
	Inspect(ctx context.Context, id string) (Info, error)
	Check(ctx context.Context, id string) error
}

// Run checks the containers' health on their schedules until ctx ends.
// As the container's main process, it must not end otherwise: the
// container (and the agents in it) would go with it.
func Run(ctx context.Context) {
	for ctx.Err() == nil {
		func() {
			defer func() {
				if p := recover(); p != nil {
					fmt.Fprintln(os.Stderr, "collie healthchecks:", p)
				}
			}()
			newRunner(cli{}, anyConmon, time.Now).run(ctx)
		}()
		select {
		case <-ctx.Done():
		case <-time.After(time.Minute):
		}
	}
}

type runner struct {
	podman Podman
	// busy tells cheaply whether any container runs at all: if not, Podman
	// isn't asked.
	busy func() bool
	now  func() time.Time

	ctrs   map[string]*ctr
	listed time.Time // last podman ps
	failed bool      // the last podman ps failed (logged once)
	done   chan done
}

type ctr struct {
	startedAt int64 // podman ps's, to tell restarts apart
	started   time.Time
	check     *Config // nil: none on a schedule
	next      time.Time
	running   bool // a check is under way
}

type done struct {
	id        string
	startedAt int64
}

func newRunner(p Podman, busy func() bool, now func() time.Time) *runner {
	return &runner{podman: p, busy: busy, now: now, ctrs: map[string]*ctr{}, done: make(chan done)}
}

func (r *runner) run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case d := <-r.done:
			r.finished(d)
		case <-t.C:
			r.step(ctx)
		}
	}
}

// finished schedules a container's next check after one ended: an
// interval after it ended, as in Docker.
func (r *runner) finished(d done) {
	c, ok := r.ctrs[d.id]
	if !ok || c.startedAt != d.startedAt {
		return // gone or restarted meanwhile
	}
	now := r.now()
	c.running = false
	c.next = now.Add(c.check.every(c.started, now))
}

// step refreshes the list when due and starts the checks that are due.
func (r *runner) step(ctx context.Context) {
	if !r.busy() {
		clear(r.ctrs)
		r.listed = time.Time{}
		return
	}
	now := r.now()
	if r.listed.IsZero() || now.Sub(r.listed) >= relist {
		r.listed = now
		r.refresh(ctx)
	}
	for id, c := range r.ctrs {
		if c.check == nil || c.running || now.Before(c.next) {
			continue
		}
		c.running = true
		go r.checkOne(ctx, id, c.startedAt, c.check.Timeout)
	}
}

func (r *runner) checkOne(ctx context.Context, id string, startedAt int64, timeout time.Duration) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	func() {
		cctx, cancel := context.WithTimeout(ctx, timeout+grace)
		defer cancel()
		defer func() {
			if p := recover(); p != nil {
				fmt.Fprintln(os.Stderr, "collie healthchecks:", p)
			}
		}()
		_ = r.podman.Check(cctx, id) // the outcome is the container's health
	}()
	select {
	case r.done <- done{id, startedAt}:
	case <-ctx.Done():
	}
}

// refresh reads which containers run, and the health check of new ones.
func (r *runner) refresh(ctx context.Context) {
	list, err := r.podman.List(ctx)
	if err != nil {
		if !r.failed {
			fmt.Fprintln(os.Stderr, "collie healthchecks: podman ps:", err)
		}
		r.failed = true
		return
	}
	r.failed = false
	seen := make(map[string]bool, len(list))
	for _, x := range list {
		seen[x.ID] = true
		if c, ok := r.ctrs[x.ID]; ok && c.startedAt == x.StartedAt {
			continue
		}
		info, err := r.podman.Inspect(ctx, x.ID)
		if err != nil {
			delete(r.ctrs, x.ID) // gone meanwhile, or try again next time
			continue
		}
		c := &ctr{startedAt: x.StartedAt, started: info.Started}
		if info.Check.scheduled() {
			if c.started.IsZero() {
				c.started = r.now()
			}
			c.check = info.Check
			// The first check comes an interval after the start, as in
			// Docker.
			c.next = c.started.Add(c.check.every(c.started, c.started))
		}
		r.ctrs[x.ID] = c
	}
	for id := range r.ctrs {
		if !seen[id] {
			delete(r.ctrs, id)
		}
	}
}

// anyConmon tells whether a container runs: each has a conmon process.
func anyConmon() bool {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return true // can't tell: ask Podman
	}
	for _, e := range ents {
		n := e.Name()
		if n == "" || n[0] < '0' || n[0] > '9' {
			continue
		}
		if b, err := os.ReadFile("/proc/" + n + "/comm"); err == nil && strings.TrimSpace(string(b)) == "conmon" {
			return true
		}
	}
	return false
}

// cli is Podman through its command line.
type cli struct{}

func podman(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "podman", args...)
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

func (cli) List(ctx context.Context) ([]Running, error) {
	out, err := podman(ctx, "ps", "--format", "json").Output()
	if err != nil {
		return nil, cmdErr(err)
	}
	var list []Running
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (cli) Inspect(ctx context.Context, id string) (Info, error) {
	out, err := podman(ctx, "inspect", "--type", "container", "--format", "json", id).Output()
	if err != nil {
		return Info{}, cmdErr(err)
	}
	var list []struct {
		State struct {
			StartedAt time.Time `json:"StartedAt"`
		} `json:"State"`
		Config struct {
			Healthcheck *Config `json:"Healthcheck"`
		} `json:"Config"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return Info{}, err
	}
	if len(list) != 1 {
		return Info{}, fmt.Errorf("podman inspect %s: %d results", id, len(list))
	}
	return Info{Started: list[0].State.StartedAt, Check: list[0].Config.Healthcheck}, nil
}

func (cli) Check(ctx context.Context, id string) error {
	return podman(ctx, "healthcheck", "run", id).Run()
}

func cmdErr(err error) error {
	if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(ee.Stderr)))
	}
	return err
}
