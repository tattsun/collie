// Package agent drives coding agent CLIs (Claude Code, Codex) over their
// machine-readable stdio protocols and translates their events into the
// normalized model.Item timeline.
package agent

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// ErrClosed is what Start returns when Close came first. Close can come
// from another goroutine at any time, even before Start has the process;
// a process Start started anyway is stopped again.
var ErrClosed = errors.New("the agent was stopped while it was starting")

// Sink receives timeline and status updates from a driver. Implementations
// must be safe for concurrent use.
type Sink interface {
	// Put inserts the item, or replaces an existing item with the same id.
	Put(it *model.Item)
	// Update mutates an existing item. Returns false if it does not exist.
	Update(id string, fn func(*model.Item)) bool
	// Append streams text onto an item field ("text" or "output").
	Append(id, field, text string)
	// Status reports the agent state (model.Status*).
	Status(status string)
	// Meta mutates session metadata (model, agent ref, cost...). What lists
	// show of the agent's words (Preview, Tasks) comes whole, up to
	// listedMax: the sink masks the secrets in it before cutting it short.
	Meta(fn func(*model.Session))
	// Caps reports slash commands / models the agent supports.
	Caps(c model.Caps)
	// Usage reports the agent account's plan usage. Windows it leaves out
	// keep their last known value.
	Usage(u model.Usage)
	// Exited is called once when the agent process ends.
	Exited(err error)
	// Blob stores an image the agent saw (a screenshot in a tool's result,
	// say) and returns its upload name, or "" if it was not kept.
	Blob(data []byte) string
}

type Config struct {
	Bin    string
	Cwd    string
	Model  string
	Effort string
	Mode   string
	Ref    string // agent conversation id to create / resume
	Resume bool
	// Wrap, when set, rewrites the command line to run elsewhere (inside the
	// project's container) and returns a function that signals the real
	// process there; signals to the local client would not reach it.
	Wrap func(argv []string, dir string) ([]string, func(sig string))
	// ExtraArgs are appended to the agent's command line.
	ExtraArgs []string
	// Env is added to the server's environment for an agent that runs
	// here (Wrap unset); a container gets its own.
	Env []string
	// Instructions are added to the agent's system prompt (Claude's
	// --append-system-prompt, Codex's developer instructions), leaving the
	// user's messages and the project's files as they are.
	Instructions string
	// AccountNotice, if set, is asked when a turn fails: a notice that
	// explains the failure by the state of the user's account (an AWS
	// sign-in that has ended, say), shown instead of the agent's own
	// error text. "" when the account is fine.
	AccountNotice func() string
	// CodexRefused, if set, is called when OpenAI refuses a Codex
	// agent's credentials (HTTP 401): the notice to show instead of the
	// agent's error text (see codexRefusedNotice for when it isn't set).
	CodexRefused func() string
	// MCP, if set, is an MCP server the agent gets for the session
	// (Collie's tools), for agents that take it from their client (ACP).
	MCP *MCPServer
	// AuthMethod, if set and the agent offers it, is the ACP sign-in
	// method Collie asks for as it starts (a Gemini API key, say).
	AuthMethod string
	// SignIn, if set, says how to sign the agent in when it reports that
	// it isn't (instead of ACPAgent.SignIn).
	SignIn string
	// ToTakeOver, if set, is asked when the agent doesn't know the
	// conversation it is to go on with: how many of those made with its
	// earlier version it has yet to take over (OpenCode 2 does so in the
	// background as it starts), this one perhaps among them.
	ToTakeOver func() (int, error)
}

// MCPServer is an MCP server an agent starts on stdio.
type MCPServer struct {
	Name    string
	Command string // absolute, where the agent runs
	Args    []string
}

type Image struct {
	Path      string // on the server
	AgentPath string // as seen by the agent, if different (container)
	Mime      string
}

type Input struct {
	ItemID string // id of the user item already on the timeline
	Text   string
	Images []Image
}

type Reply struct {
	Option  string              `json:"option"`
	Answers map[string][]string `json:"answers"`
	Text    string              `json:"text"`
	// Note, on answers to a question, tells the agent more about them
	// (that the user's Home agent gave them, say) where its protocol has
	// room for it: Claude's annotations, a "user_note:" answer for Codex.
	// Only Collie sets it, never the web app.
	Note string `json:"-"`
	// Shown are the answers as the timeline is to have them, where Collie
	// masked the choices it shows (session/asked.go). Never the web app's.
	Shown map[string][]string `json:"-"`
}

// shown is an answer v to the question qid, for the timeline.
func (r Reply) shown(qid string, v []string) string {
	if s, ok := r.Shown[qid]; ok {
		v = s
	}
	return strings.Join(v, ", ")
}

