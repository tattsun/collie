package session

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// Runtime is the live state of one session: its timeline (loaded lazily)
// and, while running, the agent driver.
type Runtime struct {
	m  *Manager
	id string

	mu       sync.Mutex
	items    []*model.Item
	idx      map[string]int
	loaded   bool
	drv      agent.Driver
	cur      *sink // the driver's
	gen      int
	startGen int
	closing  bool
	// stops counts Collie's stops (markStopping), and startWhy says why
	// the last one since a start began was made: a stop that comes while
	// the agent's container starts ends that start (startDriver).
	stops    int
	startWhy string
	// stopWhy is why Collie is stopping the agent with its container, for
	// the session to tell if it was at work (see interruptedText), and
	// stopBy who did it, if someone did.
	stopWhy    string
	stopBy     string
	oom        oomBase // the container's OOM kill count when the agent started
	lastActive time.Time
	caps       model.Caps
	// awsStale: a turn failed for want of AWS credentials (see awssso.go).
	awsStale bool
	// codexAt: when the owner's Codex login was written (ms, 0: none) as
	// their Codex agent in a container started (codexOwn), which keeps
	// what it read then (see codexlogin.go).
	codexAt  int64
	codexOwn bool
	// signInFP: the owner's Antigravity or OpenCode sign-in as their agent
	// of that kind in a container started (signInOwn), which keeps what it
	// read then (see agentsignin.go).
	signInFP  string
	signInOwn bool
	// openCodeTokens: the owner's OpenCode sign-ins' tokens as last passed
	// on to the agent (shareOpenCodeTokens).
	openCodeTokens string
	// Who sent the messages since the agent's last turn ended: the user's
	// Home agent, someone else (see endTurn).
	sentHome, sentOther bool
	// act: what the agent does now, going on the session (activity.go).
	act activityState

	queue chan delivery
	once  sync.Once
}

// queued is input waiting for the agent, with the files attached to it
// (copied for the agent on delivery, see stageInput).
type queued struct {
	agent.Input
	files []model.File
}

// delivery is a message for the worker; sent, if any, is told once the agent
// has it, or why it doesn't (not when Collie stops first).
type delivery struct {
	queued
	sent func(error)
}

func newRuntime(m *Manager, id string) *Runtime {
	return &Runtime{m: m, id: id, idx: map[string]int{}, lastActive: time.Now(), queue: make(chan delivery, 64)}
}

// ensureLoaded must be called with r.mu held.
func (r *Runtime) ensureLoaded() {
	if r.loaded {
		return
	}
	items, lines, err := r.m.st.LoadItems(r.id)
	if err != nil {
		log.Printf("session %s: load timeline: %v", r.id, err)
	}
	// Timelines from before Collie masked secrets, and secrets added
	// since (see redact.go).
	masked := false
	if len(items) > 0 {
		sess, _ := r.m.st.Session(r.id)
		red := r.m.redactorFor(sess)
		for i, it := range items {
			c := it.Clone()
			red.item(c)
			if !reflect.DeepEqual(c, it) {
				items[i], masked = c, true
			}
		}
		if red.text(sess.Preview) != sess.Preview {
			r.m.st.UpdateSession(r.id, red.listed)
		}
	}
	r.m.sizeMedia(items)
	r.items = items
	r.idx = make(map[string]int, len(items))
	for i, it := range items {
		r.idx[it.ID] = i
		if r.drv == nil {
			finalize(it)
		}
	}
	r.loaded = true
	if lines > 2*len(items)+64 || masked {
		if err := r.m.st.CompactItems(r.id, items); err != nil {
			log.Printf("session %s: compact: %v", r.id, err)
		}
	}
}

// finalize closes out an item whose producer is gone.
func finalize(it *model.Item) bool {
	changed := false
	if it.Ask != nil && it.Ask.State == "pending" {
		it.Ask.State = "cancelled"
		changed = true
	}
	if it.Tool != nil && it.Tool.Status == "running" {
		it.Tool.Status = "interrupted"
		changed = true
	}
	if !it.Done {
		it.Done = true
		changed = true
	}
	return changed
}

func persistable(it *model.Item) bool {
	switch it.Kind {
	case model.KindText, model.KindThinking:
		return it.Done
	}
	return true
}

func (r *Runtime) publishItem(it *model.Item) {
	b, _ := json.Marshal(map[string]any{"t": "item", "sid": r.id, "item": it})
	r.m.hub.publish(r.id, b)
}

// put must be called with r.mu held.
func (r *Runtime) put(it *model.Item) {
	if it.TS == 0 {
		it.TS = model.NowMs()
	}
	if i, ok := r.idx[it.ID]; ok {
		r.items[i] = it
	} else {
		r.idx[it.ID] = len(r.items)
		r.items = append(r.items, it)
	}
	r.lastActive = time.Now()
	if persistable(it) {
		if err := r.m.st.AppendItem(r.id, it); err != nil {
			log.Printf("session %s: append: %v", r.id, err)
		}
	}
	r.publishItem(it)
	r.noteActivity(it)
	if it.Kind == model.KindResult || it.Kind == model.KindError {
		r.m.noteRunItem(r.id, it)
	}
}

