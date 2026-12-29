package session

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/store"
)

func newOnce(t *testing.T, m *Manager, a Actor, project, at string) model.Schedule {
	t.Helper()
	sc, err := m.CreateSchedule(a, ScheduleReq{ProjectID: ptr(project), Prompt: ptr("check the deploy"), Once: ptr(at), TZ: ptr("Asia/Tokyo")})
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func schedule(t *testing.T, m *Manager, id string) model.Schedule {
	t.Helper()
	sc, ok := m.st.Schedule(id)
	if !ok {
		t.Fatalf("schedule %s is gone", id)
	}
	return sc
}

// A time on a clock, also where daylight saving starts and ends.
func TestOnceTime(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		at, tz, want string
		err          error
	}{
		{"2026-12-28T12:05", "Asia/Tokyo", "2026-12-28T03:05Z", nil},
		{" 2026-12-28T12:05 ", "America/New_York", "2026-12-28T17:05Z", nil},
		{"2026-03-08T01:59", "America/New_York", "2026-03-08T06:59Z", nil},
		{"2026-03-08T02:30", "America/New_York", "", errOnceSkipped}, // 2:00 becomes 3:00
		{"2026-03-08T03:00", "America/New_York", "2026-03-08T07:00Z", nil},
		{"2026-11-01T01:30", "America/New_York", "2026-11-01T05:30Z", nil}, // the first of two
		{"2026-11-01T02:00", "America/New_York", "2026-11-01T07:00Z", nil},
		{"2026-10-25T02:30", "Europe/Berlin", "2026-10-25T00:30Z", nil},
		{"2026-04-05T01:45", "Australia/Lord_Howe", "2026-04-04T14:45Z", nil}, // half an hour, twice
		{"2025-12-31T23:59", "UTC", "", errOncePast},
		{"2026-01-01T00:00", "UTC", "", errOncePast}, // now
		{"2026-02-30T09:00", "UTC", "", errOnceFormat},
		{"2026-12-28T12:05:00+09:00", "Asia/Tokyo", "", errOnceFormat},
		{"tomorrow", "UTC", "", errOnceFormat},
	} {
		got, err := OnceTime(c.at, c.tz, from)
		if !errors.Is(err, c.err) {
			t.Errorf("%s in %s: %v, want %v", c.at, c.tz, err, c.err)
		} else if err == nil && got.UTC().Format("2006-01-02T15:04Z") != c.want {
			t.Errorf("%s in %s is %s, want %s", c.at, c.tz, got.UTC(), c.want)
		}
	}
	for _, tz := range []string{"", "Local", "Mars/Olympus"} {
		if _, err := OnceTime("2026-12-28T12:05", tz, from); err == nil {
			t.Errorf("time zone %q accepted", tz)
		}
	}
}

