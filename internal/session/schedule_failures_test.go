package session

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
)

// notes collects what a schedule's owner was told (NotifySchedule).
type notes struct {
	mu  sync.Mutex
	got []string
}

func (n *notes) hook(sc model.Schedule, event string) {
	n.mu.Lock()
	n.got = append(n.got, event)
	n.mu.Unlock()
}

// wait returns the events once there are want of them (or after a while).
func (n *notes) wait(want int) []string {
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		n.mu.Lock()
		got := append([]string(nil), n.got...)
		n.mu.Unlock()
		if len(got) >= want || time.Now().After(deadline) {
			return got
		}
	}
}

// Failed runs in a row pause a schedule; runs that couldn't start count
// too, and their owner hears about them; a success starts the count over,
// and so does a run someone stopped... not at all.
func TestSchedulePausesAfterFailures(t *testing.T) {
	m, _ := newScheduleTestManager(t, "2026-11-27 08:00")
	var told notes
	m.NotifySchedule = told.hook
	var events []ops.Event
	var emu sync.Mutex
	unsub := ops.Subscribe(func(e ops.Event) {
		if e.Kind == "schedule.paused" {
			emu.Lock()
			events = append(events, e)
			emu.Unlock()
		}
	})
	defer unsub()
	sc := newSchedule(t, m, alice, "pa", "0 9 * * *")
	set := func(sid, st string) { m.updateSession(sid, func(x *model.Session) { x.Status = st }) }
	failures := func() int { got, _ := m.st.Schedule(sc.ID); return got.Failures }
	cantStart := func() {
		t.Helper()
		m.DiskFull = func() error { return errors.New("the disk is full") }
		defer func() { m.DiskFull = nil }()
		if run, _ := m.RunScheduleNow(alice, sc.ID); run.Status != model.RunError || run.SessionID != "" {
			t.Fatalf("run that can't start: %+v", run)
		}
	}

	putRun(m, sc, "e1", model.StatusRunning)
	set("e1", model.StatusError)
	if failures() != 1 {
		t.Fatalf("after a crash: %d", failures())
	}
	if got := told.wait(0); len(got) != 0 {
		t.Fatalf("told about a run whose session tells: %v", got)
	}
	cantStart()
	if failures() != 2 {
		t.Fatalf("after a run that couldn't start: %d", failures())
	}
	if got := told.wait(1); strings.Join(got, ",") != "failed" {
		t.Fatalf("told %v", got)
	}

	// A good run starts over; one someone stopped doesn't count.
	putRun(m, sc, "ok", model.StatusRunning)
	m.noteRunItem("ok", &model.Item{Kind: model.KindResult, Result: &model.Result{}})
	set("ok", model.StatusIdle)
	putRun(m, sc, "cut", model.StatusRunning)
	set("cut", model.StatusStopped)
	if failures() != 0 {
		t.Fatalf("after a good run and a stopped one: %d", failures())
	}

	putRun(m, sc, "e2", model.StatusRunning)
	m.noteRunItem("e2", &model.Item{Kind: model.KindResult, Text: "usage limit", Result: &model.Result{IsError: true}})
	set("e2", model.StatusIdle)
	putRun(m, sc, "e3", model.StatusRunning)
	set("e3", model.StatusError)
	cantStart()
	got, _ := m.st.Schedule(sc.ID)
	if !got.Paused || got.NextAt != 0 || got.Failures != 3 || !strings.Contains(got.PausedWhy, "3 failed runs in a row") {
		t.Fatalf("after 3 failures: paused %v next %d failures %d why %q", got.Paused, got.NextAt, got.Failures, got.PausedWhy)
	}
	if top := got.Runs[0]; top.Status != model.RunSkipped || top.Error != got.PausedWhy {
		t.Fatalf("history: %+v", top)
	}
	// Told once that it paused, not also that the run failed.
	if got := told.wait(2); strings.Join(got, ",") != "failed,paused" {
		t.Fatalf("told %v", got)
	}
	emu.Lock()
	if len(events) != 1 || events[0].Alert || events[0].Attrs["schedule"] != sc.ID {
		t.Fatalf("events %+v", events)
	}
	emu.Unlock()

	// Changing something else keeps it paused, with its reason.
	if got, _ := m.PatchSchedule(alice, sc.ID, ScheduleReq{Title: ptr("Deps")}); !got.Paused || got.PausedWhy == "" || got.Failures != 3 {
		t.Fatalf("edited: %+v", got)
	}
	// Turning it on again starts over.
	got, err := m.PatchSchedule(alice, sc.ID, ScheduleReq{Paused: ptr(false)})
	if err != nil || got.Paused || got.PausedWhy != "" || got.Failures != 0 || got.NextAt == 0 {
		t.Fatalf("resumed: %+v %v", got, err)
	}
	// A pause by its owner has no reason of Collie's.
	if got, _ := m.PatchSchedule(alice, sc.ID, ScheduleReq{Paused: ptr(true)}); got.PausedWhy != "" {
		t.Fatalf("paused by its owner: %q", got.PausedWhy)
	}
}

