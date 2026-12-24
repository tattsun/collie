package server

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/push"
	"github.com/tattsun/collie/internal/session"
)

// During a user's bedtime no push goes to them, whatever it is about;
// agents and what needs the user carry on. When bedtime ends, one push
// says how many sessions need them, and the news about their account's
// security that waited goes out.
func TestBedtimeHoldsEveryPush(t *testing.T) {
	ps, err := push.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := fakePushService(t, ps)
	log, err := audit.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, Options{Push: ps, Audit: log})
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	setClock := func(t time.Time) { s.bed.clock.Store(t.UnixNano()) }
	setClock(time.Date(2026, 12, 17, 22, 30, 0, 0, tokyo))

	me := s.signIn(t, s.owner)
	endpoint := "https://fcm.googleapis.com/fcm/send/phone"
	if w := s.do("POST", "/api/push/subscriptions", `{"endpoint":"`+endpoint+`","keys":`+browserKeys(t)+`}`, me); w.Code != http.StatusOK {
		t.Fatalf("subscribe: %d %s", w.Code, w.Body.String())
	}
	expect := func(what string) pushed {
		t.Helper()
		select {
		case p := <-got:
			return p
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: nothing pushed", what)
		}
		return pushed{}
	}
	quiet := func(what string) {
		t.Helper()
		select {
		case p := <-got:
			t.Fatalf("%s: pushed %+v", what, p)
		case <-time.After(150 * time.Millisecond):
		}
	}

	// Turned on, in the browser's time zone.
	w := s.do("PATCH", "/api/me/session-prefs", `{"timezone":"Asia/Tokyo","bedtime":{"on":true,"start":"23:00","end":"06:00"}}`, me)
	if w.Code != http.StatusOK {
		t.Fatalf("turn on: %d %s", w.Code, w.Body.String())
	}
	if e := s.entries(t, audit.Filter{Actions: []string{audit.Bedtime}}); len(e) != 1 || e[0].Detail["on"] != true || e[0].Detail["end"] != "06:00" {
		t.Fatalf("audit: %+v", e)
	}
	// "Not tonight" before bedtime: there is nothing to skip.
	if w := s.do("POST", "/api/me/bedtime/skip", "", me); w.Code != http.StatusConflict {
		t.Fatalf("Not tonight at 22:30: %d", w.Code)
	}

	st := s.m.Store()
	st.PutProject(model.Project{ID: "p1", Name: "webapp", OwnerUser: s.owner})
	early := model.Session{ID: "0123456789abcdef", ProjectID: "p1", Owner: s.owner, Title: "Fix the login bug", Status: model.StatusIdle}
	st.PutSession(early)
	s.notifySession(early, "done")
	expect("22:30, before bedtime")

	// 01:00: bedtime.
	setClock(time.Date(2026, 12, 18, 1, 0, 0, 0, tokyo))
	s.checkBedtimes(s.bed.now())
	waiting := model.Session{ID: "fedcba9876543210", ProjectID: "p1", Owner: s.owner, Title: "Migrate", Status: model.StatusWaiting,
		UnreadAt: time.Date(2026, 12, 18, 0, 50, 0, 0, tokyo).UnixMilli()}
	st.PutSession(waiting)
	for _, ev := range []string{"approval", "question", "done", "error"} {
		s.notifySession(waiting, ev)
		quiet(ev + " at bedtime")
	}
	s.NotifySession(model.Session{ID: "aaaaaaaaaaaaaaaa", Owner: s.owner, Title: "Train it"}, "on another machine", "question")
	quiet("a session on another server")
	s.NotifyComment(waiting, "", "someone", map[string]string{s.owner: "mention"})
	quiet("comment")
	s.notifySchedule(model.Schedule{ID: "0123456789abcdef", Owner: s.owner, ProjectID: "p1", Title: "Deps"}, "paused")
	quiet("schedule")
	s.pushAWS(s.owner, "acct", "")
	quiet("AWS sign-in")
	s.Notify(s.owner, Notice{Text: func(string) (string, string) { return "Experiment", "done" }})
	quiet("another build's notice")
	s.deliver(ops.Event{ID: "e1", Kind: "disk.low", Alert: true})
	quiet("an alert for admins")
	s.pushUser(s.owner, "recovery-link")
	quiet("account security")
	// The agent keeps waiting for its answer.
	if x, _ := st.Session(waiting.ID); x.Status != model.StatusWaiting {
		t.Fatalf("status %s", x.Status)
	}

	// The test the user asks for still comes.
	if w := s.do("POST", "/api/push/test", `{"endpoint":"`+endpoint+`"}`, me); w.Code != http.StatusOK {
		t.Fatalf("test: %d %s", w.Code, w.Body.String())
	}
	expect("the test at bedtime")

	// Not tonight: until 06:00, for every device (the server keeps it).
	w = s.do("POST", "/api/me/bedtime/skip", "", me)
	var p session.SessionPrefs
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Bedtime == nil ||
		p.Bedtime.SkipUntil != time.Date(2026, 12, 18, 6, 0, 0, 0, tokyo).UnixMilli() {
		t.Fatalf("Not tonight: %d %s", w.Code, w.Body.String())
	}
	// … which doesn't bring notifications back.
	s.notifySession(waiting, "approval")
	quiet("approval after Not tonight")

	// 06:00: bedtime ends. What waited for it about the account goes out,
	// and one push says how many sessions need the user.
	setClock(time.Date(2026, 12, 18, 6, 0, 30, 0, tokyo))
	if n := s.needYou(s.owner, time.Date(2026, 12, 17, 23, 0, 0, 0, tokyo)); n != 1 {
		t.Fatalf("%d sessions need the user, want 1", n)
	}
	s.checkBedtimes(s.bed.now())
	topics := map[string]bool{}
	for range 2 {
		p := expect("bedtime's end")
		topics[p.topic] = true
	}
	if !topics["recovery-link"] || !topics["bedtime"] {
		t.Fatalf("at the end: %v", topics)
	}
	quiet("anything else at the end")
	s.checkBedtimes(s.bed.now())
	quiet("a second look at the same end")
	s.notifySession(waiting, "approval")
	expect("an approval after bedtime")
}