// It runs once, at its time, and nothing is planned after that.
func TestScheduleRunsOnce(t *testing.T) {
	m, now := newScheduleTestManager(t, "2026-11-27 08:00")
	sc := newOnce(t, m, alice, "pa", "2026-11-27T09:00")
	if sc.Cron != "" || fmtMs(sc.NextAt) != "2026-11-27 09:00" || sc.Done() {
		t.Fatalf("created %+v", sc)
	}
	if next := m.runDue(now.now()); fmtMs(next.UnixMilli()) != "2026-11-27 09:00" {
		t.Errorf("next planned: %s", fmtMs(next.UnixMilli()))
	}
	now.set(clockAt(t, "2026-11-27 09:00"))
	if next := m.runDue(now.now()); !next.IsZero() {
		t.Errorf("planned after it ran: %s", next)
	}
	got := waitRuns(t, m, sc.ID)
	if len(got.Runs) != 1 || got.Runs[0].Trigger != model.RunScheduled || got.Runs[0].SessionID == "" || fmtMs(got.Runs[0].Planned) != "2026-11-27 09:00" {
		t.Fatalf("runs %+v", got.Runs)
	}
	if !got.Done() || got.NextAt != 0 || got.NotRun != "" {
		t.Fatalf("after it ran: %+v", got)
	}
	// (Its session failed: no podman here. It ran all the same, and doesn't
	// count towards pausing.)
	if got.Runs[0].Status != model.RunError || got.Failures != 0 || got.Paused {
		t.Errorf("after a failed run: %+v", got)
	}
	// Never again: not a day later, nor a year.
	for _, at := range []string{"2026-11-28 09:00", "2027-11-27 09:00"} {
		now.set(clockAt(t, at))
		if m.runDue(now.now()); len(schedule(t, m, sc.ID).Runs) != 1 {
			t.Fatalf("ran again on %s", at)
		}
	}
	// There is nothing to pause; other changes leave it done.
	if _, err := m.PatchSchedule(alice, sc.ID, ScheduleReq{Paused: ptr(true)}); !errors.Is(err, errOnceOver) {
		t.Errorf("pausing it: %v", err)
	}
	got, err := m.PatchSchedule(alice, sc.ID, ScheduleReq{Title: ptr("Deploy"), Once: ptr("2026-11-27T09:00"), Cron: ptr(""), TZ: ptr("Asia/Tokyo")})
	if err != nil || got.Title != "Deploy" || !got.Done() {
		t.Errorf("renamed: %+v %v", got, err)
	}
	// A run by hand leaves it done, and a new time plans it again.
	if _, err := m.RunScheduleNow(alice, sc.ID); err != nil {
		t.Errorf("run now: %v", err)
	}
	if got := waitRuns(t, m, sc.ID); len(got.Runs) != 2 || !got.Done() {
		t.Errorf("after a run by hand: %+v", got)
	}
	got, err = m.PatchSchedule(alice, sc.ID, ScheduleReq{Once: ptr("2027-12-01T07:30")})
	if err != nil || fmtMs(got.NextAt) != "2027-12-01 07:30" || got.Done() || len(got.Runs) != 2 {
		t.Errorf("a new time: %+v %v", got, err)
	}
}

func TestOnceCreateAndEdit(t *testing.T) {
	m, now := newScheduleTestManager(t, "2026-11-27 08:00")
	create := func(req ScheduleReq) error {
		req.ProjectID, req.Prompt = ptr("pa"), ptr("x")
		_, err := m.CreateSchedule(alice, req)
		return err
	}
	for _, c := range []struct {
		req  ScheduleReq
		want error
	}{
		{ScheduleReq{Once: ptr("2026-11-27T08:00"), TZ: ptr("Asia/Tokyo")}, errOncePast},
		{ScheduleReq{Once: ptr("2026-11-27T09:00"), TZ: ptr("Asia/Tokyo"), Cron: ptr("0 9 * * *")}, errCronAndOnce},
		{ScheduleReq{Once: ptr("9:00"), TZ: ptr("Asia/Tokyo")}, errOnceFormat},
		{ScheduleReq{Once: ptr("2027-03-14T02:30"), TZ: ptr("America/New_York")}, errOnceSkipped},
	} {
		if err := create(c.req); !errors.Is(err, c.want) {
			t.Errorf("%v: %v, want %v", c.req, err, c.want)
		}
	}
	if err := create(ScheduleReq{Once: ptr("  "), Cron: ptr("")}); err == nil {
		t.Error("a schedule without a time was accepted")
	}
	if n := len(m.Schedules("alice")); n != 0 {
		t.Fatalf("%d schedules made", n)
	}
	// The user's own may start any time from now on.
	if err := create(ScheduleReq{Once: ptr("2026-11-27T08:01"), TZ: ptr("Asia/Tokyo")}); err != nil {
		t.Errorf("in a minute: %v", err)
	}

	// From recurring to once and back. The time zone counts too.
	sc := newSchedule(t, m, alice, "pa", "0 9 * * *")
	sc, err := m.PatchSchedule(alice, sc.ID, ScheduleReq{Once: ptr("2026-12-01T09:00"), Cron: ptr("")})
	if err != nil || sc.Cron != "" || fmtMs(sc.NextAt) != "2026-12-01 09:00" {
		t.Fatalf("to once: %+v %v", sc, err)
	}
	sc, _ = m.PatchSchedule(alice, sc.ID, ScheduleReq{TZ: ptr("UTC")})
	if fmtMs(sc.NextAt) != "2026-12-01 18:00" {
		t.Errorf("in another time zone: %s", fmtMs(sc.NextAt))
	}
	now.set(clockAt(t, "2026-12-02 08:00"))
	m.runDue(now.now())
	now.add(catchUpGap) // (the one above was late too)
	m.runDue(now.now())
	waitRuns(t, m, sc.ID)
	sc, err = m.PatchSchedule(alice, sc.ID, ScheduleReq{Cron: ptr("0 9 * * *"), TZ: ptr("Asia/Tokyo")})
	if err != nil || sc.Once != "" || sc.Cron != "0 9 * * *" || fmtMs(sc.NextAt) != "2026-12-02 09:00" || len(sc.Runs) != 1 {
		t.Errorf("to recurring: %+v %v", sc, err)
	}
}

