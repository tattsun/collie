package agent

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// ACP drives an agent that speaks the Agent Client Protocol
// (https://agentclientprotocol.com, version 1): JSON-RPC 2.0 over stdio,
// one message per line. Collie is the client: it starts one session per
// agent process, sends the user's messages as prompts, and turns the
// session's updates into the timeline.
//
// Collie declares no file system or terminal of its own: the agent reads,
// writes and runs commands itself, where it runs (the project's
// container). It asks for permission (session/request_permission) and
// questions (elicitation/create), which go to the user as approvals and
// questions.
type ACP struct {
	cfg  Config
	kind string // its name in ACPAgents
	info ACPAgent
	sink Sink
	proc procHolder

	mu      sync.Mutex
	nextID  int64
	calls   map[int64]chan rpcReply
	sid     string // the ACP session
	caps    acpCaps
	steer   bool     // it takes messages into a running turn (_session/steering)
	modes   []string // the session modes the agent offers (ids), if as modes
	modeCur string   // the one it is in
	opts    []acpOption
	// optMu is held while Collie sets the session's options, so that a
	// model and its effort change together, and no turn starts in between.
	// It is held over the agent's answers: never take it where the agent's
	// output is read.
	optMu sync.Mutex
	// effortFailed: the effort could not be set the last time Collie tried,
	// and the session says so already.
	effortFailed bool
	pending      map[string]*acpAsk
	order        []string
	// prompting: a session/prompt is in flight (the agent's turn). What
	// the user sends meanwhile waits in queue for the next prompt: ACP has
	// no way to add to a running turn.
	prompting bool
	queue     []Input
	turnStart time.Time
	turn      int
	// preface goes with the first message of a new session: the
	// instructions, for an agent that can't take them in its system
	// prompt.
	preface string
	// replaying: session/load is replaying the conversation, which is on
	// the timeline already.
	replaying bool
	// texts are where the text being streamed goes: the agent's own (""),
	// and its sub-agents', by their sessions.
	texts    map[string]*acpText
	tools    map[string]*acpTool // the tool calls under way
	finished map[string]bool     // and those that ended (their news after is late)
	// cost is the session's cost the agent last reported (USD), if it has
	// (costSeen). costCounted: the agent's session is one Collie already
	// counted the cost of (resumed), so its first report isn't all new.
	cost        float64
	costSeen    bool
	costCounted bool
	// background: the agent tells of its sub-agents, which work in the
	// background (acp_children.go), and children are those it told of.
	background bool
	version    string // the agent's, as it says
	children   map[string]*acpChild
	// woke: the agent is at work by itself, not on a prompt; it last said
	// something of it at moved, and has said something at all (wokeSaid).
	woke, wokeSaid bool
	moved          time.Time
	// quiet: until then the agent isn't to wake (stopQuiet).
	quiet time.Time
	// params are those the session was started or resumed with.
	params map[string]any
}

// ACPAgent is an agent Collie drives over ACP.
type ACPAgent struct {
	Label string   // its name, as shown
	Bin   string   // its command (in containers, and the host's default)
	Args  []string // what makes it speak ACP on stdio
	// SignIn says how to sign it in, for when it reports that it isn't
	// (Config.SignIn may say otherwise).
	SignIn string
	// EffortDefault is the value of its effort option that leaves the
	// effort to the model, for an agent whose efforts are each model's own
	// and which otherwise picks one itself, again with each change of the
	// model (OpenCode: the model's first, mostly its lowest). Collie then
	// keeps the option at the session's effort, or at this one. "" for an
	// agent whose own choice stands when the session has none.
	EffortDefault string
}

// SignInError is an agent saying that it isn't signed in, or has no
// model it can use: Text says what to do.
type SignInError struct {
	Agent string
	Text  string
}

func (e *SignInError) Error() string { return e.Text }

// ACPAgents are the agents driven over ACP, by name.
var ACPAgents = map[string]ACPAgent{
	"antigravity": {Label: "Antigravity", Bin: "agy", Args: []string{"acp"},
		SignIn: "Antigravity isn't signed in here: open Terminal in this project, run `agy acp --login` and sign in with Google, then send your message again."},
	"opencode": {Label: "OpenCode", Bin: "opencode", Args: []string{"acp"},
		SignIn:        "OpenCode has no model provider it can use here, or the provider refused its key: open Terminal in this project and run `opencode auth login`, or set one up in opencode.json, then send your message again.",
		EffortDefault: "default"},
}

// IsACP reports whether the agent is driven over ACP.
func IsACP(name string) bool {
	_, ok := ACPAgents[name]
	return ok
}

// acpCaps is what the agent said it can do (initialize).
type acpCaps struct {
	LoadSession bool `json:"loadSession"`
	Prompt      struct {
		Image bool `json:"image"`
	} `json:"promptCapabilities"`
	Session struct {
		Resume       *struct{} `json:"resume"`
		SystemPrompt *struct{} `json:"systemPrompt"`
	} `json:"sessionCapabilities"`
	Meta struct {
		// Antigravity's own way to take a system prompt (its
		// session/new's _meta.antigravity.systemPrompt.append).
		Antigravity struct {
			SystemPrompt struct {
				Append bool `json:"append"`
			} `json:"systemPrompt"`
		} `json:"antigravity"`
		Children bool `json:"opencode/child-session-updates"`
	} `json:"_meta"`
}

// takesSystemPrompt says whether the agent takes instructions as a system
// prompt (else they go at the start of the first prompt).
func (a acpCaps) takesSystemPrompt() bool {
	return a.Session.SystemPrompt != nil || a.Meta.Antigravity.SystemPrompt.Append
}

// acpOption is one of the session's config options (session/new): those
// Collie sets are the model and the reasoning effort.
type acpOption struct {
	ID       string
	Category string
	Current  string
	Values   []model.ModelOpt // (ID: the value, Label: its name)
}

type acpAsk struct {
	rpcID   json.RawMessage
	kind    string // permission | question
	tool    string // the tool call it is about (permission)
	options []acpPermOption
	// questions: the form's fields, in order, and their types.
	questions []model.Question
	fields    []acpField
}

type acpPermOption struct {
	ID   string `json:"optionId"`
	Name string `json:"name"`
	Kind string `json:"kind"` // allow_once | allow_always | reject_once | reject_always
}

type acpField struct {
	name, typ string
	yesNo     bool // a boolean asked as Yes / No
	// custom is the field for an answer of the user's own, asked as the
	// question's "other" choice (OpenCode's "q0_custom" beside "q0",
	// Antigravity's "q1_other" beside "q1").
	custom string
	// values are the choices' values by the names shown, where they
	// differ (Antigravity's choices are "1", "2"… named "Red"…).
	values map[string]string
}

// acpText is the item the agent's streamed text or thoughts go to.
type acpText struct {
	id, kind, msg string
	n             int // bytes so far
	b             strings.Builder
}

// acpTool is what Collie knows of one tool call.
type acpTool struct {
	cwd                           string // the session's folder, which diffs name files from
	id, title, kind, name, status string
	input                         map[string]any
	paths                         []string
	output                        string
	diffs                         []string // one per file
	files                         []string
	images                        []string
	denied                        bool
}

func NewACP(name string, cfg Config, sink Sink) *ACP {
	return &ACP{
		cfg:      cfg,
		kind:     name,
		info:     ACPAgents[name],
		sink:     sink,
		calls:    map[int64]chan rpcReply{},
		pending:  map[string]*acpAsk{},
		tools:    map[string]*acpTool{},
		finished: map[string]bool{},
		texts:    map[string]*acpText{},
		children: map[string]*acpChild{},
	}
}

// acpVersion is the protocol version Collie speaks.
const acpVersion = 1

// acpAuthMethod is a way of signing in the agent offers (initialize).
type acpAuthMethod struct {
	ID string `json:"id"`
}

// errAuthRequired is ACP's "Authentication required".
const errAuthRequired = -32000

// errInvalidParams is JSON-RPC's "Invalid params".
const errInvalidParams = -32602

