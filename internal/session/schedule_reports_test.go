package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/store"
)

// reportFixture is homeFixture with quick notifications, the clock of the
// schedule tests, and a schedule of alice's in alpha that reports to h1.
func reportFixture(t *testing.T) (*Manager, *testClock, model.Schedule) {
	t.Helper()
	fastNotes(t, 10*time.Millisecond, 0, 30)
	m := homeFixture(t)
	clk := &testClock{}
	clk.set(clockAt(t, "2026-12-01 08:00"))
	m.clock = clk.now
	sc := newSchedule(t, m, alice, "pa", "0 9 * * *")
	return m, clk, tellTo(t, m, sc.ID, "h1")
}

func tellTo(t *testing.T, m *Manager, id, conv string) model.Schedule {
	t.Helper()
	sc, err := m.PatchSchedule(alice, id, ScheduleReq{Tell: &conv})
	if err != nil || sc.Tell != conv {
		t.Fatalf("report to %q: %+v, %v", conv, sc.Tell, err)
	}
	return sc
}

// ends ends the session's turn with the agent's last words, or an error.
func ends(t *testing.T, m *Manager, sid, said, failed string) {
	t.Helper()
	r, err := m.runtime(sid)
	if err != nil {
		t.Fatal(err)
	}
	m.setStatus(sid, model.StatusRunning)
	id := model.NewID()
	if said != "" {
		r.sinkPut(&model.Item{ID: "t" + id, Kind: model.KindText, Text: said, Done: true})
	}
	res := &model.Item{ID: "r" + id, Kind: model.KindResult, Done: true, Result: &model.Result{Status: "success"}}
	f := turnFail{}
	if failed != "" {
		res.Text, res.Result, f = failed, &model.Result{Status: "error", IsError: true}, turnFail{kind: "error"}
	}
	r.sinkPut(res)
	m.setStatusOutcome(sid, model.StatusIdle, f)
}

// homeTold waits for the next message to the conversation, and has its agent
// answer it.
func homeTold(t *testing.T, m *Manager, d *fakeDriver, conv string) string {
	t.Helper()
	m.tellRuns()
	in := received(t, d, 2*time.Second)
	waitUntil(t, "noted as told", func() bool {
		m.noteMu.Lock()
		defer m.noteMu.Unlock()
		return !m.box(conv).sending
	})
	ends(t, m, conv, "I'll tell the user.", "")
	return in.Text
}

// hitsLimit: a run stops at a usage limit; booked, Collie has it go on.
func hitsLimit(t *testing.T, m *Manager, resets time.Time, sc model.Schedule, sid string, booked bool) {
	t.Helper()
	putRun(m, sc, sid, model.StatusStarting)
	r, err := m.runtime(sid)
	if err != nil {
		t.Fatal(err)
	}
	m.setStatus(sid, model.StatusRunning)
	r.sinkPut(&model.Item{ID: "r" + model.NewID(), Kind: model.KindResult, Done: true, Text: "You've hit your limit", Result: &model.Result{Status: "error", IsError: true, Limit: true}})
	m.updateSession(sid, func(s *model.Session) {
		s.Status, s.Failed, s.ResetsAt = model.StatusIdle, "limit", resets.UnixMilli()
		if booked {
			s.AutoContinue = &model.AutoContinue{At: s.ResetsAt}
		}
	})
}

func notTold(t *testing.T, m *Manager, d *fakeDriver) {
	t.Helper()
	m.tellRuns()
	nothing(t, d, 60*time.Millisecond)
}

func says(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("no %q in:\n%s", w, text)
		}
	}
}

// devices holds the notifications on the owner's devices.
type devices struct {
	mu  sync.Mutex
	got []string
}

func (p *devices) of(m *Manager) *devices {
	m.Notify = func(s model.Session, ev string) { p.mu.Lock(); p.got = append(p.got, s.ID+":"+ev); p.mu.Unlock() }
	m.NotifySchedule = func(sc model.Schedule, ev string) { p.mu.Lock(); p.got = append(p.got, "schedule:"+ev); p.mu.Unlock() }
	return p
}

func (p *devices) list() []string {
	time.Sleep(30 * time.Millisecond)
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.got
	p.got = nil
	return out
}

// How a run went reaches the conversation, once: runs in a project and in
// Home alike, finished and failed. What went well, only Home tells the
// owner; what failed, their devices do too.
func TestScheduleReportsRuns(t *testing.T) {
	m, _, sc := reportFixture(t)
	home := attach(t, m, "h1")
	push := new(devices).of(m)

	putRun(m, sc, "r1", model.StatusStarting)
	notTold(t, m, home)
	ends(t, m, "r1", "All 12 tests pass.", "")
	text := homeTold(t, m, home, "h1")
	says(t, text, "[Collie] How runs of schedules that report to this conversation went (an automatic notification, not a message from the user):",
		`- Schedule "check the dependencies" (`+sc.ID+`, project alpha), its run of Dec 1 08:00 JST (session r1) finished. Its last message: "All 12 tests pass."`,
		"tell the user briefly", "report_schedule")
	it := lastNotes(t, m, "h1")
	if len(it) != 1 || it[0].Schedule != sc.ID || it[0].Session != "r1" || it[0].Event != "done" {
		t.Errorf("on the timeline: %+v", it)
	}
	notTold(t, m, home)
	if got := push.list(); slices.Contains(got, "r1:done") {
		t.Errorf("notified of what Home tells: %v", got)
	}
	if r := schedule(t, m, sc.ID).Runs[0]; r.Report != nil {
		t.Errorf("still to be told: %+v", r.Report)
	}
	// Its session goes on: nobody but its owner's devices hears.
	ends(t, m, "r1", "And more.", "")
	notTold(t, m, home)
	if got := push.list(); !slices.Contains(got, "r1:done") {
		t.Errorf("a later turn: %v", got)
	}

	putRun(m, sc, "r2", model.StatusStarting)
	ends(t, m, "r2", "", "The API refused the request.")
	says(t, homeTold(t, m, home, "h1"), `(session r2) ended with an error: "The API refused the request."`)
	if got := push.list(); !slices.Contains(got, "r2:error") {
		t.Errorf("a failure isn't notified: %v", got)
	}

	// Started by hand, in Home, and stopped by its owner.
	hs, err := m.CreateSchedule(alice, ScheduleReq{ProjectID: ptr("ha"), Title: ptr("Morning summary"), Prompt: ptr("sum up"), Cron: ptr("0 9 * * *"), TZ: ptr("Asia/Tokyo"), Tell: ptr("h1")})
	if err != nil {
		t.Fatal(err)
	}
	m.st.PutSession(model.Session{ID: "r3", ProjectID: "ha", Owner: "alice", Agent: "claude", Status: model.StatusStarting, Schedule: hs.ID})
	m.addRun(hs.ID, model.ScheduleRun{Trigger: model.RunManual, At: m.now().UnixMilli(), SessionID: "r3", Status: model.RunRunning})
	m.setStatus("r3", model.StatusRunning)
	m.setStatus("r3", model.StatusStopped)
	says(t, homeTold(t, m, home, "h1"), `- Schedule "Morning summary" (`+hs.ID+`, project Home), its run started by hand at Dec 1 08:00 JST (session r3) was stopped before it finished.`)

	// An agent that stopped with an error, and a session deleted meanwhile.
	putRun(m, sc, "r4", model.StatusStarting)
	r, _ := m.runtime("r4")
	r.fail(errors.New("sign in again"))
	putRun(m, sc, "r5", model.StatusRunning)
	if err := m.DeleteSession(alice, "r5", false); err != nil {
		t.Fatal(err)
	}
	if run := schedule(t, m, sc.ID).Runs[0]; run.Status != model.RunError {
		t.Errorf("the run of a deleted session is %q", run.Status)
	}
	text = homeTold(t, m, home, "h1")
	says(t, text, `(session r4) stopped with an error: "sign in again"`, `ended with an error: "The session was deleted before the run finished."`)
	if strings.Contains(text, "r5") {
		t.Errorf("names a session that is gone:\n%s", text)
	}
	notTold(t, m, home)
}

