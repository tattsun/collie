package session

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
	_ "time/tzdata" // schedules name time zones; don't depend on the server having them

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/cron"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
)

// Schedules start a session with the same instructions at set times (a
// cron expression read in a time zone), or once, at a date and time (see
// schedule_once.go for what differs then). Each belongs to the user who
// made it: nobody else sees or changes it, and its sessions are theirs.
//
//   - Runs never overlap: a planned time that comes while the previous run
//     is still going (working, waiting for the user, or with background work
//     left, also after Collie had it go on by itself: autosend.go) is
//     skipped and noted in the history.
//   - Planned times that pass while Collie is not running are made up for
//     with a single run when it starts again, however many were missed.
//   - A run is over when its session's first turn has ended; it failed if
//     the turn ended with an error or the agent stopped before finishing.
//   - After maxFailures failed runs in a row (runs that couldn't start
//     count too) the schedule pauses itself, and its owner is told.
//   - A run waiting for its owner (an approval, a question) holds later
//     runs back for stuckWaiting at most; then the next planned time runs
//     anyway. Its session goes on waiting.
//   - Make-up runs after downtime start catchUpGap apart, not all at once.

const (
	maxSchedules    = 50               // per user
	maxScheduleRuns = 30               // history kept per schedule
	minScheduleGap  = 5 * time.Minute  // runs at most this often
	maxPromptLen    = 20000            // characters
	catchUpAfter    = 2 * time.Minute  // a run this late is a catch-up
	startTimeout    = 10 * time.Minute // a session that never got going
	scheduleTick    = 15 * time.Second
	// maxFailures failed runs in a row pause a schedule: its runs would
	// only go on failing (a project gone, an account signed out), telling
	// its owner every time.
	maxFailures = 3
	// stuckWaiting is how long a run waiting for its owner holds later runs
	// back. Long enough for someone who looks at Collie a few times a
	// working day to answer; short enough that a daily schedule whose owner
	// is away doesn't skip day after day.
	stuckWaiting = 6 * time.Hour
	// catchUpGap spaces the make-up runs after downtime: each starts a
	// container and an agent, and all at once they would compete for the
	// server just as Collie comes up.
	catchUpGap = 30 * time.Second
)

var (
	errScheduleNever    = errors.New("the schedule never runs")
	errScheduleOften    = errors.New("a schedule can run at most every 5 minutes")
	errScheduleBusy     = errors.New("the previous run is still running")
	errTooManySchedules = fmt.Errorf("you can have at most %d schedules", maxSchedules)
	errNoInstructions   = errors.New("the instructions are empty")
)

// ScheduleReq creates a schedule (ProjectID, Prompt and either Cron or Once
// are required) or changes one (nil fields are left as they are). Cron makes
// a schedule that ran once recur, and Once the other way round.
type ScheduleReq struct {
	ProjectID *string `json:"projectId"`
	Title     *string `json:"title"`
	Prompt    *string `json:"prompt"`
	Agent     *string `json:"agent"`
	Model     *string `json:"model"`
	Effort    *string `json:"effort"`
	Mode      *string `json:"mode"`
	Worktree  *bool   `json:"worktree"`
	Shared    *bool   `json:"shared"`
	Cron      *string `json:"cron"`
	Once      *string `json:"once"` // "2026-12-28T12:05", in TZ
	TZ        *string `json:"tz"`
	Paused    *bool   `json:"paused"`
	// Tell is the Home conversation told how its runs go ("" none).
	Tell *string `json:"tell"`

	fromHome bool // made by the user's Home agent
}

func (m *Manager) now() time.Time {
	if m.clock != nil {
		return m.clock()
	}
	return time.Now()
}

// Schedules lists the user's schedules.
func (m *Manager) Schedules(uid string) []model.Schedule {
	out := []model.Schedule{}
	for _, sc := range m.st.Schedules() {
		if sc.Owner == uid {
			out = append(out, sc)
		}
	}
	return out
}

// ownSchedule: other people's schedules do not exist for the user.
func (m *Manager) ownSchedule(uid, id string) (model.Schedule, error) {
	sc, ok := m.st.Schedule(strings.TrimSpace(id))
	if !ok || sc.Owner != uid {
		return model.Schedule{}, ErrNotFound
	}
	return sc, nil
}

