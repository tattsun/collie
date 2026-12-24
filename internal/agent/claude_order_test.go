package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// quickClaude is a Claude Code as quick as can be: what it says to a line
// is read and handled before the write of that line returns.
type quickClaude struct {
	c    *Claude
	says func(line string) []string
}

func (q quickClaude) Write(b []byte) (int, error) {
	var o struct {
		Type string `json:"type"`
		ID   string `json:"request_id"`
	}
	_ = json.Unmarshal(b, &o)
	if o.Type == "control_request" {
		q.c.onLine([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"` + o.ID + `","response":{}}}`))
		return len(b), nil
	}
	for _, line := range q.says(string(b)) {
		q.c.onLine([]byte(line))
	}
	return len(b), nil
}

func (quickClaude) Close() error { return nil }

func newQuickClaude(t *testing.T, says func(line string) []string) (*Claude, *recSink) {
	t.Helper()
	s := newRecSink()
	c := NewClaude(Config{}, s)
	c.noPlan = true // (its usage isn't asked for after each turn)
	if err := c.proc.set(&proc{stdin: quickClaude{c, says}, done: make(chan struct{})}); err != nil {
		t.Fatal(err)
	}
	return c, s
}

const (
	claudeTurnOver = `{"type":"result","subtype":"success","is_error":false,"num_turns":1,"result":"ok"}`
	claudeStopped  = `{"type":"result","subtype":"error_during_execution","is_error":true,"num_turns":1}`
	claudeStarts   = `{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_9","content":[]}},"parent_tool_use_id":null}`
)

func claudeAsks(id string) string {
	return `{"type":"control_request","request_id":"` + id + `","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"make"},"tool_use_id":"toolu_` + id + `"}}`
}

// However soon Claude Code reacts to what it is sent, the session ends up
// as its reaction says: a turn that is over isn't said to run on, nor one
// that asks for something else.
func TestClaudeStatusFollowsItsReaction(t *testing.T) {
	t.Run("a message", func(t *testing.T) {
		c, s := newQuickClaude(t, func(string) []string { return []string{claudeTurnOver} })
		if err := c.Send(Input{Text: "/cost"}); err != nil {
			t.Fatal(err)
		}
		if want := []string{model.StatusRunning, model.StatusIdle}; !slices.Equal(s.status, want) || c.busy {
			t.Errorf("status %v (busy: %v), want %v", s.status, c.busy, want)
		}
	})
	// asking has a turn of the agent's wait for an answer to r1.
	asking := func(t *testing.T, reaction ...string) (*Claude, *recSink) {
		c, s := newQuickClaude(t, func(line string) []string {
			if strings.Contains(line, `"control_response"`) {
				return reaction
			}
			return nil
		})
		if err := c.Send(Input{Text: "build it"}); err != nil {
			t.Fatal(err)
		}
		c.onLine([]byte(claudeStarts))
		c.onLine([]byte(claudeAsks("r1")))
		if st := s.lastStatus(); st != model.StatusWaiting {
			t.Fatalf("status %q with a request open (all: %v)", st, s.status)
		}
		return c, s
	}
	t.Run("an interrupt while it asks", func(t *testing.T) {
		c, s := asking(t, claudeStopped)
		if err := c.Interrupt(); err != nil {
			t.Fatal(err)
		}
		if st := s.lastStatus(); st != model.StatusIdle {
			t.Errorf("status %q after the turn was stopped (all: %v)", st, s.status)
		}
	})
	t.Run("an answer, and it asks again", func(t *testing.T) {
		c, s := asking(t, claudeAsks("r2"))
		if err := c.Reply("ask-r1", Reply{Option: "allow"}); err != nil {
			t.Fatal(err)
		}
		if st := s.lastStatus(); st != model.StatusWaiting {
			t.Errorf("status %q with the second request open (all: %v)", st, s.status)
		}
		if it := s.find(func(it *model.Item) bool { return it.ID == "ask-r1" }); it.Ask.State != "answered" {
			t.Errorf("the first request: %+v", it.Ask)
		}
	})
	t.Run("an answer after the turn, and it starts another", func(t *testing.T) {
		c, s := asking(t, claudeStarts)
		c.onLine([]byte(claudeTurnOver)) // (a sub-agent asks)
		if err := c.Reply("ask-r1", Reply{Option: "allow"}); err != nil {
			t.Fatal(err)
		}
		if st := s.lastStatus(); st != model.StatusRunning {
			t.Errorf("status %q in the new turn (all: %v)", st, s.status)
		}
	})
}