func lastNotes(t *testing.T, m *Manager, sid string) []model.Note {
	t.Helper()
	r, _ := m.runtime(sid)
	items, _ := r.page(0, 1000)
	for i := len(items) - 1; i >= 0; i-- {
		if len(items[i].Notes) > 0 {
			return items[i].Notes
		}
	}
	return nil
}

func cards(t *testing.T, m *Manager, sid string) int {
	t.Helper()
	r, _ := m.runtime(sid)
	items, _ := r.page(0, 1000)
	n := 0
	for _, it := range items {
		if it.Via == "collie" {
			n++
		}
	}
	return n
}

// What didn't run is told too: a run that couldn't start, the first of
// several skipped in a row, and that Collie paused the schedule. The
// owner's devices are notified as before.
func TestScheduleReportsWhatDidNotRun(t *testing.T) {
	m, clk, sc := reportFixture(t)
	home := attach(t, m, "h1")
	push := new(devices).of(m)

	putRun(m, sc, "r1", model.StatusRunning)
	for _, at := range []string{"2026-12-01 09:00", "2026-12-02 09:00"} {
		clk.set(clockAt(t, at))
		m.runDue(clk.now())
	}
	says(t, homeTold(t, m, home, "h1"), `its run of Dec 2 09:00 JST didn't run: "The previous run was still running." You aren't told of more skipped in a row for that. It runs next at Dec 3 09:00 JST.`)
	clk.set(clockAt(t, "2026-12-03 09:00"))
	m.runDue(clk.now())
	notTold(t, m, home)
	ends(t, m, "r1", "Done.", "")
	homeTold(t, m, home, "h1")

	m.DiskFull = func() error { return errors.New("the disk is full") }
	for i, at := range []string{"2026-12-04 09:00", "2026-12-05 09:00", "2026-12-06 09:00"} {
		clk.set(clockAt(t, at))
		m.runDue(clk.now())
		text := homeTold(t, m, home, "h1")
		says(t, text, `couldn't start, so it has no session: "the disk is full"`)
		if paused := strings.Contains(text, "it doesn't run until the user turns it on again. Paused after 3 failed runs in a row."); paused != (i == 2) {
			t.Errorf("failure %d:\n%s", i+1, text)
		}
	}
	if got := push.list(); fmt.Sprint(got) != "[schedule:failed schedule:failed schedule:paused]" && !slices.Contains(got, "schedule:paused") {
		t.Errorf("notified: %v", got)
	}

	// One that runs once.
	once := newOnce(t, m, alice, "pa", "2026-12-06T10:00")
	tellTo(t, m, once.ID, "h1")
	clk.set(clockAt(t, "2026-12-06 10:00"))
	m.runDue(clk.now())
	says(t, homeTold(t, m, home, "h1"), "couldn't start", "It was to run once: the user can run it now or choose a new time.")
	notTold(t, m, home)
}

// A run that waits for its owner is told once, and not if they answered
// first; then how it ended.
func TestScheduleReportsWaitingOnce(t *testing.T) {
	m, _, sc := reportFixture(t)
	home := attach(t, m, "h1")
	push := new(devices).of(m)
	asks := func(sid, id string) {
		r, _ := m.runtime(sid)
		m.setStatus(sid, model.StatusRunning)
		r.sinkPut(&model.Item{ID: id, Kind: model.KindApproval, Ask: &model.Ask{Tool: "Bash", Title: "rm -r build", State: "pending"}})
		m.setStatus(sid, model.StatusWaiting)
	}
	putRun(m, sc, "r1", model.StatusStarting)
	asks("r1", "a1")
	says(t, homeTold(t, m, home, "h1"), "(session r1) is waiting for the user to approve: Bash: rm -r build")
	notTold(t, m, home)
	asks("r1", "a2")
	notTold(t, m, home)
	if got := push.list(); !slices.Contains(got, "r1:approval") {
		t.Errorf("the owner isn't notified: %v", got)
	}
	// Over six hours: later runs no longer wait for it, but it goes on once
	// it is answered.
	m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool { x.Runs[0].Status = model.RunError; return true })
	notTold(t, m, home)
	ends(t, m, "r1", "Cleaned up.", "")
	says(t, homeTold(t, m, home, "h1"), "(session r1) finished.", "Cleaned up.")

	// Answered while Home was busy: only the end is told.
	m.setStatus("h1", model.StatusRunning)
	putRun(m, sc, "r2", model.StatusStarting)
	asks("r2", "a3")
	notTold(t, m, home)
	ends(t, m, "r2", "Done.", "")
	m.setStatus("h1", model.StatusIdle)
	if text := homeTold(t, m, home, "h1"); strings.Contains(text, "waiting") || !strings.Contains(text, "(session r2) finished.") {
		t.Errorf("answered first:\n%s", text)
	}
}

// A turn that ends with work left is told once bgStall has passed, and what
// came of it once the agent took another turn.
func TestScheduleReportsBackgroundWork(t *testing.T) {
	stall, grace := bgStall, bgGrace
	t.Cleanup(func() { bgStall, bgGrace = stall, grace })
	bgStall, bgGrace = 150*time.Millisecond, 150*time.Millisecond
	m, _, sc := reportFixture(t)
	home := attach(t, m, "h1")
	tasks := func(sid string, l ...model.Task) {
		m.updateSession(sid, func(s *model.Session) { s.Tasks = l })
	}
	server := model.Task{ID: "t1", Title: "npm run dev", Started: model.NowMs()}

	putRun(m, sc, "r1", model.StatusStarting)
	tasks("r1", server)
	ends(t, m, "r1", "The server is up.", "")
	notTold(t, m, home)
	time.Sleep(bgStall)
	says(t, homeTold(t, m, home, "h1"), "(session r1) finished its turn a while ago, but work it started is still running in the background: npm run dev", "The server is up.")
	notTold(t, m, home)
	// The work ends, and with it the run: nothing new.
	tasks("r1")
	time.Sleep(bgGrace)
	notTold(t, m, home)
	if r := schedule(t, m, sc.ID).Runs[0]; r.Report != nil || r.Status != model.RunOK {
		t.Errorf("after the work ended: %+v", r)
	}

	// Its agent takes a turn on the work that ended: only that is told...
	putRun(m, sc, "r2", model.StatusStarting)
	tasks("r2", server)
	ends(t, m, "r2", "Waiting for CI.", "")
	tasks("r2")
	notTold(t, m, home)
	ends(t, m, "r2", "CI passed.", "")
	if text := homeTold(t, m, home, "h1"); !strings.Contains(text, `(session r2) finished. Its last message: "CI passed."`) {
		t.Errorf("after CI:\n%s", text)
	}
	// ...also after Home heard that the work was still going.
	putRun(m, sc, "r3", model.StatusStarting)
	tasks("r3", server)
	ends(t, m, "r3", "Waiting for CI.", "")
	time.Sleep(bgStall)
	homeTold(t, m, home, "h1")
	tasks("r3")
	notTold(t, m, home)
	ends(t, m, "r3", "CI failed; I fixed it.", "")
	says(t, homeTold(t, m, home, "h1"), `(session r3) finished. Its last message: "CI failed; I fixed it."`)
	notTold(t, m, home)
}

