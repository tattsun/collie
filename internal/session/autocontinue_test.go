package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/store"
)

// limitsAt is homeFixture with a clock at 13:00 in Tokyo, and stand-in
// agents for the sessions given.
func limitsAt(t *testing.T, sids ...string) (*Manager, *testClock, map[string]*fakeDriver) {
	t.Helper()
	m := homeFixture(t)
	clk := &testClock{}
	clk.set(clockAt(t, "2026-12-01 13:00"))
	m.clock = clk.now
	ds := map[string]*fakeDriver{}
	for _, sid := range sids {
		ds[sid] = attach(t, m, sid)
	}
	return m, clk, ds
}

// hitLimit plays a turn of the session that ends at the plan's usage
// limit, which resets then (zero: the agent doesn't say), after the agent
// said what is given, if anything.
func hitLimit(t *testing.T, m *Manager, sid string, resets time.Time, said ...string) model.Session {
	t.Helper()
	res := &model.Result{IsError: true, Limit: true, Status: "success"}
	if !resets.IsZero() {
		res.ResetsAt = resets.UnixMilli()
	}
	return endTurn(t, m, sid, res, append(said, "You've hit your limit · resets 3pm")...)
}

func endTurn(t *testing.T, m *Manager, sid string, res *model.Result, said ...string) model.Session {
	t.Helper()
	r, err := m.runtime(sid)
	if err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	out := newSink(r, r.gen)
	r.mu.Unlock()
	out.Status(model.StatusRunning)
	for _, text := range said {
		out.Put(&model.Item{ID: "x-" + model.NewID(), Kind: model.KindText, Text: text, Done: true})
	}
	out.Put(&model.Item{ID: "r-" + model.NewID(), Kind: model.KindResult, Text: said[len(said)-1], Result: res, Done: true})
	out.Status(model.StatusIdle)
	s, _ := m.st.Session(sid)
	return s
}

func session(m *Manager, sid string) model.Session {
	s, _ := m.st.Session(sid)
	return s
}

func continueBySetting(t *testing.T, m *Manager, uid string, on bool) {
	t.Helper()
	if _, err := m.PatchSessionPrefs(uid, SessionPrefsPatch{AutoContinue: &on}); err != nil {
		t.Fatal(err)
	}
}

// Asked to, Collie goes on with a session once its usage limit has reset,
// and a little: with a message that is told apart from the user's own.
func TestContinuesAfterTheLimitWhenAsked(t *testing.T) {
	m, clk, ds := limitsAt(t, "a1")
	reset := clk.now().Add(2 * time.Hour)
	if s := hitLimit(t, m, "a1", reset, "Half of it is done."); s.AutoContinue != nil {
		t.Fatalf("booked without being asked: %+v", s.AutoContinue)
	}
	s, err := m.AutoContinue(alice, "a1")
	if err != nil || s.AutoContinue == nil || s.AutoContinue.At != reset.Add(continueMargin).UnixMilli() || s.AutoContinue.BySetting {
		t.Fatalf("asked: %+v, %v", s.AutoContinue, err)
	}
	clk.set(reset)
	m.continueDue(clk.now())
	nothing(t, ds["a1"], 50*time.Millisecond)

	clk.add(continueMargin)
	m.continueDue(clk.now())
	if in := received(t, ds["a1"], time.Second); in.Text != continueText {
		t.Errorf("the agent got %q", in.Text)
	}
	if it := lastItem(t, m, "a1"); it.Kind != model.KindUser || it.Via != "collie" || it.Code != autoLimit || it.By != "alice" {
		t.Errorf("on the timeline: %+v", it)
	}
	if s := session(m, "a1"); s.AutoContinue != nil || s.AutoSent != 1 {
		t.Errorf("after it: booked %+v, %d sent", s.AutoContinue, s.AutoSent)
	}
	m.continueDue(clk.now().Add(time.Hour))
	nothing(t, ds["a1"], 50*time.Millisecond) // once
}

// What Collie can't tell the time of isn't offered.
func TestContinuingNeedsALimitAndItsTime(t *testing.T) {
	m, clk, _ := limitsAt(t)
	if _, err := m.AutoContinue(alice, "a1"); !errors.Is(err, errNotAtLimit) {
		t.Errorf("a session that ended well: %v", err)
	}
	hitLimit(t, m, "a1", time.Time{})
	if _, err := m.AutoContinue(alice, "a1"); !errors.Is(err, errNoReset) {
		t.Errorf("a limit with no time: %v", err)
	}
	hitLimit(t, m, "a1", clk.now().Add(time.Hour))
	clk.add(2 * time.Hour)
	if _, err := m.AutoContinue(alice, "a1"); !errors.Is(err, errNoReset) {
		t.Errorf("a limit that has reset: %v", err)
	}
	hitLimit(t, m, "a1", clk.now().Add(time.Hour))
	m.st.UpdateSession("a1", func(s *model.Session) { s.DoneAsk = 2 })
	if _, err := m.AutoContinue(alice, "a1"); !errors.Is(err, errLimitQuestion) {
		t.Errorf("a session that waits for an answer: %v", err)
	}
}

