package healthcheck

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

type fakePodman struct {
	mu      sync.Mutex
	running []Running
	infos   map[string]Info
	listErr error
	lists   int
	inspect []string
	checks  []string
}

func (f *fakePodman) List(context.Context) ([]Running, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	return slices.Clone(f.running), f.listErr
}

func (f *fakePodman) Inspect(_ context.Context, id string) (Info, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inspect = append(f.inspect, id)
	info, ok := f.infos[id]
	if !ok {
		return Info{}, errors.New("no such container")
	}
	return info, nil
}

func (f *fakePodman) Check(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks = append(f.checks, id)
	return nil
}

func (f *fakePodman) takeChecks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.checks
	f.checks = nil
	slices.Sort(c)
	return c
}

// at runs one step at now and waits for the checks it started.
func (r *runner) at(t *testing.T, ctx context.Context, clock *time.Time, now time.Time) {
	t.Helper()
	*clock = now
	r.step(ctx)
	n := 0
	for _, c := range r.ctrs {
		if c.running {
			n++
		}
	}
	for range n {
		r.finished(<-r.done)
	}
}

func TestSchedule(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	clock := t0
	f := &fakePodman{
		running: []Running{{ID: "db", StartedAt: 1}, {ID: "web", StartedAt: 1}, {ID: "manual", StartedAt: 1}, {ID: "none", StartedAt: 1}},
		infos: map[string]Info{
			"db":     {Started: t0, Check: &Config{Test: []string{"CMD", "mysqladmin", "ping"}, Interval: 5 * time.Second, Timeout: 3 * time.Second}},
			"web":    {Started: t0, Check: &Config{Test: []string{"CMD-SHELL", "curl -f localhost"}, Interval: 30 * time.Second, StartPeriod: 20 * time.Second, StartInterval: 2 * time.Second}},
			"manual": {Started: t0, Check: &Config{Test: []string{"CMD-SHELL", "true"}}}, // --health-interval=disable
			"none":   {Started: t0},
		},
	}
	busy := true
	r := newRunner(f, func() bool { return busy }, func() time.Time { return clock })

	// Nothing is due at the start: the first check comes an interval later.
	r.at(t, ctx, &clock, t0)
	if c := f.takeChecks(); len(c) != 0 {
		t.Fatalf("checked at the start: %v", c)
	}
	if !slices.Equal(f.inspect, []string{"db", "web", "manual", "none"}) {
		t.Fatalf("inspected %v", f.inspect)
	}
	// In its start period, web goes by its start interval.
	r.at(t, ctx, &clock, t0.Add(2*time.Second))
	if c := f.takeChecks(); !slices.Equal(c, []string{"web"}) {
		t.Fatalf("at 2s: %v", c)
	}
	r.at(t, ctx, &clock, t0.Add(4*time.Second))
	if c := f.takeChecks(); !slices.Equal(c, []string{"web"}) {
		t.Fatalf("at 4s: %v", c)
	}
	r.at(t, ctx, &clock, t0.Add(5*time.Second))
	if c := f.takeChecks(); !slices.Equal(c, []string{"db"}) {
		t.Fatalf("at 5s: %v", c)
	}
	// After the start period, web's next check is 30s after its last.
	for s := 6; s <= 20; s++ {
		r.at(t, ctx, &clock, t0.Add(time.Duration(s)*time.Second))
	}
	f.takeChecks()
	r.at(t, ctx, &clock, t0.Add(21*time.Second))
	r.at(t, ctx, &clock, t0.Add(49*time.Second))
	if c := f.takeChecks(); slices.Contains(c, "web") {
		t.Fatalf("web checked before its interval: %v", c)
	}
	r.at(t, ctx, &clock, t0.Add(50*time.Second))
	if c := f.takeChecks(); !slices.Contains(c, "web") {
		t.Fatalf("web not checked 30s after its last check: %v", c)
	}
	if f.lists > 11 {
		t.Errorf("podman ps %d times in 50s (every %v at most)", f.lists, relist)
	}

	// A restarted container starts its schedule over; a removed one is
	// dropped.
	f.inspect = nil
	f.running = []Running{{ID: "db", StartedAt: 2}}
	t1 := t0.Add(60 * time.Second)
	f.infos["db"] = Info{Started: t1, Check: f.infos["db"].Check}
	r.at(t, ctx, &clock, t1)
	if !slices.Equal(f.inspect, []string{"db"}) || len(r.ctrs) != 1 {
		t.Fatalf("after a restart: inspected %v, tracking %d", f.inspect, len(r.ctrs))
	}
	f.takeChecks()
	r.at(t, ctx, &clock, t1.Add(4*time.Second))
	if c := f.takeChecks(); len(c) != 0 {
		t.Fatalf("restarted db checked early: %v", c)
	}
	r.at(t, ctx, &clock, t1.Add(5*time.Second))
	if c := f.takeChecks(); !slices.Equal(c, []string{"db"}) {
		t.Fatalf("restarted db: %v", c)
	}

	// With no container running at all, podman isn't asked.
	busy = false
	lists := f.lists
	for s := 0; s < 30; s++ {
		r.at(t, ctx, &clock, t1.Add(time.Duration(10+s)*time.Second))
	}
	if f.lists != lists || len(f.takeChecks()) != 0 || len(r.ctrs) != 0 {
		t.Errorf("idle: %d podman ps, tracking %d", f.lists-lists, len(r.ctrs))
	}
}