func (m *Manager) CreateSchedule(a Actor, req ScheduleReq) (model.Schedule, error) {
	m.schedMu.Lock()
	defer m.schedMu.Unlock()
	if m.liveSchedules(a.ID) >= maxSchedules {
		return model.Schedule{}, errTooManySchedules
	}
	now := m.now()
	sc := model.Schedule{ID: model.NewID(), Owner: a.ID, Agent: "claude", TZ: m.defaultTZ(a.ID),
		CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli(), FromHome: req.fromHome}
	if req.fromHome {
		sc.Paddock = a.Paddock
	}
	if req.ProjectID == nil || req.Prompt == nil || !given(req.Cron) && !given(req.Once) {
		return model.Schedule{}, errors.New("a schedule needs a project, instructions and a time")
	}
	if err := m.applySchedule(a, &sc, req, true); err != nil {
		return model.Schedule{}, err
	}
	m.st.PutSchedule(sc)
	m.pushSchedule(sc)
	detail := map[string]any{"project": sc.ProjectID, "agent": sc.Agent, "mode": sc.Mode, "cron": sc.Cron, "paused": sc.Paused}
	if sc.Once != "" {
		delete(detail, "cron")
		detail["once"], detail["tz"] = sc.Once, sc.TZ
	}
	m.record(a, audit.Entry{Action: audit.ScheduleCreate, Scope: audit.ScopePersonal, Target: "schedule:" + sc.ID, Detail: detail})
	return sc, nil
}

// changed names the fields a schedule change sets (for the audit log: what
// changed, not what it now says).
func (req ScheduleReq) changed() []string {
	var out []string
	v := reflect.ValueOf(req)
	for i := range v.NumField() {
		f := v.Type().Field(i)
		if tag := strings.Split(f.Tag.Get("json"), ",")[0]; tag != "" && tag != "-" && v.Field(i).Kind() == reflect.Pointer && !v.Field(i).IsNil() {
			out = append(out, tag)
		}
	}
	return out
}

func (m *Manager) PatchSchedule(a Actor, id string, req ScheduleReq) (model.Schedule, error) {
	m.schedMu.Lock()
	defer m.schedMu.Unlock()
	sc, err := m.ownSchedule(a.ID, id)
	if err != nil {
		return sc, err
	}
	before, was, done := sc, sc.ProjectID, sc.Done()
	if err := m.applySchedule(a, &sc, req, false); err != nil {
		return model.Schedule{}, err
	}
	if done && !sc.Done() && m.liveSchedules(a.ID) >= maxSchedules {
		return model.Schedule{}, errTooManySchedules
	}
	// Its runs so far were in another project: their sessions and what
	// went wrong in them are that project's, and go nowhere it doesn't
	// (list_schedules shows the runs to the Homes of its project's
	// paddock, also after it moved to another one).
	moved := sc.ProjectID != was
	if moved && sc.NotRun != "" {
		sc.NotRun = notRunMoved
	}
	// Nobody is told of its runs so far any more: their owner is, at least.
	var unheard []model.Note
	if before.Tell != "" && (moved || sc.Tell == "") {
		unheard = m.dueReports(before)
	}
	sc.UpdatedAt = m.now().UnixMilli()
	// Keep runs noted since sc was read, and what they counted (or a pause
	// they caused), unless the owner pauses or resumes it now.
	sc, _ = m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool {
		runs, untold, failures := x.Runs, x.Untold, x.Failures
		paused, why := x.Paused, x.PausedWhy
		*x = sc
		x.Runs, x.Untold = runs, untold
		if moved {
			x.Runs, x.Untold, failures = nil, nil, 0
		}
		noteTell(x, x.Tell != before.Tell)
		if req.Paused == nil {
			x.Failures = failures
			if paused && why != "" {
				x.Paused, x.PausedWhy, x.NextAt = true, why, 0
			}
		}
		return true
	})
	m.pushSchedule(sc)
	m.notifyInstead(unheard)
	detail := map[string]any{"project": sc.ProjectID, "changed": req.changed()}
	if req.Mode != nil {
		detail["mode"] = sc.Mode
	}
	if req.Paused != nil {
		detail["paused"] = sc.Paused
	}
	m.record(a, audit.Entry{Action: audit.ScheduleChange, Scope: audit.ScopePersonal, Target: "schedule:" + sc.ID, Detail: detail})
	return sc, nil
}

func (m *Manager) DeleteSchedule(a Actor, id string) error {
	m.schedMu.Lock()
	defer m.schedMu.Unlock()
	sc, err := m.ownSchedule(a.ID, id)
	if err != nil {
		return err
	}
	m.deleteSchedule(sc)
	m.record(a, audit.Entry{Action: audit.ScheduleDelete, Scope: audit.ScopePersonal, Target: "schedule:" + sc.ID,
		Detail: map[string]any{"project": sc.ProjectID}})
	return nil
}

func (m *Manager) deleteSchedule(sc model.Schedule) {
	m.st.DeleteSchedule(sc.ID)
	b := mustJSON(map[string]any{"t": "schedule_del", "id": sc.ID})
	m.hub.each(func(c *Client) {
		if c.UserID == sc.Owner {
			c.enqueue(b)
		}
	})
}