type Driver interface {
	Start() error
	Send(in Input) error
	Interrupt() error
	Reply(askID string, r Reply) error
	SetMode(mode string) error
	// Close stops the agent and waits for it to exit. It may come from
	// another goroutine while Start runs: Start then fails (ErrClosed if
	// Close came before it had the process) and leaves nothing running.
	Close()
	Done() <-chan struct{}
}

// TaskStopper is a driver that can stop one of the agent's background
// tasks (model.Session.Tasks).
type TaskStopper interface {
	StopTask(id string) error
}

// MCPSigner is a driver that can sign its agent in to an MCP server that
// asks the user to sign in (OAuth) before the agent can use it
// (model.Session.MCPAuth). The user signs in in their own browser.
type MCPSigner interface {
	// MCPSignIn starts signing in to server. redirect is the page the
	// browser should come back to; a server that doesn't take it sends the
	// browser to localhost instead (MCPAuth.Local).
	MCPSignIn(server, redirect string) (MCPAuth, error)
	// MCPFinish finishes signing in with the address the browser came back
	// to, and connects the agent to the server.
	MCPFinish(server, callback string) error
	// MCPReconnect connects the agent to a server whose sign-in ended in
	// the browser (MCPAuth.NoCallback), or fails with ErrMCPSignedOut.
	MCPReconnect(server string) error
}

// ErrMCPSignedOut: the server still asks for a sign-in.
var ErrMCPSignedOut = errors.New("it isn't connected yet: finish on the page that opened, then try again")

// MCPAuth is a sign-in to an MCP server that has started.
type MCPAuth struct {
	// URL is the page to open in the browser; "" when the agent could
	// connect without one after all (a sign-in made elsewhere).
	URL string
	// State identifies the sign-in in the address the browser comes back
	// to.
	State string
	// Local: the browser comes back to localhost (the agent's machine)
	// rather than the redirect asked for, and fails to load it there; the
	// user pastes that address back.
	Local bool
	// NoCallback: the sign-in ends in the browser; nothing comes back
	// (a connector signed in on the agent's own site).
	NoCallback bool
}

// Names are the agents Collie runs, in the order they are offered.
var Names = []string{"claude", "codex", "antigravity", "opencode"}

// Known reports whether name is one of the agents Collie runs.
func Known(name string) bool { return slices.Contains(Names, name) }

// Label is an agent's name as shown.
func Label(name string) string {
	switch name {
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	}
	if a, ok := ACPAgents[name]; ok {
		return a.Label
	}
	return name
}

// Modes lists the permission modes offered for each agent.
var Modes = map[string][]ModeInfo{
	// The first mode is the default in the UI (see DefaultMode).
	"claude": {
		{ID: "auto", Label: "Auto (classifier)"},
		{ID: "default", Label: "Ask before edits & commands"},
		{ID: "acceptEdits", Label: "Auto-accept edits"},
		{ID: "plan", Label: "Plan mode"},
		{ID: "bypassPermissions", Label: "Bypass all permissions"},
	},
	"codex": {
		{ID: "auto", Label: "Auto (workspace write, ask to escalate)"},
		{ID: "untrusted", Label: "Ask for untrusted commands"},
		{ID: "read-only", Label: "Read only"},
		{ID: "full", Label: "Full access (no sandbox)"},
	},
	// The ACP agents decide themselves what they ask permission for (by
	// their own settings); Collie either asks the user, or answers yes for
	// them. Plan mode is the agent's own.
	"antigravity": {
		{ID: "default", Label: "Ask when its own settings say to"},
		{ID: "acceptEdits", Label: "Auto-accept edits"},
		{ID: "auto", Label: "Auto (asks before irreversible actions)"},
		{ID: "plan", Label: "Plan mode"},
		{ID: "bypassPermissions", Label: "Bypass all permissions"},
	},
	"opencode": {
		{ID: "default", Label: "Ask when its own settings say to"},
		{ID: "plan", Label: "Plan mode"},
		{ID: "bypassPermissions", Label: "Bypass all permissions"},
	},
}

// Efforts lists the reasoning efforts each agent takes, lowest first ("" is
// the agent's own default). A model may take more: Codex lists each
// model's own (model.ModelOpt.Efforts: "max", and "ultra" on some), and
// those count too once a user's Codex has reported them; this list is what
// all of its models take.
var Efforts = map[string][]string{
	"claude": {"low", "medium", "high", "xhigh", "max"},
	"codex":  {"low", "medium", "high", "xhigh"},
	// Antigravity's thinking levels (Low … Max, "Extra" being xhigh).
	"antigravity": {"low", "medium", "high", "xhigh"},
	// OpenCode's are each model's own, some of these or none: this list is
	// for a model whose own aren't known yet. One that turns out not to
	// take the effort runs at its default (ACP.applyEffort).
	"opencode": {"none", "minimal", "low", "medium", "high", "xhigh", "max"},
}

type ModeInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// DefaultMode is the mode a session starts in when none is chosen: auto
// for Claude Code and Codex, asking for the ACP agents. Claude Code falls
// back to asking by itself when auto mode is not available for the
// account or model.
func DefaultMode(agent string) string {
	if m := Modes[agent]; len(m) > 0 {
		return m[0].ID
	}
	return ""
}

// ---- process plumbing shared by the drivers ----

type proc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	wmu    sync.Mutex
	done   chan struct{}
	stderr *tailBuffer
	err    error
	kill   func(sig string) // remote signaller (container), may be nil
	// fault is why Collie stopped reading the agent's output (a line too
	// long, or one it could not handle). Set before done is closed.
	fault error
}

// maxLine bounds one line of an agent's output. Lines carry whole tool
// results, but Collie clips those far below this. Anything longer is an
// agent, or a process in its container writing to its stdout, trying to
// make Collie hold it all in memory.
const maxLine = 32 << 20

var errLineTooLong = fmt.Errorf("it printed a line longer than %d MB", maxLine>>20)

// readLine reads one line (with its newline) of at most max bytes.
func readLine(r *bufio.Reader, max int) ([]byte, error) {
	var line []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(line)+len(frag) > max {
			return nil, errLineTooLong
		}
		line = append(line, frag...)
		if err != bufio.ErrBufferFull {
			return line, err
		}
	}
}

// handleLine runs a driver's line handler. What an agent prints is not
// trusted (any process in its container can write to its stdout), so a
// line the handler chokes on stops that agent, never Collie.
func handleLine(onLine func([]byte), line []byte) (err error) {
	defer func() {
		if e := recover(); e != nil {
			log.Printf("agent output: panic: %v\n%s", e, debug.Stack())
			err = fmt.Errorf("Collie could not handle its output (%v)", e)
		}
	}()
	onLine(line)
	return nil
}