func (c *ACP) Start() error {
	args := append(slices.Clone(c.info.Args), c.cfg.ExtraArgs...)
	p, err := startProc(c.cfg, c.cfg.Bin, args, c.onLine)
	if err != nil {
		return err
	}
	if err := c.proc.set(p); err != nil {
		return err
	}
	go func() {
		<-p.done
		c.mu.Lock()
		for id, ch := range c.calls {
			ch <- rpcReply{err: &rpcError{Message: "agent process exited"}}
			delete(c.calls, id)
		}
		c.mu.Unlock()
		c.sink.Exited(p.exitError())
	}()
	fail := func(err error) error {
		// What the agent printed says more when it exited, but not
		// when it answered (its log may be on stderr).
		exited := false
		select {
		case <-p.done:
			exited = true
		default:
		}
		p.close()
		if e := p.exitError(); exited && e != nil {
			return e
		}
		return err
	}
	res, err := c.call("initialize", map[string]any{
		"protocolVersion": acpVersion,
		"clientCapabilities": map[string]any{
			"fs":          map[string]any{"readTextFile": false, "writeTextFile": false},
			"terminal":    false,
			"elicitation": map[string]any{"form": map[string]any{}},
			"session":     map[string]any{"notices": map[string]any{}},
			"plan":        map[string]any{},
			"_meta":       map[string]any{acpChildUpdates: true},
		},
		"clientInfo": map[string]any{"name": "collie", "title": "Collie", "version": "0.1.0"},
	}, 2*time.Minute)
	if err != nil {
		return fail(err)
	}
	var init struct {
		Version     int             `json:"protocolVersion"`
		Caps        acpCaps         `json:"agentCapabilities"`
		AuthMethods []acpAuthMethod `json:"authMethods"`
		Info        struct {
			Version string `json:"version"`
		} `json:"agentInfo"`
		Meta struct {
			Steering struct {
				Supported bool `json:"supported"`
			} `json:"steering"`
		} `json:"_meta"`
	}
	_ = json.Unmarshal(res, &init)
	if init.Version != 0 && init.Version != acpVersion {
		log.Printf("%s speaks ACP version %d; Collie speaks %d", c.info.Label, init.Version, acpVersion)
	}
	c.mu.Lock()
	c.caps = init.Caps
	c.steer = init.Meta.Steering.Supported
	c.background = init.Caps.Meta.Children && c.steer
	c.version = truncate(init.Info.Version, 40)
	c.mu.Unlock()
	if m := c.cfg.AuthMethod; m != "" && slices.ContainsFunc(init.AuthMethods, func(a acpAuthMethod) bool { return a.ID == m }) {
		if _, err := c.call("authenticate", map[string]any{"methodId": m}, 2*time.Minute); err != nil {
			log.Printf("%s: authenticate with %s: %v", c.info.Label, m, err)
			var refused *acpCallError
			if !errors.As(err, &refused) {
				return fail(err) // (no answer: not a sign-in to fix)
			}
			// It answered that it can't: that, even if it exits on it.
			p.close()
			return c.signInError(err)
		}
	}

	params := map[string]any{"cwd": c.cfg.Cwd, "mcpServers": c.mcpServers()}
	switch {
	case c.cfg.Instructions == "":
	case init.Caps.Session.SystemPrompt != nil:
		params["systemPrompt"] = map[string]any{"mode": "append",
			"content": []any{map[string]any{"type": "text", "text": c.cfg.Instructions}}}
	case init.Caps.Meta.Antigravity.SystemPrompt.Append:
		params["_meta"] = map[string]any{"antigravity": map[string]any{"systemPrompt": map[string]any{"append": c.cfg.Instructions}}}
	}
	c.mu.Lock()
	c.params = params
	c.mu.Unlock()
	sid := ""
	if c.cfg.Resume && c.cfg.Ref != "" {
		c.mu.Lock()
		c.costCounted = true
		c.mu.Unlock()
		rp := cloneMap(params)
		rp["sessionId"] = c.cfg.Ref
		resume := func() (json.RawMessage, error) {
			switch {
			case init.Caps.Session.Resume != nil:
				return c.call("session/resume", rp, 2*time.Minute)
			case init.Caps.LoadSession:
				// It replays the conversation, which the timeline has.
				c.mu.Lock()
				c.replaying = true
				c.mu.Unlock()
				defer func() {
					c.mu.Lock()
					c.replaying = false
					c.mu.Unlock()
				}()
				return c.call("session/load", rp, 5*time.Minute)
			}
			return nil, errors.New("it can't resume a session")
		}
		res, err = resume()
		if acpUnknownSession(err) && c.cfg.ToTakeOver != nil {
			res, err = c.awaitTakeOver(resume, err)
		}
		if err == nil {
			sid = c.cfg.Ref
		} else if acpAuthError(err) {
			return fail(c.signInError(err))
		} else if stuck := (*takeOverError)(nil); errors.As(err, &stuck) {
			return fail(err) // (a new session would leave this one behind)
		} else {
			c.mu.Lock()
			c.cost, c.costSeen, c.costCounted = 0, false, false
			c.mu.Unlock()
			c.sink.Put(&model.Item{ID: model.NewID(), Kind: model.KindNotice, TS: model.NowMs(), Done: true,
				Text: "Could not resume the previous " + c.info.Label + " session (" + err.Error() + "); starting a new one."})
		}
	}
	if sid == "" {
		res, err = c.call("session/new", params, 2*time.Minute)
		if err != nil {
			if acpAuthError(err) || acpNoModels(err) {
				return fail(c.signInError(err))
			}
			return fail(err)
		}
		var ns struct {
			ID string `json:"sessionId"`
		}
		_ = json.Unmarshal(res, &ns)
		if ns.ID == "" {
			return fail(errors.New(c.info.Label + " did not return a session id"))
		}
		sid = ns.ID
		if c.cfg.Instructions != "" && !init.Caps.takesSystemPrompt() {
			c.preface = c.cfg.Instructions
		}
	}
	var ss struct {
		Modes *struct {
			Current   string `json:"currentModeId"`
			Available []struct {
				ID string `json:"id"`
			} `json:"availableModes"`
		} `json:"modes"`
		Options []json.RawMessage `json:"configOptions"`
		Models  *struct {
			Current   string `json:"currentModelId"`
			Available []struct {
				ID          string `json:"modelId"`
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"availableModels"`
		} `json:"models"`
	}
	_ = json.Unmarshal(res, &ss)
	c.mu.Lock()
	c.sid = sid
	if ss.Modes != nil {
		for _, m := range ss.Modes.Available {
			c.modes = append(c.modes, m.ID)
		}
		c.modeCur = ss.Modes.Current
	}
	c.opts = parseACPOptions(ss.Options)
	if len(c.opts) == 0 && ss.Models != nil && len(ss.Models.Available) > 0 {
		// An agent that lists its models the older (unstable) way, set
		// with session/set_model.
		o := acpOption{ID: acpLegacyModel, Category: "model", Current: ss.Models.Current}
		for _, m := range ss.Models.Available {
			o.Values = append(o.Values, model.ModelOpt{ID: m.ID, Label: m.Name, Description: m.Description})
		}
		c.opts = []acpOption{o}
	}
	c.mu.Unlock()
	c.sink.Meta(func(s *model.Session) {
		s.AgentRef = sid
		s.Started = true
	})
	c.applyOptions()
	c.applyMode()
	return nil
}

// takeOverError: the agent has yet to take the conversation over from its
// earlier version, and doesn't get on with it.
type takeOverError struct {
	agent string
	left  int
}

func (e *takeOverError) Error() string {
	return fmt.Sprintf("%s hasn't taken this conversation over from its earlier version yet (%d to go), and doesn't get on with it. Nothing is lost: send your message again to go on waiting.", e.agent, e.left)
}

// How long awaitTakeOver waits between two tries, before it says what it is
// waiting for, and for the next conversation to be taken over.
var (
	takeOverPoll  = 500 * time.Millisecond
	takeOverQuiet = 3 * time.Second
	takeOverStall = 3 * time.Minute
)

// awaitTakeOver resumes the conversation once the agent has taken it over
// from its earlier version (Config.ToTakeOver). first is why it couldn't at
// first, which stands when none is left to take over.
func (c *ACP) awaitTakeOver(resume func() (json.RawMessage, error), first error) (json.RawMessage, error) {
	start := time.Now()
	last, moved, told, unread := -1, start, false, 0
	for {
		left, err := c.cfg.ToTakeOver()
		if err != nil {
			log.Printf("%s: conversations to take over: %v", c.info.Label, err)
			if unread++; unread >= 3 {
				return nil, first
			}
			left = last
		}
		if left != last {
			last, moved = left, time.Now()
		}
		// (Also when none is left: this one may just have been the last.)
		res, err := resume()
		if err == nil || !acpUnknownSession(err) || left == 0 {
			return res, err
		}
		if time.Since(moved) > takeOverStall {
			return nil, &takeOverError{c.info.Label, last}
		}
		if !told && time.Since(start) > takeOverQuiet {
			told = true
			c.sink.Put(&model.Item{ID: model.NewID(), Kind: model.KindNotice, TS: model.NowMs(), Done: true,
				Text: c.info.Label + " is taking over the conversations made with its earlier version, this one included. It goes on with your message after that."})
		}
		select {
		case <-c.proc.done():
			return nil, first // (its end says why)
		case <-time.After(takeOverPoll):
		}
	}
}

// acpLegacyModel stands for the model of an agent that has no config
// options but lists its models (set with session/set_model).
const acpLegacyModel = "\x00model"

// mcpServers are the MCP servers the session gets: Collie's tools, if
// Collie passed them (Config.MCP).
func (c *ACP) mcpServers() []any {
	out := []any{}
	if c.cfg.MCP != nil {
		out = append(out, map[string]any{"name": c.cfg.MCP.Name, "command": c.cfg.MCP.Command,
			"args": c.cfg.MCP.Args, "env": []any{}})
	}
	return out
}

func (c *ACP) signInError(err error) error {
	text := c.info.SignIn
	if c.cfg.SignIn != "" {
		text = c.cfg.SignIn
	}
	if text == "" {
		return err
	}
	return &SignInError{Agent: c.kind, Text: text}
}

// parseACPOptions reads the select options among the session's config
// options; the rest Collie leaves to the agent.
func parseACPOptions(raw []json.RawMessage) []acpOption {
	var out []acpOption
	for _, r := range raw {
		var o struct {
			ID       string          `json:"id"`
			Type     string          `json:"type"`
			Category string          `json:"category"`
			Current  any             `json:"currentValue"`
			Options  json.RawMessage `json:"options"`
		}
		if json.Unmarshal(r, &o) != nil || o.Type != "select" || o.ID == "" {
			continue
		}
		cur, _ := o.Current.(string)
		opt := acpOption{ID: o.ID, Category: o.Category, Current: cur}
		var items []struct {
			Value       string `json:"value"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Group       string `json:"group"`
			Options     []struct {
				Value       string `json:"value"`
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"options"`
		}
		_ = json.Unmarshal(o.Options, &items)
		for _, it := range items {
			if it.Group != "" || it.Options != nil {
				for _, x := range it.Options {
					opt.Values = append(opt.Values, model.ModelOpt{ID: x.Value, Label: x.Name, Description: x.Description})
				}
				continue
			}
			opt.Values = append(opt.Values, model.ModelOpt{ID: it.Value, Label: it.Name, Description: it.Description})
		}
		out = append(out, opt)
	}
	return out
}

func (c *ACP) option(category string) *acpOption {
	for i := range c.opts {
		if c.opts[i].Category == category {
			return &c.opts[i]
		}
	}
	return nil
}

// applyOptions sets the model and the effort the session was started
// with, and reports the models the agent offers. The agent's own default
// model stands when there is no such option or value.
func (c *ACP) applyOptions() {
	c.optMu.Lock()
	defer c.optMu.Unlock()
	c.awaitModel()
	c.mu.Lock()
	var current, id, lacks string
	if o := c.option("model"); o != nil {
		current = o.Current
		if want := c.cfg.Model; want != "" && want != "default" && want != o.Current {
			if hasValue(o.Values, want) {
				id, current = o.ID, want
			} else if len(o.Values) > 0 {
				lacks = want
			}
		}
	}
	caps := c.modelCaps()
	c.mu.Unlock()
	if caps.Models != nil {
		c.sink.Caps(caps)
	}
	if current != "" {
		c.sink.Meta(func(s *model.Session) { s.Model = current })
	}
	if lacks != "" {
		c.sink.Put(&model.Item{ID: model.NewID(), Kind: model.KindNotice, TS: model.NowMs(), Done: true,
			Text: fmt.Sprintf("%s doesn't offer the model %q here, so the session runs with %s. Its provider may have no key, or have changed the model's ID: choose another in the session's settings.", c.info.Label, lacks, cmp.Or(current, "its default"))})
	}
	if id != "" {
		if err := c.setOption(id, current); err != nil {
			log.Printf("%s: set %s: %v", c.info.Label, id, err)
		}
	}
	// After the model: the efforts on offer are those of the model it is
	// set to, and the agent may have changed the effort with it.
	_ = c.applyEffort()
}

// modelWait is how long awaitModel waits.
var modelWait = 3 * time.Second

// awaitModel gives an agent that may still be finding its providers' models
// (OpenCode asks a gateway or a server of one's own as it starts, and tells
// of them later) a moment to come up with the one the session is to have.
func (c *ACP) awaitModel() {
	if c.info.EffortDefault == "" {
		return
	}
	for end := time.Now().Add(modelWait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		c.mu.Lock()
		o, want := c.option("model"), c.cfg.Model
		there := o == nil || want == "" || want == "default" || want == o.Current || hasValue(o.Values, want)
		c.mu.Unlock()
		if there {
			return
		}
		select {
		case <-c.proc.done():
			return
		default:
		}
	}
}

// applyEffort sets the effort option to the session's effort, or, for an
// agent that would pick one itself (ACPAgent.EffortDefault), to the
// model's own default when the session has none. An effort the model
// doesn't take leaves such a session at that default, and the session
// says so. The error is why the option couldn't be set. c.optMu must be
// held.
func (c *ACP) applyEffort() error {
	c.mu.Lock()
	o, want, def := c.option("thought_level"), c.cfg.Effort, c.info.EffortDefault
	var id, value, mdl string
	if o != nil && want != "" {
		value = effortValue(o.Values, want)
	}
	lost := want != "" && value == "" && def != ""
	if lost {
		c.cfg.Effort = ""
		if mo := c.option("model"); mo != nil {
			mdl = mo.Current
		}
	}
	if o != nil && value == "" && def != "" && hasValue(o.Values, def) {
		value = def
	}
	if o != nil && value != o.Current {
		id = o.ID
	}
	c.mu.Unlock()
	if lost {
		c.sink.Meta(func(s *model.Session) { s.Effort = "" })
		c.sink.Put(&model.Item{ID: model.NewID(), Kind: model.KindNotice, TS: model.NowMs(), Done: true,
			Text: fmt.Sprintf("%s does not take the effort %q; the session goes on with the model's own default.", cmp.Or(mdl, "This model"), want)})
	}
	if id == "" || value == "" {
		return nil
	}
	err := c.setOption(id, value)
	if err != nil {
		log.Printf("%s: set %s: %v", c.info.Label, id, err)
	}
	c.mu.Lock()
	news := err != nil && !c.effortFailed && def != ""
	c.effortFailed = err != nil
	c.mu.Unlock()
	select {
	case <-c.proc.done():
		return err // (its end says why)
	default:
	}
	if news {
		c.sink.Put(&model.Item{ID: model.NewID(), Kind: model.KindNotice, TS: model.NowMs(), Done: true,
			Text: fmt.Sprintf("Could not set %s's effort to %q (%s), so it may run at another one. Collie tries again before the next turn.", c.info.Label, value, err)})
	}
	return err
}

// keepEffort makes sure, before a turn, that the effort option is still
// where applyEffort put it.
func (c *ACP) keepEffort() {
	if c.info.EffortDefault == "" {
		return
	}
	c.optMu.Lock()
	defer c.optMu.Unlock()
	_ = c.applyEffort()
}

// modelCaps are the models the agent offers (Models nil: it doesn't say).
// An agent whose efforts are each model's own lists those of the model it
// is set to only: that one has Efforts, empty when it takes none, and the
// others' stay nil. c.mu must be held.
func (c *ACP) modelCaps() model.Caps {
	o := c.option("model")
	if o == nil {
		return model.Caps{}
	}
	models := slices.Clone(o.Values)
	if def := c.info.EffortDefault; def != "" && o.ID != acpLegacyModel {
		efforts := []string{}
		if e := c.option("thought_level"); e != nil {
			for _, v := range e.Values {
				if v.ID != def {
					efforts = append(efforts, v.ID)
				}
			}
		}
		for i := range models {
			if models[i].ID == o.Current {
				models[i].Efforts = efforts
			}
			// ("Deep Infra/GLM-5.3", and "Deep Infra / GLM-5.3" in OpenCode 2)
			if by, name, ok := strings.Cut(models[i].Label, "/"); ok && strings.Contains(models[i].ID, "/") {
				models[i].Provider, models[i].Label = strings.TrimSpace(by), strings.TrimSpace(name)
			}
		}
	}
	caps := model.Caps{Models: models}
	if i := slices.IndexFunc(models, func(mo model.ModelOpt) bool { return mo.ID == o.Current }); i >= 0 {
		caps.Model = &models[i]
	}
	return caps
}

func hasValue(vs []model.ModelOpt, v string) bool {
	return slices.ContainsFunc(vs, func(m model.ModelOpt) bool { return m.ID == v })
}

// effortValue is the agent's value for one of Collie's reasoning efforts,
// matched by value or name ("xhigh" is also "Extra").
func effortValue(vs []model.ModelOpt, effort string) string {
	names := []string{effort}
	if effort == "xhigh" {
		names = append(names, "extra", "extra high", "extra-high", "x-high")
	}
	for _, n := range names {
		for _, v := range vs {
			if strings.EqualFold(v.ID, n) || strings.EqualFold(v.Label, n) {
				return v.ID
			}
		}
	}
	return ""
}

func (c *ACP) setOption(id, value string) error {
	c.mu.Lock()
	sid := c.sid
	c.mu.Unlock()
	var res json.RawMessage
	var err error
	if id == acpLegacyModel {
		_, err = c.call("session/set_model", map[string]any{"sessionId": sid, "modelId": value}, optionTimeout)
	} else {
		res, err = c.call("session/set_config_option", map[string]any{"sessionId": sid, "configId": id, "value": value}, optionTimeout)
	}
	if err != nil {
		return err
	}
	var r struct {
		Options []json.RawMessage `json:"configOptions"`
	}
	if json.Unmarshal(res, &r) == nil && r.Options != nil {
		c.optionsChanged(parseACPOptions(r.Options))
		return nil
	}
	c.mu.Lock()
	for i := range c.opts {
		if c.opts[i].ID == id {
			c.opts[i].Current = value
		}
	}
	c.mu.Unlock()
	return nil
}

// optionsChanged takes the session's config options as the agent now has
// them.
func (c *ACP) optionsChanged(opts []acpOption) {
	c.mu.Lock()
	c.opts = opts
	caps := c.modelCaps()
	cur := ""
	if o := c.option("model"); o != nil {
		cur = o.Current
	}
	modeOpt := c.option("mode")
	mode := ""
	if modeOpt != nil && len(c.modes) == 0 {
		mode = modeOpt.Current
	}
	c.mu.Unlock()
	if caps.Models != nil {
		c.sink.Caps(caps)
	}
	if cur != "" {
		c.sink.Meta(func(s *model.Session) { s.Model = cur })
	}
	if mode != "" {
		c.modeChanged(mode)
	}
}

// acpModes are the agent's modes each of Collie's modes asks for, the
// first the agent has (Antigravity has all of these, OpenCode only plan).
// Collie's other modes, and those the agent lacks, are its default mode:
// Collie answers its permission requests as the mode says.
var acpModes = map[string][]string{
	"plan":        {"plan"},
	"acceptEdits": {"accept-edits", "acceptEdits"},
	"auto":        {"auto"},
}

// agentMode is the agent's mode (one of modes, its default first) for
// Collie's mode.
func agentMode(mode string, modes []string) string {
	for _, id := range acpModes[mode] {
		if slices.Contains(modes, id) {
			return id
		}
	}
	return modes[0]
}

// agentModes are the agent's own modes (its session modes, or the values
// of its "mode" config option, as OpenCode has them), the default first,
// and the one it is in. m.mu must be held.
func (c *ACP) agentModes() (ids []string, current string, option string) {
	if len(c.modes) > 0 {
		return c.modes, c.modeCur, ""
	}
	if o := c.option("mode"); o != nil {
		for _, v := range o.Values {
			ids = append(ids, v.ID)
		}
		return ids, o.Current, o.ID
	}
	return nil, "", ""
}

// applyMode puts the agent in its mode for Collie's.
func (c *ACP) applyMode() {
	c.optMu.Lock()
	defer c.optMu.Unlock()
	c.mu.Lock()
	sid, mode := c.sid, c.cfg.Mode
	modes, current, option := c.agentModes()
	c.mu.Unlock()
	if sid == "" || len(modes) == 0 {
		return
	}
	want := agentMode(mode, modes)
	if want == current {
		return
	}
	var err error
	if option != "" {
		err = c.setOption(option, want)
	} else if _, err = c.call("session/set_mode", map[string]any{"sessionId": sid, "modeId": want}, 30*time.Second); err == nil {
		c.mu.Lock()
		c.modeCur = want
		c.mu.Unlock()
	}
	if err != nil {
		log.Printf("%s: set mode %s: %v", c.info.Label, want, err)
	}
}

// modeChanged follows the agent into a mode it switched to by itself (out
// of plan mode once the plan is approved, say), as Collie's mode.
func (c *ACP) modeChanged(id string) {
	c.mu.Lock()
	if len(c.modes) > 0 {
		c.modeCur = id
	}
	modes, _, _ := c.agentModes()
	cur := c.cfg.Mode
	if len(modes) > 0 && agentMode(cur, modes) != id {
		// Collie's mode for it: the one that asks for it, else the
		// default (the agent's default mode, or one Collie has no name
		// for).
		next := DefaultMode(c.kind)
		for _, m := range Modes[c.kind] {
			if m.ID != next && agentMode(m.ID, modes) == id && len(acpModes[m.ID]) > 0 {
				next = m.ID
				break
			}
		}
		c.cfg.Mode = next
	}
	mode := c.cfg.Mode
	c.mu.Unlock()
	if mode != cur {
		c.sink.Meta(func(s *model.Session) { s.Mode = mode })
	}
}

// acpCallError is the agent's error answer to a request.
type acpCallError struct {
	method string
	code   int
	msg    string
}

func (e *acpCallError) Error() string { return e.msg }

// acpUnknownSession: the agent doesn't know the session it was asked for.
func acpUnknownSession(err error) bool {
	var ce *acpCallError
	return errors.As(err, &ce) && strings.Contains(strings.ToLower(ce.msg), "not found")
}

func acpAuthError(err error) bool {
	var ce *acpCallError
	return errors.As(err, &ce) && ce.code == errAuthRequired
}

// acpQuotaWords are in the errors of a turn that failed because the
// account's quota for the model ran out (Antigravity's "You have exhausted
// your quota on this model.", Google's "You have exhausted your capacity on
// this model. Your quota will reset after 1h2m3s."), besides the usage
// limit's own (usageLimitText).
var acpQuotaWords = []string{"exhausted your quota", "exhausted your capacity"}

// acpQuotaReset reads when such a quota resets, as "reset after 1h2m3s".
var acpQuotaReset = regexp.MustCompile(`(?i)reset(?:s)? after ((?:\d+h)?(?:\d+m)?(?:\d+(?:\.\d+)?s)?)`)

// acpUsageLimit reports whether a turn failed with err because the plan's
// usage limit or quota was reached, and when that resets (unix ms; 0 if
// it doesn't say), at now.
func acpUsageLimit(err error, now time.Time) (bool, int64) {
	var ce *acpCallError
	if !errors.As(err, &ce) {
		return false, 0
	}
	hit, at := usageLimitText(ce.msg)
	low := strings.ToLower(ce.msg)
	for _, w := range acpQuotaWords {
		if strings.Contains(low, w) {
			hit = true
		}
	}
	if !hit {
		return false, 0
	}
	if m := acpQuotaReset.FindStringSubmatch(ce.msg); at == 0 && m != nil && m[1] != "" {
		if d, err := time.ParseDuration(m[1]); err == nil && d > 0 && d < 31*24*time.Hour {
			at = now.Add(d).UnixMilli()
		}
	}
	return true, at
}

// acpNoModels says whether the agent has no model it can use (OpenCode
// with no provider set up and its free models off).
func acpNoModels(err error) bool {
	var ce *acpCallError
	return errors.As(err, &ce) && strings.Contains(ce.msg, "No models are available")
}

// call sends a request and waits for its answer; timeout 0 waits as long as
// the agent runs.
func (c *ACP) call(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan rpcReply, 1)
	c.calls[id] = ch
	c.mu.Unlock()
	if err := c.proc.get().writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		c.mu.Lock()
		delete(c.calls, id)
		c.mu.Unlock()
		return nil, err
	}
	var after <-chan time.Time
	if timeout > 0 {
		t := time.NewTimer(timeout)
		defer t.Stop()
		after = t.C
	}
	select {
	case r := <-ch:
		if r.err != nil {
			msg := r.err.Message
			if msg == "" {
				msg = fmt.Sprintf("%s failed (%d)", method, r.err.Code)
			}
			return nil, &acpCallError{method: method, code: r.err.Code, msg: msg}
		}
		return r.result, nil
	case <-after:
		c.mu.Lock()
		delete(c.calls, id)
		c.mu.Unlock()
		return nil, fmt.Errorf("%s: %w", method, errNoAnswer)
	}
}

// errNoAnswer is a request the agent didn't answer in time.
var errNoAnswer = errors.New("timed out")

// optionTimeout is how long an agent may take to set one of its options.
var optionTimeout = 30 * time.Second

func (c *ACP) notify(method string, params any) error {
	return c.proc.get().writeJSON(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (c *ACP) respond(id json.RawMessage, result any) error {
	return c.proc.get().writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (c *ACP) respondError(id json.RawMessage, code int, msg string) error {
	return c.proc.get().writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}})
}

func (c *ACP) Done() <-chan struct{} { return c.proc.done() }

func (c *ACP) Close() { c.proc.close() }

func (c *ACP) SetMode(mode string) error {
	c.mu.Lock()
	c.cfg.Mode = mode
	c.mu.Unlock()
	go c.applyMode()
	return nil
}

func (c *ACP) SetModel(m string) error {
	c.optMu.Lock()
	defer c.optMu.Unlock()
	return c.setModel(m)
}

// SetEffort changes the reasoning effort from now on ("": the model's own),
// and the model with it, if mdl isn't nil: the effort is then one of the new
// model's. It returns the effort the session has now.
func (c *ACP) SetEffort(effort string, mdl *string) (string, error) {
	if c.info.EffortDefault == "" {
		return "", fmt.Errorf("%s can't change the effort of a session that runs", c.info.Label)
	}
	c.optMu.Lock()
	defer c.optMu.Unlock()
	c.mu.Lock()
	was := c.cfg.Effort
	c.cfg.Effort = effort
	c.effortFailed = true // (whoever asked is told of a failure: no notice)
	c.mu.Unlock()
	var err error
	if mdl != nil {
		err = c.setModel(*mdl)
	}
	if err == nil {
		err = c.applyEffort()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.effortFailed = false
	if err != nil {
		c.cfg.Effort = was
	}
	return c.cfg.Effort, err
}

// setModel is SetModel with c.optMu held.
func (c *ACP) setModel(m string) error {
	c.mu.Lock()
	c.cfg.Model = m
	o := c.option("model")
	var id string
	if o != nil && m != "" && m != "default" && m != o.Current {
		id = o.ID
	}
	c.mu.Unlock()
	if id == "" {
		return nil
	}
	if err := c.setOption(id, m); errors.Is(err, errNoAnswer) {
		return fmt.Errorf("%s did not answer, so the model was not changed. If it doesn't answer messages either, choose Stop agent process in the session's menu and send your message again", c.info.Label)
	} else if err != nil {
		return err
	}
	if c.info.EffortDefault != "" {
		_ = c.applyEffort()
	}
	return nil
}

func (c *ACP) Interrupt() error {
	c.mu.Lock()
	ids := slices.Clone(c.order)
	sid, running, woke := c.sid, c.prompting, c.woke
	c.mu.Unlock()
	// The agent's requests go unanswered once it is cancelled: they are
	// answered "cancelled" first, as ACP asks.
	for _, id := range ids {
		_ = c.reply(id, Reply{Option: "deny"}, true)
	}
	c.mu.Lock()
	c.quiet = time.Now().Add(stopQuiet)
	c.mu.Unlock()
	if !c.stopTasks() && !woke {
		c.mu.Lock()
		c.quiet = time.Time{}
		c.mu.Unlock()
	}
	if woke {
		return c.stopWoken()
	}
	if !running || sid == "" {
		return nil
	}
	return c.notify("session/cancel", map[string]any{"sessionId": sid})
}

func (c *ACP) Send(in Input) error {
	c.mu.Lock()
	ids := slices.Clone(c.order)
	c.mu.Unlock()
	// A message while the agent waits for an answer turns its requests
	// down; the message is its next prompt. (Not added to the turn: an agent
	// may end the turn on a denial, OpenCode does, and drop what it had
	// been given in it.)
	for _, id := range ids {
		_ = c.reply(id, Reply{Option: "deny"}, false)
	}
	denied := len(ids) > 0
	if in.Text == "" && len(in.Images) == 0 {
		return nil
	}
	c.mu.Lock()
	if c.sid == "" {
		c.mu.Unlock()
		return errors.New(c.info.Label + " has no session")
	}
	if c.prompting {
		steer, sid := c.steer, c.sid
		c.mu.Unlock()
		if steer && !denied && c.steerTurn(sid, in) {
			return nil
		}
		c.mu.Lock()
		if c.prompting {
			c.queue = append(c.queue, in)
			c.mu.Unlock()
			return nil
		}
	}
	// (It joins what the agent is at by itself, if it is.)
	c.prompting, c.woke, c.quiet = true, false, time.Time{}
	c.mu.Unlock()
	c.sink.Status(model.StatusRunning)
	go c.prompt([]Input{in})
	return nil
}

// steerTurn adds a message to the running turn, for an agent that can
// (OpenCode's _session/steering); false if it didn't take it.
func (c *ACP) steerTurn(sid string, in Input) bool {
	res, err := c.call("_session/steering", map[string]any{"sessionId": sid, "prompt": c.promptBlocks([]Input{in}, false)}, 30*time.Second)
	if err != nil {
		return false
	}
	var r struct {
		Outcome string `json:"outcome"`
	}
	_ = json.Unmarshal(res, &r)
	return r.Outcome == "injected"
}

// prompt runs the agent's turns: one for ins, then one for whatever was
// sent meanwhile, until nothing is left.
func (c *ACP) prompt(ins []Input) {
	for len(ins) > 0 {
		c.keepEffort()
		blocks := c.promptBlocks(ins, true)
		c.mu.Lock()
		sid := c.sid
		c.turn++
		c.turnStart = time.Now()
		c.mu.Unlock()
		res, err := c.call("session/prompt", map[string]any{"sessionId": sid, "prompt": blocks}, 0)
		c.endTurn(res, err)
		c.mu.Lock()
		ins, c.queue = c.queue, nil
		if len(ins) == 0 {
			c.prompting = false
		}
		waiting := len(c.pending) > 0
		c.mu.Unlock()
		select {
		case <-c.proc.done():
			return
		default:
		}
		if len(ins) == 0 && !waiting {
			c.sink.Status(model.StatusIdle)
		}
	}
}

// promptBlocks is one prompt for the messages: their texts one after the
// other, and their images. first: it starts a turn, which takes the
// instructions if they are still to go.
func (c *ACP) promptBlocks(ins []Input, first bool) []any {
	c.mu.Lock()
	preface := ""
	if first {
		preface, c.preface = c.preface, ""
	}
	images := c.caps.Prompt.Image
	c.mu.Unlock()
	blocks := []any{}
	if preface != "" {
		// For the model, not a message of the user's (ACP's audience
		// annotation; OpenCode adds it as context of its own).
		blocks = append(blocks, map[string]any{"type": "text", "text": "Instructions for this session, from the user's settings in Collie:\n\n" + preface,
			"annotations": map[string]any{"audience": []string{"assistant"}}})
	}
	var texts []string
	var imgs []any
	for _, in := range ins {
		t := in.Text
		for _, img := range in.Images {
			path := img.Path
			if img.AgentPath != "" {
				path = img.AgentPath
			}
			if b, err := os.ReadFile(img.Path); images && err == nil && len(b) <= maxPromptImage {
				imgs = append(imgs, map[string]any{"type": "image", "mimeType": img.Mime, "data": base64.StdEncoding.EncodeToString(b)})
				continue
			}
			// It can't take images: it can read the file.
			t = strings.TrimSpace(t + "\n\n[Attached image: " + path + "]")
		}
		if t != "" {
			texts = append(texts, t)
		}
	}
	if len(texts) > 0 {
		blocks = append(blocks, map[string]any{"type": "text", "text": strings.Join(texts, "\n\n")})
	}
	return append(blocks, imgs...)
}

// maxPromptImage is the largest image sent inline in a prompt.
const maxPromptImage = 20 << 20

// endTurn closes what the turn left open and notes how it ended.
func (c *ACP) endTurn(res json.RawMessage, err error) {
	c.closeText("")
	c.mu.Lock()
	dur := time.Since(c.turnStart).Milliseconds()
	c.mu.Unlock()
	now := model.NowMs()
	r := &model.Result{DurationMs: dur}
	if err != nil {
		select {
		case <-c.proc.done():
			// The process ended; Exited says why.
			return
		default:
		}
		r.IsError, r.Status = true, "failed"
		r.Limit, r.ResetsAt = acpUsageLimit(err, time.Now())
		text, code := err.Error(), ""
		if acpAuthError(err) {
			text, code = c.signInError(err).Error(), "signin"
		} else if ae := c.cfg.AccountNotice; ae != nil {
			if n := ae(); n != "" {
				text = n
			}
		}
		c.sink.Put(&model.Item{ID: model.NewID(), Kind: model.KindError, TS: now, Done: true, Text: text, Code: code})
	} else {
		var pr struct {
			Stop string `json:"stopReason"`
		}
		_ = json.Unmarshal(res, &pr)
		// In the words the timeline and Home read a turn's end in (Codex's
		// statuses, and Claude Code's for running out of turns).
		switch pr.Stop {
		case "cancelled":
			r.Status = "interrupted"
		case "refusal":
			r.IsError, r.Status = true, "failed"
			c.sink.Put(&model.Item{ID: model.NewID(), Kind: model.KindError, TS: now, Done: true, Text: c.info.Label + " refused to go on."})
		case "max_turn_requests":
			r.IsError, r.Status = true, "error_max_turns"
		case "max_tokens":
			r.Status = "completed"
			c.sink.Put(&model.Item{ID: model.NewID(), Kind: model.KindNotice, TS: now, Done: true, Text: "The reply reached the model's output limit."})
		default: // end_turn
			r.Status = "completed"
		}
	}
	c.sink.Put(&model.Item{ID: "res-" + model.NewID(), Kind: model.KindResult, TS: now, Done: true, Result: r})
}

func (c *ACP) Reply(askID string, r Reply) error { return c.reply(askID, r, false) }

// reply answers one of the agent's requests. cancel: Collie cancelled the
// turn, so a permission request is answered "cancelled".
func (c *ACP) reply(askID string, r Reply, cancel bool) error {
	c.mu.Lock()
	a, ok := c.pending[askID]
	if ok {
		delete(c.pending, askID)
		c.order = removeStr(c.order, askID)
	}
	left := len(c.pending)
	c.mu.Unlock()
	if !ok {
		return errors.New("this request is no longer pending")
	}
	var result any
	label := ""
	switch a.kind {
	case "permission":
		var chosen *acpPermOption
		if r.Option == "deny" {
			if !cancel {
				chosen = pickOption(a.options, "reject_once", "reject_always")
			}
		} else {
			for i := range a.options {
				if a.options[i].ID == r.Option {
					chosen = &a.options[i]
				}
			}
		}
		if chosen == nil {
			result, label = map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, "Denied"
		} else {
			result = map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": chosen.ID}}
			label = chosen.Name
			if strings.HasPrefix(chosen.Kind, "reject") {
				label = "Denied" // (the timeline's word for it, whatever the agent calls it)
			}
		}
		if chosen == nil || strings.HasPrefix(chosen.Kind, "reject") {
			c.mu.Lock()
			if t := c.tools[a.tool]; t != nil {
				t.denied = true
			}
			c.mu.Unlock()
		}
	case "question":
		if r.Option == "deny" {
			action := "decline"
			if cancel {
				action = "cancel"
			}
			result, label = map[string]any{"action": action}, "Declined"
			break
		}
		content := map[string]any{}
		var parts []string
		for i, q := range a.questions {
			v := r.Answers[q.ID]
			f := a.fields[i]
			shown := r.shown(q.ID, v)
			if q.Secret && shown != "" {
				shown = secretAnswer
			}
			parts = append(parts, shown)
			if f.name == "" {
				continue
			}
			if f.custom != "" {
				var chosen, own []string
				for _, x := range v {
					if slices.ContainsFunc(q.Options, func(o model.QOption) bool { return o.Label == x }) {
						chosen = append(chosen, x)
					} else if strings.TrimSpace(x) != "" {
						own = append(own, x)
					}
				}
				if len(own) > 0 {
					content[f.custom] = strings.Join(own, "\n")
				}
				v = chosen
			}
			if val, ok := fieldValue(f, v); ok {
				content[f.name] = val
			}
		}
		result = map[string]any{"action": "accept", "content": content}
		label = strings.Join(parts, " / ")
	}
	err := c.respond(a.rpcID, result)
	c.sink.Update(askID, func(it *model.Item) {
		it.Ask.State = "answered"
		it.Ask.Answer = label
		it.Done = true
	})
	if left == 0 {
		c.answered()
	}
	return err
}

// answered: none of the agent's requests waits for the user any more.
func (c *ACP) answered() {
	c.mu.Lock()
	running, sub := c.prompting || c.woke, c.background
	c.mu.Unlock()
	if running {
		c.sink.Status(model.StatusRunning)
	} else if sub {
		c.sink.Status(model.StatusIdle) // (a sub-agent asked, after the turn)
	}
}

// cancelled closes one of the agent's requests that it withdrew.
func (c *ACP) cancelled(askID string) {
	c.mu.Lock()
	_, ok := c.pending[askID]
	delete(c.pending, askID)
	c.order = removeStr(c.order, askID)
	left := len(c.pending)
	c.mu.Unlock()
	if !ok {
		return
	}
	c.sink.Update(askID, func(it *model.Item) {
		if it.Ask.State == "pending" {
			it.Ask.State = "cancelled"
		}
		it.Done = true
	})
	if left == 0 {
		c.answered()
	}
}

func pickOption(opts []acpPermOption, kinds ...string) *acpPermOption {
	for _, k := range kinds {
		for i := range opts {
			if opts[i].Kind == k {
				return &opts[i]
			}
		}
	}
	return nil
}

// fieldValue is an answer as the form's field takes it.
func fieldValue(f acpField, v []string) (any, bool) {
	if len(f.values) > 0 {
		vs := make([]string, len(v))
		for i, x := range v {
			vs[i] = cmp.Or(f.values[x], x)
		}
		v = vs
	}
	if f.typ == "array" {
		if v == nil {
			v = []string{}
		}
		return v, true
	}
	if len(v) == 0 || v[0] == "" {
		return nil, false
	}
	s := strings.TrimSpace(v[0])
	switch f.typ {
	case "boolean":
		return s == "Yes" || strings.EqualFold(s, "true"), true
	case "integer":
		n, err := strconv.ParseInt(s, 10, 64)
		return n, err == nil
	case "number":
		n, err := strconv.ParseFloat(s, 64)
		return n, err == nil
	}
	return v[0], true
}

// ---- stdout handling ----

func (c *ACP) onLine(line []byte) {
	var m rpcMsg
	if json.Unmarshal(line, &m) != nil {
		return
	}
	switch {
	case m.Method != "" && len(m.ID) > 0:
		c.onRequest(m.ID, m.Method, m.Params)
	case m.Method != "":
		switch m.Method {
		case "session/update":
			var p struct {
				Update map[string]any `json:"update"`
			}
			if json.Unmarshal(m.Params, &p) == nil && p.Update != nil {
				c.onUpdate(p.Update)
			}
		case acpChildMethod:
			c.onChildUpdate(m.Params)
		case "$/cancel_request":
			// It no longer waits for an answer to one of its requests.
			var p struct {
				ID json.RawMessage `json:"requestId"`
			}
			if json.Unmarshal(m.Params, &p) == nil && len(p.ID) > 0 {
				c.cancelled("ask-" + strings.Trim(string(p.ID), `"`))
			}
		}
	case len(m.ID) > 0:
		id, err := strconv.ParseInt(string(m.ID), 10, 64)
		if err != nil {
			return
		}
		c.mu.Lock()
		ch := c.calls[id]
		delete(c.calls, id)
		c.mu.Unlock()
		if ch != nil {
			ch <- rpcReply{result: m.Result, err: m.Error}
		}
	}
}

func (c *ACP) onUpdate(u map[string]any) {
	if ch := c.childOf(u); ch != nil {
		c.onOwnUpdate(ch, u)
		return
	}
	kind := str(u, "sessionUpdate")
	c.mu.Lock()
	replaying := c.replaying
	c.mu.Unlock()
	if replaying {
		switch kind {
		case "available_commands_update", "config_option_update", "usage_update", "current_mode_update":
		default:
			return
		}
	}
	switch kind {
	case "agent_message_chunk", "agent_thought_chunk", "tool_call", "tool_call_update":
		c.wake(true)
		c.mu.Lock()
		c.moved, c.wokeSaid = time.Now(), true
		c.mu.Unlock()
		c.onOwnUpdate(nil, u)
	case "plan":
		c.onPlan(arr(u, "entries"), "")
	case "plan_update":
		p := obj(u, "plan")
		switch str(p, "type") {
		case "items":
			c.onPlan(arr(p, "entries"), "")
		case "markdown":
			c.onPlan(nil, str(p, "content"))
		}
	case "available_commands_update":
		caps := model.Caps{Commands: []model.Command{}}
		for _, x := range arr(u, "availableCommands") {
			cmd, ok := x.(map[string]any)
			if !ok || str(cmd, "name") == "" {
				continue
			}
			caps.Commands = append(caps.Commands, model.Command{Name: strings.TrimPrefix(str(cmd, "name"), "/"),
				Description: str(cmd, "description"), Hint: str(obj(cmd, "input"), "hint")})
		}
		c.sink.Caps(caps)
	case "config_option_update":
		var raw []json.RawMessage
		if b, err := json.Marshal(u["configOptions"]); err == nil {
			_ = json.Unmarshal(b, &raw)
		}
		c.optionsChanged(parseACPOptions(raw))
	case "current_mode_update":
		c.modeChanged(str(u, "currentModeId"))
	case "usage_update":
		used, size := int64(num(u, "used")), int64(num(u, "size"))
		cost := obj(u, "cost")
		priced := cost != nil && strings.EqualFold(str(cost, "currency"), "USD")
		var total, prev float64
		var seen, counted bool
		if priced {
			total = num(cost, "amount")
			c.mu.Lock()
			prev, seen, counted = c.cost, c.costSeen, c.costCounted
			c.cost, c.costSeen = total, true
			c.mu.Unlock()
		}
		c.sink.Meta(func(s *model.Session) {
			s.CtxUsed = used
			if size > 0 {
				s.CtxMax = size
			}
			// What it says it spent, on the session's model (it doesn't
			// say which).
			var d float64
			switch {
			case !priced:
			case !seen && counted:
				// The resumed session's total so far, which the session
				// has counted already (unless it was cut short).
				d = max(0, total-s.CostUSD)
			case !seen || total < prev:
				d = total
			default:
				d = total - prev
			}
			if d > 0 {
				addSpend(s, nil, d)
			}
		})
	case "notice":
		k := model.KindNotice
		if str(u, "severity") == "error" {
			k = model.KindError
		}
		if t := str(u, "title"); t != "" {
			c.sink.Put(&model.Item{ID: model.NewID(), Kind: k, TS: model.NowMs(), Done: true, Text: t})
		}
	case "compaction_update":
		switch str(u, "status") {
		case "completed":
			c.sink.Put(&model.Item{ID: "compact-" + str(u, "compactionId"), Kind: model.KindNotice, TS: model.NowMs(), Done: true, Text: "Context compacted"})
		case "failed":
			c.sink.Put(&model.Item{ID: "compact-" + str(u, "compactionId"), Kind: model.KindNotice, TS: model.NowMs(), Done: true,
				Text: strings.TrimSuffix("Could not compact the context: "+str(u, "error"), ": ")})
		}
	}
}

// onOwnUpdate takes what the agent (ch nil) or one of its sub-agents says
// and does.
func (c *ACP) onOwnUpdate(ch *acpChild, u map[string]any) {
	child, title, parent := "", "", ""
	if ch != nil {
		c.mu.Lock()
		child, title, parent = ch.ID, ch.Title, ch.ToolID
		c.mu.Unlock()
	}
	switch kind := str(u, "sessionUpdate"); kind {
	case "agent_message_chunk":
		c.onChunk(model.KindText, u, child, parent)
	case "agent_thought_chunk":
		c.onChunk(model.KindThinking, u, child, parent)
	case "tool_call", "tool_call_update":
		c.closeText(child)
		if t := str(u, "title"); title != "" && t != "" {
			u["title"] = strings.TrimPrefix(t, title+": ") // (it goes in that sub-agent's card)
		}
		c.onTool(u, kind == "tool_call", parent)
	}
}

// maxACPText bounds one streamed text item.
const maxACPText = 4 << 20

// onChunk streams a piece of the reply or thoughts of the agent, or of its
// sub-agent child, into the item parent.
func (c *ACP) onChunk(kind string, u map[string]any, child, parent string) {
	block := obj(u, "content")
	msg := str(u, "messageId")
	if str(block, "type") == "image" {
		c.closeText(child)
		if imgs := toolImages(c.sink, []any{block}); len(imgs) > 0 {
			c.sink.Put(&model.Item{ID: model.NewID(), Kind: model.KindText, TS: model.NowMs(), Done: true, Images: imgs, Parent: parent})
		}
		return
	}
	text := blockText(block)
	if text == "" {
		return
	}
	c.mu.Lock()
	t := c.texts[child]
	if t == nil {
		t = &acpText{}
		c.texts[child] = t
	}
	if t.id != "" && (t.kind != kind || msg != "" && t.msg != "" && msg != t.msg) {
		c.mu.Unlock()
		c.closeText(child)
		c.mu.Lock()
	}
	fresh := t.id == ""
	if fresh {
		t.id, t.kind, t.msg, t.n = model.NewID(), kind, msg, 0
		t.b.Reset()
	}
	if t.n+len(text) > maxACPText {
		c.mu.Unlock()
		return
	}
	t.n += len(text)
	if kind == model.KindText && t.b.Len() < 4096 {
		t.b.WriteString(text)
	}
	id := t.id
	c.mu.Unlock()
	if fresh {
		c.sink.Put(&model.Item{ID: id, Kind: kind, TS: model.NowMs(), Text: text, Parent: parent})
		return
	}
	c.sink.Append(id, "text", text)
}

// closeText ends the item the text of the agent ("") or a sub-agent of its
// was streaming to.
func (c *ACP) closeText(child string) {
	c.mu.Lock()
	t := c.texts[child]
	if t == nil {
		c.mu.Unlock()
		return
	}
	id, kind, text := t.id, t.kind, t.b.String()
	t.id, t.kind, t.msg, t.n = "", "", "", 0
	t.b.Reset()
	c.mu.Unlock()
	if id == "" {
		return
	}
	c.sink.Update(id, func(it *model.Item) { it.Done = true })
	if child == "" && kind == model.KindText && strings.TrimSpace(text) != "" {
		preview := truncate(text, listedMax)
		c.sink.Meta(func(s *model.Session) { s.Preview = preview })
	}
}

// blockText is the text of a content block: a text block's, a resource's,
// a link's name.
func blockText(b map[string]any) string {
	switch str(b, "type") {
	case "text":
		return str(b, "text")
	case "resource":
		return str(obj(b, "resource"), "text")
	case "resource_link":
		return orDefault(str(b, "title"), str(b, "name")) + " (" + str(b, "uri") + ")"
	}
	return ""
}

func (c *ACP) onPlan(entries []any, text string) {
	var steps []model.PlanStep
	for _, x := range entries {
		e, ok := x.(map[string]any)
		if !ok {
			continue
		}
		st := str(e, "status")
		if st == "in_progress" {
			st = "inProgress"
		}
		steps = append(steps, model.PlanStep{Step: str(e, "content"), Status: st})
	}
	c.closeText("")
	c.mu.Lock()
	id := fmt.Sprintf("plan-%d", c.turn)
	c.mu.Unlock()
	c.sink.Put(&model.Item{ID: id, Kind: model.KindPlan, TS: model.NowMs(), Done: true, Text: text, Plan: steps})
}

// onTool takes a tool call, or news of one (in the item parent, for a
// sub-agent's).
func (c *ACP) onTool(u map[string]any, created bool, parent string) {
	id := str(u, "toolCallId")
	if id == "" {
		return
	}
	c.mu.Lock()
	if c.finished[id] {
		c.mu.Unlock()
		return
	}
	t := c.tools[id]
	if t == nil {
		t = &acpTool{id: id, status: "pending", cwd: c.cfg.Cwd}
		c.tools[id] = t
	}
	t.merge(u, c.sink)
	name, input, out, diff, status := t.view()
	imgs := slices.Clone(t.images)
	done := status != "running"
	if done {
		delete(c.tools, id)
		c.finished[id] = true
	}
	c.mu.Unlock()
	c.toolStarted(id, u)
	itemID := "tool-" + id
	fill := func(it *model.Item) {
		if it.Tool == nil {
			it.Tool = &model.Tool{}
		}
		if it.Parent == "" {
			it.Parent = parent
		}
		it.Tool.Name, it.Tool.Input, it.Tool.Status = name, input, status
		it.Tool.Output = clip(out)
		it.Tool.Diff = diff
		if len(imgs) > 0 {
			it.Images = imgs
		}
		it.Done = done
	}
	if !created && c.sink.Update(itemID, fill) {
		return
	}
	it := &model.Item{ID: itemID, Kind: model.KindTool, TS: model.NowMs(), Parent: parent}
	fill(it)
	c.sink.Put(it)
}

// merge takes what a tool_call or tool_call_update says (the fields it
// has; content replaces the content before).
func (t *acpTool) merge(u map[string]any, s Sink) {
	if v := str(u, "title"); v != "" {
		t.title = v
	}
	if v := str(u, "kind"); v != "" {
		t.kind = v
	}
	if v := str(u, "name"); v != "" {
		t.name = v
	}
	if v := str(u, "status"); v != "" {
		t.status = v
	}
	if in, ok := u["rawInput"].(map[string]any); ok {
		t.input = in
	}
	if locs := arr(u, "locations"); locs != nil {
		t.paths = nil
		for _, x := range locs {
			if l, ok := x.(map[string]any); ok && str(l, "path") != "" {
				t.paths = append(t.paths, str(l, "path"))
			}
		}
	}
	if content, ok := u["content"].([]any); ok {
		var texts []string
		var blocks []any
		t.diffs, t.files = nil, nil
		for _, x := range content {
			ci, ok := x.(map[string]any)
			if !ok {
				continue
			}
			switch str(ci, "type") {
			case "content":
				b := obj(ci, "content")
				if str(b, "type") == "image" {
					blocks = append(blocks, b)
				} else if txt := blockText(b); txt != "" {
					texts = append(texts, txt)
				}
			case "diff":
				path := str(ci, "path")
				old, isOld := ci["oldText"].(string)
				t.files = append(t.files, path)
				t.diffs = append(t.diffs, unifiedDiff(relPath(t.cwd, path), old, str(ci, "newText"), !isOld))
			}
		}
		t.output = strings.Join(texts, "\n")
		if len(blocks) > 0 && t.status == "completed" {
			t.images = toolImages(s, blocks)
		}
	}
	if t.output == "" {
		if out := rawOutputText(u["rawOutput"]); out != "" {
			t.output = out
		}
	}
}

// relPath is path from dir, if it is inside it.
func relPath(dir, path string) string {
	if dir == "" || !filepath.IsAbs(path) {
		return path
	}
	if r, err := filepath.Rel(dir, path); err == nil && r != "." && !strings.HasPrefix(r, "../") && r != ".." {
		return r
	}
	return path
}

// rawOutputText is what a tool's raw output says, when it gives no content.
func rawOutputText(v any) string {
	switch o := v.(type) {
	case string:
		return o
	case map[string]any:
		for _, k := range []string{"output", "stdout", "result", "error", "message"} {
			if s, ok := o[k].(string); ok && s != "" {
				return s
			}
		}
		if _, meta := o["metadata"]; meta && len(o) == 1 {
			return "" // (OpenCode's, for itself)
		}
		if len(o) > 0 {
			b, _ := json.MarshalIndent(o, "", "  ")
			return string(b)
		}
	}
	return ""
}

// view is the tool call as the timeline shows it: under the names Collie
// shows Claude Code's tools by, with their inputs, where ACP's kind says
// what it is.
func (t *acpTool) view() (name string, input json.RawMessage, output, diff string, status string) {
	in := t.input
	pick := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := in[k].(string); ok && s != "" {
				return s
			}
		}
		return ""
	}
	path := pick("file_path", "filePath", "path", "file", "absolute_path")
	if path == "" && len(t.paths) > 0 {
		path = t.paths[0]
	}
	var v map[string]any
	tool := strings.ToLower(t.name)
	switch {
	case len(t.diffs) > 0:
		name, v = "Patch", map[string]any{"files": t.files}
		diff = strings.Join(t.diffs, "")
	case tool == "todowrite" && in["todos"] != nil:
		name, v = "TodoWrite", map[string]any{"todos": in["todos"]}
	case tool == "task" || tool == "subagent":
		name, v = "Agent", map[string]any{"description": pick("description"), "prompt": pick("prompt"), "subagent_type": pick("subagent_type", "subagentType", "agent")}
	case tool == "websearch" && pick("query") != "":
		name, v = "WebSearch", map[string]any{"query": pick("query")}
	case tool == "skill":
		name, v = "Skill", map[string]any{"skill": pick("name", "skill")}
	case tool == "question" || tool == "ask_question":
		// OpenCode's and Antigravity's: its question card says it all.
		name, v = "AskUserQuestion", map[string]any{"questions": in["questions"]}
	case t.kind == "edit" && path != "" && pick("content") != "" && pick("oldString", "old_string") == "":
		name, v = "Write", map[string]any{"file_path": path, "content": pick("content")}
	case t.kind == "edit" && path != "" && (pick("oldString", "old_string") != "" || pick("newString", "new_string") != ""):
		name, v = "Edit", map[string]any{"file_path": path, "old_string": pick("oldString", "old_string"), "new_string": pick("newString", "new_string")}
	case t.kind == "execute":
		cmd := pick("command", "cmd", "commandLine", "script")
		if args, ok := in["command"].([]any); ok && cmd == "" {
			var parts []string
			for _, a := range args {
				parts = append(parts, fmt.Sprint(a))
			}
			cmd = strings.Join(parts, " ")
		}
		name, v = "Bash", map[string]any{"command": cleanCommand(orDefault(cmd, t.title))}
	case t.kind == "read" && path != "":
		name, v = "Read", map[string]any{"file_path": path}
	case (t.kind == "edit" || t.kind == "delete" || t.kind == "move") && path != "":
		name, v = "Edit", map[string]any{"file_path": path}
	case t.kind == "search":
		v = map[string]any{"pattern": orDefault(pick("pattern", "query", "regex", "glob"), t.title)}
		if p := pick("path", "directory", "dir"); p != "" {
			v["path"] = p
		}
		name = "Grep"
	case t.kind == "fetch" && pick("url") != "":
		name, v = "WebFetch", map[string]any{"url": pick("url")}
	case t.kind == "fetch" && pick("query") != "":
		name, v = "WebSearch", map[string]any{"query": pick("query")}
	default:
		name = orDefault(t.name, orDefault(t.title, "Tool"))
		// Collie's own MCP tools, as the agent names them (OpenCode
		// collie_show_media, Antigravity mcp_collie_show_media).
		for _, pre := range []string{"collie_", "mcp_collie_"} {
			if rest, ok := strings.CutPrefix(name, pre); ok {
				name = "mcp__collie__" + rest
				break
			}
		}
		v = map[string]any{}
		for k, x := range in {
			v[k] = x
		}
		if t.title != "" && t.title != name {
			v["description"] = t.title
		}
	}
	input = mustJSON(v)
	output = t.output
	switch t.status {
	case "completed":
		status = "ok"
	case "failed":
		status = "error"
		if t.denied {
			status = "denied"
		}
	default:
		status = "running"
	}
	return
}