// pauseProjectSchedules pauses the schedules of a project that moved to the
// host: they were made for its containers, and their runs would now run on
// the server itself. Their owners turn them on again if they should.
func (m *Manager) pauseProjectSchedules(projectID string) {
	m.schedMu.Lock()
	defer m.schedMu.Unlock()
	now := m.now().UnixMilli()
	for _, sc := range m.st.Schedules() {
		if sc.ProjectID != projectID || sc.Paused || onceOver(sc) {
			continue
		}
		sc, _ = m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool {
			x.Paused, x.NextAt, x.Waits, x.UpdatedAt, x.PausedWhy = true, 0, false, now, whyHostRun
			return true
		})
		m.pushSchedule(sc)
		m.addRun(sc.ID, model.ScheduleRun{Trigger: model.RunScheduled, At: now, Status: model.RunSkipped, Error: whyHostRun})
	}
}

const whyHostRun = "Paused: the project now runs directly on the server. Turn the schedule on again if it should run there."

// deleteSchedulesWhere removes the schedules of a deleted project or user.
// The sessions they started are not touched.
func (m *Manager) deleteSchedulesWhere(match func(model.Schedule) bool) {
	m.schedMu.Lock()
	defer m.schedMu.Unlock()
	for _, sc := range m.st.Schedules() {
		if match(sc) {
			m.deleteSchedule(sc)
		}
	}
}

// RunScheduleNow starts a run right away (paused schedules too), unless the
// previous one is still running.
func (m *Manager) RunScheduleNow(a Actor, id string) (model.ScheduleRun, error) {
	m.schedMu.Lock()
	defer m.schedMu.Unlock()
	sc, err := m.ownSchedule(a.ID, id)
	if err != nil {
		return model.ScheduleRun{}, err
	}
	if m.settle(sc.ID, false) {
		return model.ScheduleRun{}, errScheduleBusy
	}
	run := m.launch(sc, model.RunManual, 0, 0)
	if run.Status == model.RunError {
		return run, errors.New(run.Error)
	}
	return run, nil
}

// applySchedule checks a request and lays it over sc.
// errHomeScheduleWall: a schedule a Home made moves to no project of
// another paddock.
var errHomeScheduleWall = errors.New("a Home made this schedule in another paddock than that project's, and its instructions stay there: make a new schedule for that project")

func (m *Manager) applySchedule(a Actor, sc *model.Schedule, req ScheduleReq, create bool) error {
	if req.ProjectID != nil {
		p, err := m.visibleProject(a.ID, strings.TrimSpace(*req.ProjectID))
		if err != nil {
			return err
		}
		if !m.reaches(a, p) {
			return ErrNotFound
		}
		if !p.Isolated() && !a.Admin {
			return errHostOnly
		}
		// A Home wrote its instructions in its paddock: they run, and are
		// read, only there.
		if sc.FromHome && m.PaddockOf(p) != sc.Paddock {
			return errHomeScheduleWall
		}
		if sc.ProjectID != p.ID {
			sc.ProjectID = p.ID
			if req.Shared == nil {
				// The same default as a session started by hand.
				sc.Shared = p.OwnerGroup != ""
			}
		}
	}
	p, ok := m.st.Project(sc.ProjectID)
	if !ok {
		return ErrNotFound
	}
	if req.Title != nil {
		sc.Title = clip(strings.TrimSpace(*req.Title), 100)
	}
	if req.Prompt != nil {
		prompt := strings.TrimSpace(*req.Prompt)
		if prompt == "" {
			return errNoInstructions
		}
		if len([]rune(prompt)) > maxPromptLen {
			return fmt.Errorf("the instructions are too long (at most %d characters)", maxPromptLen)
		}
		sc.Prompt = prompt
	}
	if req.Agent != nil {
		if !agent.Known(*req.Agent) {
			return errUnknownAgent
		}
		if *req.Agent != sc.Agent {
			sc.Agent = *req.Agent
			if req.Mode == nil && !validMode(sc.Agent, sc.Mode) {
				sc.Mode = ""
			}
			// Models and efforts are the agent's own: back to the user's defaults.
			if req.Model == nil {
				sc.Model = ""
			}
			if req.Effort == nil {
				sc.Effort = ""
			}
		}
	}
	if req.Mode != nil {
		sc.Mode = strings.TrimSpace(*req.Mode)
	}
	if sc.Mode == "" {
		sc.Mode = agent.DefaultMode(sc.Agent)
	}
	if !validMode(sc.Agent, sc.Mode) {
		return fmt.Errorf("unknown mode %q", sc.Mode)
	}
	if req.Model != nil {
		sc.Model = strings.TrimSpace(*req.Model)
	}
	if req.Effort != nil {
		sc.Effort = strings.TrimSpace(*req.Effort)
	}
	if err := m.checkEffort(sc.Owner, sc.Agent, pickSetting(sc.Effort, "")); err != nil {
		return err
	}
	if req.Worktree != nil {
		sc.Worktree = *req.Worktree
	}
	if sc.Worktree && (req.Worktree != nil || req.ProjectID != nil) {
		if err := m.git(p, a.ID, true).CheckWorktrees(p.Path); err != nil {
			return err
		}
	}
	if req.Shared != nil {
		sc.Shared = *req.Shared
	}
	if p.OwnerGroup == "" {
		sc.Shared = false
	}
	if req.Tell != nil {
		if sc.Tell = strings.TrimSpace(*req.Tell); sc.Tell != "" {
			if err := m.checkTell(*sc, sc.Tell); err != nil {
				return err
			}
		}
	}
	retime := create
	if given(req.Cron) && given(req.Once) {
		return errCronAndOnce
	}
	was := *sc
	if given(req.Once) {
		sc.Once, sc.Cron = strings.TrimSpace(*req.Once), ""
	} else if req.Cron != nil {
		sc.Once, sc.Cron = "", strings.Join(strings.Fields(*req.Cron), " ")
		retime = true
	}
	if req.TZ != nil {
		sc.TZ = strings.TrimSpace(*req.TZ)
		retime = retime || sc.Once == ""
	}
	// (One that has run keeps its time while something else is changed.)
	newTime := sc.Once != was.Once || sc.TZ != was.TZ
	retime = retime || newTime
	if req.Paused != nil {
		// The owner decides now: Collie's reason to pause, and the failures
		// that led to it, are over.
		sc.PausedWhy, sc.Failures = "", 0
		if *req.Paused != sc.Paused {
			sc.Paused = *req.Paused
			retime = true
		}
	}
	switch {
	case !retime:
	case sc.Once != "":
		return m.timeOnce(sc, newTime, req.fromHome)
	default:
		times, err := ScheduleTimes(sc.Cron, sc.TZ, m.now(), 1)
		if err != nil {
			return err
		}
		sc.NextAt, sc.Waits, sc.NotRun = times[0].UnixMilli(), false, ""
		if sc.Paused {
			sc.NextAt = 0
		}
	}
	return nil
}