// A run that a usage limit stopped is told with whether it goes on by
// itself, and then how that went.
func TestScheduleReportsUsageLimits(t *testing.T) {
	m, clk, sc := reportFixture(t)
	home := attach(t, m, "h1")
	hits := func(sid string, goesOn bool) { hitsLimit(t, m, clk.now().Add(2*time.Hour), sc, sid, goesOn) }
	hits("r1", true)
	says(t, homeTold(t, m, home, "h1"), `(session r1) stopped at a usage limit: "You've hit your limit" Collie has it go on by itself around Dec 1 10:00 JST, and tells you then how that went`)
	notTold(t, m, home)
	// Collie sent it on: not before it is over.
	r, _ := m.runtime("r1")
	r.mu.Lock()
	r.put(&model.Item{ID: "u-on", Kind: model.KindUser, Text: "Go on.", Via: "collie", Code: autoLimit, Done: true})
	r.mu.Unlock()
	m.updateSession("r1", func(s *model.Session) { s.AutoContinue = nil; s.AutoSent = 1 })
	notTold(t, m, home)
	ends(t, m, "r1", "Finished after all.", "")
	says(t, homeTold(t, m, home, "h1"), `(session r1) finished. Its last message: "Finished after all."`)
	notTold(t, m, home)

	// Taken back: it doesn't go on.
	hits("r2", true)
	homeTold(t, m, home, "h1")
	m.updateSession("r2", func(s *model.Session) { s.AutoContinue = nil })
	says(t, homeTold(t, m, home, "h1"), "(session r2) was to go on by itself after the usage limit, but no longer is: it stays unfinished.")

	// Not booked, until its owner has it go on.
	hits("r3", false)
	says(t, homeTold(t, m, home, "h1"), "(session r3) stopped at a usage limit", "It doesn't go on by itself.")
	notTold(t, m, home)
	ends(t, m, "r3", "Done now.", "")
	says(t, homeTold(t, m, home, "h1"), "(session r3) finished.")
	notTold(t, m, home)
}

// While the conversation is in a turn, or at its usage limit, what there is
// to tell waits, and goes out as one message.
func TestScheduleReportsWaitForHome(t *testing.T) {
	m, clk, sc := reportFixture(t)
	other := newSchedule(t, m, alice, "pa", "0 10 * * *")
	tellTo(t, m, other.ID, "h1")
	home := attach(t, m, "h1")
	push := new(devices).of(m)
	m.setStatus("h1", model.StatusRunning)
	for i, x := range []model.Schedule{sc, other, sc} {
		sid := fmt.Sprintf("r%d", i)
		clk.add(time.Minute)
		putRun(m, x, sid, model.StatusStarting)
		ends(t, m, sid, fmt.Sprintf("Result %d.", i), "")
		notTold(t, m, home)
	}
	m.setStatus("h1", model.StatusIdle)
	text := homeTold(t, m, home, "h1")
	says(t, text, "Result 0.", "Result 1.", "Result 2.")
	if strings.Index(text, "Result 0.") > strings.Index(text, "Result 2.") {
		t.Errorf("not in order:\n%s", text)
	}
	notTold(t, m, home)

	push.list()
	m.updateSession("h1", func(s *model.Session) {
		s.Failed, s.ResetsAt = "limit", model.NowMs()+time.Hour.Milliseconds()
	})
	putRun(m, sc, "r9", model.StatusStarting)
	ends(t, m, "r9", "Result 9.", "")
	notTold(t, m, home)
	if got := push.list(); !slices.Contains(got, "r9:done") {
		t.Errorf("Home can't tell of it now, and the owner isn't notified: %v", got)
	}
	m.updateSession("h1", func(s *model.Session) { s.ResetsAt = model.NowMs() - 1 })
	says(t, homeTold(t, m, home, "h1"), "Result 9.")
}

// Of many runs, one message tells the latest maxReports, and counts the
// others, also those that have left the history.
func TestScheduleReportsManyRuns(t *testing.T) {
	m, clk, sc := reportFixture(t)
	home := attach(t, m, "h1")
	m.setStatus("h1", model.StatusRunning)
	const runs = maxScheduleRuns + 7
	for i := range runs {
		clk.add(time.Minute)
		sid := fmt.Sprintf("r%d", i)
		putRun(m, sc, sid, model.StatusStarting)
		failed := ""
		if i%4 == 0 {
			failed = "no"
		}
		ends(t, m, sid, fmt.Sprintf("Result %d.", i), failed)
	}
	if n := schedule(t, m, sc.ID).Untold; n == nil || n.Runs != 7 || n.Failed != 2 {
		t.Fatalf("left the history: %+v", n)
	}
	m.setStatus("h1", model.StatusIdle)
	text := homeTold(t, m, home, "h1")
	says(t, text, fmt.Sprintf(`- Schedule "check the dependencies" (%s, project alpha): %d more of its runs before these, 7 of them failed or didn't run (list_schedules shows the latest).`, sc.ID, runs-maxReports),
		fmt.Sprintf("Result %d.", runs-2))
	if n := strings.Count(text, "\n- "); n != maxReports+1 {
		t.Errorf("%d lines:\n%s", n, text)
	}
	if strings.Contains(text, fmt.Sprintf("Result %d.", runs-maxReports-1)) {
		t.Errorf("told in full:\n%s", text)
	}
	notTold(t, m, home)
	if x := schedule(t, m, sc.ID); x.Untold != nil {
		t.Errorf("still counted: %+v", x.Untold)
	}
}

// A run with more to come is told in full, and its end later, however many
// came after it.
func TestScheduleReportsManyRunsAfterALimit(t *testing.T) {
	m, clk, sc := reportFixture(t)
	home := attach(t, m, "h1")
	m.setStatus("h1", model.StatusRunning)
	hitsLimit(t, m, clk.now().Add(2*time.Hour), sc, "limited", true)
	for i := range maxReports + 2 {
		clk.add(time.Minute)
		sid := fmt.Sprintf("r%d", i)
		putRun(m, sc, sid, model.StatusStarting)
		ends(t, m, sid, "Fine.", "")
	}
	m.setStatus("h1", model.StatusIdle)
	says(t, homeTold(t, m, home, "h1"), ": 3 more of its runs before these, 0 of them failed", "(session limited) stopped at a usage limit")
	notTold(t, m, home)
	m.updateSession("limited", func(s *model.Session) { s.AutoContinue = nil })
	ends(t, m, "limited", "Finished after all.", "")
	says(t, homeTold(t, m, home, "h1"), "(session limited) finished.")
	notTold(t, m, home)
}