// asked is the input of the tool call as its approval shows it: view's, and
// whatever else the agent gave for it, under the agent's own names. With a
// diff, that says what changes in the file.
func (t *acpTool) asked(view json.RawMessage, diff bool) json.RawMessage {
	var v map[string]any
	if json.Unmarshal(view, &v) != nil || v == nil {
		return view
	}
	said := []any{}
	for _, x := range v {
		said = append(said, x)
	}
	for _, f := range t.files {
		said = append(said, f)
	}
	for k, x := range t.input {
		if _, there := v[k]; there || x == nil || x == "" {
			continue
		}
		if slices.ContainsFunc(said, func(y any) bool { return reflect.DeepEqual(x, y) }) {
			continue
		}
		if diff && slices.Contains([]string{"content", "oldString", "old_string", "newString", "new_string", "diff", "patch"}, k) {
			continue
		}
		v[k] = x
	}
	return mustJSON(v)
}

func (c *ACP) onRequest(id json.RawMessage, method string, raw json.RawMessage) {
	var p map[string]any
	_ = json.Unmarshal(raw, &p)
	askID := "ask-" + strings.Trim(string(id), `"`)
	switch method {
	case "session/request_permission":
		c.onPermission(id, askID, p)
	case "elicitation/create":
		c.onElicitation(id, askID, p)
	default:
		// fs/*, terminal/*: Collie declared none of them.
		_ = c.respondError(id, -32601, method+" is not supported by Collie")
	}
}