// parseSchedule reads a cron expression in a time zone.
func parseSchedule(expr, tz string) (*cron.Expr, *time.Location, error) {
	e, err := cron.Parse(expr)
	if err != nil {
		return nil, nil, err
	}
	loc, err := scheduleZone(tz)
	return e, loc, err
}

func scheduleZone(tz string) (*time.Location, error) {
	if tz == "" || strings.EqualFold(tz, "local") {
		return nil, errors.New("a schedule needs a time zone")
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("unknown time zone %q", tz)
	}
	return loc, nil
}

// ScheduleTimes lists the next n times a schedule would run after from, and
// refuses schedules that never run or run more often than every five
// minutes.
func ScheduleTimes(expr, tz string, from time.Time, n int) ([]time.Time, error) {
	e, loc, err := parseSchedule(expr, tz)
	if err != nil {
		return nil, err
	}
	var out []time.Time
	t := from.In(loc)
	// Runs that come too close together tend to come in bursts: look at
	// enough of them to see one.
	for i := 0; i < max(n, 48); i++ {
		next := e.Next(t)
		if next.IsZero() {
			break
		}
		if i > 0 && next.Sub(t) < minScheduleGap {
			return nil, errScheduleOften
		}
		if len(out) < n {
			out = append(out, next)
		}
		t = next
	}
	if len(out) == 0 {
		return nil, errScheduleNever
	}
	return out, nil
}

// defaultTZ is the time zone of the user's browser (as it last told), else
// of their latest schedule, else the server's (UTC on many cloud servers).
func (m *Manager) defaultTZ(uid string) string {
	if tz := m.SessionPrefs(uid).TimeZone; tz != "" {
		return tz
	}
	var tz string
	var at int64
	for _, sc := range m.Schedules(uid) {
		if sc.UpdatedAt > at && sc.TZ != "" {
			tz, at = sc.TZ, sc.UpdatedAt
		}
	}
	if tz != "" {
		return tz
	}
	return localTZ()
}

// localTZ names the server's time zone.
func localTZ() string {
	valid := func(name string) bool {
		_, err := time.LoadLocation(name)
		return name != "" && !strings.EqualFold(name, "local") && err == nil
	}
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); valid(tz) {
		return tz
	}
	if p, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(p, "zoneinfo/"); ok && valid(name) {
			return name
		}
	}
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		if tz := strings.TrimSpace(string(b)); valid(tz) {
			return tz
		}
	}
	return "UTC"
}

// ---- running ----

// StartSchedules has the schedules run from now on. Collie calls it once the
// server is set up, along with what a build adds: until then nobody would
// hear of a run that was missed or couldn't start, and a conversation on
// another server (SetReportsElsewhere) would look like one that is gone,
// with nothing kept for it.
func (m *Manager) StartSchedules() { m.schedGoOnce.Do(func() { close(m.schedGo) }) }