func (r *Runtime) snapshot(limit int) map[string]any {
	start := 0
	if len(r.items) > limit {
		start = len(r.items) - limit
	}
	items := r.items[start:]
	// Requests still open from before those come too, first (early says how
	// many): the web app shows them by the composer however far back they
	// are, as the agent may have gone on since (a background sub-agent's
	// approval, or a Home agent's request to mark issues Done).
	early := openAsks(r.items[:start])
	if len(early) > 0 {
		items = append(early, items...)
	}
	return map[string]any{"t": "snap", "sid": r.id, "items": items, "start": start, "early": len(early), "caps": r.caps}
}

// openAsks are the approvals, questions and requests to mark issues Done
// among items not answered yet.
func openAsks(items []*model.Item) []*model.Item {
	var out []*model.Item
	for _, it := range items {
		if openAsk(it) {
			out = append(out, it)
		}
	}
	return out
}

func openAsk(it *model.Item) bool {
	switch it.Kind {
	case model.KindApproval, model.KindQuestion:
		return it.Ask != nil && it.Ask.State == "pending"
	case model.KindDoneAsk:
		return it.DoneAsk != nil && it.DoneAsk.State == model.DoneAskPending
	}
	return false
}

func (r *Runtime) page(before, limit int) ([]*model.Item, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureLoaded()
	if before <= 0 || before > len(r.items) {
		before = len(r.items)
	}
	start := before - limit
	if start < 0 {
		start = 0
	}
	out := make([]*model.Item, before-start)
	copy(out, r.items[start:before])
	return out, start
}

// worker delivers user input to the agent strictly in order, starting (or
// resuming) the agent process when needed.
func (r *Runtime) worker() {
	stop := r.m.bg.stopped()
	for {
		var q delivery
		select {
		case q = <-r.queue:
		case <-stop:
			return
		}
		if err := r.deliver(q.queued); q.sent != nil && (err == nil || !r.m.shutdown.Load()) {
			q.sent(err)
		}
	}
}

// deliver starts the agent if needed and gives it q. A session's worktree
// isn't removed (or its session deleted) meanwhile: it is made again
// first if it was removed, and once the agent has the message, it is at
// work (see sessionBusy).
func (r *Runtime) deliver(q queued) error {
	if s, ok := r.m.st.Session(r.id); ok && s.Worktree {
		unlock := r.m.wtLock(r.id)
		defer unlock()
	}
	d, err := r.ensureDriver()
	if err != nil {
		// When Collie is stopping, the session stays as it was, for
		// the next start to tell (see interruptedByRestart).
		if !r.m.shutdown.Load() {
			r.fail(err)
		}
		return err
	}
	in, err := r.m.stageInput(r.id, q)
	if err == nil {
		err = d.Send(in)
	}
	if err != nil {
		r.fail(err)
	}
	return err
}

func (r *Runtime) enqueue(in agent.Input, files []model.File) {
	r.enqueueThen(in, files, nil)
}

// enqueueThen is enqueue, telling sent how it went (see delivery).
func (r *Runtime) enqueueThen(in agent.Input, files []model.File, sent func(error)) {
	r.once.Do(func() { r.m.goBg(r.worker) })
	r.queue <- delivery{queued{in, files}, sent}
}

// sentBy notes who sent a message to the agent (via, as on the item: "home"
// is the user's Home agent). r.mu must be held.
func (r *Runtime) sentBy(via string) {
	if via == "home" {
		r.sentHome = true
	} else {
		r.sentOther = true
	}
}

// endTurn reports whether the user's Home agent started the turn that is
// ending: it sent every message since the turn before ended or, when none
// was sent (the agent went on by itself, say once its background work
// ended), the latest one. A message sent while the turn went on counts
// for it: if the user typed one, the turn is theirs too. The next turn's
// count starts afresh.
func (r *Runtime) endTurn() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	home, other := r.sentHome, r.sentOther
	r.sentHome, r.sentOther = false, false
	if home || other {
		return !other
	}
	r.ensureLoaded()
	for i := len(r.items) - 1; i >= 0; i-- {
		if it := r.items[i]; it.Kind == model.KindUser {
			return it.Via == "home"
		}
	}
	return false
}

func (r *Runtime) driver() agent.Driver {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.drv
}

func (r *Runtime) ensureDriver() (agent.Driver, error) {
	if d := r.driver(); d != nil {
		if !r.renewForAWS() && !r.renewForCodex() && !r.renewForSignIn() {
			r.shareOpenCodeTokens(false)
			return d, nil
		}
		r.stop()
	}
	d, err := r.startDriver(false)
	if err == nil {
		return d, nil
	}
	sess, _ := r.m.st.Session(r.id)
	var se setupError
	if sess.Agent != "claude" || errors.As(err, &se) || r.stopping() {
		return nil, err
	}
	// Claude: the conversation file may be missing (never written) or
	// already exist (written by an earlier run); flip the mode once. Not
	// when Collie stopped it as it started (r.stopping): that is why it
	// failed, and a second start would leave an agent nobody stops.
	log.Printf("session %s: claude start failed (%v); retrying", r.id, err)
	return r.startDriver(true)
}