// Paused when its time comes: it doesn't run, and can't be resumed without a
// new time.
func TestOncePaused(t *testing.T) {
	m, now := newScheduleTestManager(t, "2026-11-27 08:00")
	sc := newOnce(t, m, alice, "pa", "2026-11-27T09:00")
	pause := func(p bool) (model.Schedule, error) { return m.PatchSchedule(alice, sc.ID, ScheduleReq{Paused: &p}) }

	// In time, it goes on as planned.
	if got, err := pause(true); err != nil || got.NextAt != 0 || got.Done() {
		t.Fatalf("paused: %+v %v", got, err)
	}
	if got, err := pause(false); err != nil || fmtMs(got.NextAt) != "2026-11-27 09:00" {
		t.Fatalf("resumed: %+v %v", got, err)
	}
	pause(true)
	now.set(clockAt(t, "2026-11-27 10:00"))
	if m.runDue(now.now()); len(schedule(t, m, sc.ID).Runs) != 0 {
		t.Fatal("ran while paused")
	}
	if _, err := pause(false); !errors.Is(err, errOncePast) {
		t.Errorf("resumed after its time: %v", err)
	}
	if got := schedule(t, m, sc.ID); !got.Paused {
		t.Errorf("after that: %+v", got)
	}
	got, err := m.PatchSchedule(alice, sc.ID, ScheduleReq{Paused: ptr(false), Once: ptr("2026-11-28T09:00")})
	if err != nil || got.Paused || fmtMs(got.NextAt) != "2026-11-28 09:00" {
		t.Errorf("with a new time: %+v %v", got, err)
	}
	// Run by hand after its time, it has had its run.
	pause(true)
	now.set(clockAt(t, "2026-11-29 09:00"))
	if _, err := m.RunScheduleNow(alice, sc.ID); err != nil {
		t.Fatal(err)
	}
	if got := waitRuns(t, m, sc.ID); got.Paused || !got.Done() {
		t.Errorf("run by hand after its time: %+v", got)
	}
}

// Collie wasn't running at its time: it runs once when Collie is back.
func TestOnceCatchesUp(t *testing.T) {
	m, now := newScheduleTestManager(t, "2026-11-27 08:00")
	sc := newOnce(t, m, alice, "pa", "2026-11-27T09:00")
	now.set(clockAt(t, "2026-12-04 08:00"))
	m.runDue(now.now())
	m.runDue(now.now())
	got := waitRuns(t, m, sc.ID)
	if len(got.Runs) != 1 || got.Runs[0].Trigger != model.RunCatchUp || got.Runs[0].Missed != 0 || fmtMs(got.Runs[0].Planned) != "2026-11-27 09:00" || !got.Done() {
		t.Fatalf("after a week: %+v", got)
	}
}

