package agent

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// The test binary is also a scripted ACP agent (TestMain), started by the
// driver as its agent process.
const fakeACPEnv = "COLLIE_FAKE_ACP"

func TestMain(m *testing.M) {
	if os.Getenv(fakeACPEnv) != "" {
		fakeACPAgent(os.Getenv(fakeACPEnv))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeACPAgent answers like an ACP agent, and logs what it was sent to
// the file named log.
func fakeACPAgent(log string) {
	lf, _ := os.Create(log)
	defer lf.Close()
	out := json.NewEncoder(os.Stdout)
	var mu sync.Mutex
	send := func(v any) {
		mu.Lock()
		defer mu.Unlock()
		_ = out.Encode(v)
	}
	update := func(u map[string]any) {
		send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "s1", "update": u}})
	}
	options := func(model, mode string) []any {
		return []any{
			map[string]any{"id": "model", "name": "Model", "category": "model", "type": "select", "currentValue": model,
				"options": []any{map[string]any{"value": "prov/small", "name": "Small"}, map[string]any{"value": "prov/big", "name": "Big"}}},
			map[string]any{"id": "mode", "name": "Mode", "category": "mode", "type": "select", "currentValue": mode,
				"options": []any{map[string]any{"value": "build", "name": "Build"}, map[string]any{"value": "plan", "name": "Plan"}}},
		}
	}
	answers := make(chan map[string]any, 4)
	var nextID int
	ask := func(method string, params any) map[string]any {
		nextID++
		send(map[string]any{"jsonrpc": "2.0", "id": 1000 + nextID, "method": method, "params": params})
		select {
		case a := <-answers:
			return a
		case <-time.After(10 * time.Second):
			return nil
		}
	}
	cancel := make(chan struct{}, 1)
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(nil, 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		fmt.Fprintf(lf, "%s\n", line)
		_ = lf.Sync()
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
			Result map[string]any  `json:"result"`
		}
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		reply := func(r any) { send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": r}) }
		switch m.Method {
		case "":
			answers <- m.Result
		case "initialize":
			reply(map[string]any{"protocolVersion": 1,
				"agentCapabilities": map[string]any{"loadSession": true, "promptCapabilities": map[string]any{"image": true},
					"sessionCapabilities": map[string]any{"resume": map[string]any{}}},
				"authMethods": []any{map[string]any{"id": "gemini-api-key", "name": "Gemini API key"}, map[string]any{"id": "refuse-me", "name": "No"}},
				"_meta":       map[string]any{"steering": map[string]any{"supported": true}}})
		case "authenticate":
			if m.Params["methodId"] == "refuse-me" {
				send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32000, "message": "Authentication required"}})
				continue
			}
			reply(map[string]any{})
		case "session/new":
			reply(map[string]any{"sessionId": "s1", "configOptions": options("prov/small", "build")})
		case "session/resume":
			if m.Params["sessionId"] != "s1" {
				send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32602, "message": "session not found"}})
				continue
			}
			reply(map[string]any{"configOptions": options("prov/small", "build")})
		case "session/set_config_option":
			mdl, mode := "prov/small", "build"
			if m.Params["configId"] == "model" {
				mdl = fmt.Sprint(m.Params["value"])
			} else {
				mode = fmt.Sprint(m.Params["value"])
			}
			reply(map[string]any{"configOptions": options(mdl, mode)})
		case "_session/steering":
			reply(map[string]any{"outcome": "injected"})
		case "session/cancel":
			cancel <- struct{}{}
		case "session/prompt":
			id := m.ID
			text := ""
			if blocks, ok := m.Params["prompt"].([]any); ok {
				for _, b := range blocks {
					if bm, ok := b.(map[string]any); ok && bm["annotations"] == nil {
						text += fmt.Sprint(bm["text"])
					}
				}
			}
			go func() {
				end := func(reason string) {
					send(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"stopReason": reason}})
				}
				switch {
				case strings.Contains(text, "hang"):
					<-cancel
					end("cancelled")
					return
				case strings.Contains(text, "fail"):
					send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32000, "message": "Authentication required"}})
					return
				case strings.Contains(text, "quota"):
					send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32603,
						"message": "You have exhausted your capacity on this model. Your quota will reset after 1h2m3s."}})
					return
				case strings.Contains(text, "usage"):
					update(map[string]any{"sessionUpdate": "usage_update", "used": 900, "size": 200000, "cost": map[string]any{"amount": 0.4, "currency": "USD"}})
					end("end_turn")
					return
				case strings.Contains(text, "pick"):
					// Antigravity's question: numbered choices with names,
					// and a free text field beside them.
					update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "aq1", "name": "ask_question", "title": "Run ask_question", "kind": "other", "status": "in_progress",
						"rawInput": map[string]any{"questions": []any{map[string]any{"question": "Which color?", "options": []any{"Red", "Green"}}}}})
					q := ask("elicitation/create", map[string]any{"mode": "form", "sessionId": "s1", "message": "The agent has a question.",
						"requestedSchema": map[string]any{"type": "object", "properties": map[string]any{
							"q1":       map[string]any{"type": "string", "title": "Which color?", "oneOf": []any{map[string]any{"const": "1", "title": "Red"}, map[string]any{"const": "2", "title": "Green"}}},
							"q1_other": map[string]any{"type": "string", "title": "Other", "description": "Optional free-form answer to: Which color?"},
						}}})
					fmt.Fprintf(lf, "PICKED %s\n", mustJSON(q))
					end("end_turn")
					return
				case strings.Contains(text, "gate"):
					// As OpenCode does: a denial ends the turn.
					a := ask("session/request_permission", map[string]any{"sessionId": "s1",
						"toolCall": map[string]any{"toolCallId": "g1", "title": "rm -rf build", "kind": "execute", "rawInput": map[string]any{"command": "rm -rf build"}},
						"options": []any{
							map[string]any{"optionId": "once", "kind": "allow_once", "name": "Allow once"},
							map[string]any{"optionId": "reject", "kind": "reject_once", "name": "Reject"},
						}})
					if fmt.Sprint(a["outcome"]) == "map[optionId:reject outcome:selected]" {
						end("cancelled")
						return
					}
					end("end_turn")
					return
				case strings.Contains(text, "again"):
					update(map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": "m2", "content": map[string]any{"type": "text", "text": "Done"}})
					end("end_turn")
					return
				}
				update(map[string]any{"sessionUpdate": "agent_thought_chunk", "messageId": "m1:r", "content": map[string]any{"type": "text", "text": "thinking"}})
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": "m1", "content": map[string]any{"type": "text", "text": "Hello "}})
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": "m1", "content": map[string]any{"type": "text", "text": "world"}})
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "name": "shell", "title": "shell", "kind": "execute", "status": "pending", "rawInput": map[string]any{"cwd": "/w"}})
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "in_progress", "title": "ls -la", "kind": "execute", "rawInput": map[string]any{"command": "ls -la", "cwd": "/w"}})
				a := ask("session/request_permission", map[string]any{"sessionId": "s1",
					"toolCall": map[string]any{"toolCallId": "t1", "title": "ls -la", "kind": "execute", "rawInput": map[string]any{"command": "ls -la"}},
					"options": []any{
						map[string]any{"optionId": "once", "kind": "allow_once", "name": "Allow once"},
						map[string]any{"optionId": "reject", "kind": "reject_once", "name": "Reject"},
					}})
				fmt.Fprintf(lf, "PERMISSION %s\n", mustJSON(a))
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed",
					"content":   []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "a.txt\nb.txt"}}},
					"rawOutput": map[string]any{"metadata": map[string]any{"exit": 0}}})
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t2", "name": "edit", "title": "edit", "kind": "edit", "status": "pending",
					"rawInput": map[string]any{"filePath": "/w/a.txt", "oldString": "one", "newString": "uno"}})
				update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t2", "status": "completed",
					"content": []any{map[string]any{"type": "diff", "path": "/w/a.txt", "oldText": "one\ntwo\n", "newText": "uno\ntwo\n"}}})
				q := ask("elicitation/create", map[string]any{"mode": "form", "sessionId": "s1", "message": "Questions",
					"requestedSchema": map[string]any{"type": "object", "required": []any{}, "properties": map[string]any{
						"q0":        map[string]any{"type": "string", "title": "Color", "description": "Which color?", "oneOf": []any{map[string]any{"const": "Red", "title": "Red"}, map[string]any{"const": "Blue", "title": "Blue"}}},
						"q0_custom": map[string]any{"type": "string", "title": "Color (other)", "description": "Type your own answer"},
					}}})
				fmt.Fprintf(lf, "ELICIT %s\n", mustJSON(q))
				update(map[string]any{"sessionUpdate": "usage_update", "used": 1200, "size": 200000, "cost": map[string]any{"amount": 0.25, "currency": "USD"}})
				update(map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": []any{map[string]any{"name": "compact", "description": "Compact the session"}}})
				end("end_turn")
			}()
		}
	}
}