func (r *Runtime) startDriver(flip bool) (agent.Driver, error) {
	r.mu.Lock()
	stops := r.stops
	r.startWhy = ""
	r.mu.Unlock()
	sess, ok := r.m.st.Session(r.id)
	if !ok {
		return nil, errSessionGone
	}
	cfg := agent.Config{
		Cwd: sess.Cwd, Model: sess.Model, Effort: sess.Effort, Mode: sess.Mode,
		Ref: sess.AgentRef, Resume: sess.Started,
		// The agent runs for whoever started the session.
		Instructions: joinInstructions(r.m.SessionPrefs(sess.Owner).Instructions, r.m.issueInstructions(sess)),
	}

	if flip {
		if cfg.Resume {
			cfg.Resume = false
			cfg.Ref = model.NewUUID()
			r.sinkPut(&model.Item{ID: model.NewID(), Kind: model.KindNotice, Done: true,
				Text: "Could not resume the previous Claude conversation; started a fresh one."})
		} else {
			cfg.Resume = true
		}
		ref, resume := cfg.Ref, cfg.Resume
		r.m.updateSession(r.id, func(s *model.Session) { s.AgentRef = ref; s.Started = resume })
	}
	if sess.Agent == "claude" && cfg.Ref == "" {
		cfg.Ref = model.NewUUID()
		ref := cfg.Ref
		r.m.updateSession(r.id, func(s *model.Session) { s.AgentRef = ref })
	}

	if !r.m.sessionDrivable(sess) {
		// Whatever got here (a queued message, a schedule, Home): the
		// agent would run with the accounts of someone who lost them.
		return nil, setupError{errOwnerGone}
	}
	proj, _ := r.m.st.Project(sess.ProjectID)
	isolated := proj.Isolated()
	if !isolated && !r.m.isAdmin(sess.Owner) {
		// Defense in depth: a non-admin's agent never runs outside a container.
		return nil, setupError{errHostOnly}
	}
	if sess.Agent == "claude" && r.m.sb != nil && r.m.sb.AccountLost(proj.ID, sess.Owner) {
		return nil, setupError{errClaudeAccountLost}
	}
	if sess.Agent == "claude" {
		if mdl := r.m.claudeModel(proj, sess.Owner, cfg.Model); mdl != cfg.Model {
			// Kept, so the session shows the model that runs.
			cfg.Model = mdl
			r.m.updateSession(r.id, func(s *model.Session) { s.Model = mdl })
		}
	}
	if sess.Worktree {
		// If its owner removed the worktree to free disk, it is made
		// again from its branch, at the same path, where the agent's
		// conversation is. deliver holds the session's worktree lock, so
		// a removal can't slip in between (it waits, then finds the
		// session at work or unarchived).
		if sess.WorktreeRemoved {
			r.m.setStatus(r.id, model.StatusStarting)
		}
		s, err := r.m.restoreWorktreeLocked(r.id, Actor{ID: sess.Owner}, func(text string) {
			r.sinkPut(&model.Item{ID: model.NewID(), Kind: model.KindNotice, Done: true, Text: text})
		})
		if err != nil {
			return nil, setupError{err}
		}
		sess = s
	}
	if !isolated && sess.Worktree {
		// Without its folder, the agent would start in Collie's own.
		if err := workDirMissing(sess); err != nil {
			return nil, setupError{err}
		}
	}
	if isolated {
		r.m.setStatus(r.id, model.StatusStarting)
		if err := r.m.ensureContainer(proj, sess.Owner, func(msg string) {
			r.sinkPut(&model.Item{ID: model.NewID(), Kind: model.KindNotice, Done: true, Text: msg})
		}); err != nil {
			return nil, setupError{err}
		}
		if sess.Agent == "claude" && !sess.Sealed {
			// Before Claude Code starts: it loads plugins only at startup.
			// (A sealed one has a home of its own, without them.)
			r.m.syncPlugins(proj, sess.Owner, sess.Cwd, func(msg string) {
				r.sinkPut(&model.Item{ID: model.NewID(), Kind: model.KindNotice, Done: true, Text: msg})
			})
		}
		if s, ok := r.m.st.Session(r.id); !ok || !r.m.sessionDrivable(s) {
			// Again, as making its container may take a while: Collie may
			// have taken the project away from its owner meanwhile (held
			// the Home of someone who left its group, say), and stopped
			// their containers before this one was made.
			return nil, setupError{errOwnerGone}
		}
	}

	// Collie's tools: show_media, attach_files and the issue tools for
	// every agent, and for Home the tools that coordinate the projects. A
	// container left running from before it had them mounted lacks them
	// (it is re-created once nothing is at work in it).
	var toolCmd string
	var toolArgs []string
	allowed := append(slices.Concat(mediaTools, []string{"attach_files"}), agentIssueToolNames()...)
	if proj.Home {
		writeHomeInstructions(proj.Path, cmp.Or(r.m.paddockName(proj.Paddock), proj.Paddock))
		r.m.writeHomeHelp(proj.Path)
		// attach_files, like show_media, only hands the user a file
		// Home can read already.
		allowed = slices.Concat(homeReadTools, mediaTools, []string{"attach_files"})
	}
	if proj.Home || !isolated || !r.m.sb.ToolsMissing(proj.ID, sess.Owner) {
		c, args, err := r.m.collieTools(proj, sess)
		switch {
		case err == nil:
			toolCmd, toolArgs = c, args
		case proj.Home:
			return nil, setupError{fmt.Errorf("prepare Home tools: %w", err)}
		case sess.Sealed:
			return nil, setupError{fmt.Errorf("prepare Collie's tools: %w", err)}
		default:
			log.Printf("session %s: Collie's tools: %v", r.id, err)
		}
	}

	// A Home behind a paddock's wall: no connectors, and without the
	// internet none of the agent's own tools that reach out from its
	// maker's servers, past Collie's proxy. (Checked before the agent's
	// sign-ins are put in place for it.)
	walled, shut := r.m.homeWalled(proj), r.m.homeShut(proj)
	if shut && !paddockAgent(sess.Agent) {
		return nil, setupError{errPaddockAgent}
	}
	if walled && !isolated {
		return nil, setupError{errWalledHost}
	}
	if !isolated && r.m.PaddockOf(proj) != "" {
		return nil, setupError{errPaddockHostRun}
	}

	// An account that signs in with AWS SSO: Claude Code asks Collie for
	// the role's credentials.
	var awsSettings map[string]any
	if sess.Agent == "claude" {
		s, err := r.m.awsClaudeSettings(proj, sess.Owner, toolCmd, toolArgs)
		if err != nil {
			return nil, setupError{err}
		}
		awsSettings = s
	}

	// Antigravity's and OpenCode's sign-ins, kept for all of the owner's
	// projects (agentsignin.go).
	var signIn acpSignIn
	if isolated && agent.IsACP(sess.Agent) {
		signIn = r.m.prepareACPSignIn(sess.Agent, proj.ID, sess.Owner)
		if signIn.err != nil {
			return nil, setupError{signIn.err}
		}
	}
	openCodeTokens := ""
	if isolated && sess.Agent == "opencode" {
		openCodeTokens = r.m.sb.OpenCodeTokens(r.m.signInsOf(sess))
	}

	// A sealed session's agent runs in a view of the container of its own
	// (sealed.go). Nothing runs without it.
	var sealed []string
	if sess.Sealed {
		if !isolated {
			return nil, setupError{errors.New("a session is sealed off only in a container")}
		}
		p, err := r.m.sealPrefix(proj, sess)
		if err != nil {
			return nil, setupError{fmt.Errorf("seal the agent off: %w", err)}
		}
		sealed = p
	}

	// What it writes is masked with its starter's secrets as they are now
	// (read before r.mu: files).
	red := r.m.redactorFor(sess)
	// The plan usage it reports is that of the account it starts with,
	// also once the project's choice changes (it reaches the next start).
	usageKey := r.m.usageKeyFor(proj, sess.Owner, sess.Agent)
	if usageKey != sess.UsageKey {
		r.m.updateSession(r.id, func(s *model.Session) { s.UsageKey = usageKey })
	}
	r.mu.Lock()
	if r.stops != stops {
		// Collie stopped it while its container started (its network
		// changed, it moved, someone stopped it): it doesn't start in
		// what may be the container from before.
		why := r.startWhy
		r.mu.Unlock()
		return nil, setupError{errors.New(interruptedText(why))}
	}
	r.gen++
	gen := r.gen
	r.startGen = gen
	r.closing, r.stopWhy, r.stopBy = false, "", ""
	r.awsStale = false
	r.codexOwn = false
	r.signInFP, r.signInOwn = signIn.fp, isolated && agent.IsACP(sess.Agent)
	r.openCodeTokens = openCodeTokens
	s := newSink(r, gen)
	s.red = red
	s.usageKey = usageKey
	r.cur = s
	if isolated {
		sb := r.m.sb
		execID := fmt.Sprintf("%s-%d", r.id, gen)
		owner := sess.Owner
		envFiles := signIn.envFiles
		cfg.Wrap = func(argv []string, dir string) ([]string, func(string)) {
			if len(sealed) > 0 {
				argv = append(slices.Clone(sealed), argv...)
			}
			if len(envFiles) > 0 {
				return sb.ExecWith(proj.ID, owner, dir, execID, envFiles, argv)
			}
			return sb.Exec(proj.ID, owner, dir, execID, false, nil, argv)
		}
	} else {
		// On the host, the same environment and Claude account as in a
		// container, over the server's own.
		cfg.Env = r.m.HostEnv(proj, sess.Owner)
	}
	var d agent.Driver
	if agent.IsACP(sess.Agent) {
		cfg.Bin = r.m.acpBin(sess.Agent)
		if isolated {
			cfg.Bin = agent.ACPAgents[sess.Agent].Bin
			cfg.AuthMethod, cfg.SignIn = signIn.method, signIn.hint
		}
		if sess.Agent == "opencode" {
			cfg.ToTakeOver = r.m.openCodeLeft(proj, sess.Owner, cfg.Bin, cfg.Env)
		}
		if toolCmd != "" {
			cfg.MCP = &agent.MCPServer{Name: "collie", Command: toolCmd, Args: toolArgs}
		}
		d = agent.NewACP(sess.Agent, cfg, s)
	} else if sess.Agent == "codex" {
		cfg.Bin = r.m.cfg.CodexBin
		if isolated {
			cfg.Bin = "codex"
			// (A sealed one's home is readied with its view.)
			if !sess.Sealed {
				if err := r.m.sb.PrepareCodex(proj.ID, sess.Owner); err != nil {
					log.Printf("session %s: prepare codex config: %v", r.id, err)
				}
			}
			signIns := r.m.signInsOf(sess)
			at := r.m.codexLoginAt(signIns)
			r.codexAt, r.codexOwn = at, true
			cfg.CodexRefused = func() string { return r.m.codexRefused(signIns, at) }
		}
		if toolCmd != "" {
			cfg.ExtraArgs = collieCodexArgs(cfg.ExtraArgs, toolCmd, toolArgs)
		}
		conn := walled && r.m.sb != nil && r.m.sb.ConnectorsOn(proj.ID, sess.Owner)
		cfg.ExtraArgs = append(cfg.ExtraArgs, codexWallArgs(walled, shut, conn)...)
		d = agent.NewCodex(cfg, s)
	} else {
		cfg.Bin = r.m.cfg.ClaudeBin
		if isolated {
			cfg.Bin = "claude"
			cfg.ExtraArgs = r.m.sb.ClaudeArgsWith(proj.ID, sess.Owner, awsSettings)
		} else if awsSettings != nil {
			cfg.ExtraArgs = []string{"--settings", string(mustJSON(awsSettings))}
		}
		if awsSettings != nil {
			pid, owner := proj.ID, sess.Owner
			cfg.AccountNotice = func() string {
				note := r.m.awsSignInNotice(pid, owner)
				if note != "" {
					r.mu.Lock()
					r.awsStale = true
					r.mu.Unlock()
				}
				return note
			}
		}
		if toolCmd != "" {
			cfg.ExtraArgs = collieClaudeArgs(cfg.ExtraArgs, toolCmd, toolArgs, allowed)
		}
		cfg.ExtraArgs = append(cfg.ExtraArgs, r.m.claudeStageArgs(proj, sess)...)
		if shut {
			cfg.ExtraArgs = append(cfg.ExtraArgs, walledClaudeArgs...)
		}
		d = agent.NewClaude(cfg, s)
	}
	r.drv = d
	r.mu.Unlock()

	r.m.setStatus(r.id, model.StatusStarting)
	err := d.Start()
	r.mu.Lock()
	if r.startGen == gen {
		r.startGen = 0
	}
	if err != nil && r.gen == gen {
		r.drv = nil
		r.gen++
	}
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if isolated {
		// To tell later whether the kernel killed it for want of memory.
		r.m.goBg(func() { r.noteOOMBase(gen, proj.ID, sess.Owner) })
	}
	return d, nil
}