// The end of bedtime is news only if something came to need the user in
// the night; turning bedtime off ends it too.
func TestBedtimeEndSummary(t *testing.T) {
	ps, err := push.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := fakePushService(t, ps)
	s := newTestServer(t, Options{Push: ps})
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	s.bed.clock.Store(time.Date(2026, 12, 18, 2, 0, 0, 0, tokyo).UnixNano())
	if _, err := ps.Add(push.Subscription{UserID: s.owner, Endpoint: "https://fcm.googleapis.com/fcm/send/phone",
		P256dh: browserKeysP256(t), Auth: browserKeysAuth(t), Lang: "en"}); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := s.m.PatchSessionPrefs(s.owner, session.SessionPrefsPatch{TimeZone: new("Asia/Tokyo"), Bedtime: &session.BedtimePatch{On: &on}}); err != nil {
		t.Fatal(err)
	}
	st := s.m.Store()
	st.PutProject(model.Project{ID: "p1", Name: "webapp", OwnerUser: s.owner})
	// Waiting since the evening, and already notified then.
	st.PutSession(model.Session{ID: "0123456789abcdef", ProjectID: "p1", Owner: s.owner, Status: model.StatusWaiting,
		UnreadAt: time.Date(2026, 12, 17, 21, 0, 0, 0, tokyo).UnixMilli()})
	s.checkBedtimes(s.bed.now())

	off := false
	if _, err := s.m.PatchSessionPrefs(s.owner, session.SessionPrefsPatch{Bedtime: &session.BedtimePatch{On: &off}}); err != nil {
		t.Fatal(err)
	}
	s.checkBedtimes(s.bed.now())
	select {
	case p := <-got:
		t.Fatalf("nothing new in the night, but pushed %+v", p)
	case <-time.After(150 * time.Millisecond):
	}

	// Once more, with a session that finished in the night.
	if _, err := s.m.PatchSessionPrefs(s.owner, session.SessionPrefsPatch{Bedtime: &session.BedtimePatch{On: &on}}); err != nil {
		t.Fatal(err)
	}
	s.checkBedtimes(s.bed.now())
	st.PutSession(model.Session{ID: "fedcba9876543210", ProjectID: "p1", Owner: s.owner, Status: model.StatusIdle,
		UnreadAt: time.Date(2026, 12, 18, 1, 30, 0, 0, tokyo).UnixMilli()})
	if n := s.needYou(s.owner, time.Date(2026, 12, 17, 23, 0, 0, 0, tokyo)); n != 2 {
		t.Fatalf("%d sessions need the user, want 2", n)
	}
	if _, err := s.m.PatchSessionPrefs(s.owner, session.SessionPrefsPatch{Bedtime: &session.BedtimePatch{On: &off}}); err != nil {
		t.Fatal(err)
	}
	s.checkBedtimes(s.bed.now())
	select {
	case p := <-got:
		if p.topic != "bedtime" {
			t.Fatalf("pushed %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no push at bedtime's end")
	}
}

func TestBedtimePayload(t *testing.T) {
	var p map[string]any
	_ = json.Unmarshal(mustJSON(pushPayload{Status: "bedtime", N: 3, Lang: "ja"}), &p)
	if len(p) != 3 || p["status"] != "bedtime" || p["n"] != float64(3) {
		t.Fatalf("payload %v", p)
	}
}