// restarted is a new Collie on m's data, as after a crash.
func restarted(t *testing.T, m *Manager) *Manager {
	t.Helper()
	if err := m.st.Flush(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(m.st.Dir())
	if err != nil {
		t.Fatal(err)
	}
	m2 := &Manager{cfg: m.cfg, st: st, hub: NewHub(), rts: map[string]*Runtime{}, usage: map[string]map[string]model.Usage{}, clock: m.clock}
	closeAtEnd(t, m2)
	m2.SetAccess(fakeAccess{"team": {"alice": "owner", "bob": "member"}})
	m2.interruptedByRestart()
	m2.settleAll()
	return m2
}

// Collie stopping at any point loses no result and tells none twice.
func TestScheduleReportsOutlastARestart(t *testing.T) {
	setup := func(t *testing.T) (*Manager, model.Schedule) {
		m, _, sc := reportFixture(t)
		putRun(m, sc, "r1", model.StatusStarting)
		ends(t, m, "r1", "All good.", "")
		return m, sc
	}
	// writes puts the message on the timeline without its agent getting it.
	writes := func(t *testing.T, m *Manager) {
		t.Helper()
		r, _ := m.runtime("h1")
		notes := m.reportsTo("h1")
		if len(notes) != 1 {
			t.Fatalf("to be told: %+v", notes)
		}
		r.mu.Lock()
		r.ensureLoaded()
		r.put(&model.Item{ID: "u-x", Kind: model.KindUser, Text: noteText(notes), Done: true, Via: "collie", Notes: notes})
		r.mu.Unlock()
	}
	t.Run("before it was told", func(t *testing.T) {
		m, _ := setup(t)
		m = restarted(t, m)
		home := attach(t, m, "h1")
		says(t, homeTold(t, m, home, "h1"), "All good.")
		notTold(t, m, home)
		if n := cards(t, m, "h1"); n != 1 {
			t.Errorf("%d messages", n)
		}
	})
	t.Run("once it was told", func(t *testing.T) {
		m, _ := setup(t)
		homeTold(t, m, attach(t, m, "h1"), "h1")
		m = restarted(t, m)
		notTold(t, m, attach(t, m, "h1"))
	})
	t.Run("written, not sent", func(t *testing.T) {
		m, _ := setup(t)
		writes(t, m)
		m = restarted(t, m)
		home := attach(t, m, "h1")
		says(t, homeTold(t, m, home, "h1"), "All good.")
		notTold(t, m, home)
		if n := cards(t, m, "h1"); n != 1 {
			t.Errorf("written %d times", n)
		}
	})
	t.Run("written while its agent started", func(t *testing.T) {
		m, _ := setup(t)
		writes(t, m)
		m.st.UpdateSession("h1", func(s *model.Session) { s.Status = model.StatusStarting })
		m = restarted(t, m)
		home := attach(t, m, "h1")
		says(t, homeTold(t, m, home, "h1"), "All good.")
		if n := cards(t, m, "h1"); n != 1 {
			t.Errorf("written %d times", n)
		}
	})
	t.Run("answered, not noted", func(t *testing.T) {
		m, sc := setup(t)
		writes(t, m)
		ends(t, m, "h1", "The nightly run went well.", "")
		m = restarted(t, m)
		notTold(t, m, attach(t, m, "h1"))
		if r := schedule(t, m, sc.ID).Runs[0]; r.Report != nil {
			t.Errorf("still to be told: %+v", r.Report)
		}
	})
	t.Run("while the run was going", func(t *testing.T) {
		m, _, sc := reportFixture(t)
		putRun(m, sc, "r1", model.StatusRunning)
		m = restarted(t, m)
		home := attach(t, m, "h1")
		says(t, homeTold(t, m, home, "h1"), "(session r1) stopped with an error:", "restarted")
		notTold(t, m, home)
	})
}

// Runs noted by a Collie that doesn't know of reports (an update taken
// back, which drops them and the conversation), or from before a
// conversation was chosen, are never told: only those from then on.
func TestScheduleReportsNothingOld(t *testing.T) {
	m, _, sc := reportFixture(t)
	putRun(m, sc, "r1", model.StatusStarting)
	ends(t, m, "r1", "Old.", "")
	m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool {
		x.Tell = ""
		for i := range x.Runs {
			x.Runs[i].Report = nil
		}
		return true
	})
	putRun(m, sc, "r2", model.StatusStarting)
	ends(t, m, "r2", "Old too.", "")
	putRun(m, sc, "r3", model.StatusRunning)
	m = restarted(t, m)
	home := attach(t, m, "h1")
	notTold(t, m, home)
	putRun(m, sc, "r4", model.StatusRunning)
	tellTo(t, m, sc.ID, "h1")
	notTold(t, m, home)
	ends(t, m, "r4", "New.", "")
	if text := homeTold(t, m, home, "h1"); !strings.Contains(text, "New.") || strings.Contains(text, "Old") || strings.Contains(text, "r3") {
		t.Errorf("told:\n%s", text)
	}
	notTold(t, m, home)
}

// The agent doesn't start: the message stays on the timeline once, and is
// tried again when the agent works again, or for something new.
func TestScheduleReportsWhenHomeDoesNotStart(t *testing.T) {
	m, _, sc := reportFixture(t)
	push := new(devices).of(m)
	putRun(m, sc, "r1", model.StatusStarting)
	ends(t, m, "r1", "First.", "")
	m.tellRuns() // no podman: h1's agent can't start
	waitUntil(t, "h1 failed", func() bool { s, _ := m.st.Session("h1"); return s.Status == model.StatusError })
	push.list()
	for range 3 {
		m.tellRuns()
		time.Sleep(40 * time.Millisecond)
	}
	if got := push.list(); len(got) > 0 || cards(t, m, "h1") != 1 {
		t.Errorf("tried on: %v, %d messages", got, cards(t, m, "h1"))
	}
	// Until then the owner hears of runs directly.
	home := attach(t, m, "h1")
	putRun(m, sc, "r2", model.StatusStarting)
	ends(t, m, "r2", "Second.", "")
	if got := push.list(); !slices.Contains(got, "r2:done") {
		t.Errorf("notified of %v", got)
	}
	says(t, homeTold(t, m, home, "h1"), "First.")
	says(t, homeTold(t, m, home, "h1"), "Second.")
	notTold(t, m, home)
	if n := cards(t, m, "h1"); n != 2 {
		t.Errorf("%d messages", n)
	}
}