// runSchedules starts runs as they come due. Its first pass makes up for
// the times missed while Collie was not running.
func (m *Manager) runSchedules() {
	stop := m.bg.stopped()
	for {
		next := m.runDue(m.now())
		m.tellRuns()
		wait := scheduleTick
		if !next.IsZero() {
			wait = min(wait, max(time.Until(next), time.Second))
		}
		select {
		case <-time.After(wait):
		case <-stop:
			return
		}
	}
}

// runDue starts the runs that are due at now and returns the earliest
// planned time left.
func (m *Manager) runDue(now time.Time) time.Time {
	m.schedMu.Lock()
	defer m.schedMu.Unlock()
	var earliest time.Time
	sooner := func(t time.Time) {
		if earliest.IsZero() || t.Before(earliest) {
			earliest = t
		}
	}
	list := m.st.Schedules()
	m.trimDone(list)
	for _, sc := range list {
		if sc.Paused || sc.NextAt == 0 {
			continue
		}
		if now.UnixMilli() >= sc.NextAt {
			if m.onceWaits(sc, now) {
				continue // looked at again every scheduleTick
			}
			if catchUp(sc, now) {
				// One make-up run at a time; the others wait their turn.
				if turn := m.lastCatchUp.Add(catchUpGap); now.Before(turn) {
					sooner(turn)
					continue
				}
				m.lastCatchUp = now
			}
			sc = m.fire(sc, now)
		}
		if sc.NextAt != 0 {
			sooner(time.UnixMilli(sc.NextAt))
		}
	}
	return earliest
}

// catchUp reports whether a due schedule's run is a make-up one: it is
// late, or stands for more than one planned time (see fire).
func catchUp(sc model.Schedule, now time.Time) bool {
	due := time.UnixMilli(sc.NextAt)
	if now.Sub(due) > catchUpAfter {
		return true
	}
	if sc.Once != "" {
		return false
	}
	e, loc, err := parseSchedule(sc.Cron, sc.TZ)
	if err != nil {
		return false
	}
	next := e.Next(due.In(loc))
	return !next.IsZero() && !next.After(now)
}

// fire handles a schedule whose planned time has come: it moves on to the
// next planned time and starts one run, however many planned times have
// passed (more than one only when Collie was not running).
func (m *Manager) fire(sc model.Schedule, now time.Time) model.Schedule {
	if sc.Once != "" {
		return m.fireOnce(sc, now)
	}
	due := time.UnixMilli(sc.NextAt)
	e, loc, err := parseSchedule(sc.Cron, sc.TZ)
	var next time.Time
	missed := 1
	if err == nil {
		for t := e.Next(due.In(loc)); !t.IsZero() && !t.After(now) && missed < 1000; t = e.Next(t) {
			missed++
		}
		next = e.Next(now.In(loc))
	}
	sc, _ = m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool {
		x.NextAt = 0
		if !next.IsZero() {
			x.NextAt = next.UnixMilli()
		}
		return true
	})
	trigger := model.RunScheduled
	if missed > 1 || now.Sub(due) > catchUpAfter {
		trigger = model.RunCatchUp
	}
	if missed == 1 {
		missed = 0
	}
	switch {
	case err != nil:
		m.addRun(sc.ID, model.ScheduleRun{Trigger: trigger, At: now.UnixMilli(), Planned: due.UnixMilli(), Status: model.RunError, Error: err.Error()})
		m.failedToStart(sc.ID)
	case !m.userActive(sc.Owner):
		m.addRun(sc.ID, model.ScheduleRun{Trigger: trigger, At: now.UnixMilli(), Planned: due.UnixMilli(), Missed: missed,
			Status: model.RunSkipped, Error: skippedDisabled})
	case m.settle(sc.ID, false):
		m.addRun(sc.ID, model.ScheduleRun{Trigger: trigger, At: now.UnixMilli(), Planned: due.UnixMilli(), Missed: missed,
			Status: model.RunSkipped, Error: skippedBusy})
	case m.awsSkip(sc):
		m.addRun(sc.ID, model.ScheduleRun{Trigger: trigger, At: now.UnixMilli(), Planned: due.UnixMilli(), Missed: missed,
			Status: model.RunSkipped, Error: scheduleAWSSkipped})
	default:
		m.launch(sc, trigger, due.UnixMilli(), missed)
	}
	sc, _ = m.st.Schedule(sc.ID)
	return sc
}

// Why a planned time was skipped (see also scheduleAWSSkipped).
const (
	skippedDisabled = "Your account is disabled."
	skippedBusy     = "The previous run was still running."
)

// How a run is closed that nothing else ends.
const (
	runStopped     = "Stopped before it finished."
	runSessionGone = "The session was deleted before the run finished."
)