// A run that waits for its owner holds later runs back only so long; then
// it is given up on (its session still waits) and the next time runs.
func TestStuckRunNoLongerBlocks(t *testing.T) {
	m, now := newScheduleTestManager(t, "2026-11-27 08:00")
	sc := newSchedule(t, m, alice, "pa", "0 * * * *")
	putRun(m, sc, "s1", model.StatusWaiting)
	m.st.UpdateSession("s1", func(x *model.Session) { x.UpdatedAt = now.now().UnixMilli() })

	now.set(clockAt(t, "2026-11-27 09:00"))
	m.runDue(now.now())
	got, _ := m.st.Schedule(sc.ID)
	if got.Runs[0].Status != model.RunSkipped || got.Runs[1].Status != model.RunRunning {
		t.Fatalf("an hour later: %+v", got.Runs)
	}
	now.set(clockAt(t, "2026-11-27 14:30"))
	m.runDue(now.now())
	got = waitRuns(t, m, sc.ID)
	var stuck *model.ScheduleRun
	for i := range got.Runs {
		if got.Runs[i].SessionID == "s1" {
			stuck = &got.Runs[i]
		}
	}
	if stuck == nil || stuck.Status != model.RunError || !strings.Contains(stuck.Error, "over 6 hours") {
		t.Fatalf("stuck run: %+v", stuck)
	}
	if got.Runs[0].SessionID == "" || got.Runs[0].SessionID == "s1" {
		t.Fatalf("no new run: %+v", got.Runs[0])
	}
	if got.Failures > 1 {
		t.Errorf("giving up on a run counted as a failure: %d", got.Failures)
	}
	if s, _ := m.st.Session("s1"); s.Status != model.StatusWaiting {
		t.Errorf("the stuck session stopped waiting: %s", s.Status)
	}
	items, _, _ := m.st.LoadItems("s1")
	if len(items) != 1 || items[0].Kind != model.KindNotice || !strings.Contains(items[0].Text, "later runs no longer wait") {
		t.Errorf("notice: %+v", items)
	}
}

// After downtime, make-up runs start one by one; a run on time doesn't
// wait for them.
func TestCatchUpsAreStaggered(t *testing.T) {
	m, now := newScheduleTestManager(t, "2026-11-27 08:00")
	a := newSchedule(t, m, alice, "pa", "0 9 * * *")
	b := newSchedule(t, m, alice, "pa", "0 9 * * *")
	c := newSchedule(t, m, alice, "pa", "0 9 * * *")
	now.set(clockAt(t, "2026-11-28 09:59"))
	d := newSchedule(t, m, alice, "pa", "0 10 * * *")
	// How many of the late ones have run (they tie: any may go first).
	ran := func() int {
		n := 0
		for _, sc := range []model.Schedule{a, b, c} {
			if got := waitRuns(t, m, sc.ID); len(got.Runs) > 0 {
				if r := got.Runs[0]; r.Trigger != model.RunCatchUp || r.Missed != 2 {
					t.Errorf("make-up run %+v", r)
				}
				n++
			}
		}
		return n
	}

	now.set(clockAt(t, "2026-11-28 10:00"))
	next := m.runDue(now.now())
	if n, d := ran(), len(waitRuns(t, m, d.ID).Runs); n != 1 || d != 1 {
		t.Fatalf("at once: %d make-up runs, %d on time", n, d)
	}
	if want := now.now().Add(catchUpGap); !next.Equal(want) {
		t.Errorf("next look at %s, want %s", next, want)
	}
	now.add(catchUpGap / 2)
	m.runDue(now.now())
	if ran() != 1 {
		t.Fatal("a second make-up run too soon")
	}
	now.add(catchUpGap / 2)
	m.runDue(now.now())
	if n := ran(); n != 2 {
		t.Fatalf("one gap later: %d", n)
	}
	now.add(catchUpGap)
	m.runDue(now.now())
	if n := ran(); n != 3 {
		t.Fatalf("two gaps later: %d", n)
	}
}

// Schedules made without a time zone (by Home) are read in the zone of
// the user's browser.
func TestSchedulesTakeTheBrowsersTimeZone(t *testing.T) {
	m, _ := newScheduleTestManager(t, "2026-11-27 10:00")
	if tz := m.defaultTZ("alice"); tz == "" {
		t.Fatal("no default")
	}
	if _, err := m.PatchSessionPrefs("alice", SessionPrefsPatch{TimeZone: ptr("Mars/Olympus")}); err == nil {
		t.Fatal("an unknown zone was taken")
	}
	if _, err := m.PatchSessionPrefs("alice", SessionPrefsPatch{TimeZone: ptr("America/New_York")}); err != nil {
		t.Fatal(err)
	}
	// The browser's zone beats the zone of the latest schedule.
	newSchedule(t, m, alice, "pa", "0 9 * * *") // Asia/Tokyo
	if tz := m.defaultTZ("alice"); tz != "America/New_York" {
		t.Fatalf("default %s", tz)
	}
	if tz := m.defaultTZ("bob"); tz == "America/New_York" {
		t.Fatal("someone else's zone")
	}
	m.st.PutProject(model.Project{ID: "ha", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container"})
	if text, isErr := call(t, m, "alice", "create_schedule", map[string]any{"project": "alpha", "prompt": "x", "cron": "0 9 * * 1"}); isErr {
		t.Fatalf("create: %s", text)
	}
	for _, sc := range m.Schedules("alice") {
		if sc.Prompt == "x" && sc.TZ != "America/New_York" {
			t.Fatalf("Home's schedule is in %s", sc.TZ)
		}
	}
	// Cleared, it falls back.
	if p, _ := m.PatchSessionPrefs("alice", SessionPrefsPatch{TimeZone: ptr("")}); p.TimeZone != "" {
		t.Fatalf("not cleared: %q", p.TimeZone)
	}
}