// setupError is a failure to prepare the environment (e.g. the container),
// as opposed to the agent itself failing to start.
type setupError struct{ err error }

func (e setupError) Error() string { return e.err.Error() }
func (e setupError) Unwrap() error { return e.err }

func (r *Runtime) sinkPut(it *model.Item) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureLoaded()
	r.put(it)
}

func (r *Runtime) fail(err error) {
	sess, _ := r.m.st.Session(r.id) // (what the agent printed may be in err)
	it := &model.Item{ID: model.NewID(), Kind: model.KindError, Done: true, Text: r.m.redactorFor(sess).text(err.Error())}
	if se := (*agent.SignInError)(nil); errors.As(err, &se) {
		it.Code = "signin" // (the owner signs in under Account)
	}
	r.sinkPut(it)
	r.m.setStatus(r.id, model.StatusError)
}

// stop closes the agent process (if any) and waits for it to exit.
func (r *Runtime) stop() { r.interrupt("", "") }

// markStopping says that Collie is about to stop the agent (why, if it
// does so with the agent's container: see interruptedText; by, the user
// who had it done), before its process may be killed with the container.
func (r *Runtime) markStopping(why, by string) {
	r.mu.Lock()
	r.closing = true
	r.stops++
	if why != "" {
		r.startWhy = why
	}
	if r.drv != nil && why != "" {
		r.stopWhy, r.stopBy = why, by
	}
	r.mu.Unlock()
}

