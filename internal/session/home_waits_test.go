package session

import (
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// Home's messages don't answer for the user: a session that waits for them
// gets none, nor does Antigravity in Plan mode; one that doesn't wait does.
func TestHomeSendsNothingToAWaitingSession(t *testing.T) {
	send := func(m *Manager) (string, bool) {
		return callOn(t, m, homeConn("alice", "h1"), "send_message", map[string]any{"session": "a1", "text": "Go on"})
	}
	for _, c := range []struct {
		what        string
		agent, mode string
		status      string
		ask         *model.Item
		refused     string // a part of what Home is told
	}{
		{"idle", "claude", "default", model.StatusIdle, nil, ""},
		{"at work", "claude", "plan", model.StatusRunning, nil, ""},
		{"an approval", "claude", "default", model.StatusWaiting, &model.Item{ID: "q", Kind: model.KindApproval, Ask: &model.Ask{Tool: "Bash", State: "pending"}}, "waits for the user's approval"},
		{"a question", "codex", "default", model.StatusWaiting, &model.Item{ID: "q", Kind: model.KindQuestion, Ask: &model.Ask{State: "pending", Questions: []model.Question{{ID: "q", Question: "Which?"}}}}, "answer_question"},
		{"a question just asked", "opencode", "default", model.StatusRunning, &model.Item{ID: "q", Kind: model.KindQuestion, Ask: &model.Ask{State: "pending"}}, "waits for the user's"},
		{"Antigravity's plan", "antigravity", "plan", model.StatusIdle, nil, "approves its plan"},
		{"Antigravity, planning", "antigravity", "plan", model.StatusRunning, nil, "approves its plan"},
		{"Antigravity, not planning", "antigravity", "default", model.StatusIdle, nil, ""},
		{"OpenCode's Plan mode", "opencode", "plan", model.StatusIdle, nil, ""},
	} {
		t.Run(c.what, func(t *testing.T) {
			m := homeFixture(t)
			m.st.UpdateSession("a1", func(s *model.Session) { s.Agent, s.Mode = c.agent, c.mode })
			r, sk := driverSink(t, m, "a1")
			d := attach(t, m, "a1")
			if c.ask != nil {
				sk.Put(c.ask)
			}
			m.setStatus("a1", c.status)
			text, isErr := send(m)
			if c.refused == "" {
				if isErr {
					t.Fatalf("refused: %s", text)
				}
				if in := <-d.sent; !strings.Contains(in.Text, "Go on") {
					t.Errorf("the agent got %q", in.Text)
				}
				return
			}
			if !isErr || !strings.Contains(text, "not sent") || !strings.Contains(text, c.refused) {
				t.Errorf("Home is told %v %q", isErr, text)
			}
			r.mu.Lock()
			for _, it := range r.items {
				if it.Kind == model.KindUser {
					t.Errorf("on the timeline: %+v", it)
				}
			}
			r.mu.Unlock()
			select {
			case in := <-d.sent:
				t.Errorf("the agent got %q", in.Text)
			default:
			}
			// The user's own message goes as before.
			if err := m.Send(Actor{ID: "alice"}, "a1", "Go on", nil, nil); err != nil {
				t.Error(err)
			}
			<-d.sent
		})
	}
}