// Another member sees that a session goes on by itself, but it is its
// owner's to ask for and to cancel; and the account's fingerprint stays on
// the server.
func TestOnlyTheOwnerHasASessionContinue(t *testing.T) {
	m, clk, _ := limitsAt(t)
	hitLimit(t, m, "t-alice", clk.now().Add(time.Hour))
	bob := Actor{ID: "bob", Name: "bob"}
	if _, err := m.AutoContinue(bob, "t-alice"); err == nil {
		t.Error("bob had alice's session go on")
	}
	if _, err := m.AutoContinue(alice, "t-alice"); err != nil {
		t.Fatal(err)
	}
	m.st.UpdateSession("t-alice", func(s *model.Session) {
		c := *s.AutoContinue
		c.Account = "fingerprint"
		s.AutoContinue = &c
	})
	if _, err := m.CancelAutoContinue(bob, "t-alice"); err == nil || session(m, "t-alice").AutoContinue == nil {
		t.Errorf("bob cancelled it: %v", err)
	}
	for _, uid := range []string{"alice", "bob"} {
		b, _ := json.Marshal(m.ForUser(session(m, "t-alice"), uid))
		if !strings.Contains(string(b), `"autoContinue":{"at":`) || strings.Contains(string(b), "fingerprint") {
			t.Errorf("%s gets %s", uid, b)
		}
	}
	if session(m, "t-alice").AutoContinue.Account == "" {
		t.Error("the server's own copy lost it")
	}
}

// With the setting, off at first, Collie books it itself, but only for a
// limit that is back within hours; the owner may ask for the others.
func TestTheSettingBooksOnlyLimitsOfHours(t *testing.T) {
	m, clk, _ := limitsAt(t)
	in := func(d time.Duration) time.Time { return clk.now().Add(d) }
	continueBySetting(t, m, "alice", true)
	if s := hitLimit(t, m, "a1", in(3*time.Hour)); s.AutoContinue == nil || !s.AutoContinue.BySetting {
		t.Errorf("a 5-hour limit: %+v", s.AutoContinue)
	}
	if s := hitLimit(t, m, "t-bob", in(3*time.Hour)); s.AutoContinue != nil {
		t.Errorf("bob's, who left it off: %+v", s.AutoContinue)
	}
	if s := hitLimit(t, m, "a2", time.Time{}); s.AutoContinue != nil {
		t.Errorf("no time known: %+v", s.AutoContinue)
	}
	if s := hitLimit(t, m, "a2", in(50*time.Hour)); s.AutoContinue != nil {
		t.Errorf("a limit two days away: %+v", s.AutoContinue)
	}
	// A weekly limit that happens to reset soon is still a weekly one.
	m.st.UpdateSession("a2", func(s *model.Session) { s.Agent = "claude" })
	m.umu.Lock()
	m.usage["alice"] = map[string]model.Usage{"claude": {Windows: []model.UsageWindow{
		{ID: "five_hour", Pct: 40, Mins: 300, ResetsAt: in(90 * time.Minute).UnixMilli()},
		{ID: "seven_day", Pct: 100, Mins: 7 * 24 * 60, ResetsAt: in(2 * time.Hour).UnixMilli()},
	}}}
	m.umu.Unlock()
	if s := hitLimit(t, m, "a2", in(2*time.Hour)); s.AutoContinue != nil {
		t.Errorf("the weekly limit, back in 2 hours: %+v", s.AutoContinue)
	}
	if s, err := m.AutoContinue(alice, "a2"); err != nil || s.AutoContinue == nil {
		t.Errorf("the weekly limit, asked for: %+v, %v", s.AutoContinue, err)
	}
}

// The setting leaves Home, sessions that code looks after, and a schedule
// about to run anew alone.
func TestTheSettingLeavesSomeSessionsAlone(t *testing.T) {
	m, clk, _ := limitsAt(t)
	continueBySetting(t, m, "alice", true)
	reset := clk.now().Add(time.Hour)
	if s := hitLimit(t, m, "h1", reset); s.AutoContinue != nil {
		t.Errorf("a Home conversation: %+v", s.AutoContinue)
	}
	if s, err := m.AutoContinue(alice, "h1"); err != nil || s.AutoContinue == nil {
		t.Errorf("a Home conversation, asked for: %+v, %v", s.AutoContinue, err)
	}
	m.st.UpdateSession("a2", func(s *model.Session) { s.Quiet = true })
	if s := hitLimit(t, m, "a2", reset); s.AutoContinue != nil {
		t.Errorf("a quiet session: %+v", s.AutoContinue)
	}
	sc := model.Schedule{ID: "sc", ProjectID: "pa", Owner: "alice", NextAt: clk.now().Add(20 * time.Hour).UnixMilli(),
		Runs: []model.ScheduleRun{{SessionID: "a1"}}}
	m.st.PutSchedule(sc)
	m.st.UpdateSession("a1", func(s *model.Session) { s.Schedule = "sc" })
	if s := hitLimit(t, m, "a1", reset); s.AutoContinue == nil {
		t.Error("a daily schedule's session isn't gone on with")
	}
	// Its next run started meanwhile (Run now): that one does the work.
	sc.Runs = []model.ScheduleRun{{SessionID: "other"}, {SessionID: "a1"}}
	m.st.PutSchedule(sc)
	m.continueDue(clk.now())
	if s := session(m, "a1"); s.AutoContinue != nil || lastItem(t, m, "a1").Text != noticeContinueSchedule {
		t.Errorf("after the next run: %+v, %q", s.AutoContinue, lastItem(t, m, "a1").Text)
	}
	sc.Runs = sc.Runs[1:]
	sc.NextAt = clk.now().Add(30 * time.Minute).UnixMilli()
	m.st.PutSchedule(sc)
	if s := hitLimit(t, m, "a1", reset); s.AutoContinue != nil {
		t.Errorf("a schedule that runs before the reset: %+v", s.AutoContinue)
	}
	sc.Paused = true
	m.st.PutSchedule(sc)
	if s := hitLimit(t, m, "a1", reset); s.AutoContinue == nil {
		t.Error("a paused schedule's session isn't gone on with")
	}
}