// stopping reports whether Collie stopped the agent since it last started
// one (see markStopping): e.g. while it was starting.
func (r *Runtime) stopping() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closing
}

// interrupt is stop for when Collie stops the agent's container: if the
// session was at work, it then says why (and who did it, by).
func (r *Runtime) interrupt(why, by string) {
	r.markStopping(why, by)
	if d := r.driver(); d != nil {
		d.Close()
	}
}

// ---- sink ----

// sink is how one run of an agent (one driver, one generation) writes to
// the timeline.
//
// The ids a driver uses come from the agent: its message and tool call
// ids, its request numbers. What an agent prints is not trusted (any
// process in its container can write to its stdout), so a driver only
// ever changes items it made itself in this run. An id that already names
// another item (a user's message, an approval of an earlier run, Collie's
// own notices) or that would change an item's kind gets a timeline id of
// its own instead, and the driver goes on using its id for that item.
type sink struct {
	r   *Runtime
	gen int
	// red masks secrets in what the agent writes (see redact.go); nil
	// masks tokens only.
	red *redactor
	// usageKey is whose plan usage the agent reports (see usageKeyFor).
	usageKey string
	// With r.mu held:
	ids     map[string]string  // driver's id → timeline id, where they differ
	agentID map[string]string  // the other way round
	mine    map[string]string  // timeline ids this run made → their kind
	streams map[string]*stream // fields being appended to, by timeline id + "\x00" + field
	// asked is what the requests that wait for the user said before they
	// were masked, by timeline id (see asked.go). Never sent nor stored.
	asked map[string]model.Ask
	// MCP servers the user took off the session's sign-in list while this
	// run lasts (see mcpoff.go).
	mcpMu  sync.Mutex
	mcpOff map[string]bool
}

func newSink(r *Runtime, gen int) *sink {
	return &sink{r: r, gen: gen, ids: map[string]string{}, agentID: map[string]string{}, mine: map[string]string{}, streams: map[string]*stream{}, asked: map[string]model.Ask{}}
}