// scheduleSessionReq is the session a run starts, for the schedule's owner.
// A model or effort left empty is the owner's default at the time of the
// run ("default": the agent's own), so schedules follow changed defaults.
// The owner's instructions for all sessions reach it as they reach any
// session they start (see Runtime.startDriver).
func (m *Manager) scheduleSessionReq(sc model.Schedule) CreateSessionReq {
	shared := sc.Shared
	req := CreateSessionReq{ProjectID: sc.ProjectID, Agent: sc.Agent, Mode: sc.Mode,
		Title: sc.Title, Prompt: sc.Prompt, Worktree: sc.Worktree, Shared: &shared}
	req.Model, req.Effort = m.ResolveModelEffort(sc.Owner, sc.Agent, sc.Model, sc.Effort)
	return req
}

// launch starts a run: a new session of the schedule's owner. The run is
// noted first, with the session's id, so that the session's progress can
// find it from its very first update.
func (m *Manager) launch(sc model.Schedule, trigger string, planned int64, missed int) model.ScheduleRun {
	now := m.now().UnixMilli()
	run := model.ScheduleRun{ID: model.NewID(), Trigger: trigger, At: now, Planned: planned, Missed: missed,
		SessionID: model.NewID(), Status: model.RunRunning}
	m.addRun(sc.ID, run)
	req := m.scheduleSessionReq(sc)
	req.id, req.schedule = run.SessionID, sc.ID
	who := Actor{ID: sc.Owner, Admin: m.isAdmin(sc.Owner)}
	if sc.FromHome {
		// Home wrote its instructions: its runs may do what Home may, also
		// in a project that moved to the host after it was made, and only
		// in its paddock.
		who = m.toolActor(sc.Owner, sc.Paddock)
		req.home = model.HomeUnknown
	}
	s, err := m.createSession(who, req, "schedule")
	if err == nil {
		m.onceRan(sc.ID)
		m.goBg(func() { m.trimScheduleRuns(sc.ID) })
		return run
	}
	switch {
	case errors.Is(err, ErrNotFound):
		err = errors.New("the project is gone, or you no longer have access to it")
	case sc.FromHome && errors.Is(err, errHostOnly):
		err = errors.New("your Home agent made this schedule, and the project now runs directly on the server, where Home's schedules don't run; make a schedule for it in Collie yourself")
	}
	log.Printf("schedule %s: start run: %v", sc.ID, err)
	run, _ = m.updateRun(sc.ID, run.ID, func(r *model.ScheduleRun) {
		if s.ID == "" {
			r.SessionID = "" // no session was created
		}
		r.Status, r.Error, r.EndedAt = model.RunError, err.Error(), now
	})
	if sc.Once != "" && planned != 0 {
		m.setNotRun(sc.ID, err.Error())
	}
	m.failedToStart(sc.ID)
	return run
}

// failedToStart counts a run that couldn't start, and tells the owner (no
// session does): that it failed (of one that runs once, Schedule.NotRun says
// more), or that the schedule is paused now.
func (m *Manager) failedToStart(id string) {
	sc, paused := m.countRun(id, model.RunError)
	if notify := m.NotifySchedule; !paused && sc.ID != "" && notify != nil {
		m.goBg(func() { notify(sc, "failed") })
	}
}

// countRun counts a finished run's outcome towards pausing the schedule
// (see countOutcome), and reports whether that paused it.
func (m *Manager) countRun(id, outcome string) (model.Schedule, bool) {
	now := m.now().UnixMilli()
	paused := false
	sc, changed := m.st.UpdateSchedule(id, func(x *model.Schedule) bool {
		before := x.Failures
		paused = countOutcome(x, outcome, now)
		return paused || x.Failures != before
	})
	if changed {
		m.pushSchedule(sc)
	}
	if paused {
		m.schedulePaused(sc)
	}
	return sc, paused
}

// countOutcome counts a finished run: failures in a row, until a run
// succeeds. maxFailures of them pause the schedule, with a reason its
// owner sees and an entry in its history. It reports whether it paused it.
// One that runs once doesn't go on failing by itself: nothing to pause.
func countOutcome(x *model.Schedule, outcome string, now int64) bool {
	if x.Once != "" {
		return false
	}
	switch outcome {
	case model.RunOK:
		x.Failures = 0
		return false
	case model.RunError:
		x.Failures++
	default:
		return false
	}
	if x.Failures < maxFailures || x.Paused {
		return false
	}
	why := fmt.Sprintf("Paused after %d failed runs in a row. Check the latest one, then turn the schedule on again.", x.Failures)
	x.Paused, x.NextAt, x.UpdatedAt, x.PausedWhy = true, 0, now, why
	x.Runs = append([]model.ScheduleRun{{ID: model.NewID(), Trigger: model.RunScheduled, At: now, Status: model.RunSkipped, Error: why, Report: reports(x)}}, x.Runs...)
	trimRuns(x)
	return true
}

