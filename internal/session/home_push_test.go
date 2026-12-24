package session

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Who started a turn decides who hears how it ended: a turn the Home
// agent started, in a session one of the owner's Home conversations
// watches, is told to Home only (it tells the user); anything else
// reaches the owner's devices as before.

// pushes records what Collie notifies session owners of on their devices.
func pushes(m *Manager) chan string {
	got := make(chan string, 64)
	m.Notify = func(s model.Session, ev string) { got <- s.ID + ":" + ev }
	return got
}

func pushed(t *testing.T, got chan string, want string) {
	t.Helper()
	select {
	case ev := <-got:
		if ev != want {
			t.Fatalf("pushed %q, want %q", ev, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("nothing pushed, want %q", want)
	}
}

func notPushed(t *testing.T, got chan string) {
	t.Helper()
	select {
	case ev := <-got:
		t.Fatalf("pushed %q", ev)
	case <-time.After(150 * time.Millisecond):
	}
}

// playedSession is a session of alice's with a fake agent that the test
// plays.
type playedSession struct {
	t   *testing.T
	m   *Manager
	sid string
	d   *fakeDriver
	sk  *sink
}

func playSession(t *testing.T, m *Manager, sid string) *playedSession {
	t.Helper()
	d := running(t, m, sid)
	r, _ := m.runtime(sid)
	return &playedSession{t: t, m: m, sid: sid, d: d, sk: r.cur}
}

// fromHome sends a message as alice's Home conversation h1 does
// (send_message), and waits for the agent to get it.
func (p *playedSession) fromHome(text string) {
	p.t.Helper()
	if out, isErr := callOn(p.t, p.m, homeConn("alice", "h1"), "send_message", map[string]any{"session": p.sid, "text": text}); isErr {
		p.t.Fatalf("send_message: %s", out)
	}
	received(p.t, p.d, 2*time.Second)
}

// fromUser sends a message as alice typing it in the session.
func (p *playedSession) fromUser(text string) { p.from(text, "") }

func (p *playedSession) from(text, via string) {
	p.t.Helper()
	if err := p.m.send(Actor{ID: "alice"}, p.sid, text, nil, nil, via, Quoting{}); err != nil {
		p.t.Fatal(err)
	}
	received(p.t, p.d, 2*time.Second)
}

// end ends the agent's turn with res.
func (p *playedSession) end(res model.Result) {
	p.sk.Put(&model.Item{ID: "x-" + model.NewID(), Kind: model.KindText, Text: "Done.", Done: true})
	p.sk.Put(&model.Item{ID: "res-" + model.NewID(), Kind: model.KindResult, Done: true, Result: &res})
	p.sk.Status(model.StatusIdle)
}

// turn is a whole turn: the agent takes up what it was sent, or goes on by
// itself, and ends it well.
func (p *playedSession) turn() {
	p.sk.Status(model.StatusRunning)
	p.end(model.Result{Status: "success"})
}

func (p *playedSession) session() model.Session {
	s, _ := p.m.st.Session(p.sid)
	return s
}

var success = model.Result{Status: "success"}

func told(t *testing.T, home *fakeDriver, what string) {
	t.Helper()
	if in := received(t, home, 2*time.Second); !strings.Contains(in.Text, what) {
		t.Fatalf("Home was told:\n%s\nwant %q", in.Text, what)
	}
}

func TestHomeTellsTheUserOfTurnsItStarted(t *testing.T) {
	fastNotes(t, 20*time.Millisecond, 0, 30)
	m := homeFixture(t)
	home := attach(t, m, "h1")
	if _, err := watchAs(m, "h1", "a1"); err != nil {
		t.Fatal(err)
	}
	got := pushes(m)
	a1 := playSession(t, m, "a1")

	// A turn Home started: Home is told, the user's devices are not. The
	// session is unread as ever.
	before := a1.session().UnreadAt
	a1.fromHome("run the tests")
	a1.turn()
	told(t, home, "finished its turn")
	notPushed(t, got)
	if s := a1.session(); !s.HomeTells || !s.UnreadFor("alice") || s.UnreadAt <= before {
		t.Errorf("after Home's turn: %+v", s)
	}
	if s := a1.session(); !s.ForUser("alice").HomeTells || s.ForUser("bob").HomeTells {
		t.Error("HomeTells must go to the owner only")
	}
	// The agent goes on by itself (its background work ended): still Home's.
	a1.turn()
	told(t, home, "finished its turn")
	notPushed(t, got)

	// It asks for an approval in a turn Home started: that reaches the user
	// at once, and so does a question. How the turn ends is Home's again.
	a1.fromHome("deploy it")
	a1.sk.Status(model.StatusRunning)
	a1.sk.Status(model.StatusWaiting)
	pushed(t, got, "a1:approval")
	told(t, home, "is waiting for the user")
	a1.sk.Status(model.StatusRunning) // approved
	a1.sk.Put(&model.Item{ID: "q-1", Kind: model.KindQuestion, Done: true, Ask: &model.Ask{State: "pending"}})
	a1.sk.Status(model.StatusWaiting)
	pushed(t, got, "a1:question")
	told(t, home, "has a question")
	a1.sk.Update("q-1", func(it *model.Item) { it.Ask.State = "answered" })
	a1.sk.Status(model.StatusRunning)
	a1.end(success)
	told(t, home, "finished its turn")
	notPushed(t, got)

	// A turn the user started, though Home watches: their devices hear of
	// it, and of a turn the agent then goes on with by itself.
	a1.fromUser("also fix the docs")
	a1.turn()
	pushed(t, got, "a1:done")
	told(t, home, "finished its turn")
	if a1.session().HomeTells {
		t.Error("HomeTells after the user's turn")
	}
	a1.turn()
	pushed(t, got, "a1:done")
	told(t, home, "finished its turn")

	// The user writes while a turn Home started goes on: that turn is
	// theirs too, and so is the one taking up their message.
	a1.fromHome("refactor it")
	a1.sk.Status(model.StatusRunning)
	a1.fromUser("keep the old API")
	a1.end(success)
	pushed(t, got, "a1:done")
	told(t, home, "finished its turn")
	a1.turn()
	pushed(t, got, "a1:done")
	told(t, home, "finished its turn")

	// A turn Home started fails: Home is told, not the user's devices. It
	// is still a failure for the user's list (Needs you).
	a1.fromHome("try again")
	a1.sk.Status(model.StatusRunning)
	a1.end(model.Result{Status: "error_max_turns", IsError: true})
	told(t, home, "ended its turn with an error")
	notPushed(t, got)
	if s := a1.session(); s.Failed != "error" || !s.HomeTells || !s.UnreadFor("alice") {
		t.Errorf("after Home's failed turn: %+v", s)
	}
	// Hitting the plan's usage limit reaches the user: Home most likely
	// can't go on either.
	a1.fromHome("once more")
	a1.sk.Status(model.StatusRunning)
	a1.end(model.Result{IsError: true, Limit: true})
	pushed(t, got, "a1:error")
	told(t, home, "ended its turn with an error")
	if s := a1.session(); s.Failed != "limit" || s.HomeTells {
		t.Errorf("after the usage limit: %+v", s)
	}

	// Home conversations themselves are never watched: their turns reach
	// the user, notifications included.
	m.setStatus("h1", model.StatusRunning)
	m.setStatus("h1", model.StatusIdle)
	pushed(t, got, "h1:done")
}

// HomeTells goes with the unread mark: while the session is unread for a
// turn Home tells the user about, it stays, whatever the agent does next,
// so the session doesn't come to count as news for them. Other news ends it.
func TestHomeTellsLastsAsLongAsItsNews(t *testing.T) {
	fastNotes(t, 20*time.Millisecond, 0, 30)
	m := homeFixture(t)
	attach(t, m, "h1")
	if _, err := watchAs(m, "h1", "a1"); err != nil {
		t.Fatal(err)
	}
	got := pushes(m)
	a1 := playSession(t, m, "a1")
	is := func(when string, homeTells, needsYou bool) {
		t.Helper()
		s := a1.session()
		if !s.UnreadFor("alice") || s.HomeTells != homeTells || NeedsYou(s.ForUser("alice"), "alice") != needsYou {
			t.Errorf("%s: %+v, want HomeTells %v, needs alice %v", when, s, homeTells, needsYou)
		}
	}

	a1.fromHome("run the tests")
	a1.turn()
	is("after Home's turn", true, false)
	// Home's next message sets the agent to work again.
	a1.fromHome("fix the one that fails")
	a1.sk.Status(model.StatusRunning)
	is("at work again", true, false)
	a1.sk.Status(model.StatusWaiting)
	pushed(t, got, "a1:approval")
	is("waiting for an approval", false, true)
	a1.sk.Status(model.StatusRunning)
	a1.end(success)
	is("after that turn", true, false)
	// The agent is stopped once it has been idle for a while.
	m.setStatus("a1", model.StatusStopped)
	is("stopped while idle", true, false)
	notPushed(t, got)

	// A turn of the user's own, not opened since.
	a1.fromUser("also fix the docs")
	a1.turn()
	pushed(t, got, "a1:done")
	is("after the user's turn", false, true)
	m.setStatus("a1", model.StatusStopped)
	is("then stopped", false, true)

	// Home's turn fails: under Needs you, until the next one starts.
	a1.fromHome("try again")
	a1.sk.Status(model.StatusRunning)
	a1.end(model.Result{Status: "error_max_turns", IsError: true})
	is("after Home's failed turn", true, true)
	a1.fromHome("once more")
	a1.sk.Status(model.StatusRunning)
	is("at work after the failure", true, false)
	notPushed(t, got)
}

func TestUserIsNotifiedWhenNoHomeOfTheirsFollows(t *testing.T) {
	fastNotes(t, 20*time.Millisecond, 0, 30)
	m := homeFixture(t)
	attach(t, m, "h1")
	attach(t, m, "h2")
	attach(t, m, "hb1")
	got := pushes(m)
	a1 := playSession(t, m, "a1")
	homeTurn := func() {
		t.Helper()
		a1.fromHome("go on")
		a1.turn()
	}

	// Not watched.
	homeTurn()
	pushed(t, got, "a1:done")

	// Watched by a Home conversation the user archived.
	if _, err := watchAs(m, "h1", "a1"); err != nil {
		t.Fatal(err)
	}
	m.updateSession("h1", func(s *model.Session) { s.Archived = true })
	homeTurn()
	pushed(t, got, "a1:done")
	m.updateSession("h1", func(s *model.Session) { s.Archived = false })
	homeTurn()
	notPushed(t, got)

	// Unwatched by the user.
	if err := m.Unwatch(Actor{ID: "alice"}, "h1", "a1"); err != nil {
		t.Fatal(err)
	}
	homeTurn()
	pushed(t, got, "a1:done")

	// Watched by another Home conversation (Home's messages may come from
	// any of them), which is then deleted.
	if _, err := watchAs(m, "h2", "a1"); err != nil {
		t.Fatal(err)
	}
	homeTurn()
	notPushed(t, got)
	m.st.DeleteSession("h2")
	homeTurn()
	pushed(t, got, "a1:done")

	// A turn a schedule started, watched by Home: the user is away, and
	// hears of it.
	if _, err := watchAs(m, "h1", "a1"); err != nil {
		t.Fatal(err)
	}
	a1.from("the daily report", "schedule")
	a1.turn()
	pushed(t, got, "a1:done")

	// Another member's Home watching it doesn't tell its owner.
	ta := playSession(t, m, "t-alice")
	if _, err := m.toolWatch(Actor{ID: "bob"}, "hb1", "t-alice"); err != nil {
		t.Fatal(err)
	}
	ta.fromHome("check the build")
	ta.turn()
	pushed(t, got, "t-alice:done")
}

// When Collie cuts off a turn Home started (stopping the container, or
// itself, see TestRestartLeavesARecord), the user hears of it directly: the
// work stays stopped until someone sends a message.
func TestInterruptedHomeTurnsReachTheUser(t *testing.T) {
	fastNotes(t, 20*time.Millisecond, 0, 30)
	m := homeFixture(t)
	home := attach(t, m, "h1")
	if _, err := watchAs(m, "h1", "a1"); err != nil {
		t.Fatal(err)
	}
	got := pushes(m)
	a1 := playSession(t, m, "a1")
	a1.fromHome("run the migration")
	a1.sk.Status(model.StatusRunning)
	r, _ := m.runtime("a1")
	r.interrupt(whyStop, "alice")
	pushed(t, got, "a1:error")
	told(t, home, "stopped with an error")
	if s := a1.session(); s.Status != model.StatusError || s.HomeTells {
		t.Errorf("after the interruption: %+v", s)
	}
}

// start_session watches the session before its first message goes out,
// so a first turn that ends at once is Home's to tell too.
func TestHomeStartedSessionsAreWatchedFromTheStart(t *testing.T) {
	fastNotes(t, 20*time.Millisecond, 0, 30)
	m := homeFixture(t)
	home := attach(t, m, "h1")
	got := pushes(m)
	tc := homeConn("alice", "h1")
	start := func(args map[string]any) string {
		t.Helper()
		text, isErr := callOn(t, m, tc, "start_session", args)
		var out struct {
			ID string `json:"id"`
		}
		if isErr || json.Unmarshal([]byte(text), &out) != nil || out.ID == "" {
			t.Fatalf("start_session: %s", text)
		}
		return out.ID
	}
	// There is no podman in the tests, so the agents fail to start, at
	// once.
	for range 5 {
		sid := start(map[string]any{"project": "alpha", "prompt": "fix the build"})
		told(t, home, "stopped with an error")
		notPushed(t, got)
		if s, _ := m.st.Session(sid); s.Status != model.StatusError || !s.HomeTells {
			t.Fatalf("%s: %+v", sid, s)
		}
	}
	sid := start(map[string]any{"project": "alpha", "prompt": "quietly", "watch": false})
	pushed(t, got, sid+":error")
	nothing(t, home, 100*time.Millisecond)
}