// flushStreams sends what the item's streamed fields still hold back
// (all items' with id ""), with r.mu held. Into it, if given (an item
// about to be put whole); else published as the fields change.
func (s *sink) flushStreams(id string, into *model.Item) {
	for key, st := range s.streams {
		sid, field, _ := strings.Cut(key, "\x00")
		if id != "" && sid != id {
			continue
		}
		delete(s.streams, key)
		target := into
		if target == nil {
			i, ok := s.r.idx[sid]
			if !ok {
				continue
			}
			target = s.r.items[i].Clone()
		}
		f := streamField(target, field)
		if f == nil {
			continue
		}
		out, whole := st.advance("", s.red, true)
		if out == "" && !whole {
			continue
		}
		if whole {
			*f = out
		} else {
			*f += out
		}
		if into == nil {
			s.r.put(target)
		}
	}
}

func (s *sink) lock() bool {
	s.r.mu.Lock()
	if s.r.gen != s.gen {
		s.r.mu.Unlock()
		return false
	}
	s.r.ensureLoaded()
	return true
}

// timelineID is the item a driver's id stands for. s.r.mu must be held.
func (s *sink) timelineID(id string) string {
	if t, ok := s.ids[id]; ok {
		return t
	}
	return id
}

// own is the timeline id of an item this run made. s.r.mu must be held.
func (s *sink) own(id string) (string, string, bool) {
	id = s.timelineID(id)
	kind, ok := s.mine[id]
	if _, there := s.r.idx[id]; !there {
		ok = false
	}
	return id, kind, ok
}

func (s *sink) Put(it *model.Item) {
	if !s.lock() {
		return
	}
	defer s.r.mu.Unlock()
	switch it.Kind {
	case model.KindUser, model.KindMedia:
		// Only Collie writes the user's messages and the files shown.
		log.Printf("session %s: ignored a %s item from the agent", s.r.id, it.Kind)
		return
	}
	c := it.Clone()
	code := c.Code
	c.By, c.Via, c.Notes, c.Media, c.Code, c.Quotes, c.Replies, c.HomeAnswer, c.Corrects = "", "", nil, nil, "", nil, nil, nil, ""
	if (code == "codex-login" || code == "signin") && c.Kind == model.KindError {
		// The drivers' own (OpenAI refused Codex's login; an ACP agent
		// isn't signed in). Should what runs in the container fake it,
		// the owner is only offered Collie's own sign-in.
		c.Code = code
	}
	var asked *model.Ask
	if c.Ask != nil && openAsk(c) {
		a := *c.Ask
		if c.Kind == model.KindApproval {
			sess, _ := s.r.m.st.Session(s.r.id)
			c.Ask.Risks = risks(a, sess.Cwd)
		}
		asked = &a
	}
	s.red.item(c)
	if asked != nil {
		c.Ask.Masked = !sameAsk(*asked, *c.Ask)
	}
	agentID := c.ID
	id := s.timelineID(agentID)
	kind, mine := s.mine[id]
	_, there := s.r.idx[id]
	switch {
	case there && !mine:
		// Someone else's item: from now on the agent's id means this one.
		id = agentID + "~" + model.NewID()
		s.ids[agentID] = id
		s.agentID[id] = agentID
	case mine && kind != c.Kind:
		// The agent used one of its ids again for something else (a tool
		// call named like a pending approval, say): the first item keeps
		// the id, this one is shown apart.
		log.Printf("session %s: the agent reused %q for a %s item", s.r.id, agentID, c.Kind)
		id = agentID + "~" + model.NewID()
		s.agentID[id] = agentID
	}
	c.ID = id
	s.mine[id] = c.Kind
	if delete(s.asked, id); asked != nil {
		s.asked[id] = *asked
	}
	for _, f := range []string{"text", "output"} {
		delete(s.streams, id+"\x00"+f) // replaced whole
	}
	s.r.put(c)
}

// Update changes an item this run made. For any other id it reports false,
// so that the driver puts a new item (which gets an id of its own).
func (s *sink) Update(id string, fn func(*model.Item)) bool {
	answered := false
	defer func() { // (with r.mu free again)
		if answered {
			s.r.m.nextAsking(s.r.id)
		}
	}()
	if !s.lock() {
		return true
	}
	defer s.r.mu.Unlock()
	id, kind, ok := s.own(id)
	if !ok {
		return false
	}
	it := s.r.items[s.r.idx[id]].Clone()
	wasOpen := openAsk(it)
	s.flushStreams(id, it)
	if it.Kind == model.KindTool && it.Tool == nil {
		it.Tool = &model.Tool{Status: "running"}
	}
	if (it.Kind == model.KindApproval || it.Kind == model.KindQuestion) && it.Ask == nil {
		it.Ask = &model.Ask{}
	}
	if err := applyUpdate(it, fn); err != nil {
		// E.g. a tool's result for an id the agent gave a text block.
		log.Printf("session %s: ignored an update of %s (%s) from the agent: %v", s.r.id, id, kind, err)
		return true
	}
	it.ID, it.Kind, it.Code = id, kind, ""
	s.red.item(it)
	s.r.put(it)
	if !openAsk(it) {
		delete(s.asked, id)
	}
	answered = wasOpen && !openAsk(it)
	return true
}

// applyUpdate runs a driver's change on an item, which may be of another
// kind than the driver expects (the agent chose the id).
func applyUpdate(it *model.Item, fn func(*model.Item)) (err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("%v", e)
		}
	}()
	fn(it)
	return nil
}

// answeredBy notes on an approval or question that uid answered it.
func (r *Runtime) answeredBy(id, uid string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureLoaded()
	i, ok := r.idx[id]
	if !ok {
		return
	}
	it := r.items[i]
	if it.Ask == nil || it.Ask.State == "pending" || it.By == uid {
		return
	}
	c := it.Clone()
	c.By = uid
	r.put(c)
}