func startProc(cfg Config, bin string, args []string, onLine func([]byte)) (*proc, error) {
	argv := append([]string{bin}, args...)
	var kill func(string)
	if cfg.Wrap != nil {
		argv, kill = cfg.Wrap(argv, cfg.Cwd)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = cfg.Cwd
	if _, err := os.Stat(cfg.Cwd); err != nil {
		cmd.Dir = ""
	}
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	if cfg.Wrap == nil {
		cmd.Env = append(cmd.Env, cfg.Env...)
	}
	cmd.SysProcAttr = procAttr()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	p := &proc{cmd: cmd, stdin: stdin, done: make(chan struct{}), stderr: &tailBuffer{max: 8 << 10}, kill: kill}
	cmd.Stderr = p.stderr
	if err := cmd.Start(); err != nil {
		if cfg.Wrap == nil && (errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist)) {
			// On the host, the agent is the server user's own install.
			return nil, fmt.Errorf("%s is not installed for the server user, or not on the PATH Collie was installed with: see “Host-run projects” in docs/setup.md", argv[0])
		}
		return nil, fmt.Errorf("start %s: %w", argv[0], err)
	}
	go func() {
		r := bufio.NewReaderSize(stdout, 1<<16)
		for {
			line, err := readLine(r, maxLine)
			if len(line) > 1 {
				if herr := handleLine(onLine, line); herr != nil {
					err = herr
				}
			}
			if err != nil {
				if err != io.EOF && !errors.Is(err, os.ErrClosed) {
					p.stop(err)
				}
				break
			}
		}
		p.err = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

// stop ends an agent whose output Collie gave up on.
func (p *proc) stop(why error) {
	p.fault = why
	log.Printf("agent %s: stopping it: %v", p.cmd.Path, why)
	p.wmu.Lock()
	_ = p.stdin.Close()
	p.wmu.Unlock()
	p.signal("KILL", syscall.SIGKILL)
}

func (p *proc) writeJSON(v any) error {
	if p == nil {
		return errors.New("agent process is not running")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	p.wmu.Lock()
	defer p.wmu.Unlock()
	select {
	case <-p.done:
		return errors.New("agent process has exited")
	default:
	}
	_, err = p.stdin.Write(b)
	return err
}

// procHolder is a driver's agent process, for the goroutines that use it:
// Close can come from another one at any time, even while Start is still
// starting the process.
type procHolder struct {
	mu     sync.Mutex
	p      *proc
	closed bool
}

// set makes p the driver's process, unless Close came first: then it
// stops p and returns ErrClosed.
func (h *procHolder) set(p *proc) error {
	h.mu.Lock()
	closed := h.closed
	if !closed {
		h.p = p
	}
	h.mu.Unlock()
	if closed {
		p.close()
		return ErrClosed
	}
	return nil
}

// get is the process, nil until Start has one.
func (h *procHolder) get() *proc {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.p
}

// done is closed when the process has exited (never before Start has one).
func (h *procHolder) done() <-chan struct{} {
	if p := h.get(); p != nil {
		return p.done
	}
	return nil
}

// close stops the process, and any that Start gets after it.
func (h *procHolder) close() {
	h.mu.Lock()
	h.closed = true
	p := h.p
	h.mu.Unlock()
	if p != nil {
		p.close()
	}
}

// close asks the process to exit by closing stdin, then escalates.
func (p *proc) close() {
	p.wmu.Lock()
	_ = p.stdin.Close()
	p.wmu.Unlock()
	select {
	case <-p.done:
		return
	case <-time.After(2 * time.Second):
	}
	p.signal("TERM", syscall.SIGTERM)
	select {
	case <-p.done:
		return
	case <-time.After(3 * time.Second):
	}
	p.signal("KILL", syscall.SIGKILL)
	select {
	case <-p.done:
	case <-time.After(10 * time.Second):
	}
}

func (p *proc) signal(name string, sig syscall.Signal) {
	if p.kill != nil {
		p.kill(name)
	}
	if p.cmd.Process == nil {
		return
	}
	pgid := p.cmd.Process.Pid
	_ = syscall.Kill(-pgid, sig)
	if sig != syscall.SIGKILL {
		return
	}
	// A process the agent was forking as the group got the signal can
	// come out of fork without it (macOS lets it; Linux doesn't), and
	// would hold the agent's output open. Kill the group again until the
	// agent is done. The group id stays the agent's while any of them is
	// left, so it can't belong to anything else.
	go func() {
		for range 50 {
			select {
			case <-p.done:
				return
			case <-time.After(100 * time.Millisecond):
			}
			if syscall.Kill(-pgid, syscall.SIGKILL) != nil {
				return // (nothing left in the group)
			}
		}
	}()
}

func (p *proc) exitError() error {
	if p.fault != nil {
		return fmt.Errorf("Collie stopped the agent: %w", p.fault)
	}
	tail := strings.TrimSpace(p.stderr.String())
	if p.err == nil && tail == "" {
		return nil
	}
	e := newExitError(p.err, tail)
	e.Stderr = lastLines(e.Stderr, 12)
	return e
}

type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (t *tailBuffer) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(b), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

func lastLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// ---- small helpers ----

const maxOutput = 48 << 10

// clip keeps the head and tail of very long tool output.
func clip(s string) string {
	if len(s) <= maxOutput {
		return s
	}
	head := s[:maxOutput*2/3]
	tail := s[len(s)-maxOutput/3:]
	return head + fmt.Sprintf("\n\n… %d bytes omitted …\n\n", len(s)-len(head)-len(tail)) + tail
}

// maxToolImages caps how many images of one tool result are kept.
const maxToolImages = 8

// toolImages stores the images in a tool result's content blocks, in
// Claude's ({"type":"image","source":{"type":"base64","data":…}}) or MCP's
// ({"type":"image","data":…,"mimeType":…}) form, and returns their names.
func toolImages(s Sink, content any) []string {
	blocks, _ := content.([]any)
	var out []string
	for _, x := range blocks {
		b, ok := x.(map[string]any)
		if !ok || str(b, "type") != "image" || len(out) == maxToolImages {
			continue
		}
		data := str(b, "data")
		if src := obj(b, "source"); src != nil && str(src, "type") == "base64" {
			data = str(src, "data")
		}
		if data == "" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			continue
		}
		if name := s.Blob(raw); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// plainJSON is v as JSON to read, with < > & as they are.
func plainJSON(v any) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSpace(b.String())
}

func str(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return ""
}

func num(m map[string]any, k string) float64 {
	if v, ok := m[k].(float64); ok {
		return v
	}
	return 0
}

func obj(m map[string]any, k string) map[string]any {
	if v, ok := m[k].(map[string]any); ok {
		return v
	}
	return nil
}

func arr(m map[string]any, k string) []any {
	if v, ok := m[k].([]any); ok {
		return v
	}
	return nil
}

// listedMax bounds what goes to Sink.Meta to be shown in lists.
const listedMax = 4 << 10

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