// A schedule's next run doesn't start beside one Collie went on with; one
// its owner went on with is theirs, as before.
func TestARunGoneOnWithHoldsTheNextBack(t *testing.T) {
	m, clk, ds := limitsAt(t, "a1")
	m.st.PutSchedule(model.Schedule{ID: "sc", ProjectID: "pa", Owner: "alice", Cron: "0 18 * * *", TZ: "Asia/Tokyo",
		NextAt: clockAt(t, "2026-12-01 18:00").UnixMilli(), Runs: []model.ScheduleRun{{ID: "r1", SessionID: "a1", Status: model.RunRunning}}})
	m.st.UpdateSession("a1", func(s *model.Session) { s.Schedule = "sc" })
	continueBySetting(t, m, "alice", true)
	hitLimit(t, m, "a1", clk.now().Add(4*time.Hour))
	if sc, _ := m.st.Schedule("sc"); sc.Runs[0].Status != model.RunError || m.settle("sc", false) {
		t.Fatalf("the run at the limit: %+v", sc.Runs[0])
	}
	clk.add(4*time.Hour + continueMargin)
	m.continueDue(clk.now())
	received(t, ds["a1"], time.Second)
	m.setStatus("a1", model.StatusRunning)
	if !m.settle("sc", false) {
		t.Error("the next run would start beside it")
	}
	if err := m.Send(alice, "a1", "and the docs", nil, nil); err != nil {
		t.Fatal(err)
	}
	if m.settle("sc", false) {
		t.Error("it is held back by work its owner asked for")
	}
}

// Collie goes on 3 times in a row at most, however it was asked, until a
// person writes or asks again; the user's Home agent is no person.
func TestContinuesAtMostThreeTimesInARow(t *testing.T) {
	m, clk, ds := limitsAt(t, "a1")
	d := ds["a1"]
	continueBySetting(t, m, "alice", true)
	five := func() time.Time { return clk.now().Add(5 * time.Hour) }
	rounds := func(n int) {
		t.Helper()
		for i := range n {
			s := hitLimit(t, m, "a1", five(), "Some more is done.")
			if s.AutoContinue == nil {
				t.Fatalf("round %d: nothing booked (%d sent)", i+1, s.AutoSent)
			}
			clk.set(time.UnixMilli(s.AutoContinue.At))
			m.continueDue(clk.now())
			received(t, d, time.Second)
		}
	}
	rounds(maxAutoSent)
	if s := hitLimit(t, m, "a1", five(), "Some more is done."); s.AutoContinue != nil || s.AutoSent != maxAutoSent {
		t.Fatalf("a fourth time: %+v, %d sent", s.AutoContinue, s.AutoSent)
	}
	// Home writes to it: the count stays.
	if err := m.send(alice, "a1", "How is it going?", nil, nil, "home", Quoting{}); err != nil {
		t.Fatal(err)
	}
	received(t, d, time.Second)
	if s := hitLimit(t, m, "a1", five()); s.AutoContinue != nil || s.AutoSent != maxAutoSent {
		t.Fatalf("after Home's message: %+v, %d sent", s.AutoContinue, s.AutoSent)
	}
	// The owner does.
	if err := m.Send(alice, "a1", "go on", nil, nil); err != nil {
		t.Fatal(err)
	}
	received(t, d, time.Second)
	rounds(maxAutoSent)
	if s := hitLimit(t, m, "a1", five(), "Some more is done."); s.AutoContinue != nil {
		t.Fatalf("after three more: %+v", s.AutoContinue)
	}
	// Or presses the button.
	if s, err := m.AutoContinue(alice, "a1"); err != nil || s.AutoSent != 0 {
		t.Fatalf("asked again: %d sent, %v", s.AutoSent, err)
	}
}

