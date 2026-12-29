package session

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Schedules that run once (Schedule.Once), at a date and time read in the
// schedule's time zone. No later run makes up for one that doesn't happen,
// so nothing is skipped quietly:
//
//   - Its time comes while an earlier run is still going (one started by
//     hand, or from before it got this time): it waits for that one to end
//     and starts then, for onceWait at most.
//   - Its owner's AWS sign-in has ended, their account is disabled, or the
//     run can't start: it doesn't run. Schedule.NotRun says why, its owner is
//     told, and they run it by hand or choose a new time. It doesn't start by
//     itself once the reason is gone, which may be days later.
//   - Collie wasn't running at its time: it runs when Collie starts again,
//     as any schedule does.
//   - It was paused at its time: it is resumed only with a new time.
//
// A run started by hand before its time is an extra one: the run at its time
// stands. After its time, it takes the place of the run that didn't happen.
//
// Those that have run (Schedule.Done) stay in the list with their results,
// the latest maxDone of them, and don't count towards maxSchedules.

const (
	maxDone  = 20             // per user
	onceWait = 24 * time.Hour // how long an earlier run holds it back at most (longer than stuckWaiting)

	onceLayout = "2006-01-02T15:04"
)

var (
	errOnceFormat  = errors.New("write the date and time as 2026-12-28T12:05, in the schedule's time zone")
	errOncePast    = errors.New("that time has passed: choose one that is still to come")
	errOnceSkipped = errors.New("that time doesn't exist on that day: the clocks go forward over it")
	errOnceOver    = errors.New("there is no run to come")
	errOnceSoon    = fmt.Errorf("a run that Home schedules starts at least %d minutes from now", int(minScheduleGap.Minutes()))
	errCronAndOnce = errors.New("a schedule runs either again and again or once: give a cron expression or a date and time, not both")
)

// notRunMoved replaces the reason of a schedule that moved to another
// project: what went wrong is the old one's.
const notRunMoved = "It was moved to another project after its time."

// notRunOlder is the reason of one that came due under a Collie from before
// Once, which only knew that it had no cron expression for it (mendOnce).
const notRunOlder = "An older version of Collie, which can't run a schedule once, was running at that time."

func given(s *string) bool { return s != nil && strings.TrimSpace(*s) != "" }

// onceTime is the moment a clock in the time zone shows at. Of a time the
// clocks show twice (daylight saving ends) it is the first, as for cron
// expressions; one they never show is refused.
func onceTime(at, tz string) (time.Time, error) {
	loc, err := scheduleZone(tz)
	if err != nil {
		return time.Time{}, err
	}
	t, err := time.ParseInLocation(onceLayout, at, loc)
	if err != nil {
		return time.Time{}, errOnceFormat
	}
	if t.Format(onceLayout) != at {
		return time.Time{}, errOnceSkipped
	}
	_, off := t.Zone()
	if _, before := t.Add(-3 * time.Hour).Zone(); before > off {
		if first := t.Add(-time.Duration(before-off) * time.Second); first.Format(onceLayout) == at {
			t = first
		}
	}
	return t, nil
}

// OnceTime is when a schedule that runs once at a date and time would, if
// that is still to come at from.
func OnceTime(at, tz string, from time.Time) (time.Time, error) {
	t, err := onceTime(strings.TrimSpace(at), tz)
	if err == nil && !t.After(from) {
		err = errOncePast
	}
	return t, err
}

// timeOnce plans the run of a schedule that runs once, when its time was set
// (newTime) or it was paused or resumed.
func (m *Manager) timeOnce(sc *model.Schedule, newTime, fromHome bool) error {
	if sc.Paused && !newTime {
		if sc.NextAt == 0 {
			return errOnceOver
		}
		sc.NextAt, sc.Waits = 0, false
		return nil
	}
	at, err := OnceTime(sc.Once, sc.TZ, m.now())
	if err != nil {
		return err
	}
	// Or a run in Home could go on waking itself, minute after minute.
	if fromHome && at.Sub(m.now()) < minScheduleGap {
		return errOnceSoon
	}
	sc.NextAt, sc.Waits, sc.NotRun = at.UnixMilli(), false, ""
	if sc.Paused {
		sc.NextAt = 0
	}
	return nil
}

// onceOver: it was to run once, and nothing is to come: it has run, or
// couldn't.
func onceOver(sc model.Schedule) bool { return sc.Once != "" && sc.NextAt == 0 && !sc.Paused }

// ranOnce: the single run of the schedule has started. There is nothing in
// it to hand to somebody else.
func ranOnce(sc model.Schedule) bool { return onceOver(sc) && sc.NotRun == "" }

// liveSchedules counts the user's schedules but those that ran once.
func (m *Manager) liveSchedules(uid string) int {
	n := 0
	for _, sc := range m.Schedules(uid) {
		if !sc.Done() {
			n++
		}
	}
	return n
}

