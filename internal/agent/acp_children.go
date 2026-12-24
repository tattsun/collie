package agent

import (
	"cmp"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// OpenCode 2's sub-agents always work in the background, each in a session
// of its own (a child): the tool call that starts one ends at once, the
// agent's turn may end before the sub-agent does, and when that is done,
// the agent wakes up by itself to go on with what it found. ACP has nothing
// for either yet. OpenCode tells of the children in notifications of its
// own to a client that asks for them, and Collie shows them as Claude
// Code's: what a child does goes into the tool call that started it, it is
// one of the session's background tasks (model.Session.Tasks) while it
// works, and the agent is at work while it is awake.

const (
	acpChildUpdates = "opencode/child-session-updates" // (a capability, on both sides)
	acpChildMethod  = "opencode/session/child_update"
	acpChildMeta    = "opencode/child-session"
)

// acpChild is the session of a sub-agent.
type acpChild struct {
	model.Task        // (ToolID: the tool call that started it, "" if unknown)
	parent     string // the session that started it
	open       bool   // it is at work
}

// childOf is the sub-agent an update or a request is of (nil: the agent's
// own).
func (c *ACP) childOf(p map[string]any) *acpChild {
	m := obj(obj(p, "_meta"), acpChildMeta)
	id := str(m, "id")
	if id == "" {
		return nil
	}
	return c.child(id, str(m, "parentID"), str(m, "title"))
}

// child is what is known of the sub-agent with that session.
func (c *ACP) child(id, parent, title string) *acpChild {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := c.children[id]
	if ch == nil {
		ch = &acpChild{parent: parent, Task: model.Task{ID: id, Kind: "local_agent", Title: title, Started: model.NowMs()}}
		c.children[id] = ch
	}
	if ch.Title == "" {
		ch.Title = title
	}
	if ch.ToolID == "" {
		ch.ToolID = c.startedBy(ch)
	}
	return ch
}

// asks is which sub-agent sends a request ("": the agent itself), and the
// item of the tool call that started it.
func (c *ACP) asks(p map[string]any) (child, parent string) {
	ch := c.childOf(p)
	if ch == nil {
		// A question only names its tool call, after the child's session.
		id, _, _ := strings.Cut(orDefault(str(obj(p, "toolCall"), "toolCallId"), str(p, "toolCallId")), ":")
		c.mu.Lock()
		ch = c.children[id]
		c.mu.Unlock()
	}
	if ch == nil {
		c.wake(true)
		return "", ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return ch.ID, ch.ToolID
}

// startedBy finds the tool call that started a sub-agent, before it says so
// itself (toolStarted): one still under way in the session it was started
// from, for what it is titled after, that has started none yet. c.mu must
// be held.
func (c *ACP) startedBy(ch *acpChild) string {
	taken := map[string]bool{}
	for _, o := range c.children {
		taken[o.ToolID] = true
	}
	pre := ""
	if c.children[ch.parent] != nil {
		pre = ch.parent + ":" // (how OpenCode names the tool calls of a child)
	}
	var ids []string
	for id, t := range c.tools {
		rest, in := strings.CutPrefix(id, pre)
		if in && (pre != "" || !strings.Contains(rest, ":")) && t.subagent() && str(t.input, "description") == ch.Title && !taken["tool-"+id] {
			ids = append(ids, "tool-"+id)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	return slices.Min(ids)
}

func (t *acpTool) subagent() bool {
	n := strings.ToLower(t.name)
	return n == "task" || n == "subagent"
}

// toolStarted notes the sub-agent a tool call says it started.
func (c *ACP) toolStarted(tool string, u map[string]any) {
	id := str(obj(obj(u, "rawOutput"), "metadata"), "sessionID")
	if id == "" {
		return
	}
	c.mu.Lock()
	ch := c.children[id]
	news := ch != nil && ch.ToolID != "tool-"+tool
	if news {
		ch.ToolID = "tool-" + tool
	}
	c.mu.Unlock()
	if news {
		c.reportTasks()
	}
}

// onChildUpdate takes news of a sub-agent.
func (c *ACP) onChildUpdate(raw json.RawMessage) {
	var p struct {
		Child  string         `json:"childSessionId"`
		Parent string         `json:"parentSessionId"`
		Title  string         `json:"title"`
		Type   string         `json:"type"` // update | status
		Update map[string]any `json:"update"`
		Status string         `json:"status"` // created | running | completed | failed | interrupted
		Error  struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &p) != nil || p.Child == "" {
		return
	}
	ch := c.child(p.Child, p.Parent, p.Title)
	switch {
	case p.Type == "update" && p.Update != nil:
		c.onOwnUpdate(ch, p.Update)
	case p.Type != "status":
	case p.Status == "created" || p.Status == "running":
		c.mu.Lock()
		news := !ch.open
		ch.open = true
		c.mu.Unlock()
		if news {
			c.reportTasks()
		}
	default:
		c.childEnded(ch, p.Status, p.Error.Message)
	}
}

// childEnded: a sub-agent is done with its work (or was stopped). The agent
// takes it up in its turn, or wakes for it.
func (c *ACP) childEnded(ch *acpChild, status, why string) {
	c.closeText(ch.ID)
	c.mu.Lock()
	was, inTurn := ch.open, c.prompting
	ch.open = false
	t := claudeTask{Task: ch.Task, bg: true}
	c.mu.Unlock()
	if !was {
		return
	}
	if status == "interrupted" {
		status = "stopped"
	}
	if !inTurn || status != "completed" {
		text := taskEndNotice(&t, status)
		if why != "" {
			text += "\n" + truncate(why, 1000)
		}
		c.sink.Put(&model.Item{ID: model.NewID(), Kind: model.KindNotice, TS: model.NowMs(), Done: true, Text: text})
	}
	// At work before the task is over, so that the session isn't done in
	// between.
	c.wake(false)
	c.reportTasks()
}

// reportTasks tells the session which sub-agents are at work.
func (c *ACP) reportTasks() {
	c.mu.Lock()
	var list []model.Task
	for _, ch := range c.children {
		if ch.open {
			list = append(list, ch.Task)
		}
	}
	c.mu.Unlock()
	slices.SortFunc(list, func(a, b model.Task) int {
		return cmp.Or(cmp.Compare(a.Started, b.Started), cmp.Compare(a.ID, b.ID))
	})
	c.sink.Meta(func(s *model.Session) { s.Tasks = list })
}

// StopTask stops one of the agent's sub-agents.
func (c *ACP) StopTask(id string) error {
	c.mu.Lock()
	ch := c.children[id]
	c.mu.Unlock()
	if ch == nil {
		return errors.New("this task is over")
	}
	// (Of a session it isn't connected to, that only stops it.)
	if _, err := c.call("session/close", map[string]any{"sessionId": id}, 15*time.Second); err != nil {
		return err
	}
	c.childEnded(ch, "interrupted", "")
	return nil
}

// How often followWoken asks whether the agent is still at work, once it
// has been silent for as long; after how long a silence it no longer takes
// its word for it; and after how long it takes an agent it can't ask for
// idle.
var (
	wokePoll   = time.Second
	wokeLost   = 15 * time.Minute
	wokeSilent = 30 * time.Second
)

// stopQuiet is how long after the user stopped the agent it doesn't wake: it
// would for the sub-agents stopped with it, to go on without them.
const stopQuiet = 15 * time.Second

// wake notes that the agent is at work without a message from Collie (or
// about to be, before it said anything): it goes on with what its background
// work came to.
func (c *ACP) wake(said bool) {
	c.mu.Lock()
	stopped := time.Now().Before(c.quiet)
	if !c.background || c.prompting || c.sid == "" || stopped && !said {
		c.mu.Unlock()
		return
	}
	c.moved = time.Now()
	if c.woke {
		c.mu.Unlock()
		return
	}
	c.woke, c.wokeSaid = true, false
	c.turn++
	c.turnStart = c.moved
	asking := len(c.pending) > 0
	c.mu.Unlock()
	if !asking {
		c.sink.Status(model.StatusRunning)
	}
	go func() {
		if stopped {
			if err := c.stopWoken(); err == nil {
				return
			} else {
				log.Printf("%s: stop: %v", c.info.Label, err)
			}
		}
		c.followWoken()
	}()
}

// followWoken ends the turn the agent started itself once it is idle again.
// OpenCode doesn't say so: it is asked.
func (c *ACP) followWoken() {
	for {
		select {
		case <-c.proc.done():
			return
		case <-time.After(wokePoll):
		}
		c.mu.Lock()
		on, asking, silent := c.woke, len(c.pending) > 0, time.Since(c.moved)
		tool := false
		for id := range c.tools {
			tool = tool || !strings.Contains(id, ":") // (not a sub-agent's)
		}
		c.mu.Unlock()
		if !on {
			return // (a message of the user's took over, or they stopped it)
		}
		if asking || silent < wokePoll {
			continue
		}
		switch c.atWork() {
		case acpBusy:
			if tool || silent < wokeLost {
				continue
			}
		case acpUnsure:
			if tool || silent < wokeSilent {
				continue
			}
		}
		c.endWoken("completed")
		return
	}
}

// endWoken ends the turn the agent started itself.
func (c *ACP) endWoken(status string) {
	c.mu.Lock()
	if !c.woke {
		c.mu.Unlock()
		return
	}
	c.woke = false
	said, dur, asking := c.wokeSaid, time.Since(c.turnStart).Milliseconds(), len(c.pending) > 0
	c.mu.Unlock()
	c.closeText("")
	if said {
		c.sink.Put(&model.Item{ID: "res-" + model.NewID(), Kind: model.KindResult, TS: model.NowMs(), Done: true,
			Result: &model.Result{DurationMs: dur, Status: status}})
	}
	if !asking {
		c.sink.Status(model.StatusIdle)
	}
}

// What atWork says.
const (
	acpIdle = iota
	acpBusy
	acpUnsure
)

// acpTookAsk are the agents (name and version) that took atWork's question
// for a message: they aren't asked again.
var acpTookAsk sync.Map

// atWork asks the agent whether it is in a turn. ACP has no request for
// that, nor has OpenCode one of its own. But it takes a message into a turn
// (_session/steering), and says so when it is in none. So this offers it one
// that it turns down: with an image that has no picture.
//
// A version that took it after all would get one every second. So the first
// that isn't turned down is the last, for every session with that version,
// and what the agent does tells whether it is at work (wokeSilent). The text
// is for that one time: a message without any could make the model's provider
// refuse the conversation from then on.
func (c *ACP) atWork() int {
	c.mu.Lock()
	sid, agent := c.sid, c.info.Label+" "+c.version
	c.mu.Unlock()
	if _, took := acpTookAsk.Load(agent); took {
		return acpUnsure
	}
	res, err := c.call("_session/steering", map[string]any{"sessionId": sid,
		"prompt": []any{
			map[string]any{"type": "text", "text": "Go on."},
			map[string]any{"type": "image", "mimeType": "image/png", "data": ""},
		}}, 30*time.Second)
	if err != nil {
		var ce *acpCallError
		switch {
		case errors.Is(err, errNoAnswer):
			return acpBusy
		case errors.As(err, &ce) && ce.code == errInvalidParams:
			return acpBusy // (turned down)
		}
		return acpUnsure
	}
	var r struct {
		Outcome string `json:"outcome"`
	}
	_ = json.Unmarshal(res, &r)
	if r.Outcome == "promptRequired" {
		return acpIdle
	}
	acpTookAsk.Store(agent, true)
	log.Printf("%s took a question whether it is at work for a message (%s): not asking it again", agent, truncate(string(res), 200))
	return acpUnsure
}

// stopTasks stops the sub-agents at work: the user stops the agent, whose
// sub-agents they are. It says whether there were any.
func (c *ACP) stopTasks() bool {
	c.mu.Lock()
	var open []string
	for id, ch := range c.children {
		if ch.open {
			open = append(open, id)
		}
	}
	c.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range open {
		wg.Go(func() {
			if err := c.StopTask(id); err != nil {
				log.Printf("%s: stop sub-agent %s: %v", c.info.Label, id, err)
			}
		})
	}
	wg.Wait()
	return len(open) > 0
}

// stopWoken stops the turn the agent started itself: there is no prompt to
// cancel. OpenCode stops a session that is closed; it is then taken up
// again.
func (c *ACP) stopWoken() error {
	// (No prompt goes to it in between: keepEffort.)
	c.optMu.Lock()
	defer c.optMu.Unlock()
	c.mu.Lock()
	sid, params := c.sid, cloneMap(c.params)
	c.mu.Unlock()
	if _, err := c.call("session/close", map[string]any{"sessionId": sid}, 15*time.Second); err != nil {
		return err
	}
	params["sessionId"] = sid
	res, err := c.call("session/resume", params, 2*time.Minute)
	if err != nil {
		// The session is closed: the next message starts the agent anew.
		c.proc.close()
		return err
	}
	var ss struct {
		Options []json.RawMessage `json:"configOptions"`
	}
	_ = json.Unmarshal(res, &ss)
	c.mu.Lock()
	c.opts = parseACPOptions(ss.Options)
	c.mu.Unlock()
	c.endWoken("interrupted")
	return nil
}