// recSink keeps the timeline the way the session runtime does.
type recSink struct {
	mu     sync.Mutex
	items  []*model.Item
	idx    map[string]int
	sess   model.Session
	caps   []model.Caps
	status []string
	exited chan error
}

func newRecSink() *recSink { return &recSink{idx: map[string]int{}, exited: make(chan error, 1)} }

func (s *recSink) Put(it *model.Item) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := it.Clone()
	if i, ok := s.idx[c.ID]; ok {
		s.items[i] = c
		return
	}
	s.idx[c.ID] = len(s.items)
	s.items = append(s.items, c)
}

func (s *recSink) Update(id string, fn func(*model.Item)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.idx[id]
	if !ok {
		return false
	}
	fn(s.items[i])
	return true
}

func (s *recSink) Append(id, field, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i, ok := s.idx[id]; ok {
		if field == "output" {
			s.items[i].Tool.Output += text
		} else {
			s.items[i].Text += text
		}
	}
}

func (s *recSink) Status(st string) {
	s.mu.Lock()
	s.status = append(s.status, st)
	s.mu.Unlock()
}

func (s *recSink) Meta(fn func(*model.Session)) {
	s.mu.Lock()
	fn(&s.sess)
	s.mu.Unlock()
}

func (s *recSink) Caps(c model.Caps) {
	s.mu.Lock()
	s.caps = append(s.caps, c)
	s.mu.Unlock()
}