// askTool is the tool a request on the timeline is about ("" for a
// question).
func (r *Runtime) askTool(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureLoaded()
	if i, ok := r.idx[id]; ok && r.items[i].Ask != nil {
		return r.items[i].Ask.Tool
	}
	return ""
}

// agentAskID is the id the running agent knows a timeline item by, if this
// run of it made the item.
func (r *Runtime) agentAskID(id string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.cur
	if s == nil || s.gen != r.gen {
		return "", false
	}
	if _, ok := s.mine[id]; !ok {
		return "", false
	}
	if a, ok := s.agentID[id]; ok {
		return a, true
	}
	return id, true
}

func (s *sink) Append(id, field, text string) {
	if text == "" || !s.lock() {
		return
	}
	defer s.r.mu.Unlock()
	id, _, ok := s.own(id)
	if !ok {
		return
	}
	i := s.r.idx[id]
	it := s.r.items[i].Clone()
	if field != "output" {
		field = "text"
	}
	f := streamField(it, field)
	if f == nil || field == "output" && len(*f) > 256<<10 {
		return
	}
	key := id + "\x00" + field
	st := s.streams[key]
	if st == nil {
		st = &stream{base: *f}
		s.streams[key] = st
	}
	s.r.lastActive = time.Now()
	out, whole := st.advance(text, s.red, false)
	switch {
	case whole:
		// Masking changed what went out already: the field goes whole.
		*f = out
		s.r.put(it)
		return
	case out == "":
		return // held back for now
	}
	*f += out
	s.r.items[i] = it
	b, _ := json.Marshal(map[string]any{"t": "delta", "sid": s.r.id, "id": id, "f": field, "d": out})
	s.r.m.hub.publish(s.r.id, b)
}

func (s *sink) Status(st string) {
	// Work the agent goes on with in the background (a sub-agent, a
	// command) outlasts the turn, and so do the tool calls in it.
	var bg map[string]bool
	if st == model.StatusIdle {
		if sess, found := s.r.m.st.Session(s.r.id); found {
			for _, t := range sess.Tasks {
				if t.ToolID != "" {
					if bg == nil {
						bg = map[string]bool{}
					}
					bg[t.ToolID] = true
				}
			}
		}
	}
	s.r.mu.Lock()
	ok := s.r.gen == s.gen
	s.r.lastActive = time.Now()
	if ok && !inTurn(st) {
		s.r.forgetActivity()
	}
	var fail turnFail
	if ok && st == model.StatusIdle && s.r.loaded {
		s.flushStreams("", nil)
		fail = turnFailure(s.r.items)
		// The turn is over: anything still marked running was cut off
		// (e.g. by an interrupt) and will never report back.
		for i := len(s.r.items) - 1; i >= 0 && i >= len(s.r.items)-200; i-- {
			it := s.r.items[i]
			if it.Tool != nil && it.Tool.Status == "running" && !s.r.within(it, bg) {
				c := it.Clone()
				c.Tool.Status = "interrupted"
				c.Done = true
				s.r.put(c)
			}
		}
	}
	s.r.mu.Unlock()
	if ok {
		s.r.m.setStatusOutcome(s.r.id, st, fail)
		if st == model.StatusIdle {
			s.r.m.goBg(func() { s.r.shareOpenCodeTokens(true) })
		}
	}
}

// within reports whether an item is one of ids or inside one (a
// sub-agent's item, by its Parent). r.mu must be held.
func (r *Runtime) within(it *model.Item, ids map[string]bool) bool {
	for n := 0; len(ids) > 0 && n < 50; n++ {
		if ids[it.ID] {
			return true
		}
		i, ok := r.idx[it.Parent]
		if it.Parent == "" || !ok {
			return ids[it.Parent]
		}
		it = r.items[i]
	}
	return false
}

// turnFailure reads whether the last turn ended with an error result (as
// turnOutcome does for Home), and whether that was the plan's usage limit.
func turnFailure(items []*model.Item) turnFail {
	for i := len(items) - 1; i >= 0 && i >= len(items)-200 && items[i].Kind != model.KindUser; i-- {
		it := items[i]
		if it.Kind != model.KindResult || it.Result == nil {
			continue
		}
		res := it.Result
		st := res.Status
		if st == "interrupted" || st == "error_during_execution" || !(res.IsError || (st != "" && st != "success" && st != "completed")) {
			return turnFail{}
		}
		if res.Limit {
			return turnFail{kind: "limit", resetsAt: res.ResetsAt, again: triedInVain(items)}
		}
		return turnFail{kind: "error"}
	}
	return turnFail{}
}

func (s *sink) Meta(fn func(*model.Session)) {
	s.r.mu.Lock()
	ok, red := s.r.gen == s.gen, s.red
	s.r.mu.Unlock()
	if ok {
		s.r.m.updateSession(s.r.id, func(x *model.Session) {
			was := *x
			fn(x)
			x.MCPAuth = s.shownMCP(x.MCPAuth)
			if x.Preview != was.Preview || !slices.Equal(x.Tasks, was.Tasks) {
				red.listed(x)
			}
		})
	}
}