func TestListFailure(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	clock := t0
	f := &fakePodman{listErr: errors.New("boot ID differs")}
	r := newRunner(f, func() bool { return true }, func() time.Time { return clock })
	for s := 0; s < 10; s++ {
		r.at(t, ctx, &clock, t0.Add(time.Duration(s)*time.Second))
	}
	// Retried, but not on every tick.
	if f.lists < 2 || f.lists > 3 {
		t.Errorf("podman ps %d times in 10s while it fails", f.lists)
	}
}

func TestCheckRunsInBackground(t *testing.T) {
	// A slow check holds up neither the others nor the loop, and a
	// container isn't checked again while its check runs.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t0 := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	clock := t0
	release := make(chan struct{})
	slow := &slowPodman{started: make(chan struct{}), fakePodman: fakePodman{
		running: []Running{{ID: "slow", StartedAt: 1}, {ID: "fast", StartedAt: 1}},
		infos: map[string]Info{
			"slow": {Started: t0, Check: &Config{Test: []string{"CMD", "x"}, Interval: time.Second}},
			"fast": {Started: t0, Check: &Config{Test: []string{"CMD", "x"}, Interval: time.Second}},
		},
	}, release: release}
	r := newRunner(slow, func() bool { return true }, func() time.Time { return clock })
	clock = t0
	r.step(ctx)
	for s := 1; s <= 3; s++ {
		clock = t0.Add(time.Duration(s) * time.Second)
		r.step(ctx)
		// Only the fast one comes back.
		d := <-r.done
		if d.id != "fast" {
			t.Fatalf("got %q back", d.id)
		}
		r.finished(d)
	}
	<-slow.started
	slow.mu.Lock()
	n := 0
	for _, c := range slow.checks {
		if c == "slow" {
			n++
		}
	}
	slow.mu.Unlock()
	if n != 1 {
		t.Errorf("slow container checked %d times while its check ran", n)
	}
	close(release)
	if d := <-r.done; d.id != "slow" {
		t.Fatalf("got %q back", d.id)
	}
}

type slowPodman struct {
	fakePodman
	release, started chan struct{}
}

func (s *slowPodman) Check(ctx context.Context, id string) error {
	s.fakePodman.Check(ctx, id)
	if id == "slow" {
		close(s.started) // a second check would panic here
		<-s.release
	}
	return nil
}

func TestScheduled(t *testing.T) {
	for _, c := range []struct {
		cfg  *Config
		want bool
	}{
		{nil, false},
		{&Config{}, false},
		{&Config{Test: []string{"NONE"}, Interval: time.Second}, false},
		{&Config{Test: []string{"CMD-SHELL", "true"}}, false},
		{&Config{Test: []string{"CMD-SHELL", "true"}, Interval: time.Second}, true},
	} {
		if got := c.cfg.scheduled(); got != c.want {
			t.Errorf("%+v: scheduled %v", c.cfg, got)
		}
	}
}