// onceWaits reports whether a due schedule that runs once has to wait for an
// earlier run of it, and notes that it does.
func (m *Manager) onceWaits(sc model.Schedule, now time.Time) bool {
	if sc.Once == "" || !m.userActive(sc.Owner) || now.Sub(time.UnixMilli(sc.NextAt)) > onceWait || !m.settle(sc.ID, false) {
		return false
	}
	if !sc.Waits {
		sc, _ = m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool { x.Waits = true; return true })
		m.pushSchedule(sc)
	}
	return true
}

// fireOnce handles a schedule whose single time has come: it runs, or its
// owner is told why it doesn't. Noting the run spends the time (addRun).
func (m *Manager) fireOnce(sc model.Schedule, now time.Time) model.Schedule {
	trigger, due := model.RunScheduled, sc.NextAt
	if !sc.Waits && now.Sub(time.UnixMilli(due)) > catchUpAfter {
		trigger = model.RunCatchUp
	}
	why := ""
	switch {
	case !m.userActive(sc.Owner):
		why = skippedDisabled
	case m.settle(sc.ID, false):
		why = skippedBusy
	case m.awsSkip(sc):
		why = scheduleAWSSkipped
	}
	if why == "" {
		m.launch(sc, trigger, due, 0)
	} else {
		m.addRun(sc.ID, model.ScheduleRun{Trigger: trigger, At: now.UnixMilli(), Planned: due, Status: model.RunSkipped, Error: why})
		m.failedToStart(sc.ID)
	}
	sc, _ = m.st.Schedule(sc.ID)
	return sc
}

// spendOnce: the run is the one a schedule that runs once was to have.
func spendOnce(x *model.Schedule, run model.ScheduleRun) {
	if x.Once == "" || run.Planned == 0 {
		return
	}
	x.NextAt, x.Waits, x.NotRun = 0, false, ""
	if run.Status == model.RunSkipped {
		x.NotRun = run.Error
	}
}

func (m *Manager) setNotRun(id, why string) {
	if sc, ok := m.st.UpdateSchedule(id, func(x *model.Schedule) bool { x.NotRun = why; return true }); ok {
		m.pushSchedule(sc)
	}
}

// onceRan: a run started. After its time, it is the run that a schedule that
// runs once had missed, also one paused then.
func (m *Manager) onceRan(id string) {
	now := m.now()
	sc, changed := m.st.UpdateSchedule(id, func(x *model.Schedule) bool {
		if x.Once == "" || x.NextAt != 0 || x.NotRun == "" && !x.Paused {
			return false
		}
		if at, err := onceTime(x.Once, x.TZ); err == nil && at.After(now) {
			return false // paused, with its time to come
		}
		x.NotRun, x.Paused, x.PausedWhy = "", false, ""
		return true
	})
	if changed {
		m.pushSchedule(sc)
	}
}

// trimDone deletes the schedules that ran once beyond their owner's latest
// maxDone. The sessions they started are kept.
func (m *Manager) trimDone(list []model.Schedule) {
	done := map[string][]model.Schedule{}
	for _, sc := range list {
		if sc.Done() {
			done[sc.Owner] = append(done[sc.Owner], sc)
		}
	}
	at := func(sc model.Schedule) int64 {
		if len(sc.Runs) > 0 {
			return sc.Runs[0].At
		}
		return sc.UpdatedAt
	}
	for _, l := range done {
		if len(l) <= maxDone {
			continue
		}
		sort.SliceStable(l, func(i, j int) bool { return at(l[i]) > at(l[j]) })
		for _, sc := range l[maxDone:] {
			m.deleteSchedule(sc)
		}
	}
}

// mendOnce puts back what a Collie from before Once dropped from schedules
// that run once, when it ran on this data in between (an update taken
// back): it kept NextAt and the history.
func (m *Manager) mendOnce() {
	for _, sc := range m.st.Schedules() {
		if sc.Cron != "" {
			continue
		}
		m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool {
			before := x.Once + x.NotRun
			// The latest run at a planned time, unless one by hand came after.
			var planned int64
			why := ""
			for _, r := range x.Runs {
				if r.SessionID != "" || r.Planned != 0 {
					planned = r.Planned
					if r.SessionID == "" {
						why = r.Error
					}
					break
				}
			}
			if x.Once == "" {
				if why != "" {
					why = notRunOlder
				}
				at := x.NextAt
				if at == 0 {
					at = planned
				}
				if at == 0 {
					at = x.UpdatedAt
				}
				x.Once = time.UnixMilli(at).In(zone(x.TZ)).Format(onceLayout)
			}
			if onceOver(*x) && x.NotRun == "" {
				x.NotRun = why
			}
			return x.Once+x.NotRun != before
		})
	}
}
