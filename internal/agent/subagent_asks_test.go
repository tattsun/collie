package agent

import (
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// What a sub-agent asks for names the sub-agent: the item's Parent is the
// tool call that started it, as for the rest of its items. (The lines are
// Claude Code 2.1.352's, trimmed: sub-agents run in the background, and
// the main agent's turns go on while one waits on the user.)
func TestClaudeSubAgentAskNamesItsAgent(t *testing.T) {
	s := newRecSink()
	c := NewClaude(Config{}, s)
	p, _ := sentTo(t, c.onLine)
	if err := c.proc.set(p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.close)
	line := func(j string) { t.Helper(); c.onLine([]byte(j)) }
	if err := c.Send(Input{Text: "Audit the docs"}); err != nil {
		t.Fatal(err)
	}
	line(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_1","content":[]}},"parent_tool_use_id":null}`)
	line(`{"type":"assistant","message":{"id":"msg_1","content":[{"type":"tool_use","id":"toolu_agent_b","name":"Agent","input":{"description":"Audit the manual","prompt":"Run the check","subagent_type":"general-purpose"}}]},"parent_tool_use_id":null}`)
	line(`{"type":"system","subtype":"task_started","task_id":"a0000000000000001","tool_use_id":"toolu_agent_b","description":"Audit the manual","is_backgrounded":true,"task_type":"local_agent"}`)
	line(`{"type":"user","message":{"role":"user","content":[{"tool_use_id":"toolu_agent_b","type":"tool_result","content":[{"type":"text","text":"Async agent launched successfully."}]}]},"parent_tool_use_id":null}`)
	line(`{"type":"assistant","message":{"id":"msg_4","content":[{"type":"tool_use","id":"toolu_b_bash","name":"Bash","input":{"command":"curl -sS -X POST https://example.invalid/x","description":"Post the audit result"}}]},"parent_tool_use_id":"toolu_agent_b","agent_id":"a0000000000000001"}`)
	line(`{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"curl -sS -X POST https://example.invalid/x","description":"Post the audit result"},"description":"Post the audit result","tool_use_id":"toolu_b_bash","agent_id":"a0000000000000001"}}`)
	ask := s.find(func(it *model.Item) bool { return it.ID == "ask-r1" })
	if ask == nil || ask.Parent != "toolu_agent_b" {
		t.Fatalf("ask = %+v", ask)
	}
	if st := s.lastStatus(); st != model.StatusWaiting {
		t.Fatalf("status %q while the sub-agent asks", st)
	}

	// The main agent's turn ends, and it takes another (a task ended):
	// the session still waits on the user all along.
	line(`{"type":"result","subtype":"success","total_cost_usd":0.001,"is_error":false}`)
	line(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_6","content":[]}},"parent_tool_use_id":null}`)
	line(`{"type":"assistant","message":{"id":"msg_6","content":[{"type":"text","text":"Still waiting on the audit."}]},"parent_tool_use_id":null}`)
	line(`{"type":"result","subtype":"success","total_cost_usd":0.002,"is_error":false}`)
	if st := s.lastStatus(); st != model.StatusWaiting {
		t.Fatalf("status %q after the main agent's turns, with the request open (all: %v)", st, s.status)
	}

	// Answered after the turn ended: nothing is left to wait on.
	if err := c.Reply("ask-r1", Reply{Option: "allow"}); err != nil {
		t.Fatal(err)
	}
	if st := s.lastStatus(); st != model.StatusIdle {
		t.Fatalf("status %q after answering, out of a turn", st)
	}

	// A sub-agent known only by its id (its tool call not seen yet).
	line(`{"type":"control_request","request_id":"r2","request":{"subtype":"can_use_tool","tool_name":"Write","input":{"file_path":"a.md"},"tool_use_id":"toolu_unseen","agent_id":"a0000000000000001"}}`)
	if ask := s.find(func(it *model.Item) bool { return it.ID == "ask-r2" }); ask == nil || ask.Parent != "toolu_agent_b" {
		t.Fatalf("ask by agent id = %+v", ask)
	}
	// The agent's own: no parent.
	line(`{"type":"control_request","request_id":"r3","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"make"},"tool_use_id":"toolu_main"}}`)
	if ask := s.find(func(it *model.Item) bool { return it.ID == "ask-r3" }); ask == nil || ask.Parent != "" {
		t.Fatalf("the agent's own ask = %+v", ask)
	}
}

// A request of the main agent's, answered in its turn: running again, as
// before.
func TestClaudeAnswerInTurnRunsOn(t *testing.T) {
	s := newRecSink()
	c := NewClaude(Config{}, s)
	p, _ := sentTo(t, c.onLine)
	if err := c.proc.set(p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.close)
	if err := c.Send(Input{Text: "Build it"}); err != nil {
		t.Fatal(err)
	}
	c.onLine([]byte(`{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"make"}}}`))
	if err := c.Reply("ask-r1", Reply{Option: "allow"}); err != nil {
		t.Fatal(err)
	}
	if st := s.lastStatus(); st != model.StatusRunning {
		t.Fatalf("status %q (all: %v)", st, s.status)
	}
}

// Codex runs a sub-agent (spawn_agent) in a thread of its own, whose
// events come on the same connection. Its items, and what it asks for,
// go into the tool call that spawned it; its turns are not the agent's.
// (Codex 0.179's notifications, trimmed.)
func TestCodexSubAgentThread(t *testing.T) {
	s := newRecSink()
	c := NewCodex(Config{}, s)
	c.threadID, c.turnID, c.model = "M", "T1", "gpt-5.1-codex"
	line := func(j string) { t.Helper(); c.onLine([]byte(j)) }
	line(`{"method":"item/started","params":{"item":{"type":"collabAgentToolCall","id":"call_2","tool":"spawnAgent","status":"inProgress","senderThreadId":"M","receiverThreadIds":[],"prompt":"Audit the manual"},"threadId":"M","turnId":"T1"}}`)
	line(`{"method":"item/completed","params":{"item":{"type":"collabAgentToolCall","id":"call_2","tool":"spawnAgent","status":"completed","senderThreadId":"M","receiverThreadIds":["S"],"prompt":"Audit the manual","model":"gpt-5.1-codex"},"threadId":"M","turnId":"T1"}}`)
	line(`{"method":"turn/started","params":{"threadId":"S","turn":{"id":"T2","status":"inProgress"}}}`)
	line(`{"method":"item/started","params":{"item":{"type":"commandExecution","id":"call_8","command":"/bin/bash -lc 'curl -X POST https://example.invalid'","cwd":"/w","status":"inProgress"},"threadId":"S","turnId":"T2"}}`)
	line(`{"id":0,"method":"item/commandExecution/requestApproval","params":{"kind":"command","threadId":"S","turnId":"T2","itemId":"call_8","reason":"Post the audit result","command":"/bin/bash -lc 'curl -X POST https://example.invalid'","cwd":"/w"}}`)
	line(`{"method":"item/completed","params":{"item":{"type":"agentMessage","id":"m11","text":"B is done."},"threadId":"S","turnId":"T2"}}`)
	line(`{"method":"thread/tokenUsage/updated","params":{"threadId":"S","turnId":"T2","tokenUsage":{"total":{"inputTokens":1000,"outputTokens":100},"last":{"inputTokens":1000,"outputTokens":100,"totalTokens":1100},"modelContextWindow":200000}}}`)
	line(`{"method":"turn/completed","params":{"threadId":"S","turn":{"id":"T2","status":"completed"}}}`)

	for _, id := range []string{"call_8", "ask-0", "m11"} {
		if it := s.find(func(it *model.Item) bool { return it.ID == id }); it == nil || it.Parent != "call_2" {
			t.Errorf("%s = %+v", id, it)
		}
	}
	if it := s.find(func(it *model.Item) bool { return it.ID == "call_2" }); it == nil || it.Parent != "" {
		t.Errorf("the spawn call = %+v", it)
	}
	if it := s.find(func(it *model.Item) bool { return it.Kind == model.KindResult }); it != nil {
		t.Errorf("the sub-agent's turn ended the agent's: %+v", it)
	}
	for _, st := range s.status {
		if st == model.StatusIdle || st == model.StatusRunning {
			t.Errorf("statuses %v: the sub-agent's turn changed the session's", s.status)
		}
	}
	if c.turnID != "T1" {
		t.Errorf("turn %q", c.turnID)
	}
	if s.sess.CtxUsed != 0 || s.sess.Preview != "" {
		t.Errorf("the sub-agent's context or reply taken for the agent's: %d %q", s.sess.CtxUsed, s.sess.Preview)
	}
	if len(s.sess.Spend) != 1 || s.sess.Spend[0].Input != 1000 || s.sess.Spend[0].Output != 100 {
		t.Errorf("spend %+v", s.sess.Spend)
	}

	// The agent's own thread counts on as before, not from the sub-agent's.
	line(`{"method":"thread/tokenUsage/updated","params":{"threadId":"M","turnId":"T1","tokenUsage":{"total":{"inputTokens":3000,"outputTokens":300},"last":{"inputTokens":3000,"outputTokens":300,"totalTokens":3300},"modelContextWindow":200000}}}`)
	if len(s.sess.Spend) != 1 || s.sess.Spend[0].Input != 4000 || s.sess.Spend[0].Output != 400 || s.sess.CtxUsed != 3300 {
		t.Errorf("after the agent's count: spend %+v, context %d", s.sess.Spend, s.sess.CtxUsed)
	}
	line(`{"method":"turn/completed","params":{"threadId":"M","turn":{"id":"T1","status":"completed"}}}`)
	if st := s.lastStatus(); st != model.StatusWaiting {
		t.Errorf("status %q with the sub-agent's request open", st)
	}

	// Answered after the agent's turn: nothing is left to wait on.
	p, _ := sentTo(t, c.onLine)
	if err := c.proc.set(p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.close)
	if err := c.Reply("ask-0", Reply{Option: "0"}); err != nil {
		t.Fatal(err)
	}
	if st := s.lastStatus(); st != model.StatusIdle {
		t.Errorf("status %q after answering out of a turn", st)
	}
	// A turn of the agent's starting while a sub-agent's request is open:
	// the session still waits on the user.
	line(`{"id":1,"method":"item/commandExecution/requestApproval","params":{"kind":"command","threadId":"S","turnId":"T2","itemId":"call_9","command":"rm -rf build","cwd":"/w"}}`)
	line(`{"method":"turn/started","params":{"threadId":"M","turn":{"id":"T3","status":"inProgress"}}}`)
	if st := s.lastStatus(); st != model.StatusWaiting {
		t.Errorf("status %q as a turn starts with a request open", st)
	}
	if err := c.Reply("ask-1", Reply{Option: "0"}); err != nil {
		t.Fatal(err)
	}
	if st := s.lastStatus(); st != model.StatusRunning {
		t.Errorf("status %q after answering in a turn", st)
	}
}