// A message, a stop, an interrupt, archiving, a stopped project, a
// question or an error: what was booked is gone.
func TestWhatEndsAContinuation(t *testing.T) {
	bySink := func(st string) func(*Manager) error {
		return func(m *Manager) error { m.setStatus("a1", st); return nil }
	}
	for name, end := range map[string]func(*Manager) error{
		"a message":      func(m *Manager) error { return m.Send(alice, "a1", "never mind", nil, nil) },
		"Home's message": func(m *Manager) error { return m.send(alice, "a1", "never mind", nil, nil, "home", Quoting{}) },
		"stop":           func(m *Manager) error { return m.Stop(alice, "a1") },
		"interrupt":      func(m *Manager) error { return m.Interrupt(alice, "a1") },
		"cancel":         func(m *Manager) error { _, err := m.CancelAutoContinue(alice, "a1"); return err },
		"archive": func(m *Manager) error {
			_, err := m.Patch(alice, "a1", PatchSessionReq{Archived: ptr(true)})
			return err
		},
		"archive many": func(m *Manager) error { _, err := m.ArchiveSessions(alice, []string{"a1"}, true); return err },
		"a question":   bySink(model.StatusWaiting),
		"an error":     bySink(model.StatusError),
		"setting off": func(m *Manager) error {
			m.changePrefs("alice", func(p *SessionPrefs) error { p.AutoContinue = false; return nil })
			m.continueDue(m.now())
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, clk, ds := limitsAt(t, "a1")
			continueBySetting(t, m, "alice", true)
			if s := hitLimit(t, m, "a1", clk.now().Add(time.Hour)); s.AutoContinue == nil {
				t.Fatal("nothing booked")
			}
			if err := end(m); err != nil {
				t.Fatal(err)
			}
			if s := session(m, "a1"); s.AutoContinue != nil {
				t.Fatalf("still booked: %+v", s.AutoContinue)
			}
			if strings.HasSuffix(name, "message") {
				if in := received(t, ds["a1"], time.Second); in.Text != "never mind" {
					t.Fatalf("got %q", in.Text)
				}
			}
			clk.add(2 * time.Hour)
			m.continueDue(clk.now())
			nothing(t, ds["a1"], 50*time.Millisecond)
		})
	}
}

// Turning the setting off takes back only what the setting booked, and
// cancelling keeps it from booking the session again until its owner
// writes.
func TestCancellingOutlastsTheSetting(t *testing.T) {
	m, clk, ds := limitsAt(t, "a1")
	reset := clk.now().Add(time.Hour)
	hitLimit(t, m, "a2", reset)
	if _, err := m.AutoContinue(alice, "a2"); err != nil {
		t.Fatal(err)
	}
	continueBySetting(t, m, "alice", true)
	hitLimit(t, m, "a1", reset)
	continueBySetting(t, m, "alice", false)
	waitUntil(t, "the setting's own to go", func() bool { return session(m, "a1").AutoContinue == nil })
	if session(m, "a2").AutoContinue == nil {
		t.Error("what the owner asked for went with the setting")
	}
	continueBySetting(t, m, "alice", true)
	if s := hitLimit(t, m, "a1", reset); s.AutoContinue == nil {
		t.Fatal("not booked again")
	}
	if _, err := m.CancelAutoContinue(alice, "a1"); err != nil {
		t.Fatal(err)
	}
	// Background work ends, and the agent runs into the limit again.
	if s := hitLimit(t, m, "a1", reset); s.AutoContinue != nil {
		t.Errorf("booked again after it was cancelled: %+v", s.AutoContinue)
	}
	if err := m.Send(alice, "a1", "go on", nil, nil); err != nil {
		t.Fatal(err)
	}
	received(t, ds["a1"], time.Second)
	if s := hitLimit(t, m, "a1", reset); s.AutoContinue == nil {
		t.Error("not booked after its owner wrote")
	}
}

// Still at the limit when Collie goes on, it waits for the next reset,
// also as asked for once; not when the agent got some work done.
func TestTriesAgainAtTheNextReset(t *testing.T) {
	m, clk, ds := limitsAt(t, "a1")
	reset := clk.now().Add(time.Hour)
	hitLimit(t, m, "a1", reset, "Half of it is done.")
	if _, err := m.AutoContinue(alice, "a1"); err != nil {
		t.Fatal(err)
	}
	next := func() {
		t.Helper()
		clk.set(time.UnixMilli(session(m, "a1").AutoContinue.At))
		m.continueDue(clk.now())
		received(t, ds["a1"], time.Second)
	}
	next()
	reset2 := clk.now().Add(5 * time.Hour)
	s := hitLimit(t, m, "a1", reset2)
	if s.AutoContinue == nil || s.AutoContinue.At != reset2.Add(continueMargin).UnixMilli() || s.AutoContinue.BySetting || s.AutoSent != 1 {
		t.Fatalf("still at the limit: %+v, %d sent", s.AutoContinue, s.AutoSent)
	}
	next()
	// (No later reset known: nothing to wait for.)
	if s := hitLimit(t, m, "a1", clk.now().Add(-time.Minute)); s.AutoContinue != nil {
		t.Fatalf("no reset ahead: %+v", s.AutoContinue)
	}
	if _, err := m.AutoContinue(alice, "a1"); !errors.Is(err, errNoReset) {
		t.Fatal(err)
	}
	hitLimit(t, m, "a1", clk.now().Add(time.Hour))
	if _, err := m.AutoContinue(alice, "a1"); err != nil {
		t.Fatal(err)
	}
	next()
	if s := hitLimit(t, m, "a1", clk.now().Add(5*time.Hour), "The rest is done, but for the docs."); s.AutoContinue != nil {
		t.Errorf("asked for once, and it did some work: %+v", s.AutoContinue)
	}
}