// listed masks what the agent wrote of what lists show of its session, and
// only then cuts it short: half a token no longer looks like one.
func (rd *redactor) listed(x *model.Session) {
	x.Preview = clip(rd.text(x.Preview), 140)
	x.Tasks = slices.Clone(x.Tasks) // (the driver still holds them)
	for i := range x.Tasks {
		t := &x.Tasks[i]
		t.Title, t.Summary = rd.text(t.Title), clip(rd.text(t.Summary), 200)
	}
}

func (s *sink) Caps(c model.Caps) {
	sess, ok := s.r.m.st.Session(s.r.id)
	openCode := ok && sess.Agent == "opencode"
	if openCode {
		c = openCodeCaps(c)
	} else {
		c = cleanCaps(c)
	}
	s.r.mu.Lock()
	if s.r.gen != s.gen {
		s.r.mu.Unlock()
		return
	}
	was := s.r.caps
	if c.Commands != nil {
		s.r.caps.Commands = c.Commands
	}
	if openCode && c.Models != nil {
		// The session's pages ask for the others (OpenCodeModels): there
		// may be thousands.
		s.r.caps.Model = c.Model
	} else if c.Models != nil {
		s.r.caps.Models, s.r.caps.Cut = c.Models, c.Cut
	}
	if caps := s.r.caps; !reflect.DeepEqual(caps, was) {
		b, _ := json.Marshal(map[string]any{"t": "caps", "sid": s.r.id, "caps": caps})
		s.r.m.hub.publish(s.r.id, b)
	}
	s.r.mu.Unlock()
	if ok {
		// Its owner's: the agent runs with their accounts and lists
		// their commands.
		if openCode {
			s.r.m.openCodeListed(sess, c)
		}
		s.r.m.reportCaps(sess.Owner, sess.Agent, c)
	}
}

func (s *sink) Usage(u model.Usage) {
	s.r.mu.Lock()
	ok := s.r.gen == s.gen
	s.r.mu.Unlock()
	if !ok {
		return
	}
	if sess, found := s.r.m.st.Session(s.r.id); found {
		s.r.m.reportUsage(sess.Owner, cmp.Or(s.usageKey, sess.Agent), u)
	}
}

func (s *sink) Blob(data []byte) string { return s.r.m.blob(s.r.id, data) }

func (s *sink) Exited(err error) {
	r := s.r
	r.mu.Lock()
	if r.gen != s.gen {
		r.mu.Unlock()
		return
	}
	duringStart, closing, base := r.startGen == s.gen, r.closing, r.oom
	r.mu.Unlock()
	shutdown := r.m.shutdown.Load()
	var msg, code string
	if err != nil && !closing && !duringStart && !shutdown {
		// May ask the container (podman exec): not with r.mu held.
		msg, code = r.m.explainExit(r.id, err, base, s.gen)
	}
	r.mu.Lock()
	if r.gen != s.gen {
		r.mu.Unlock()
		return
	}
	r.ensureLoaded()
	s.flushStreams("", nil) // what it was still writing
	r.drv = nil
	r.gen++
	duringStart = r.startGen == s.gen
	closing = r.closing
	why, by := r.stopWhy, r.stopBy
	r.stopWhy, r.stopBy = "", ""
	r.ensureLoaded()
	for _, it := range r.items {
		if it.Done && (it.Ask == nil || it.Ask.State != "pending") && (it.Tool == nil || it.Tool.Status != "running") {
			continue
		}
		c := it.Clone()
		if finalize(c) {
			r.put(c)
		}
	}
	if shutdown {
		// Collie is stopping: the session stays as it was, for the next
		// start to tell (see interruptedByRestart).
		r.mu.Unlock()
		return
	}
	sess, _ := r.m.st.Session(r.id)
	wasBusy := sess.Status == model.StatusRunning || sess.Status == model.StatusWaiting
	// Background tasks end with the agent too.
	atWork := wasBusy || len(sess.Tasks) > 0
	byCollie := closing && why != "" && !duringStart
	interrupted := byCollie && wasBusy
	switch {
	case interrupted:
		r.put(&model.Item{ID: model.NewID(), Kind: model.KindError, Done: true, Text: interruptedText(why), Code: "interrupted", By: by})
	case byCollie && atWork:
		// Its turn was over: only what it left running in the background
		// stopped, which is no error.
		r.put(&model.Item{ID: model.NewID(), Kind: model.KindNotice, Done: true, Text: bgStoppedText(why, sess.Tasks), Code: "interrupted", By: by})
	}
	if err != nil && !closing && !duringStart {
		if msg == "" {
			msg = err.Error()
		}
		var xe *agent.ExitError
		if !atWork && code == "" && errors.As(err, &xe) && xe.Signal != 0 {
			msg = "" // e.g. killed while idle: nothing was lost
		}
		if msg != "" {
			r.put(&model.Item{ID: model.NewID(), Kind: model.KindError, Done: true, Text: s.red.text(msg), Code: code})
		}
	}
	r.mu.Unlock()
	if len(sess.Tasks) > 0 || len(sess.MCPAuth) > 0 {
		// Its background tasks ended with it, and what it said of its MCP
		// servers is the next one's to say.
		r.m.updateSession(r.id, func(s *model.Session) { s.Tasks, s.MCPAuth, s.MCPConnectors = nil, nil, nil })
	}
	if duringStart {
		return
	}
	switch {
	case interrupted:
		r.m.setStatusOutcome(r.id, model.StatusError, turnFail{kind: "interrupted"})
	case err != nil && !closing && atWork:
		r.m.setStatus(r.id, model.StatusError)
	default:
		r.m.setStatus(r.id, model.StatusStopped)
	}
}