func (s *recSink) Usage(model.Usage) {}
func (s *recSink) Exited(err error) {
	select {
	case s.exited <- err:
	default:
	}
}
func (s *recSink) Blob([]byte) string { return "" }

func (s *recSink) lastStatus() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.status) == 0 {
		return ""
	}
	return s.status[len(s.status)-1]
}

// find returns a copy of the first item that matches.
func (s *recSink) find(ok func(*model.Item) bool) *model.Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range s.items {
		if ok(it) {
			return it.Clone()
		}
	}
	return nil
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func startFakeACP(t *testing.T, cfg Config) (*ACP, *recSink, string) {
	t.Helper()
	return startFakeACPWith(t, cfg, newRecSink())
}

func startFakeACPWith(t *testing.T, cfg Config, s *recSink) (*ACP, *recSink, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := t.TempDir() + "/sent"
	t.Setenv(fakeACPEnv, log)
	cfg.Bin = exe
	if cfg.Cwd == "" {
		cfg.Cwd = t.TempDir()
	}
	c := NewACP("opencode", cfg, s)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c, s, log
}

func sentLines(t *testing.T, log string) string {
	t.Helper()
	b, _ := os.ReadFile(log)
	return string(b)
}

func TestACPTurn(t *testing.T) {
	c, s, log := startFakeACP(t, Config{Model: "prov/big", Mode: "default", Instructions: "Answer in Japanese",
		MCP: &MCPServer{Name: "collie", Command: "/opt/collie/collie", Args: []string{"mcp-bridge", "/run/sock", "sid"}}})

	sent := sentLines(t, log)
	for _, want := range []string{`"method":"initialize"`, `"elicitation":{"form":{}}`,
		`"mcpServers":[{"args":["mcp-bridge","/run/sock","sid"],"command":"/opt/collie/collie","env":[],"name":"collie"}]`,
		`"method":"session/set_config_option","params":{"configId":"model","sessionId":"s1","value":"prov/big"}`} {
		if !strings.Contains(sent, want) {
			t.Errorf("the agent was not sent %s:\n%s", want, sent)
		}
	}
	if strings.Contains(sent, `"configId":"mode"`) {
		t.Errorf("the agent's mode was changed though it is in its default one:\n%s", sent)
	}
	s.mu.Lock()
	if s.sess.AgentRef != "s1" || !s.sess.Started || s.sess.Model != "prov/big" {
		t.Errorf("session = %+v", s.sess)
	}
	if len(s.caps) == 0 || len(s.caps[0].Models) != 2 {
		t.Errorf("caps = %+v", s.caps)
	}
	s.mu.Unlock()

	if err := c.Send(Input{Text: "list the files"}); err != nil {
		t.Fatal(err)
	}
	var ask *model.Item
	waitFor(t, "the permission request", func() bool {
		ask = s.find(func(it *model.Item) bool { return it.Kind == model.KindApproval })
		return ask != nil
	})
	if ask.Ask.Tool != "Bash" || !strings.Contains(string(ask.Ask.Input), `"command":"ls -la"`) || len(ask.Ask.Options) != 2 ||
		ask.Ask.Options[0].Style != "primary" || ask.Ask.Options[1].Style != "danger" {
		t.Errorf("approval = %+v (input %s)", ask.Ask, ask.Ask.Input)
	}
	if s.lastStatus() != model.StatusWaiting {
		t.Errorf("status = %q while it waits", s.lastStatus())
	}
	if err := c.Reply(ask.ID, Reply{Option: "once"}); err != nil {
		t.Fatal(err)
	}
	var q *model.Item
	waitFor(t, "the question", func() bool {
		q = s.find(func(it *model.Item) bool { return it.Kind == model.KindQuestion })
		return q != nil
	})
	if len(q.Ask.Questions) != 1 || q.Ask.Questions[0].Question != "Which color?" || q.Ask.Questions[0].Header != "Color" ||
		len(q.Ask.Questions[0].Options) != 2 || !q.Ask.Questions[0].Other {
		t.Fatalf("question = %+v", q.Ask.Questions)
	}
	if err := c.Reply(q.ID, Reply{Answers: map[string][]string{"0": {"Green, please"}}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the end of the turn", func() bool { return s.find(func(it *model.Item) bool { return it.Kind == model.KindResult }) != nil })
	waitFor(t, "idle", func() bool { return s.lastStatus() == model.StatusIdle })

	sent = sentLines(t, log)
	for _, want := range []string{`PERMISSION {"outcome":{"optionId":"once","outcome":"selected"}}`,
		`ELICIT {"action":"accept","content":{"q0_custom":"Green, please"}}`,
		`"annotations":{"audience":["assistant"]},"text":"Instructions for this session, from the user's settings in Collie:\n\nAnswer in Japanese"`} {
		if !strings.Contains(sent, want) {
			t.Errorf("the agent did not get %s:\n%s", want, sent)
		}
	}
	// A turn that ended as it should reads as done, not as an error.
	if r := s.find(func(it *model.Item) bool { return it.Kind == model.KindResult }); r.Result.Status != "completed" || r.Result.IsError {
		t.Errorf("result = %+v", r.Result)
	}
	text := s.find(func(it *model.Item) bool { return it.Kind == model.KindText })
	if text == nil || text.Text != "Hello world" || !text.Done {
		t.Errorf("text = %+v", text)
	}
	if th := s.find(func(it *model.Item) bool { return it.Kind == model.KindThinking }); th == nil || th.Text != "thinking" || !th.Done {
		t.Errorf("thinking = %+v", th)
	}
	bash := s.find(func(it *model.Item) bool { return it.ID == "tool-t1" })
	if bash == nil || bash.Tool.Name != "Bash" || bash.Tool.Status != "ok" || bash.Tool.Output != "a.txt\nb.txt" || !bash.Done {
		t.Errorf("bash = %+v", bash)
	}
	edit := s.find(func(it *model.Item) bool { return it.ID == "tool-t2" })
	if edit == nil || edit.Tool.Name != "Patch" || !strings.Contains(edit.Tool.Diff, "-one\n+uno\n two\n") ||
		!strings.Contains(string(edit.Tool.Input), `"files":["/w/a.txt"]`) {
		t.Errorf("edit = %+v", edit.Tool)
	}
	s.mu.Lock()
	if s.sess.CtxUsed != 1200 || s.sess.CtxMax != 200000 || s.sess.CostUSD != 0.25 || s.sess.Preview != "Hello world" {
		t.Errorf("session = %+v", s.sess)
	}
	last := s.caps[len(s.caps)-1]
	s.mu.Unlock()
	if len(last.Commands) != 1 || last.Commands[0].Name != "compact" {
		t.Errorf("commands = %+v", last.Commands)
	}

	// The second turn's prompt has no instructions; plan mode is the
	// agent's own.
	if err := c.SetMode("plan"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "plan mode", func() bool {
		return strings.Contains(sentLines(t, log), `"configId":"mode","sessionId":"s1","value":"plan"`)
	})
	if err := c.Send(Input{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second turn", func() bool {
		return strings.Count(sentLines(t, log), `"method":"session/prompt"`) == 2 && s.lastStatus() == model.StatusIdle
	})
	if n := strings.Count(sentLines(t, log), "Instructions for this session"); n != 1 {
		t.Errorf("the instructions went %d times", n)
	}
}

// A message while the agent is at work goes into its turn (steering); the
// stop button cancels the turn.
func TestACPSteerAndCancel(t *testing.T) {
	c, s, log := startFakeACP(t, Config{})
	if err := c.Send(Input{Text: "hang"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the prompt", func() bool { return strings.Contains(sentLines(t, log), `"method":"session/prompt"`) })
	if err := c.Send(Input{Text: "also this"}); err != nil {
		t.Fatal(err)
	}
	if got := sentLines(t, log); !strings.Contains(got, `"method":"_session/steering"`) || !strings.Contains(got, "also this") {
		t.Fatalf("not steered:\n%s", got)
	}
	if err := c.Interrupt(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the cancelled turn", func() bool {
		r := s.find(func(it *model.Item) bool { return it.Kind == model.KindResult })
		return r != nil && r.Result.Status == "interrupted" && !r.Result.IsError
	})
	waitFor(t, "idle", func() bool { return s.lastStatus() == model.StatusIdle })
}

// An agent that wants a sign-in says what to do about it.
func TestACPSignIn(t *testing.T) {
	c, s, _ := startFakeACP(t, Config{})
	if err := c.Send(Input{Text: "fail"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the end of the turn", func() bool { return s.find(func(it *model.Item) bool { return it.Kind == model.KindResult }) != nil })
	e := s.find(func(it *model.Item) bool { return it.Kind == model.KindError })
	if e == nil || !strings.Contains(e.Text, "opencode auth login") || e.Code != "signin" {
		t.Errorf("error = %+v", e)
	}
	r := s.find(func(it *model.Item) bool { return it.Kind == model.KindResult })
	if !r.Result.IsError || r.Result.Status != "failed" {
		t.Errorf("result = %+v", r)
	}
}

// A turn that fails on the account's quota for the model is the usage
// limit's, with when it resets where the agent says.
func TestACPQuota(t *testing.T) {
	c, s, _ := startFakeACP(t, Config{})
	before := time.Now()
	if err := c.Send(Input{Text: "quota"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the end of the turn", func() bool { return s.find(func(it *model.Item) bool { return it.Kind == model.KindResult }) != nil })
	r := s.find(func(it *model.Item) bool { return it.Kind == model.KindResult }).Result
	want := before.Add(time.Hour + 2*time.Minute + 3*time.Second)
	if !r.IsError || !r.Limit || r.ResetsAt < want.UnixMilli() || r.ResetsAt > want.Add(10*time.Second).UnixMilli() {
		t.Errorf("result = %+v", r)
	}
	if e := s.find(func(it *model.Item) bool { return it.Kind == model.KindError }); e == nil || !strings.Contains(e.Text, "exhausted your capacity") {
		t.Errorf("error = %+v", e)
	}
}

func TestACPUsageLimit(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	for msg, want := range map[string]string{
		"You have exhausted your quota on this model.":                                             "true 0",
		"You have exhausted your capacity on this model. Your quota will reset after 2h30m.":       "true 1800009000000",
		"You have exhausted your capacity on this model. Your quota will reset after 45s.":         "true 1800000045000",
		"5-hour usage limit reached":                                                               "true 0",
		"Claude AI usage limit reached|1800000600":                                                 "true 1800000600000",
		"Authentication required":                                                                  "false 0",
		"Rate limit reached for model in organization org-x on tokens per min":                     "false 0",
		"You have exhausted your quota on this model. Your quota will reset after soon":            "true 0",
		"You have exhausted your capacity on this model. Your quota will reset after 999999h0m0s.": "true 0",
	} {
		limit, at := acpUsageLimit(&acpCallError{msg: msg}, now)
		if got := fmt.Sprintf("%v %d", limit, at); got != want {
			t.Errorf("%q: %s, want %s", msg, got, want)
		}
	}
	if limit, _ := acpUsageLimit(errors.New("You have exhausted your quota on this model."), now); limit {
		t.Error("not the agent's error, but read as its quota")
	}
}

// Collie asks for the sign-in method it was told to, when the agent offers
// it; a refusal says how to sign in.
func TestACPAuthenticate(t *testing.T) {
	_, _, log := startFakeACP(t, Config{AuthMethod: "gemini-api-key"})
	got := sentLines(t, log)
	if !strings.Contains(got, `"method":"authenticate","params":{"methodId":"gemini-api-key"}`) {
		t.Errorf("no authenticate:\n%s", got)
	}
	if strings.Index(got, `"authenticate"`) > strings.Index(got, `"session/new"`) {
		t.Errorf("authenticated after the session started:\n%s", got)
	}
	_, _, log = startFakeACP(t, Config{AuthMethod: "not-offered"})
	if got := sentLines(t, log); strings.Contains(got, `"authenticate"`) {
		t.Errorf("asked for a method it doesn't offer:\n%s", got)
	}

	exe, _ := os.Executable()
	t.Setenv(fakeACPEnv, t.TempDir()+"/sent")
	c := NewACP("antigravity", Config{Bin: exe, Cwd: t.TempDir(), AuthMethod: "refuse-me", SignIn: "Sign in under Account."}, newRecSink())
	defer c.Close()
	err := c.Start()
	var se *SignInError
	if !errors.As(err, &se) || se.Text != "Sign in under Account." || se.Agent != "antigravity" {
		t.Fatalf("start = %v", err)
	}
}

// Resuming takes up the agent's session; one it lost starts afresh.
func TestACPResume(t *testing.T) {
	_, s, log := startFakeACP(t, Config{Ref: "s1", Resume: true})
	if got := sentLines(t, log); !strings.Contains(got, `"method":"session/resume"`) || strings.Contains(got, `"method":"session/new"`) {
		t.Errorf("not resumed:\n%s", got)
	}
	if s.sess.AgentRef != "s1" {
		t.Errorf("ref = %q", s.sess.AgentRef)
	}
	_, s, log = startFakeACP(t, Config{Ref: "gone", Resume: true})
	if got := sentLines(t, log); !strings.Contains(got, `"method":"session/new"`) {
		t.Errorf("no new session:\n%s", got)
	}
	if n := s.find(func(it *model.Item) bool { return it.Kind == model.KindNotice }); n == nil || !strings.Contains(n.Text, "Could not resume") {
		t.Errorf("notice = %+v", n)
	}
}

// Collie answers yes for the user in "bypass all permissions".
func TestACPBypass(t *testing.T) {
	c, s, log := startFakeACP(t, Config{Mode: "bypassPermissions"})
	if err := c.Send(Input{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	var q *model.Item
	waitFor(t, "the question", func() bool {
		q = s.find(func(it *model.Item) bool { return it.Kind == model.KindQuestion })
		return q != nil
	})
	if a := s.find(func(it *model.Item) bool { return it.Kind == model.KindApproval }); a != nil {
		t.Errorf("asked the user: %+v", a.Ask)
	}
	if !strings.Contains(sentLines(t, log), `PERMISSION {"outcome":{"optionId":"once","outcome":"selected"}}`) {
		t.Errorf("not allowed:\n%s", sentLines(t, log))
	}
	// Choosing an option of the question.
	if err := c.Reply(q.ID, Reply{Answers: map[string][]string{"0": {"Blue"}}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the answer", func() bool {
		return strings.Contains(sentLines(t, log), `ELICIT {"action":"accept","content":{"q0":"Blue"}}`)
	})
}

func TestUnifiedDiff(t *testing.T) {
	from := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\n"
	to := "a\nB\nc\nd\ne\nf\ng\nh\ni\nj\nk\nl\n"
	got := unifiedDiff("x.txt", from, to, false)
	want := "diff --git a/x.txt b/x.txt\n--- a/x.txt\n+++ b/x.txt\n" +
		"@@ -1,5 +1,5 @@\n a\n-b\n+B\n c\n d\n e\n" +
		"@@ -9,3 +9,4 @@\n i\n j\n k\n+l\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	got = unifiedDiff("new.txt", "", "x\ny\n", true)
	if !strings.Contains(got, "--- /dev/null\n+++ b/new.txt\n@@ -0,0 +1,2 @@\n+x\n+y\n") {
		t.Errorf("new file:\n%s", got)
	}
	if got := unifiedDiff("gone.txt", "x\n", "", false); !strings.Contains(got, "@@ -1 +0,0 @@\n-x\n") {
		t.Errorf("emptied file:\n%s", got)
	}
}

// A resumed session's cost, as the agent totals it, isn't counted again.
func TestACPResumedCost(t *testing.T) {
	s := newRecSink()
	s.sess.CostUSD = 0.25 // what the session cost before
	c, s, _ := startFakeACPWith(t, Config{Ref: "s1", Resume: true}, s)
	if err := c.Send(Input{Text: "usage"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the end of the turn", func() bool { return s.find(func(it *model.Item) bool { return it.Kind == model.KindResult }) != nil })
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess.CostUSD != 0.4 || s.sess.CtxUsed != 900 {
		t.Errorf("cost %v, context %d; want 0.4, 900", s.sess.CostUSD, s.sess.CtxUsed)
	}
}

// A diff names a file in the session's folder from there.
func TestRelPath(t *testing.T) {
	for _, c := range [][3]string{
		{"/w", "/w/a/b.txt", "a/b.txt"},
		{"/w", "/w", "/w"},
		{"/w", "/x/b.txt", "/x/b.txt"},
		{"/w", "/w2/b.txt", "/w2/b.txt"},
		{"/w", "rel.txt", "rel.txt"},
		{"", "/w/a.txt", "/w/a.txt"},
	} {
		if got := relPath(c[0], c[1]); got != c[2] {
			t.Errorf("relPath(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// A message sent while the agent waits for an approval denies it and is
// the agent's next prompt, not added to the turn the denial may end.
func TestACPMessageDeniesThenPrompts(t *testing.T) {
	c, s, log := startFakeACP(t, Config{})
	if err := c.Send(Input{Text: "gate"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the approval", func() bool { return s.lastStatus() == model.StatusWaiting })
	if err := c.Send(Input{Text: "again, but keep the build folder"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the next prompt", func() bool {
		return strings.Count(sentLines(t, log), `"method":"session/prompt"`) == 2 && s.lastStatus() == model.StatusIdle
	})
	sent := sentLines(t, log)
	if strings.Contains(sent, "_session/steering") || !strings.Contains(sent, "keep the build folder") {
		t.Errorf("sent:\n%s", sent)
	}
	ask := s.find(func(it *model.Item) bool { return it.Kind == model.KindApproval })
	if ask == nil || ask.Ask.State != "answered" || ask.Ask.Answer != "Denied" {
		t.Errorf("approval = %+v", ask)
	}
}

// A question whose choices have values and names (Antigravity's) shows the
// names and answers with the values; its free text field is the "other".
func TestACPQuestionChoiceNames(t *testing.T) {
	c, s, log := startFakeACP(t, Config{})
	for _, answer := range [][]string{{"Green"}, {"Teal"}} {
		if err := c.Send(Input{Text: "pick"}); err != nil {
			t.Fatal(err)
		}
		var q *model.Item
		waitFor(t, "the question", func() bool {
			q = s.find(func(it *model.Item) bool { return it.Kind == model.KindQuestion && it.Ask.State == "pending" })
			return q != nil
		})
		qs := q.Ask.Questions
		if len(qs) != 1 || qs[0].Header != "" || qs[0].Question != "Which color?" || !qs[0].Other ||
			len(qs[0].Options) != 2 || qs[0].Options[0].Label != "Red" || qs[0].Options[1].Label != "Green" {
			t.Fatalf("questions = %+v", qs)
		}
		if err := c.Reply(q.ID, Reply{Answers: map[string][]string{"0": answer}}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "idle", func() bool { return s.lastStatus() == model.StatusIdle })
	}
	// Its question card stands for the tool, which the timeline leaves out.
	if it := s.find(func(it *model.Item) bool { return it.ID == "tool-aq1" }); it == nil || it.Tool.Name != "AskUserQuestion" || !strings.Contains(string(it.Tool.Input), "Which color?") {
		t.Errorf("the question tool = %+v", it)
	}
	sent := sentLines(t, log)
	for _, want := range []string{`PICKED {"action":"accept","content":{"q1":"2"}}`, `PICKED {"action":"accept","content":{"q1_other":"Teal"}}`} {
		if !strings.Contains(sent, want) {
			t.Errorf("the agent did not get %s:\n%s", want, sent)
		}
	}
}

// Collie's own tools are shown under their usual names, however the agent
// names them.
func TestACPCollieToolNames(t *testing.T) {
	for name, want := range map[string]string{
		"collie_show_media":     "mcp__collie__show_media",
		"mcp_collie_show_media": "mcp__collie__show_media",
		"mcp_other_tool":        "mcp_other_tool",
	} {
		tl := &acpTool{id: "t1", status: "completed"}
		tl.merge(map[string]any{"name": name, "kind": "other", "rawInput": map[string]any{"files": []any{"/w/a.png"}}}, newRecSink())
		if got, _, _, _, _ := tl.view(); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}
