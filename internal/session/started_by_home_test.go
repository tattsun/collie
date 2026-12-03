package session

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// A session the user's Home agent starts says so, and which Home
// conversation started it, to the user only.
func TestStartedByHome(t *testing.T) {
	m := homeFixture(t)
	start := func(tc *toolConn, project string) model.Session {
		t.Helper()
		text, isErr := callOn(t, m, tc, "start_session", map[string]any{"project": project, "prompt": "fix the build", "watch": false})
		if isErr {
			t.Fatalf("start_session: %s", text)
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal([]byte(text), &out); err != nil || out.ID == "" {
			t.Fatalf("start_session result: %s", text)
		}
		s, _ := m.st.Session(out.ID)
		return s
	}

	// In a group project, shared with the group: bob sees the session, but
	// not what alice's Home has to do with it.
	s := start(homeConn("alice", "h1"), "teamproj")
	if s.StartedByHome != "h1" || !s.Shared {
		t.Fatalf("started by Home: %q, shared %v", s.StartedByHome, s.Shared)
	}
	seen := func(uid string) (model.Session, bool) {
		for _, x := range m.VisibleSessions(uid) {
			if x.ID == s.ID {
				return x, true
			}
		}
		return model.Session{}, false
	}
	if x, ok := seen("alice"); !ok || x.StartedByHome != "h1" {
		t.Errorf("alice's view: %v %q", ok, x.StartedByHome)
	}
	if x, ok := seen("bob"); !ok || x.StartedByHome != "" {
		t.Errorf("bob's view: %v %q", ok, x.StartedByHome)
	}
	if b, _ := json.Marshal(s.ForUser("bob")); strings.Contains(string(b), "startedByHome") {
		t.Errorf("sent to bob: %s", b)
	}

	// A conversation that didn't name itself: Home started it all the same.
	if s := start(homeConn("alice", ""), "alpha"); s.StartedByHome != model.HomeUnknown {
		t.Errorf("unknown conversation: %q", s.StartedByHome)
	}
	// What the user starts themselves.
	own, err := m.CreateSession(Actor{ID: "alice"}, CreateSessionReq{ProjectID: "pa", Agent: "claude", Prompt: "by hand"})
	if err != nil || own.StartedByHome != "" {
		t.Errorf("the user's own session: %v %q", err, own.StartedByHome)
	}
}

// The runs of a schedule Home made count as started by Home; no one Home
// conversation started them.
func TestHomeScheduleRunsAreStartedByHome(t *testing.T) {
	m := homeFixture(t)
	if text, isErr := callOn(t, m, homeConn("alice", "h1"), "create_schedule", map[string]any{"project": "alpha", "prompt": "HOME-WRITTEN", "cron": "0 9 * * *"}); isErr {
		t.Fatal(text)
	}
	if _, err := m.CreateSchedule(Actor{ID: "alice"}, ScheduleReq{ProjectID: ptr("pa"), Prompt: ptr("MINE"), Cron: ptr("0 10 * * *"), TZ: ptr("UTC")}); err != nil {
		t.Fatal(err)
	}
	scs := m.Schedules("alice")
	if len(scs) != 2 {
		t.Fatalf("schedules: %+v", scs)
	}
	for _, sc := range scs {
		run := m.launch(sc, model.RunScheduled, 0, 0)
		s, ok := m.st.Session(run.SessionID)
		want := ""
		if sc.FromHome {
			want = model.HomeUnknown
		}
		if !ok || s.StartedByHome != want {
			t.Errorf("run of %q: session %v, started by Home %q", sc.Prompt, ok, s.StartedByHome)
		}
	}
}