// An earlier run still going: its run waits for it, without being lost.
func TestOnceWaitsForTheRunBefore(t *testing.T) {
	m, now := newScheduleTestManager(t, "2026-11-27 08:00")
	var told notes
	m.NotifySchedule = told.hook
	sc := newOnce(t, m, alice, "pa", "2026-11-27T09:00")
	// Started by hand before its time: an extra run.
	putRun(m, sc, "s1", model.StatusRunning)
	for _, at := range []string{"2026-11-27 09:00", "2026-11-27 11:00"} {
		now.set(clockAt(t, at))
		m.runDue(now.now())
		if got := schedule(t, m, sc.ID); len(got.Runs) != 1 || !got.Waits || fmtMs(got.NextAt) != "2026-11-27 09:00" || got.Done() {
			t.Fatalf("at %s: %+v", at, got)
		}
	}
	m.updateSession("s1", func(x *model.Session) { x.Status = model.StatusIdle })
	m.runDue(now.now())
	got := waitRuns(t, m, sc.ID)
	// (On schedule, with when it was planned: Collie was running.)
	if len(got.Runs) != 2 || got.Runs[0].Trigger != model.RunScheduled || fmtMs(got.Runs[0].Planned) != "2026-11-27 09:00" || got.Waits || !got.Done() {
		t.Fatalf("after the run before: %+v", got)
	}

	// Not for ever: a day later it is told as not run.
	sc = newOnce(t, m, alice, "pa", "2026-11-27T12:00")
	putRun(m, sc, "s2", model.StatusRunning)
	now.set(clockAt(t, "2026-11-28 12:00"))
	if m.runDue(now.now()); !schedule(t, m, sc.ID).Waits {
		t.Error("gave up early")
	}
	if got := told.wait(0); len(got) != 0 {
		t.Errorf("told %v", got)
	}
	now.set(clockAt(t, "2026-11-28 12:01"))
	m.runDue(now.now())
	if got := schedule(t, m, sc.ID); got.NotRun != skippedBusy || got.NextAt != 0 || got.Waits || got.Runs[0].Status != model.RunSkipped {
		t.Errorf("after a day: %+v", got)
	}
	if got := told.wait(1); strings.Join(got, ",") != "failed" {
		t.Errorf("told %v", got)
	}
	// Pausing one that waits lets go of its time.
	sc = newOnce(t, m, alice, "pa", "2026-11-28T13:00")
	putRun(m, sc, "s3", model.StatusRunning)
	now.set(clockAt(t, "2026-11-28 13:00"))
	m.runDue(now.now())
	if got, err := m.PatchSchedule(alice, sc.ID, ScheduleReq{Paused: ptr(true)}); err != nil || got.Waits || got.NextAt != 0 {
		t.Errorf("paused while it waits: %+v %v", got, err)
	}
}