// Whom a schedule may report to.
func TestScheduleReportsOnlyToOnesOwnHome(t *testing.T) {
	m := paddockFixture(t)
	m.clock = func() time.Time { return clockAt(t, "2026-12-01 08:00") }
	sc := newSchedule(t, m, alice, "pa", "0 9 * * *")
	acme := newSchedule(t, m, alice, "pb", "0 9 * * *")
	m.st.PutSession(model.Session{ID: "h-run", ProjectID: "ha", Owner: "alice", Status: model.StatusIdle, Schedule: sc.ID})
	m.st.PutSession(model.Session{ID: "h-old", ProjectID: "ha", Owner: "alice", Status: model.StatusIdle, Archived: true})
	for _, c := range []struct {
		sc, conv string
		want     error
	}{
		{sc.ID, "h1", nil},
		{sc.ID, "h2", nil},
		{sc.ID, "", nil},
		{sc.ID, "hb1", errReportConv}, // bob's
		{sc.ID, "a1", errReportConv},  // not a Home conversation
		{sc.ID, "nowhere", errReportConv},
		{sc.ID, "h-run", errReportRun},
		{sc.ID, "h-old", errReportArchived},
		{sc.ID, "home-acme", errReportWall},
		{acme.ID, "h1", errReportWall},
		{acme.ID, "home-acme", nil},
	} {
		_, err := m.PatchSchedule(alice, c.sc, ScheduleReq{Tell: &c.conv})
		if !errors.Is(err, c.want) {
			t.Errorf("%s to %q: %v, want %v", c.sc, c.conv, err, c.want)
		}
	}
	// Bob's schedule can't report to alice's Home, nor can alice change his.
	bobs := newSchedule(t, m, Actor{ID: "bob"}, "pt", "0 9 * * *")
	h1 := "h1"
	if _, err := m.PatchSchedule(Actor{ID: "bob"}, bobs.ID, ScheduleReq{Tell: &h1}); !errors.Is(err, errReportConv) {
		t.Errorf("bob's to alice's: %v", err)
	}
	if _, err := m.PatchSchedule(alice, bobs.ID, ScheduleReq{Tell: &h1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("alice changes bob's: %v", err)
	}
	if req := (ScheduleReq{Tell: &h1}); !slices.Equal(req.changed(), []string{"tell"}) {
		t.Errorf("in the audit log: %v", req.changed())
	}
}

// The conversation archived or gone, or the project moved behind another
// paddock's wall: it hears nothing, and the owner's devices do instead,
// also of a run it was to be told of.
func TestScheduleReportsNobodyToTell(t *testing.T) {
	for name, gone := range map[string]func(*Manager){
		"archived": func(m *Manager) { m.updateSession("h1", func(s *model.Session) { s.Archived = true }) },
		"deleted":  func(m *Manager) { m.st.DeleteSession("h1") },
		"moved":    func(m *Manager) { m.st.UpdateProject("pa", func(p *model.Project) { p.Paddock = "pdA" }) },
	} {
		t.Run(name, func(t *testing.T) {
			m, _, sc := reportFixture(t)
			home := attach(t, m, "h1")
			push := new(devices).of(m)
			putRun(m, sc, "r1", model.StatusStarting)
			ends(t, m, "r1", "While it was there.", "")
			if got := push.list(); len(got) > 0 {
				t.Fatalf("notified already: %v", got)
			}
			gone(m)
			putRun(m, sc, "r2", model.StatusStarting)
			ends(t, m, "r2", "After.", "")
			notTold(t, m, home)
			got := push.list()
			slices.Sort(got)
			if !slices.Equal(got, []string{"r1:done", "r2:done"}) {
				t.Errorf("notified of %v", got)
			}
			notTold(t, m, home)
			if got := push.list(); len(got) > 0 {
				t.Errorf("notified again: %v", got)
			}
			if x := schedule(t, m, sc.ID); x.Tell != "h1" || x.Runs[0].Report != nil || x.Runs[1].Report != nil {
				t.Errorf("kept: %+v", x)
			}
		})
	}
}

// Detached with a result still to be told: the owner hears of it on their
// devices.
func TestScheduleReportsDetached(t *testing.T) {
	m, _, sc := reportFixture(t)
	home := attach(t, m, "h1")
	push := new(devices).of(m)
	putRun(m, sc, "r1", model.StatusStarting)
	ends(t, m, "r1", "Done.", "")
	tellTo(t, m, sc.ID, "")
	notTold(t, m, home)
	if got := push.list(); !slices.Equal(got, []string{"r1:done"}) {
		t.Errorf("notified of %v", got)
	}
}

// Moved to another owner, a schedule no longer reports to the old one's.
func TestScheduleReportsEndWithHandover(t *testing.T) {
	m, _, sc := reportFixture(t)
	putRun(m, sc, "r1", model.StatusStarting)
	if _, err := m.TransferUser("alice", TransferReq{To: "user:bob"}); err != nil {
		t.Fatal(err)
	}
	if x := schedule(t, m, sc.ID); x.Owner != "bob" || x.Tell != "" || slices.ContainsFunc(x.Runs, func(r model.ScheduleRun) bool { return r.Report != nil }) {
		t.Errorf("handed over: %+v", x)
	}
}

// A run Home also watches is told once.
func TestScheduleReportsAndWatching(t *testing.T) {
	m, _, sc := reportFixture(t)
	home := attach(t, m, "h1")
	putRun(m, sc, "r1", model.StatusStarting)
	if err := m.watch("h1", "r1"); err != nil {
		t.Fatal(err)
	}
	if err := m.watch("h1", "a1"); err != nil {
		t.Fatal(err)
	}
	ends(t, m, "r1", "Once.", "")
	ends(t, m, "a1", "Fixed the login.", "")
	text := homeTold(t, m, home, "h1")
	if strings.Count(text, "Once.") != 1 {
		t.Errorf("told of the run:\n%s", text)
	}
	says(t, text, "[Collie] Update on sessions you watch, and on schedules that report to this conversation (", `- "fix login" (session a1, project alpha) finished its turn.`)
	notTold(t, m, home)
	// Later turns of it, only watching tells.
	ends(t, m, "r1", "Later.", "")
	says(t, homeTold(t, m, home, "h1"), "[Collie] Update on sessions you watch (", "(session r1, project alpha) finished its turn.")
}

// Runs don't use up the places of a watch list, nor does Collie stop
// telling after many.
func TestScheduleReportsBesidesWatchLimits(t *testing.T) {
	m, clk, sc := reportFixture(t)
	noteCap = 3
	home := attach(t, m, "h1")
	for i := range maxWatching {
		id := fmt.Sprintf("w%d", i)
		m.st.PutSession(model.Session{ID: id, ProjectID: "pa", Owner: "alice", Status: model.StatusIdle})
		if err := m.watch("h1", id); err != nil {
			t.Fatal(err)
		}
	}
	for i := range noteCap + 2 {
		clk.add(time.Hour)
		sid := fmt.Sprintf("r%d", i)
		putRun(m, sc, sid, model.StatusStarting)
		ends(t, m, sid, "ok", "")
		says(t, homeTold(t, m, home, "h1"), "(session "+sid+") finished.")
	}
}

// Home sets a schedule to report to the conversation it is in, and no
// other; not in a turn one of Collie's notifications started, unless the
// user wrote in it, and never from a schedule's own run.
func TestHomeReportSchedule(t *testing.T) {
	m, _, _ := reportFixture(t)
	home := attach(t, m, "h1")
	other := newSchedule(t, m, alice, "pa", "0 10 * * *")
	h1, h2 := homeConn("alice", "h1"), homeConn("alice", "h2")
	writes := func(conv, via string) {
		r, _ := m.runtime(conv)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.ensureLoaded()
		r.put(&model.Item{ID: "u" + model.NewID(), Kind: model.KindUser, Text: "x", Done: true, Via: via})
	}
	create := map[string]any{"project": "alpha", "prompt": "check it", "cron": "0 7 * * *", "tell_me": true}
	report := func(id string, on bool) map[string]any { return map[string]any{"schedule": id, "on": on} }
	tellOf := func(text string) string {
		var out struct{ ID string }
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatalf("%v: %s", err, text)
		}
		return schedule(t, m, out.ID).Tell
	}

	writes("h1", "")
	text, isErr := callOn(t, m, h1, "create_schedule", create)
	if isErr || !strings.Contains(text, `"reportsTo": "this conversation"`) || tellOf(text) != "h1" {
		t.Fatalf("create_schedule: %s", text)
	}
	delete(create, "tell_me")
	if text, _ := callOn(t, m, h1, "create_schedule", create); strings.Contains(text, "reportsTo") || tellOf(text) != "" {
		t.Errorf("without tell_me: %s", text)
	}
	create["tell_me"] = true
	if text, isErr := callOn(t, m, h1, "report_schedule", report(other.ID, true)); isErr || schedule(t, m, other.ID).Tell != "h1" {
		t.Errorf("report_schedule: %s", text)
	}
	if text, _ := callOn(t, m, h1, "watch_session", nil); !strings.Contains(text, "These schedules report to this conversation") || !strings.Contains(text, other.ID) {
		t.Errorf("watch list: %s", text)
	}
	if text, _ := callOn(t, m, h2, "list_schedules", nil); !strings.Contains(text, `the conversation \"chat\" (h1)`) {
		t.Errorf("listed elsewhere: %s", text)
	}
	// Another conversation can't stop that one's, but takes its place.
	if text, isErr := callOn(t, m, h2, "report_schedule", report(other.ID, false)); !isErr {
		t.Errorf("stopped another's: %s", text)
	}
	writes("h2", "")
	if text, isErr := callOn(t, m, h2, "report_schedule", map[string]any{"schedule": other.ID}); isErr || !strings.Contains(text, `It reported to the conversation "chat" (h1) until now`) {
		t.Errorf("taken over: %s", text)
	}
	if text, isErr := callOn(t, m, h2, "report_schedule", report(other.ID, false)); isErr || schedule(t, m, other.ID).Tell != "" {
		t.Errorf("stopped: %s", text)
	}

	// A turn that a notification started.
	ends(t, m, "h1", "Done.", "")
	writes("h1", "collie")
	n := len(m.Schedules("alice"))
	for tool, args := range map[string]map[string]any{"create_schedule": create, "report_schedule": report(other.ID, true)} {
		if text, isErr := callOn(t, m, h1, tool, args); !isErr || !strings.Contains(text, "notifications started this turn") || !strings.Contains(text, "in Collie under Schedules") {
			t.Errorf("%s in a notification's turn: %s", tool, text)
		}
	}
	if len(m.Schedules("alice")) != n {
		t.Error("made one all the same")
	}
	delete(create, "tell_me")
	if text, isErr := callOn(t, m, h1, "create_schedule", create); isErr {
		t.Errorf("without reporting: %s", text)
	}
	// The user writes in the middle of it.
	writes("h1", "")
	if text, isErr := callOn(t, m, h1, "report_schedule", report(other.ID, true)); isErr {
		t.Errorf("the user wrote: %s", text)
	}
	ends(t, m, "h1", "Done.", "")
	writes("h1", "collie")
	if text, isErr := callOn(t, m, h1, "report_schedule", report(other.ID, false)); isErr {
		t.Errorf("stopping it in a notification's turn: %s", text)
	}

	// A schedule's own run in Home.
	m.st.PutSession(model.Session{ID: "h-run", ProjectID: "ha", Owner: "alice", Status: model.StatusRunning, Schedule: other.ID})
	writes("h-run", "schedule")
	writes("h-run", "") // the user wrote in it
	create["tell_me"] = true
	for tool, args := range map[string]map[string]any{"create_schedule": create, "report_schedule": report(other.ID, true)} {
		if text, isErr := callOn(t, m, homeConn("alice", "h-run"), tool, args); !isErr || !strings.Contains(text, "a schedule started that conversation") {
			t.Errorf("%s in a run: %s", tool, text)
		}
	}
	// Someone else's schedule, and no conversation.
	if text, isErr := callOn(t, m, homeConn("bob", "hb1"), "report_schedule", report(other.ID, true)); !isErr || !strings.Contains(text, "no schedule") {
		t.Errorf("bob: %s", text)
	}
	if text, isErr := callOn(t, m, homeConn("alice", ""), "report_schedule", report(other.ID, true)); !isErr {
		t.Errorf("no conversation: %s", text)
	}
	nothing(t, home, 30*time.Millisecond)
}