// schedulePaused tells about a schedule that paused itself.
func (m *Manager) schedulePaused(sc model.Schedule) {
	ops.Emit(ops.Event{Kind: "schedule.paused", Level: ops.Warn,
		Attrs: map[string]any{"schedule": sc.ID, "owner": sc.Owner, "failures": sc.Failures},
		Text:  fmt.Sprintf("Schedule %s of %s paused itself after %d failed runs in a row", sc.ID, m.loginName(sc.Owner), sc.Failures)})
	if notify := m.NotifySchedule; notify != nil {
		m.goBg(func() { notify(sc, "paused") })
	}
}

// addRun notes a run at the top of the history. A skip right after a skip
// for the same reason is folded into it.
func (m *Manager) addRun(id string, run model.ScheduleRun) {
	if run.ID == "" {
		run.ID = model.NewID()
	}
	sc, changed := m.st.UpdateSchedule(id, func(x *model.Schedule) bool {
		spendOnce(x, run)
		if run.Status == model.RunSkipped && len(x.Runs) > 0 && x.Once == "" {
			if top := &x.Runs[0]; top.Status == model.RunSkipped && top.Error == run.Error {
				top.Count = max(top.Count, 1) + 1
				top.At, top.Planned = run.At, run.Planned
				return true
			}
		}
		run.Report = reports(x)
		x.Runs = append([]model.ScheduleRun{run}, x.Runs...)
		trimRuns(x)
		return true
	})
	if changed {
		m.pushSchedule(sc)
	}
}

func (m *Manager) updateRun(id, runID string, fn func(*model.ScheduleRun)) (model.ScheduleRun, bool) {
	var run model.ScheduleRun
	sc, changed := m.st.UpdateSchedule(id, func(x *model.Schedule) bool {
		for i := range x.Runs {
			if x.Runs[i].ID == runID {
				fn(&x.Runs[i])
				run = x.Runs[i]
				return true
			}
		}
		return false
	})
	if changed {
		m.pushSchedule(sc)
	}
	return run, changed
}

// sessionBusy: the agent is at work, waiting for the user, or has
// background work left.
func sessionBusy(s model.Session) bool {
	switch s.Status {
	case model.StatusStarting, model.StatusRunning, model.StatusWaiting:
		return true
	}
	return len(s.Tasks) > 0
}

// finishRun closes a run; outcome "" takes how the first turn ended.
func finishRun(r *model.ScheduleRun, outcome, why string, now int64) {
	if outcome == "" {
		outcome = model.RunOK
		if r.Result == model.RunError {
			outcome = model.RunError
		}
	}
	r.Status, r.EndedAt = outcome, now
	switch {
	case outcome == model.RunOK:
		r.Error = "" // errors along the way that the turn got past
	case r.Error == "":
		r.Error = why
	}
}

// settle closes the schedule's runs that are over but still marked
// running (their session went away, or Collie restarted under them), and
// reports whether one is still running. After a restart nothing is.
func (m *Manager) settle(id string, restarted bool) (busy bool) {
	sc, ok := m.st.Schedule(id)
	if !ok {
		return false
	}
	now := m.now().UnixMilli()
	// count: the outcome counts towards pausing the schedule (a deleted
	// session, a restart of Collie or an owner who didn't answer are not
	// the schedule failing).
	type end struct {
		outcome, why string
		count        bool
	}
	ends := map[string]end{}
	var stuck []string
	for _, r := range sc.Runs {
		s, ok := m.st.Session(r.SessionID)
		long := s.Status == model.StatusWaiting && now-max(s.UpdatedAt, r.At) > stuckWaiting.Milliseconds()
		if r.Status != model.RunRunning {
			// Over, but Collie had its agent go on with it by itself since
			// (autosend.go).
			busy = busy || ok && s.AutoSent > 0 && sessionBusy(s) && !long
			continue
		}
		var e end
		switch {
		case r.SessionID == "" || !ok:
			e = end{model.RunError, runSessionGone, false}
		case restarted && r.Result == "":
			e = end{model.RunError, "Collie restarted before the run finished.", false}
		case restarted:
			e.count = true
		case long:
			// Asked to start the next run, after waiting long enough.
			e = end{model.RunError, fmt.Sprintf("Waited for you for over %d hours, so later runs no longer wait for it. The session still waits for your answer.", int(stuckWaiting.Hours())), false}
			stuck = append(stuck, s.ID)
		case sessionBusy(s):
			busy = true
			continue
		case s.Status == model.StatusError:
			e = end{model.RunError, "The agent stopped with an error.", true}
		case r.Result != "" || s.Status == model.StatusIdle:
			e.count = true
		case now-r.At > startTimeout.Milliseconds():
			e = end{model.RunError, "The session did not start.", true}
		default:
			busy = true // just started: its agent is on the way
			continue
		}
		ends[r.ID] = e
	}
	if len(ends) == 0 {
		return busy
	}
	paused := false
	sc, changed := m.st.UpdateSchedule(id, func(x *model.Schedule) bool {
		changed := false
		var counted []string
		for i := range x.Runs {
			if e, ok := ends[x.Runs[i].ID]; ok && x.Runs[i].Status == model.RunRunning {
				finishRun(&x.Runs[i], e.outcome, e.why, now)
				if e.count {
					counted = append(counted, x.Runs[i].Status)
				}
				changed = true
			}
		}
		// Oldest first (pausing adds to the history).
		for i := len(counted) - 1; i >= 0; i-- {
			paused = countOutcome(x, counted[i], now) || paused
		}
		return changed
	})
	if changed {
		m.pushSchedule(sc)
	}
	if paused {
		m.schedulePaused(sc)
	}
	for _, sid := range stuck {
		m.noticeIn(sid, fmt.Sprintf("This scheduled run waited for you for over %d hours, so the schedule's later runs no longer wait for it. You can still answer here.", int(stuckWaiting.Hours())))
	}
	return busy
}