// What keeps it from running is said, told, and mended by a run by hand or a
// new time. It never starts later by itself.
func TestOnceThatCannotRun(t *testing.T) {
	setup := func(t *testing.T) (*Manager, *testClock, *notes, model.Schedule, *liveAccess) {
		m, now := newScheduleTestManager(t, "2026-11-27 08:00")
		acc := newLiveAccess(m.acc.(fakeAccess))
		m.SetAccess(acc)
		told := &notes{}
		m.NotifySchedule = told.hook
		return m, now, told, newOnce(t, m, alice, "pt", "2026-11-27T09:00"), acc
	}
	notRun := func(t *testing.T, m *Manager, now *testClock, sc model.Schedule, status, why string) {
		t.Helper()
		now.set(clockAt(t, "2026-11-27 09:00"))
		m.runDue(now.now())
		got := schedule(t, m, sc.ID)
		if !strings.Contains(got.NotRun, why) || got.NextAt != 0 || got.Paused || got.Done() {
			t.Fatalf("%+v, want it not run: %s", got, why)
		}
		if len(got.Runs) != 1 || got.Runs[0].Status != status || got.Runs[0].Error != got.NotRun || got.Runs[0].SessionID != "" || fmtMs(got.Runs[0].Planned) != "2026-11-27 09:00" {
			t.Fatalf("history %+v", got.Runs)
		}
	}
	later := func(t *testing.T, m *Manager, now *testClock, sc model.Schedule) {
		t.Helper()
		now.add(48 * time.Hour)
		if m.runDue(now.now()); len(schedule(t, m, sc.ID).Runs) != 1 {
			t.Error("it started later by itself")
		}
	}

	t.Run("the project can't be reached", func(t *testing.T) {
		m, now, told, sc, acc := setup(t)
		acc.set(fakeAccess{"team": {"bob": "owner"}})
		notRun(t, m, now, sc, model.RunError, "no longer have access")
		if got := told.wait(1); strings.Join(got, ",") != "failed" {
			t.Errorf("told %v", got)
		}
		// Runs by hand that fail too leave it as it is, however many.
		for range 4 {
			if _, err := m.RunScheduleNow(alice, sc.ID); err == nil {
				t.Fatal("ran without access")
			}
		}
		if got := schedule(t, m, sc.ID); got.Paused || got.NotRun == "" || got.Failures != 0 {
			t.Errorf("after failing by hand: %+v", got)
		}
		// Moved to a project of theirs, with what went wrong left behind.
		got, err := m.PatchSchedule(alice, sc.ID, ScheduleReq{ProjectID: ptr("pa")})
		if err != nil || got.NotRun != notRunMoved || len(got.Runs) != 0 {
			t.Errorf("moved: %+v %v", got, err)
		}
		if _, err := m.RunScheduleNow(alice, sc.ID); err != nil {
			t.Error(err)
		}
		if got := waitRuns(t, m, sc.ID); got.NotRun != "" || !got.Done() {
			t.Errorf("run by hand: %+v", got)
		}
	})
	t.Run("the disk is full", func(t *testing.T) {
		m, now, told, sc, _ := setup(t)
		m.DiskFull = func() error { return errors.New("the disk is full") }
		notRun(t, m, now, sc, model.RunError, "the disk is full")
		if got := told.wait(1); strings.Join(got, ",") != "failed" {
			t.Errorf("told %v", got)
		}
		m.DiskFull = nil
		later(t, m, now, sc)
		got, err := m.PatchSchedule(alice, sc.ID, ScheduleReq{Once: ptr("2026-12-01T09:00")})
		if err != nil || got.NotRun != "" || fmtMs(got.NextAt) != "2026-12-01 09:00" {
			t.Errorf("a new time: %+v %v", got, err)
		}
	})
	t.Run("the account is disabled", func(t *testing.T) {
		m, now, _, sc, _ := setup(t)
		m.UserActive = func(string) bool { return false }
		notRun(t, m, now, sc, model.RunSkipped, skippedDisabled)
		m.UserActive = nil
		later(t, m, now, sc)
	})
	t.Run("the project is deleted", func(t *testing.T) {
		m, now, _, sc, _ := setup(t)
		m.deleteProject("pt")
		now.set(clockAt(t, "2026-11-27 09:00"))
		m.runDue(now.now())
		if _, ok := m.st.Schedule(sc.ID); ok {
			t.Error("it outlived its project")
		}
	})
}