func (c *ACP) onPermission(id json.RawMessage, askID string, p map[string]any) {
	tc := obj(p, "toolCall")
	var opts []acpPermOption
	if b, err := json.Marshal(p["options"]); err == nil {
		_ = json.Unmarshal(b, &opts)
	}
	tid := str(tc, "toolCallId")
	c.mu.Lock()
	t := c.tools[tid]
	if t == nil {
		t = &acpTool{id: tid, status: "pending", cwd: c.cfg.Cwd}
		if tid != "" {
			c.tools[tid] = t
		}
	}
	t.merge(tc, c.sink)
	name, input, _, diff, _ := t.view()
	input = t.asked(input, diff != "")
	title := t.title
	said := "" // what the request itself says of it
	if tc["content"] != nil && t.output != title {
		said = t.output
	}
	bypass := c.cfg.Mode == "bypassPermissions"
	c.mu.Unlock()
	if bypass {
		// Collie answers yes for the user, once each time.
		if o := pickOption(opts, "allow_once", "allow_always"); o != nil {
			_ = c.respond(id, map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": o.ID}})
			return
		}
	}
	child, parent := c.asks(p)
	c.closeText(child)
	ask := &model.Ask{State: "pending", Tool: name, Input: input, Title: title}
	if diff != "" {
		ask.Body, ask.BodyKind = diff, "diff"
	} else if said != "" {
		ask.Body, ask.BodyKind = said, "code"
	}
	for _, o := range opts {
		op := model.Option{ID: o.ID, Label: o.Name}
		switch o.Kind {
		case "allow_once":
			op.Style = "primary"
		case "reject_once", "reject_always":
			op.Style = "danger"
		}
		ask.Options = append(ask.Options, op)
	}
	if len(ask.Options) == 0 {
		_ = c.respond(id, map[string]any{"outcome": map[string]any{"outcome": "cancelled"}})
		return
	}
	c.mu.Lock()
	c.pending[askID] = &acpAsk{rpcID: id, kind: "permission", tool: tid, options: opts}
	c.order = append(c.order, askID)
	c.mu.Unlock()
	c.sink.Put(&model.Item{ID: askID, Kind: model.KindApproval, TS: model.NowMs(), Ask: ask, Parent: parent})
	c.sink.Status(model.StatusWaiting)
}

// onElicitation asks the user the questions of a form the agent sends (a
// question tool, say). A link to open is declined: the user can't follow
// it from here.
func (c *ACP) onElicitation(id json.RawMessage, askID string, p map[string]any) {
	if str(p, "mode") != "form" {
		_ = c.respond(id, map[string]any{"action": "decline"})
		msg := "The agent asked to open a link, which Collie declined."
		if u := str(p, "url"); u != "" {
			msg = "The agent asked to open " + u + ", which Collie declined."
		}
		c.sink.Put(&model.Item{ID: model.NewID(), Kind: model.KindNotice, TS: model.NowMs(), Done: true, Text: msg})
		return
	}
	schema := obj(p, "requestedSchema")
	props := obj(schema, "properties")
	a := &acpAsk{rpcID: id, kind: "question"}
	// The fields in the schema's order where it has one: JSON objects have
	// none, so they are taken by "required" first, then by name.
	var names []string
	for _, x := range arr(schema, "required") {
		if n, ok := x.(string); ok && props[n] != nil && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	var rest []string
	for n := range props {
		if !slices.Contains(names, n) {
			rest = append(rest, n)
		}
	}
	slices.Sort(rest)
	names = append(names, rest...)
	enum := func(m map[string]any) bool {
		return len(arr(m, "enum")) > 0 || len(arr(m, "oneOf")) > 0 || len(arr(m, "anyOf")) > 0
	}
	// A free text field named after a choice's ("q0_custom", "q1_other")
	// is that choice's "other" answer.
	customOf := map[string]string{}
	for _, n := range names {
		ps, _ := props[n].(map[string]any)
		if !enum(ps) && !enum(obj(ps, "items")) {
			continue
		}
		for _, suffix := range []string{"_custom", "_other"} {
			if cs, _ := props[n+suffix].(map[string]any); cs != nil && str(cs, "type") == "string" && !enum(cs) {
				customOf[n] = n + suffix
				break
			}
		}
	}
	var shown []string
	for _, n := range names {
		if !slices.Contains(slices.Collect(maps.Values(customOf)), n) {
			shown = append(shown, n)
		}
	}
	names = shown
	for i, n := range names {
		ps, _ := props[n].(map[string]any)
		f := acpField{name: n, typ: str(ps, "type"), custom: customOf[n]}
		// The title is a header over the description, or the question
		// itself when there is no description.
		q := model.Question{ID: strconv.Itoa(i), Header: str(ps, "title"), Question: str(ps, "description")}
		if q.Question == "" || q.Question == q.Header {
			q.Header, q.Question = "", orDefault(q.Header, orDefault(str(p, "message"), n))
		}
		addEnum := func(m map[string]any) {
			for _, x := range arr(m, "enum") {
				if s, ok := x.(string); ok {
					q.Options = append(q.Options, model.QOption{Label: s})
				}
			}
			// A choice is shown by its title, and answered with its value.
			for _, x := range append(arr(m, "oneOf"), arr(m, "anyOf")...) {
				o, ok := x.(map[string]any)
				if !ok || str(o, "const") == "" {
					continue
				}
				v := str(o, "const")
				label := orDefault(str(o, "title"), v)
				if label != v && !slices.ContainsFunc(q.Options, func(o model.QOption) bool { return o.Label == label }) {
					if f.values == nil {
						f.values = map[string]string{}
					}
					f.values[label] = v
				} else {
					label = v
				}
				q.Options = append(q.Options, model.QOption{Label: label, Description: str(o, "description")})
			}
		}
		switch f.typ {
		case "boolean":
			f.yesNo = true
			q.Options = []model.QOption{{Label: "Yes"}, {Label: "No"}}
		case "array":
			q.Multi = true
			addEnum(obj(ps, "items"))
		default:
			addEnum(ps)
			q.Secret = str(ps, "format") == "password"
		}
		if len(q.Options) == 0 || f.custom != "" {
			q.Other = true
		}
		a.questions = append(a.questions, q)
		a.fields = append(a.fields, f)
	}
	if len(a.questions) == 0 {
		// Nothing to ask: a confirmation.
		a.questions = []model.Question{{ID: "0", Question: orDefault(str(p, "message"), "Go on?"), Options: []model.QOption{{Label: "Yes"}}}}
		a.fields = []acpField{{name: "", typ: "confirm"}}
	}
	child, parent := c.asks(p)
	c.closeText(child)
	c.mu.Lock()
	c.pending[askID] = a
	c.order = append(c.order, askID)
	c.mu.Unlock()
	c.sink.Put(&model.Item{ID: askID, Kind: model.KindQuestion, TS: model.NowMs(), Parent: parent,
		Ask: &model.Ask{State: "pending", Title: str(p, "message"), Questions: a.questions}})
	c.sink.Status(model.StatusWaiting)
}