// noticeIn adds one of Collie's notices to a session's timeline.
func (m *Manager) noticeIn(sid, text string) {
	r, err := m.runtime(sid)
	if err != nil {
		return
	}
	r.mu.Lock()
	r.ensureLoaded()
	r.put(&model.Item{ID: "n-" + model.NewID(), Kind: model.KindNotice, Done: true, Text: text})
	r.mu.Unlock()
}

// settleAll closes every run left running by a previous Collie process.
func (m *Manager) settleAll() {
	for _, sc := range m.st.Schedules() {
		m.settle(sc.ID, true)
	}
}

// trackRun follows a scheduled session's status changes to close its run.
func (m *Manager) trackRun(before, s model.Session) {
	if s.Schedule == "" || s.Status == before.Status && len(s.Tasks) == len(before.Tasks) {
		return
	}
	m.noteRunWork(before, s)
	var outcome, why string
	// Someone stopping a run is not the schedule failing: that doesn't
	// count towards pausing it.
	count := true
	switch s.Status {
	case model.StatusError:
		outcome, why = model.RunError, "The agent stopped with an error."
	case model.StatusIdle:
		if len(s.Tasks) > 0 {
			return // the turn is over, its background work is not
		}
	case model.StatusStopped:
		switch before.Status {
		case model.StatusIdle:
		case model.StatusStarting, model.StatusRunning, model.StatusWaiting:
			outcome, why, count = model.RunError, runStopped, false
		default:
			return // just created
		}
	default:
		return
	}
	now := m.now().UnixMilli()
	paused := false
	sc, changed := m.st.UpdateSchedule(s.Schedule, func(x *model.Schedule) bool {
		for i := range x.Runs {
			if r := &x.Runs[i]; r.SessionID == s.ID && r.Status == model.RunRunning {
				finishRun(r, outcome, why, now)
				paused = count && countOutcome(x, r.Status, now)
				return true
			}
		}
		return false
	})
	if changed {
		m.pushSchedule(sc)
	}
	if paused {
		m.schedulePaused(sc)
	}
}

// noteRunItem notes, on a scheduled session's run, how its first turn
// ended (a result) and what went wrong (an error). Called with the
// session's runtime locked.
func (m *Manager) noteRunItem(sid string, it *model.Item) {
	s, ok := m.st.Session(sid)
	if !ok || s.Schedule == "" || (it.Kind == model.KindResult && it.Result == nil) {
		return
	}
	text := clip(firstLineOf(it.Text), 300)
	sc, changed := m.st.UpdateSchedule(s.Schedule, func(x *model.Schedule) bool {
		for i := range x.Runs {
			r := &x.Runs[i]
			if r.SessionID != sid || r.Status != model.RunRunning || r.Result != "" {
				continue
			}
			switch {
			case it.Kind == model.KindError:
				if r.Error != "" || text == "" {
					return false
				}
				r.Error = text
			case it.Result.IsError:
				r.Result = model.RunError
				r.Error = cmp.Or(text, r.Error, "The turn ended with an error.")
			default:
				r.Result = model.RunOK
			}
			return true
		}
		return false
	})
	if changed {
		m.pushSchedule(sc)
	}
}

func firstLineOf(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// pushSchedule sends a schedule to its owner's clients (only theirs).
func (m *Manager) pushSchedule(sc model.Schedule) {
	if sc.ID == "" {
		return
	}
	b := mustJSON(map[string]any{"t": "schedule", "schedule": sc})
	m.hub.each(func(c *Client) {
		if c.UserID == sc.Owner {
			c.enqueue(b)
		}
	})
}