// A user's sessions go on one after the other; another user's don't wait
// for them.
func TestContinuesOneSessionAfterTheOther(t *testing.T) {
	m, clk, ds := limitsAt(t, "a1", "a2", "t-bob")
	reset := clk.now().Add(time.Hour)
	for sid, a := range map[string]Actor{"a1": alice, "a2": alice, "t-bob": {ID: "bob"}} {
		hitLimit(t, m, sid, reset)
		if _, err := m.AutoContinue(a, sid); err != nil {
			t.Fatal(err)
		}
	}
	clk.set(reset.Add(continueMargin))
	m.continueDue(clk.now())
	received(t, ds["t-bob"], time.Second)
	left := func() (n int) {
		for _, s := range m.booked() {
			if s.Owner == "alice" {
				n++
			}
		}
		return n
	}
	if left() != 1 {
		t.Fatalf("%d of alice's left after the first pass", left())
	}
	clk.add(continueGap / 2)
	m.continueDue(clk.now())
	if left() != 1 {
		t.Fatal("the second went on too soon")
	}
	clk.add(continueGap / 2)
	m.continueDue(clk.now())
	received(t, ds["a1"], time.Second)
	received(t, ds["a2"], time.Second)
}

// What is booked outlasts a restart. Due while Collie was down, it is
// made up for, unless that is over a day ago: the session says so then.
func TestContinuationsOutlastARestart(t *testing.T) {
	m, clk, _ := limitsAt(t)
	reset := clk.now().Add(time.Hour)
	for _, sid := range []string{"a1", "a2"} {
		hitLimit(t, m, sid, reset)
		if _, err := m.AutoContinue(alice, sid); err != nil {
			t.Fatal(err)
		}
	}
	m.st.UpdateSession("a2", func(s *model.Session) { // (from yesterday)
		c := *s.AutoContinue
		c.At -= continueLate.Milliseconds()
		s.AutoContinue = &c
	})
	m.interruptedByRestart()
	if err := m.st.Flush(); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(m.st.Dir())
	if err != nil {
		t.Fatal(err)
	}
	m2 := &Manager{cfg: m.cfg, st: st, hub: NewHub(), rts: map[string]*Runtime{}, usage: map[string]map[string]model.Usage{}, clock: clk.now}
	closeAtEnd(t, m2)
	m2.SetAccess(fakeAccess{})
	d1, d2 := attach(t, m2, "a1"), attach(t, m2, "a2")
	clk.set(reset.Add(3 * time.Hour))
	m2.continueDue(clk.now())
	if in := received(t, d1, time.Second); in.Text != continueText {
		t.Errorf("a1 got %q", in.Text)
	}
	nothing(t, d2, 50*time.Millisecond)
	if s := session(m2, "a2"); s.AutoContinue != nil || !s.UnreadFor("alice") || lastItem(t, m2, "a2").Text != noticeContinueLate {
		t.Errorf("a2: %+v, unread %v, %q", s.AutoContinue, s.UnreadFor("alice"), lastItem(t, m2, "a2").Text)
	}
}

// While Collie sees an agent at work or waiting, it writes nothing; and
// between Collie's look at a session and its message, the owner's word
// comes first.
func TestSendsOnlyBetweenTurns(t *testing.T) {
	m, clk, ds := limitsAt(t, "a1")
	hitLimit(t, m, "a1", clk.now().Add(time.Hour))
	if _, err := m.AutoContinue(alice, "a1"); err != nil {
		t.Fatal(err)
	}
	m.setStatus("a1", model.StatusRunning) // background work woke the agent
	clk.add(2 * time.Hour)
	m.continueDue(clk.now())
	nothing(t, ds["a1"], 50*time.Millisecond)
	if session(m, "a1").AutoContinue == nil {
		t.Error("gone while the agent runs, which may run into the limit again")
	}
	if s := endTurn(t, m, "a1", &model.Result{Status: "success"}, "All done."); s.AutoContinue != nil {
		t.Errorf("the agent went on without it: %+v", s.AutoContinue)
	}

	always := func(*model.Session) bool { return true }
	for name, change := range map[string]func(*model.Session){
		"running":  func(s *model.Session) { s.Status = model.StatusRunning },
		"waiting":  func(s *model.Session) { s.Status = model.StatusWaiting },
		"archived": func(s *model.Session) { s.Archived = true },
		"asked":    func(s *model.Session) { s.DoneAsk = 1 },
		"capped":   func(s *model.Session) { s.AutoSent = maxAutoSent },
	} {
		was := session(m, "a2")
		m.st.UpdateSession("a2", change)
		if err := m.autoSend(session(m, "a2"), autoMessage{why: autoLimit, text: "x"}, always); !errors.Is(err, errNotReady) {
			t.Errorf("%s: %v", name, err)
		}
		m.st.UpdateSession("a2", func(s *model.Session) { *s = was })
	}
	if err := m.autoSend(session(m, "a2"), autoMessage{why: autoLimit, text: "x"}, func(*model.Session) bool { return false }); !errors.Is(err, errNotReady) {
		t.Errorf("no longer asked for: %v", err)
	}
	if items, _, _ := m.Items(alice, "a2", 0, 10); len(items) != 0 {
		t.Errorf("it left %+v", items)
	}
}