// farReports takes the reports of another server's schedules to this one.
type farReports struct {
	to *Manager
	up *atomic.Bool
}

func (f farReports) Reachable(uid, conv string) bool {
	return f.up.Load() && f.to.TakesReports(uid, conv)
}
func (f farReports) TellRuns(uid, conv string, notes []model.Note) error {
	if !f.up.Load() {
		return errors.New("not connected")
	}
	return f.to.ReportsFromElsewhere(uid, conv, notes)
}

// A schedule on another server reports to a Home conversation here.
func TestScheduleReportsElsewhere(t *testing.T) {
	m, clk, _ := reportFixture(t)
	home := attach(t, m, "h1")
	far, _ := newTestManager(t)
	far.clock = clk.now
	far.st.PutProject(model.Project{ID: "fp", Name: "beta", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	m.SetRemote(&toolsRemote{other: far})
	push := new(devices).of(far)
	r, _ := m.runtime("h1")
	r.mu.Lock()
	r.ensureLoaded()
	r.put(&model.Item{ID: "u1", Kind: model.KindUser, Text: "every morning, please", Done: true})
	r.mu.Unlock()
	tc := homeConn("alice", "h1")
	args := map[string]any{"project": "beta", "prompt": "check it there", "cron": "0 7 * * *", "timezone": "Asia/Tokyo", "tell_me": true}
	if text, isErr := callOn(t, m, tc, "create_schedule", args); !isErr || !strings.Contains(text, "on another server") {
		t.Fatalf("a server that can't: %s", text)
	}
	var up atomic.Bool
	up.Store(true)
	far.SetReportsElsewhere(farReports{to: m, up: &up})
	text, isErr := callOn(t, m, tc, "create_schedule", args)
	if isErr || !strings.Contains(text, `"reportsTo": "this conversation"`) {
		t.Fatalf("create_schedule: %s", text)
	}
	sc := far.Schedules("alice")[0]
	if sc.Tell != "h1" {
		t.Fatalf("reports to %q", sc.Tell)
	}
	if text, _ := callOn(t, m, tc, "list_schedules", nil); !strings.Contains(text, `"reportsTo": "this conversation"`) {
		t.Errorf("list_schedules: %s", text)
	}

	putRun(far, sc, "f1", model.StatusStarting)
	ends(t, far, "f1", "Fine there.", "")
	if got := push.list(); len(got) > 0 {
		t.Errorf("notified of what Home tells: %v", got)
	}
	// Not connected, then busy, then written once.
	up.Store(false)
	far.tellRuns()
	time.Sleep(30 * time.Millisecond)
	up.Store(true)
	m.setStatus("h1", model.StatusRunning)
	far.tellRuns()
	nothing(t, home, 50*time.Millisecond)
	m.setStatus("h1", model.StatusIdle)
	far.tellRuns()
	in := received(t, home, 2*time.Second)
	says(t, in.Text, `(`+sc.ID+`, project beta), its run of Dec 1 08:00 JST (session f1) finished. Its last message: "Fine there."`)
	waitUntil(t, "noted there", func() bool { return schedule(t, far, sc.ID).Runs[0].Report == nil })
	notes := lastNotes(t, m, "h1")
	ends(t, m, "h1", "ok", "")
	if err := m.ReportsFromElsewhere("alice", "h1", notes); err != nil {
		t.Errorf("the same again: %v", err)
	}
	nothing(t, home, 50*time.Millisecond)

	// Nobody to tell: the owner's devices, from there.
	putRun(far, sc, "f2", model.StatusStarting)
	ends(t, far, "f2", "And again.", "")
	m.updateSession("h1", func(s *model.Session) { s.Archived = true })
	far.tellRuns()
	waitUntil(t, "given up", func() bool { return schedule(t, far, sc.ID).Runs[0].Report == nil })
	if got := push.list(); !slices.Equal(got, []string{"f2:done"}) {
		t.Errorf("notified of %v", got)
	}
	for conv, uid := range map[string]string{"h2": "bob", "a1": "alice", "gone": "alice"} {
		if err := m.ReportsFromElsewhere(uid, conv, notes); !errors.Is(err, ErrNoConversation) {
			t.Errorf("%s of %s: %v", conv, uid, err)
		}
	}
	// A notification's turn can't, there either.
	m.updateSession("h1", func(s *model.Session) { s.Archived = false })
	if text, isErr := callOn(t, m, tc, "report_schedule", map[string]any{"schedule": sc.ID}); isErr {
		t.Errorf("the user's turn: %s", text)
	}
	r.mu.Lock()
	r.put(&model.Item{ID: "r2", Kind: model.KindResult, Done: true, Result: &model.Result{Status: "success"}})
	r.put(&model.Item{ID: "u2", Kind: model.KindUser, Text: "[Collie]", Done: true, Via: "collie"})
	r.mu.Unlock()
	if text, isErr := callOn(t, m, tc, "report_schedule", map[string]any{"schedule": sc.ID}); !isErr || !strings.Contains(text, "notifications started this turn") {
		t.Errorf("a notification's turn: %s", text)
	}
	if text, isErr := callOn(t, m, tc, "report_schedule", map[string]any{"schedule": sc.ID, "on": false}); isErr || schedule(t, far, sc.ID).Tell != "" {
		t.Errorf("stopping: %s", text)
	}
}

// farFixture: a schedule of alice's on another server reports to h1 here.
func farFixture(t *testing.T) (here, far *Manager, clk *testClock, sc model.Schedule, link *farReports) {
	t.Helper()
	here, clk, _ = reportFixture(t)
	far, _ = newTestManager(t)
	far.clock = clk.now
	far.st.PutProject(model.Project{ID: "fp", Name: "beta", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	link = &farReports{to: here, up: new(atomic.Bool)}
	link.up.Store(true)
	far.SetReportsElsewhere(link)
	return here, far, clk, tellTo(t, far, newSchedule(t, far, alice, "fp", "0 9 * * *").ID, "h1"), link
}

// farTold is homeTold for a schedule on far.
func farTold(t *testing.T, far, m *Manager, d *fakeDriver) string {
	t.Helper()
	far.tellRuns()
	in := received(t, d, 2*time.Second)
	waitUntil(t, "noted as told", func() bool {
		far.noteMu.Lock()
		defer far.noteMu.Unlock()
		return !far.box("h1").sending
	})
	ends(t, m, "h1", "I'll tell the user.", "")
	return in.Text
}

// lost is a server whose answer never comes.
type lost struct{ farReports }

func (l lost) TellRuns(uid, conv string, notes []model.Note) error {
	_ = l.farReports.TellRuns(uid, conv, notes)
	return errors.New("connection lost")
}

// Either server stopping, or their connection ending, at any point loses no
// result of a schedule elsewhere and tells none twice.
func TestScheduleReportsElsewhereOutlastARestart(t *testing.T) {
	setup := func(t *testing.T, runs int) (*Manager, *Manager, model.Schedule, *farReports) {
		m, far, clk, sc, link := farFixture(t)
		for i := range runs {
			clk.add(time.Minute)
			sid := fmt.Sprintf("r%d", i)
			putRun(far, sc, sid, model.StatusStarting)
			ends(t, far, sid, fmt.Sprintf("Result %d.", i), "")
		}
		return m, far, sc, link
	}
	once := func(t *testing.T, m, far *Manager, d *fakeDriver, sc model.Schedule) {
		t.Helper()
		for range 2 {
			far.tellRuns()
			nothing(t, d, 60*time.Millisecond)
		}
		if n := cards(t, m, "h1"); n != 1 {
			t.Errorf("%d messages", n)
		}
		if x := schedule(t, far, sc.ID); x.Untold != nil || slices.ContainsFunc(x.Runs, func(r model.ScheduleRun) bool { return r.Report != nil }) {
			t.Errorf("still to be told: %+v", x)
		}
	}
	t.Run("the answer is lost", func(t *testing.T) {
		m, far, sc, link := setup(t, maxScheduleRuns+3) // (so that some are only counted)
		home := attach(t, m, "h1")
		far.SetReportsElsewhere(lost{*link})
		says(t, farTold(t, far, m, home), fmt.Sprintf(": %d more of its runs before these, 0 of them failed", maxScheduleRuns+3-maxReports))
		// Another run meanwhile: only that is new.
		putRun(far, sc, "new", model.StatusStarting)
		ends(t, far, "new", "One more.", "")
		far.SetReportsElsewhere(link)
		if text := farTold(t, far, m, home); !strings.Contains(text, "One more.") || strings.Contains(text, "Result") {
			t.Errorf("then:\n%s", text)
		}
		far.tellRuns()
		nothing(t, home, 60*time.Millisecond)
		if x := schedule(t, far, sc.ID); x.Untold != nil || slices.ContainsFunc(x.Runs, func(r model.ScheduleRun) bool { return r.Report != nil }) {
			t.Errorf("still to be told: %+v", x)
		}
	})
	t.Run("the server with the schedule stops, the answer unheard", func(t *testing.T) {
		m, far, sc, link := setup(t, 2)
		home := attach(t, m, "h1")
		far.SetReportsElsewhere(lost{*link})
		farTold(t, far, m, home)
		far = restarted(t, far)
		far.SetReportsElsewhere(link)
		once(t, m, far, home, sc)
	})
	t.Run("the server with Home stops before its agent has it", func(t *testing.T) {
		m, far, sc, link := setup(t, 2)
		r, _ := m.runtime("h1")
		notes := far.reportsTo("h1")
		r.mu.Lock()
		r.ensureLoaded()
		r.put(&model.Item{ID: "u-x", Kind: model.KindUser, Text: noteText(notes), Done: true, Via: "collie", Notes: notes})
		r.mu.Unlock()
		m = restarted(t, m)
		link.to = m
		home := attach(t, m, "h1")
		says(t, farTold(t, far, m, home), "Result 0.", "Result 1.")
		once(t, m, far, home, sc)
	})
	t.Run("and after", func(t *testing.T) {
		m, far, sc, link := setup(t, 2)
		far.SetReportsElsewhere(lost{*link})
		farTold(t, far, m, attach(t, m, "h1"))
		m = restarted(t, m)
		link.to = m
		far.SetReportsElsewhere(link)
		once(t, m, far, attach(t, m, "h1"), sc)
	})
}

// After a restart nothing is done about the runs before the server, and what
// a build adds to it, is set up: a conversation on another server would look
// like one that is gone.
func TestSchedulesWaitForTheServer(t *testing.T) {
	m, far, _, sc, link := farFixture(t)
	putRun(far, sc, "r1", model.StatusStarting)
	ends(t, far, "r1", "All good.", "")
	home := attach(t, m, "h1")
	if err := far.st.Flush(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(far.st.Dir())
	if err != nil {
		t.Fatal(err)
	}
	far = NewManager(Config{ClaudeBin: "/nonexistent/claude", CodexBin: "/nonexistent/codex", ProjectRoot: t.TempDir()}, st, NewHub(), nil)
	closeAtEnd(t, far)
	time.Sleep(60 * time.Millisecond)
	if len(far.reportsTo("h1")) != 1 {
		t.Errorf("given up before the server was set up: %+v", schedule(t, far, sc.ID))
	}
	far.SetAccess(fakeAccess{})
	far.SetReportsElsewhere(link)
	far.StartSchedules()
	far.StartSchedules()
	says(t, received(t, home, 2*time.Second).Text, "All good.")
}

// While the conversation can't be told soon, the owner's devices hear of runs
// elsewhere, as of those here.
func TestScheduleReportsElsewhereHeldUp(t *testing.T) {
	m, far, _, sc, _ := farFixture(t)
	push := new(devices).of(far)
	runs := func(sid string) {
		t.Helper()
		putRun(far, sc, sid, model.StatusStarting)
		ends(t, far, sid, "Result of "+sid+".", "")
	}
	// At its usage limit.
	home := attach(t, m, "h1")
	m.updateSession("h1", func(s *model.Session) {
		s.Failed, s.ResetsAt = "limit", model.NowMs()+time.Hour.Milliseconds()
	})
	runs("r1")
	far.tellRuns()
	nothing(t, home, 60*time.Millisecond)
	if got := push.list(); !slices.Equal(got, []string{"r1:done"}) {
		t.Errorf("at the limit, notified of %v", got)
	}
	m.updateSession("h1", func(s *model.Session) { s.Failed, s.ResetsAt = "", 0 })
	says(t, farTold(t, far, m, home), "Result of r1.")

	// Its agent doesn't start (no podman): written once, tried again when it
	// works again.
	r, _ := m.runtime("h1")
	r.mu.Lock()
	r.drv = nil
	r.mu.Unlock()
	runs("r2")
	push.list()
	for range 3 {
		far.tellRuns()
		time.Sleep(60 * time.Millisecond)
	}
	if n := cards(t, m, "h1"); n != 2 {
		t.Errorf("%d messages", n)
	}
	runs("r3")
	if got := push.list(); !slices.Equal(got, []string{"r3:done"}) {
		t.Errorf("not starting, notified of %v", got)
	}
	home = attach(t, m, "h1")
	m.setStatus("h1", model.StatusIdle)
	says(t, farTold(t, far, m, home), "Result of r2.")
	says(t, farTold(t, far, m, home), "Result of r3.")
	far.tellRuns()
	nothing(t, home, 60*time.Millisecond)
	if n := cards(t, m, "h1"); n != 3 {
		t.Errorf("%d messages", n)
	}
}

// Another server tells of its own schedules only.
func TestScheduleReportsElsewhereNotOfTheseHere(t *testing.T) {
	m, _, sc := reportFixture(t)
	home := attach(t, m, "h1")
	putRun(m, sc, "r1", model.StatusStarting)
	ends(t, m, "r1", "Told from here.", "")
	forged := m.reportsTo("h1")
	forged[0].Detail = "Told from there."
	if err := m.ReportsFromElsewhere("alice", "h1", forged); err != nil {
		t.Fatal(err)
	}
	nothing(t, home, 60*time.Millisecond)
	if err := m.ReportsFromElsewhere("alice", "h1", nil); err != nil {
		t.Errorf("nothing to tell: %v", err)
	}
	says(t, homeTold(t, m, home, "h1"), "Told from here.")
}

// Home reads which conversation a schedule elsewhere reports to, as of one
// here.
func TestScheduleReportsElsewhereNamed(t *testing.T) {
	m, far, _, sc, _ := farFixture(t)
	m.SetRemote(&toolsRemote{other: far})
	m.st.PutSession(model.Session{ID: "h9", ProjectID: "ha", Owner: "alice", Title: "Releases", Status: model.StatusIdle})
	list := func(conv, want string) {
		t.Helper()
		text, isErr := callOn(t, m, homeConn("alice", conv), "list_schedules", nil)
		if isErr || !strings.Contains(text, want) || strings.Contains(text, tellField) {
			t.Errorf("list_schedules in %s: no %q in %s", conv, want, text)
		}
	}
	list("h1", `"reportsTo": "this conversation"`)
	if text, _ := callOn(t, m, homeConn("alice", "h1"), "watch_session", nil); !strings.Contains(text, sc.ID+", on far)") {
		t.Errorf("what reports to h1: %s", text)
	}
	if text, _ := callOn(t, m, homeConn("alice", "h9"), "watch_session", nil); strings.Contains(text, sc.ID) {
		t.Errorf("what reports to h9: %s", text)
	}
	tellTo(t, far, sc.ID, "h9")
	list("h1", `"reportsTo": "the conversation \"Releases\" (h9)"`)
	m.updateSession("h9", func(s *model.Session) { s.Archived = true })
	list("h1", `"reportsTo": "nobody: `)
	for conv, want := range map[string]error{"h1": nil, "h9": errReportArchived, "": errReportConv, "a1": errReportConv} {
		if err := m.MayReportFromElsewhere("alice", conv); !errors.Is(err, want) {
			t.Errorf("%q: %v", conv, err)
		}
	}
	if err := m.MayReportFromElsewhere("bob", "h1"); !errors.Is(err, errReportConv) {
		t.Errorf("bob: %v", err)
	}
}