// Those that ran don't fill the list, and the oldest of them go; what didn't
// run stays until its owner deals with it.
func TestDoneSchedulesAreTrimmed(t *testing.T) {
	m, now := newScheduleTestManager(t, "2026-11-27 08:00")
	put := func(id string, at int64, x model.Schedule) {
		x.ID, x.Owner, x.ProjectID, x.Once, x.TZ, x.UpdatedAt = id, cmp.Or(x.Owner, "alice"), "pa", "2026-11-01T09:00", "Asia/Tokyo", at
		x.Agent, x.Mode = "claude", "auto"
		m.st.PutSchedule(x)
	}
	ran := func(at int64) []model.ScheduleRun {
		return []model.ScheduleRun{{ID: "r", At: at, Planned: at, Status: model.RunOK, SessionID: "gone"}}
	}
	for i := range int64(maxDone + 5) {
		put(fmt.Sprintf("done%02d", i), 1, model.Schedule{Runs: ran(1000 + i)})
	}
	put("missed", 1, model.Schedule{NotRun: "the disk is full"})
	put("paused", 1, model.Schedule{Paused: true})
	put("bobs", 1, model.Schedule{Owner: "bob", Runs: ran(1)})
	m.runDue(now.now())
	for i := range maxDone + 5 {
		if _, ok := m.st.Schedule(fmt.Sprintf("done%02d", i)); ok != (i >= 5) {
			t.Errorf("done%02d kept: %v", i, ok)
		}
	}
	for _, id := range []string{"missed", "paused", "bobs"} {
		schedule(t, m, id)
	}

	// The limit counts what is still to run, or didn't.
	for i := range maxSchedules - 2 {
		m.st.PutSchedule(model.Schedule{ID: fmt.Sprintf("s%02d", i), Owner: "alice", ProjectID: "pa", Cron: "0 9 * * *", TZ: "UTC"})
	}
	if _, err := m.CreateSchedule(alice, ScheduleReq{ProjectID: ptr("pa"), Prompt: ptr("x"), Once: ptr("2026-12-01T09:00")}); !errors.Is(err, errTooManySchedules) {
		t.Errorf("one more: %v", err)
	}
	if _, err := m.PatchSchedule(alice, "done10", ScheduleReq{Once: ptr("2026-12-01T09:00")}); !errors.Is(err, errTooManySchedules) {
		t.Errorf("one that ran, planned again: %v", err)
	}
	if err := m.DeleteSchedule(alice, "missed"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PatchSchedule(alice, "done10", ScheduleReq{Prompt: ptr("x"), Once: ptr("2026-12-01T09:00")}); err != nil {
		t.Errorf("with room again: %v", err)
	}
}

// An update taken back: a Collie from before Once reads and writes the data
// without its fields. It must not run such a schedule again and again, and
// the next update finds it as it was.
// Its owner's AWS sign-in has ended: it doesn't run, now or by itself after
// they sign in again; they run it by hand.
func TestOnceWithoutAnAWSSignIn(t *testing.T) {
	m, _, id := newAWSTestManager(t)
	now := &testClock{}
	now.set(clockAt(t, "2026-12-03 08:00"))
	m.clock = now.now
	told := &notes{}
	m.NotifySchedule = told.hook
	sc := newOnce(t, m, alice, "pa", "2026-12-03T09:00")
	now.set(clockAt(t, "2026-12-03 09:00"))
	m.runDue(now.now())
	if got := schedule(t, m, sc.ID); got.NotRun != scheduleAWSSkipped || got.NextAt != 0 || got.Done() || len(got.Runs) != 1 || got.Runs[0].Status != model.RunSkipped {
		t.Fatalf("without a sign-in: %+v", got)
	}
	if l := told.wait(1); len(l) != 1 || l[0] != "failed" {
		t.Fatalf("told %v", l)
	}

	awsSignIn(t, m, "alice", id)
	now.set(clockAt(t, "2026-12-03 09:01"))
	m.runDue(now.now())
	if got := schedule(t, m, sc.ID); len(got.Runs) != 1 {
		t.Fatalf("it started by itself: %+v", got.Runs)
	}
	if _, err := m.RunScheduleNow(alice, sc.ID); err != nil {
		t.Fatal(err)
	}
	waitRuns(t, m, sc.ID)
	if got := schedule(t, m, sc.ID); !got.Done() || got.NotRun != "" {
		t.Fatalf("run by hand: %+v", got)
	}
}

func TestOnceAfterAnOlderCollie(t *testing.T) {
	m, now := newScheduleTestManager(t, "2026-11-27 08:00")
	waiting := newOnce(t, m, alice, "pa", "2026-12-28T12:05")
	paused := newOnce(t, m, alice, "pa", "2026-12-28T12:05")
	m.PatchSchedule(alice, paused.ID, ScheduleReq{Paused: ptr(true)})
	ran := newOnce(t, m, alice, "pa", "2026-11-27T09:00")
	now.set(clockAt(t, "2026-11-27 09:00"))
	m.runDue(now.now())
	waitRuns(t, m, ran.ID)

	// (What it knows of a schedule: no expression, and the times.)
	b, _ := json.Marshal(waiting)
	var old map[string]any
	_ = json.Unmarshal(b, &old)
	if old["cron"] != "" {
		t.Fatalf("an older Collie would read %v", old)
	}
	if _, _, err := parseSchedule("", waiting.TZ); err == nil {
		t.Fatal("an older Collie would find times for it")
	}
	drop := func(id string) {
		m.st.UpdateSchedule(id, func(x *model.Schedule) bool { x.Once, x.Waits, x.NotRun = "", false, ""; return true })
	}
	for _, sc := range []model.Schedule{waiting, paused, ran} {
		drop(sc.ID)
	}
	// One came due there: it noted a run that failed to start.
	due := newOnce(t, m, alice, "pa", "2026-11-28T09:00")
	drop(due.ID)
	m.st.UpdateSchedule(due.ID, func(x *model.Schedule) bool {
		x.NextAt = 0
		x.Runs = []model.ScheduleRun{{ID: "r", Trigger: model.RunScheduled, At: 1, Planned: due.NextAt, Status: model.RunError, Error: "invalid cron expression"}}
		return true
	})

	m.mendOnce()
	if got := schedule(t, m, waiting.ID); got.Once != "2026-12-28T12:05" || got.NextAt != waiting.NextAt {
		t.Errorf("still to come: %+v", got)
	}
	if got := schedule(t, m, ran.ID); got.Once != "2026-11-27T09:00" || !got.Done() {
		t.Errorf("one that ran: %+v", got)
	}
	if got := schedule(t, m, due.ID); got.Once != "2026-11-28T09:00" || got.NotRun != notRunOlder || got.Done() {
		t.Errorf("one that came due there: %+v", got)
	}
	if got := schedule(t, m, paused.ID); got.Once == "" || !got.Paused || got.Done() {
		t.Errorf("a paused one: %+v", got)
	} else if _, err := m.PatchSchedule(alice, paused.ID, ScheduleReq{Paused: ptr(false)}); !errors.Is(err, errOncePast) {
		t.Errorf("resumed, its time unknown: %v", err)
	}
	// Mending again changes nothing, and nothing runs that shouldn't.
	before, _ := json.Marshal(m.Schedules("alice"))
	m.mendOnce()
	now.set(clockAt(t, "2026-12-01 09:00"))
	m.runDue(now.now())
	if after, _ := json.Marshal(m.Schedules("alice")); string(after) != string(before) {
		t.Errorf("changed:\n%s\n%s", before, after)
	}
}

func TestOncePersists(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st.PutSchedule(model.Schedule{ID: "s1", Owner: "alice", Once: "2026-12-28T12:05", TZ: "Asia/Tokyo", NextAt: 5, Waits: true})
	st.PutSchedule(model.Schedule{ID: "s2", Owner: "alice", Once: "2026-12-28T12:05", TZ: "Asia/Tokyo", NotRun: "why"})
	st.Flush()
	st2, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := st2.Schedule("s1")
	b, _ := st2.Schedule("s2")
	if a.Once != "2026-12-28T12:05" || !a.Waits || a.NextAt != 5 || b.NotRun != "why" {
		t.Errorf("read back %+v %+v", a, b)
	}
}

// A project that moves to the host, or to another user, takes along what is
// still to come, paused; one that has run stays as it is.
func TestOnceMovesWithItsProject(t *testing.T) {
	m, now := newScheduleTestManager(t, "2026-11-27 08:00")
	ran := newOnce(t, m, alice, "pa", "2026-11-27T09:00")
	now.set(clockAt(t, "2026-11-27 09:00"))
	m.runDue(now.now())
	waitRuns(t, m, ran.ID)
	soon := newOnce(t, m, alice, "pa", "2026-11-28T09:00")
	missed := newOnce(t, m, alice, "pa", "2026-11-28T09:00")
	m.st.UpdateSchedule(missed.ID, func(x *model.Schedule) bool { x.NextAt, x.NotRun = 0, "the disk is full"; return true })

	m.pauseProjectSchedules("pa")
	if got := schedule(t, m, soon.ID); !got.Paused || got.NextAt != 0 || got.PausedWhy != whyHostRun || got.Done() {
		t.Errorf("to the host, still to come: %+v", got)
	}
	if got := schedule(t, m, ran.ID); got.Paused || !got.Done() {
		t.Errorf("to the host, has run: %+v", got)
	}
	if got := schedule(t, m, missed.ID); got.Paused || got.NotRun == "" {
		t.Errorf("to the host, didn't run: %+v", got)
	}

	if o := m.OffboardingPreview("alice"); len(o.Schedules) != 2 {
		t.Fatalf("to hand over: %+v", o.Schedules)
	}
	res, err := m.TransferUser("alice", TransferReq{To: "user:bob"})
	if err != nil || res.Schedules != 2 {
		t.Fatalf("handed over: %+v %v", res, err)
	}
	bob := Actor{ID: "bob", Name: "bob"}
	for _, id := range []string{soon.ID, missed.ID} {
		if got := schedule(t, m, id); got.Owner != "bob" || !got.Paused || got.NotRun != "" || got.Done() {
			t.Errorf("bob's now: %+v", got)
		}
	}
	if got := schedule(t, m, ran.ID); got.Owner != "alice" {
		t.Errorf("one that has run went to %s", got.Owner)
	}
	if got, err := m.PatchSchedule(bob, soon.ID, ScheduleReq{Paused: ptr(false)}); err != nil || fmtMs(got.NextAt) != "2026-11-28 09:00" {
		t.Errorf("bob turns it on in time: %+v %v", got, err)
	}
	now.set(clockAt(t, "2026-11-29 09:00"))
	if _, err := m.PatchSchedule(bob, missed.ID, ScheduleReq{Paused: ptr(false)}); !errors.Is(err, errOncePast) {
		t.Errorf("bob turns it on too late: %v", err)
	}
}

func TestHomeSchedulesOnce(t *testing.T) {
	m, now := newScheduleTestManager(t, "2026-11-27 10:00")
	m.st.PutProject(model.Project{ID: "ha", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container"})
	create := func(args map[string]any) (string, bool) {
		args["project"], args["prompt"], args["timezone"] = "home", "check the deploy", "Asia/Tokyo"
		return call(t, m, "alice", "create_schedule", args)
	}
	text, isErr := create(map[string]any{"at": "2026-11-28T09:00"})
	if isErr || !strings.Contains(text, "Sat 2026-11-28 09:00 JST") || strings.Contains(text, "cron") {
		t.Fatalf("create: %s", text)
	}
	list := m.Schedules("alice")
	if len(list) != 1 || list[0].Once != "2026-11-28T09:00" || !list[0].FromHome {
		t.Fatalf("created %+v", list)
	}
	// A run in Home can't have itself started again right away: the same
	// gap as between the runs of a cron expression.
	for at, want := range map[string]string{
		"2026-11-27T10:01": "at least 5 minutes from now",
		"2026-11-27T10:04": "at least 5 minutes from now",
		"2026-11-27T09:00": "that time has passed",
		"tomorrow":         "2026-12-28T12:05",
	} {
		if text, isErr := create(map[string]any{"at": at}); !isErr || !strings.Contains(text, want) {
			t.Errorf("at %s: %s", at, text)
		}
	}
	if text, isErr := create(map[string]any{}); !isErr || !strings.Contains(text, "`at`") {
		t.Errorf("without a time: %s", text)
	}
	if text, isErr := create(map[string]any{"at": "2026-11-28T09:00", "cron": "0 9 * * *"}); !isErr || !strings.Contains(text, "not both") {
		t.Errorf("both: %s", text)
	}
	if text, isErr := create(map[string]any{"at": "2026-11-27T10:05"}); isErr {
		t.Errorf("in 5 minutes: %s", text)
	}

	now.set(clockAt(t, "2026-11-28 09:00"))
	m.runDue(now.now())
	m.lastCatchUp = time.Time{}
	m.runDue(now.now())
	for _, sc := range m.Schedules("alice") {
		waitRuns(t, m, sc.ID)
	}
	if text, _ := call(t, m, "alice", "list_schedules", map[string]any{}); strings.Count(text, `"done": true`) != 2 || strings.Contains(text, "nextRuns") {
		t.Errorf("list after they ran: %s", text)
	}
	m.setNotRun(list[0].ID, "the disk is full")
	if text, _ := call(t, m, "alice", "list_schedules", map[string]any{}); !strings.Contains(text, `"didNotRun": "the disk is full"`) {
		t.Errorf("list of one that didn't run: %s", text)
	}
}