// Another account or sign-in for the agent, for the project, its paddock
// or by default: the limit isn't the same one any more.
func TestAnotherAccountEndsAContinuation(t *testing.T) {
	m, clk, ds := limitsAt(t, "a1")
	m.sb = sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: m.st.Dir()})
	claude := func(name, token string) string {
		t.Helper()
		id, err := m.sb.SaveAccount("alice", sandbox.AccountInput{Name: name, Kind: sandbox.KindAPIKey, Values: map[string]string{"ANTHROPIC_API_KEY": token}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first, second := claude("First", "k1"), claude("Second", "k2")
	if err := m.sb.SetDefaultAccount("alice", first); err != nil {
		t.Fatal(err)
	}
	book := func() {
		t.Helper()
		pa, _ := m.st.Project("pa")
		m.st.UpdateSession("a1", func(s *model.Session) { s.Agent, s.UsageKey = "claude", m.usageKeyFor(pa, "alice", "claude") })
		hitLimit(t, m, "a1", clk.now().Add(time.Hour))
		if _, err := m.AutoContinue(alice, "a1"); err != nil {
			t.Fatal(err)
		}
		m.continueDue(clk.now())
		if session(m, "a1").AutoContinue == nil {
			t.Fatal("gone with the account unchanged")
		}
	}
	gone := func(what string) {
		t.Helper()
		m.continueDue(clk.now())
		if s := session(m, "a1"); s.AutoContinue != nil || lastItem(t, m, "a1").Text != noticeContinueAccount {
			t.Errorf("%s: %+v, %q", what, s.AutoContinue, lastItem(t, m, "a1").Text)
		}
	}
	book()
	if err := m.sb.SetProjectAccount("alice", "pa", second); err != nil {
		t.Fatal(err)
	}
	gone("another account for the project")
	// Stopped at the limit with the account before: not offered either.
	hitLimit(t, m, "a1", clk.now().Add(time.Hour))
	if _, err := m.AutoContinue(alice, "a1"); !errors.Is(err, errLimitAccount) {
		t.Errorf("asked after the account changed: %v", err)
	}
	if err := m.sb.SetProjectAccount("alice", "pa", ""); err != nil {
		t.Fatal(err)
	}
	book()
	if err := m.sb.SetDefaultAccount("alice", second); err != nil {
		t.Fatal(err)
	}
	gone("another default account")
	book()
	if _, err := m.sb.SaveAccount("alice", sandbox.AccountInput{ID: second, Name: "Second", Kind: sandbox.KindAPIKey, Values: map[string]string{"ANTHROPIC_API_KEY": "k3"}}); err != nil {
		t.Fatal(err)
	}
	gone("another key in the same account")
	nothing(t, ds["a1"], 50*time.Millisecond)
}

// Codex doesn't say with its error when the limit resets: its plan usage
// does.
func TestCodexLimitResetsByItsUsage(t *testing.T) {
	m, clk, _ := limitsAt(t)
	continueBySetting(t, m, "alice", true)
	m.st.UpdateSession("a1", func(s *model.Session) { s.Agent = "codex" })
	in := func(d time.Duration) int64 { return clk.now().Add(d).UnixMilli() }
	windows := func(w ...model.UsageWindow) {
		m.umu.Lock()
		m.usage["alice"] = map[string]model.Usage{"codex": {Windows: w}}
		m.umu.Unlock()
	}
	five := model.UsageWindow{ID: "primary", Pct: 100, Mins: 300, ResetsAt: in(2 * time.Hour)}
	week := model.UsageWindow{ID: "secondary", Pct: 60, Mins: 7 * 24 * 60, ResetsAt: in(80 * time.Hour)}
	windows(five, week)
	if s := hitLimit(t, m, "a1", time.Time{}); s.ResetsAt != five.ResetsAt || s.AutoContinue == nil {
		t.Errorf("the 5-hour limit: resets %d, %+v", s.ResetsAt, s.AutoContinue)
	}
	m.CancelAutoContinue(alice, "a1")
	week.Pct = 100
	windows(five, week)
	m.st.UpdateSession("a1", func(s *model.Session) { s.AutoOff = false })
	if s := hitLimit(t, m, "a1", time.Time{}); s.ResetsAt != week.ResetsAt || s.AutoContinue != nil {
		t.Errorf("both used up: resets %d, %+v", s.ResetsAt, s.AutoContinue)
	}
	five.Pct, week.Pct = 30, 60
	windows(five, week)
	if s := hitLimit(t, m, "a1", time.Time{}); s.ResetsAt != 0 || s.AutoContinue != nil {
		t.Errorf("none used up: resets %d, %+v", s.ResetsAt, s.AutoContinue)
	}
}

// Home hears that a session it follows goes on by itself, so that it
// doesn't send it on too, and can tell Collie's messages from the user's.
func TestHomeKnowsWhatGoesOnByItself(t *testing.T) {
	m, clk, ds := limitsAt(t, "a1")
	hitLimit(t, m, "a1", clk.now().Add(time.Hour))
	if n, ok := m.sessionNote(alice, "a1", "done"); !ok || strings.Contains(n.Detail, "go on by itself") {
		t.Errorf("not asked to go on: %+v, %v", n, ok)
	}
	if _, err := m.AutoContinue(alice, "a1"); err != nil {
		t.Fatal(err)
	}
	if n, ok := m.sessionNote(alice, "a1", "done"); !ok || !strings.Contains(n.Detail, "go on by itself around ") {
		t.Errorf("asked to: %+v, %v", n, ok)
	}
	clk.add(2 * time.Hour)
	m.continueDue(clk.now())
	received(t, ds["a1"], time.Second)
	text, isErr := callOn(t, m, homeConn("alice", "h1"), "read_session", map[string]any{"session": "a1"})
	if isErr || !strings.Contains(text, "Collie (to have the agent go on by itself, not from the user)") {
		t.Errorf("read_session: %s", text)
	}
}

// Stand-ins for the four agents hit the limit in their first turn. Collie
// goes on with the same conversation, whether the agent still runs or has
// to be started again.
func TestEveryAgentGoesOnWithItsConversation(t *testing.T) {
	for _, name := range []string{"claude", "codex", "opencode", "antigravity"} {
		for _, stopped := range []bool{false, true} {
			t.Run(name+map[bool]string{true: " stopped"}[stopped], func(t *testing.T) {
				t.Parallel()
				goesOn(t, name, stopped)
			})
		}
	}
}

func goesOn(t *testing.T, name string, stopped bool) {
	m, me := newHomeTestManager(t), Actor{ID: "alice", Admin: true}
	m.SetAccess(allAdmins{fakeAccess{}})
	clk := &testClock{}
	clk.set(time.Now())
	m.clock = clk.now
	log := filepath.Join(t.TempDir(), "log")
	reset := time.Now().Add(time.Hour).Truncate(time.Second)
	bin := limitedAgent(t, name, log, reset)
	m.cfg.ClaudeBin, m.cfg.CodexBin, m.cfg.OpenCodeBin, m.cfg.AgyBin = bin, bin, bin, bin
	m.st.PutProject(model.Project{ID: "pa", Name: "a", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "pa", Owner: "alice", Agent: name, Mode: "default", Cwd: t.TempDir(), Status: model.StatusStopped})
	if err := m.Send(me, "s1", "build it", nil, nil); err != nil {
		t.Fatal(err)
	}
	idle := func(what string, ok func(model.Session) bool) {
		t.Helper()
		end := time.Now().Add(20 * time.Second)
		for s := session(m, "s1"); s.Status != model.StatusIdle || !ok(s); s = session(m, "s1") {
			if time.Now().After(end) {
				b, _ := os.ReadFile(log)
				items, _, _ := m.Items(me, "s1", 0, 20)
				j, _ := json.Marshal(items)
				t.Fatalf("%s: %+v\nitems: %s\nthe agent got:\n%s", what, s, j, b)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	idle("the limit", func(s model.Session) bool { return s.Failed == "limit" && s.ResetsAt != 0 })
	if s := session(m, "s1"); max(s.ResetsAt-reset.UnixMilli(), reset.UnixMilli()-s.ResetsAt) > time.Minute.Milliseconds() {
		t.Errorf("resets at %d, not %d", s.ResetsAt, reset.UnixMilli())
	}
	if _, err := m.AutoContinue(me, "s1"); err != nil {
		t.Fatal(err)
	}
	if stopped {
		r, _ := m.runtime("s1")
		r.stop() // (as once it has been idle for a while)
		waitUntil(t, "the agent to stop", func() bool { return status(m, "s1") == model.StatusStopped })
		if session(m, "s1").AutoContinue == nil {
			t.Fatal("what was booked went with the agent")
		}
	}
	clk.set(time.UnixMilli(session(m, "s1").AutoContinue.At))
	m.continueDue(clk.now())
	idle("going on", func(s model.Session) bool { return s.Failed == "" && s.AutoSent == 1 })
	if it := lastItem(t, m, "s1"); it.Kind != model.KindResult || it.Result.IsError {
		t.Errorf("it ended with %+v", it)
	}
	b, _ := os.ReadFile(log)
	got := string(b)
	if !strings.Contains(got, "build it") || !strings.Contains(got, "Go on with that work from where it stopped") {
		t.Errorf("the agent got:\n%s", got)
	}
	// Started again, it takes up the conversation it had.
	starts := strings.Split(got, "started\n")[1:]
	if !stopped {
		if len(starts) != 1 {
			t.Errorf("started %d times:\n%s", len(starts), got)
		}
		return
	}
	resumed := map[string]string{"claude": "--resume\n" + session(m, "s1").AgentRef, "codex": `"method":"thread/resume"`,
		"opencode": `"method":"session/resume"`, "antigravity": `"method":"session/load"`}[name]
	if len(starts) != 2 || !strings.Contains(starts[1], resumed) || strings.Contains(starts[1], "session/new") || strings.Contains(starts[1], "thread/start") {
		t.Errorf("started again with:\n%s", got)
	}
}

// limitedAgent writes a stand-in for an agent, which logs how it was
// started and each line it gets. Asked to "build it" it hits its plan's
// usage limit, which resets then, and says so as the agent does; it does
// whatever else it is asked. A conversation it takes up has to be the one
// it began.
func limitedAgent(t *testing.T, name, log string, reset time.Time) string {
	t.Helper()
	at := strconv.FormatInt(reset.Unix(), 10)
	script := map[string]string{
		"claude": `id() { printf '%s' "$1" | sed -n 's/.*"request_id":"\([^"]*\)".*/\1/p'; }
say() { echo '{"type":"assistant","message":{"id":"m'$$'","role":"assistant","content":[{"type":"text","text":"'"$1"'"}]}}'; }
while IFS= read -r line; do
  printf '%s\n' "$line" >> "$log"
  case "$line" in
  *'"type":"control_request"'*) echo '{"type":"control_response","response":{"subtype":"success","request_id":"'$(id "$line")'","response":{}}}' ;;
  *'"type":"user"'*)
    echo '{"type":"system","subtype":"init","session_id":"'$ref'","model":"claude-opus-5-5"}'
    case "$line" in
    *"build it"*)
      echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","rateLimitType":"five_hour","resetsAt":'$at'}}'
      say "You have hit your limit"
      echo '{"type":"result","subtype":"success","is_error":true,"num_turns":1,"result":"You have hit your limit"}' ;;
    *)
      say "All done."
      echo '{"type":"result","subtype":"success","is_error":false,"num_turns":1,"result":"All done."}' ;;
    esac ;;
  esac
done
`,
		"codex": `id() { printf '%s' "$1" | sed -n 's/^{"id":\([0-9]*\).*/\1/p'; }
limits() { echo '{"method":"account/rateLimits/updated","params":{"rateLimits":{"limitId":"codex","primary":{"usedPercent":'$1',"windowDurationMins":300,"resetsAt":'$at'}}}}'; }
while IFS= read -r line; do
  printf '%s\n' "$line" >> "$log"
  case "$line" in
  *'"method":"thread/start"'*) echo '{"id":'$(id "$line")',"result":{"thread":{"id":"T1"}}}' ;;
  *'"method":"thread/resume"'*'"threadId":"T1"'*) echo '{"id":'$(id "$line")',"result":{"thread":{"id":"T1"}}}' ;;
  *'"method":"thread/resume"'*) echo '{"id":'$(id "$line")',"error":{"code":-1,"message":"no such thread"}}' ;;
  *'"method":"turn/start"'*)
    echo '{"id":'$(id "$line")',"result":{"turn":{"id":"u1"}}}'
    echo '{"method":"turn/started","params":{"threadId":"T1","turn":{"id":"u1"}}}'
    sleep 0.2 # (OpenAI takes a while to answer)
    case "$line" in
    *"build it"*)
      limits 100
      echo '{"method":"turn/completed","params":{"threadId":"T1","turn":{"id":"u1","status":"failed","error":{"message":"You have hit your usage limit.","codexErrorInfo":"usageLimitExceeded"}}}}' ;;
    *)
      limits 5
      echo '{"method":"turn/completed","params":{"threadId":"T1","turn":{"id":"u1","status":"completed"}}}' ;;
    esac ;;
  *'"id":'*) echo '{"id":'$(id "$line")',"result":{}}' ;;
  esac
done
`,
	}[name]
	if script == "" { // over ACP
		caps, text := `{"sessionCapabilities":{"resume":{}}}`, "The usage limit has been reached|"+at
		if name == "antigravity" {
			caps, text = `{"loadSession":true}`, "You have exhausted your capacity on this model. Your quota will reset after 1h0m0s."
		}
		script = `id() { printf '%s' "$1" | sed -n 's/^{"id":\([0-9]*\).*/\1/p'; }
ok() { echo '{"jsonrpc":"2.0","id":'$(id "$line")',"result":'"$1"'}'; }
while IFS= read -r line; do
  printf '%s\n' "$line" >> "$log"
  case "$line" in
  *'"method":"initialize"'*) ok '{"protocolVersion":1,"agentCapabilities":` + caps + `}' ;;
  *'"method":"session/new"'*) ok '{"sessionId":"S1"}' ;;
  *'"method":"session/resume"'*'"sessionId":"S1"'* | *'"method":"session/load"'*'"sessionId":"S1"'*) ok '{}' ;;
  *'"method":"session/prompt"'*"build it"*) echo '{"jsonrpc":"2.0","id":'$(id "$line")',"error":{"code":-32603,"message":"` + text + `"}}' ;;
  *'"method":"session/prompt"'*'"sessionId":"S1"'*) ok '{"stopReason":"end_turn"}' ;;
  *'"id":'*) echo '{"jsonrpc":"2.0","id":'$(id "$line")',"error":{"code":-32601,"message":"no such method or session"}}' ;;
  esac
done
`
	}
	script = `#!/bin/sh
log='` + log + `' at=` + at + ` ref= prev=
echo started >> "$log"
for a; do
  printf '%s\n' "$a" >> "$log"
  case "$prev" in --session-id | --resume) ref=$a ;; esac
  prev=$a
done
` + script
	bin := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}
