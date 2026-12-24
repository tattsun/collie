package session

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// What agents offer, by user and agent: the models and slash commands
// their agents last reported. Like plan usage, they belong to the user
// whose agent reported them and are only shown to them. A list names the
// user's own skills and commands, and what an agent prints is not
// trusted: another user's agent must never put words into someone's model
// picker or their Home's tool descriptions.
//
// Before a user's own agents have reported, they see what Collie's own
// probes found (the models, asked by Collie itself, not by an agent):
// Codex's once, Claude's whenever its Claude Code may have changed. A
// probe of a newer Claude Code also stands in for a user's older list
// when it loses nothing of it (see probeSupersedes).

const (
	// (OpenCode's are more: maxOpenCodeModels.) The text is bounded too: a
	// list is kept, and sent to the user's pages, whole.
	maxCapModels     = 4000
	maxCapModelsText = 256 << 10
	maxCapCommands   = 300
	maxCapEfforts    = 16
)

var (
	// Model ids are names, never sentences (they also go into Home's tool
	// descriptions). ("edenai/~claude-fable-latest" is one.)
	capModelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/+~\[\]-]{0,99}$`)
	// Commands are the user's own (~/.claude/commands, skills), in any
	// script and with spaces; they never reach Home's tool descriptions.
	capCommandRe = regexp.MustCompile(`^[\p{L}\p{N}_][\p{L}\p{N}\p{M} ._:/+-]{0,99}$`)
	// Reasoning efforts are short words ("xhigh"); they also go into
	// Home's tool descriptions.
	capEffortRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,23}$`)
	// An agent's version ("2.1.353").
	capVersionRe = regexp.MustCompile(`^[0-9][0-9A-Za-z.+-]{0,31}$`)
)

// capText is one line of display text from an agent, of at most n runes.
func capText(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)
	return clip(strings.Join(strings.Fields(s), " "), n)
}

// cleanCaps keeps what an agent reported only as names and short labels.
// Nil lists stay nil (not reported). How many models that leaves out is in
// Cut.
func cleanCaps(c model.Caps) model.Caps { return cleanCapsTo(c, maxCapModels, maxCapModelsText) }

func cleanCapsTo(c model.Caps, maxModels, maxText int) model.Caps {
	var out model.Caps
	if c.Models != nil {
		out.Models = []model.ModelOpt{}
		text := 0
		for _, mo := range c.Models {
			if len(out.Models) >= maxModels {
				break
			}
			if !capModelRe.MatchString(mo.ID) {
				continue
			}
			clean := model.ModelOpt{ID: mo.ID, Label: capText(mo.Label, 80), Description: capText(mo.Description, 300), Default: mo.Default}
			if mo.Efforts != nil {
				clean.Efforts = []string{} // (known, if only to be none)
			}
			for _, e := range mo.Efforts {
				if len(clean.Efforts) < maxCapEfforts && capEffortRe.MatchString(e) && !slices.Contains(clean.Efforts, e) {
					clean.Efforts = append(clean.Efforts, e)
				}
			}
			if capEffortRe.MatchString(mo.DefaultEffort) {
				clean.DefaultEffort = mo.DefaultEffort
			}
			clean.Provider = capText(mo.Provider, 60)
			if p := mo.Price; p != nil && p.In >= 0 && p.In < 1e6 && p.Out >= 0 && p.Out < 1e6 {
				clean.Price = new(*p)
			}
			if mo.Context > 0 {
				clean.Context = mo.Context
			}
			text += len(clean.ID) + len(clean.Label) + len(clean.Description) + len(clean.Provider)
			for _, e := range clean.Efforts {
				text += len(e)
			}
			if text > maxText {
				break
			}
			out.Models = append(out.Models, clean)
			if c.Model != nil && c.Model.ID == clean.ID {
				out.Model = &clean
			}
		}
		out.Cut = max(c.Cut, 0) + len(c.Models) - len(out.Models)
		if capVersionRe.MatchString(c.Version) {
			out.Version = c.Version
		}
	}
	if c.Commands != nil {
		out.Commands = []model.Command{}
		for _, cmd := range c.Commands {
			if len(out.Commands) >= maxCapCommands {
				break
			}
			if !capCommandRe.MatchString(cmd.Name) {
				continue
			}
			out.Commands = append(out.Commands, model.Command{Name: cmd.Name, Description: capText(cmd.Description, 300), Hint: capText(cmd.Hint, 100)})
		}
	}
	return out
}

// capsPath is "" without a data directory for users (then they are only
// kept in memory).
func (m *Manager) capsPath(uid string) string {
	if m.sb == nil {
		return ""
	}
	return filepath.Join(m.sb.UserDir(uid), "caps.json")
}

func (m *Manager) probedPath() string { return filepath.Join(m.st.Dir(), "probed-caps.json") }

// loadCaps reads what Collie's probe found. The one list for everyone that
// earlier versions kept (caps.json) came from agents: it goes. Only its
// Codex model ids (cleaned) stay, as the probe's answer until Collie probes
// itself, which needs Codex on the server (the image has its own).
func (m *Manager) loadCaps() {
	legacy := filepath.Join(m.st.Dir(), "caps.json")
	var old map[string]model.Caps
	if b, err := os.ReadFile(legacy); err == nil {
		_ = json.Unmarshal(b, &old)
	}
	_ = os.Remove(legacy)
	defer func() {
		if cx := cleanCaps(model.Caps{Models: old["codex"].Models}); len(cx.Models) > 0 {
			m.cmu.Lock()
			if _, have := m.probed["codex"]; !have {
				if m.probed == nil {
					m.probed = map[string]model.Caps{}
				}
				m.probed["codex"] = cx
				if b, err := json.Marshal(m.probed); err == nil {
					_ = os.WriteFile(m.probedPath(), b, 0o600)
				}
			}
			m.cmu.Unlock()
		}
	}()
	if b, err := os.ReadFile(m.probedPath()); err == nil {
		var p map[string]model.Caps
		if json.Unmarshal(b, &p) == nil {
			m.cmu.Lock()
			for k, v := range p {
				if m.probed == nil {
					m.probed = map[string]model.Caps{}
				}
				m.probed[k] = cleanCaps(v)
			}
			m.cmu.Unlock()
		}
	}
}

// capsLocked returns the user's caps by agent, loading them on first use.
// m.cmu must be held.
func (m *Manager) capsLocked(uid string) map[string]model.Caps {
	c, ok := m.caps[uid]
	if ok {
		return c
	}
	c = map[string]model.Caps{}
	if m.caps == nil {
		m.caps = map[string]map[string]model.Caps{}
	}
	if p := m.capsPath(uid); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			var saved map[string]model.Caps
			if json.Unmarshal(b, &saved) == nil {
				for k, v := range saved {
					if k == "opencode" {
						c[k] = openCodeCaps(v)
					} else {
						c[k] = cleanCaps(v)
					}
				}
			}
		}
	}
	m.caps[uid] = c
	return c
}

// AgentCapsFor is what the user's agents offer, by agent ("claude",
// "codex"), with Collie's probe filling in what they have not reported,
// or reported from an older version of the agent (probeSupersedes).
func (m *Manager) AgentCapsFor(uid string) map[string]model.Caps {
	m.cmu.Lock()
	defer m.cmu.Unlock()
	out := map[string]model.Caps{}
	for k, v := range m.probed {
		out[k] = v
	}
	if uid == "" {
		return out
	}
	for k, v := range m.capsLocked(uid) {
		cur := out[k]
		if len(v.Models) > 0 && !probeSupersedes(cur, v) {
			cur.Models, cur.Version, cur.Cut = v.Models, v.Version, v.Cut
		}
		if v.Commands != nil {
			cur.Commands = v.Commands
		}
		out[k] = cur
	}
	return out
}

// ClientCapsFor is AgentCapsFor for the user's pages: without OpenCode's
// models, maybe thousands, which the pages that need them ask for by
// project (OpenCodeModels).
func (m *Manager) ClientCapsFor(uid string) map[string]model.Caps {
	out := m.AgentCapsFor(uid)
	if c, ok := out["opencode"]; ok {
		out["opencode"] = model.Caps{Commands: c.Commands}
	}
	return out
}

// keepEfforts gives the models an agent listed without saying which
// efforts they take (nil) those it said before: OpenCode says so only for
// the model a session is set to.
func keepEfforts(models, before []model.ModelOpt) {
	known := make(map[string][]string, len(before))
	for _, mo := range before {
		if mo.Efforts != nil {
			known[mo.ID] = mo.Efforts
		}
	}
	for i := range models {
		if models[i].Efforts == nil {
			models[i].Efforts = known[models[i].ID]
		}
	}
}

// reportCaps notes what one of the user's agents offers and tells the
// user's clients, if it is news.
func (m *Manager) reportCaps(uid, agentName string, c model.Caps) {
	if uid == "" || agentName == "" {
		return
	}
	if agentName == "opencode" {
		c = openCodeCaps(c)
	} else {
		c = cleanCaps(c)
	}
	m.cmu.Lock()
	all := m.capsLocked(uid)
	cur := all[agentName]
	was := cur
	if c.Commands != nil {
		cur.Commands = c.Commands
	}
	if c.Models != nil {
		if agent.IsACP(agentName) {
			keepEfforts(c.Models, cur.Models)
		}
		cur.Models, cur.Version, cur.Cut = c.Models, c.Version, c.Cut
	}
	cur.Model = nil // (a session's)
	if reflect.DeepEqual(cur, was) {
		// (OpenCode lists its models again with every option set.)
		m.cmu.Unlock()
		return
	}
	all[agentName] = cur
	var err error
	if p := m.capsPath(uid); p != "" {
		var b []byte
		if b, err = json.Marshal(all); err == nil {
			if err = os.MkdirAll(filepath.Dir(p), 0o700); err == nil {
				err = os.WriteFile(p, b, 0o600)
			}
		}
	}
	m.cmu.Unlock()
	if err != nil {
		log.Printf("save caps of %s: %v", uid, err)
	}
	if agentName == "opencode" && reflect.DeepEqual(cur.Commands, was.Commands) {
		return // (its pages ask for its models: openCodeListed)
	}
	shown := m.ClientCapsFor(uid)[agentName]
	m.hub.BroadcastWhere(map[string]any{"t": "agentcaps", "agent": agentName, "caps": shown}, func(id string) bool { return id == uid })
}

func (m *Manager) forgetCaps(uid string) {
	m.cmu.Lock()
	delete(m.caps, uid)
	m.cmu.Unlock()
	m.ocMu.Lock()
	maps.DeleteFunc(m.ocLists, func(k string, _ *openCodeList) bool { return strings.HasPrefix(k, uid+"/") })
	m.ocMu.Unlock()
}

// AgentsAvailable reports which agents can run, by where a project's
// agents run: "container" (isolated projects, and Home where Podman is)
// and "host" (host-run projects).
//
// In a container they are the image's own: the standard image has all of
// them, and a custom image's build is refused without them; the image is built
// when a session needs it if it isn't yet. So they are there wherever
// containers are. On the host they are the server user's own install,
// looked up on Collie's PATH each time, so one installed while Collie runs
// counts at once.
func (m *Manager) AgentsAvailable() map[string]map[string]bool {
	containers := m.sb != nil && m.sb.Available()
	out := map[string]map[string]bool{"container": {}, "host": {}}
	for _, name := range agent.Names {
		bin := m.agentBin(name)
		_, err := exec.LookPath(bin)
		out["host"][name] = bin != "" && err == nil
		out["container"][name] = containers
	}
	return out
}

// agentBin is the server's own executable of an agent (host-run projects).
func (m *Manager) agentBin(name string) string {
	switch name {
	case "claude":
		return m.cfg.ClaudeBin
	case "codex":
		return m.cfg.CodexBin
	}
	return m.acpBin(name)
}

// acpBin is the server's executable of an ACP agent: the one configured,
// or its usual name.
func (m *Manager) acpBin(name string) string {
	var bin string
	switch name {
	case "antigravity":
		bin = m.cfg.AgyBin
	case "opencode":
		bin = m.cfg.OpenCodeBin
	}
	if bin == "" {
		bin = agent.ACPAgents[name].Bin
	}
	return bin
}

// probeCaps fills in the Codex model list once, so the new-session form
// can offer models before the user's first Codex session. (Claude's is
// watchClaude's.) A list kept from before Collie read the models' efforts
// is asked again.
func (m *Manager) probeCaps() {
	m.cmu.Lock()
	have := slices.ContainsFunc(m.probed["codex"].Models, func(mo model.ModelOpt) bool { return len(mo.Efforts) > 0 })
	m.cmu.Unlock()
	if have {
		return
	}
	if _, err := exec.LookPath(m.cfg.CodexBin); err != nil {
		return
	}
	home, _ := os.UserHomeDir()
	caps, err := agent.ProbeCodex(m.cfg.CodexBin, home)
	if err != nil {
		log.Printf("codex model probe: %v", err)
		return
	}
	caps = cleanCaps(model.Caps{Models: caps.Models})
	if len(caps.Models) == 0 {
		return
	}
	m.cmu.Lock()
	if m.probed == nil {
		m.probed = map[string]model.Caps{}
	}
	m.probed["codex"] = caps
	b, err := json.Marshal(m.probed)
	m.cmu.Unlock()
	if err == nil {
		_ = os.WriteFile(m.probedPath(), b, 0o600)
	}
	m.tellProbed("codex")
}

// tellProbed shows everyone the models a probe of an agent found, where
// they stand in for their own (AgentCapsFor).
func (m *Manager) tellProbed(agentName string) {
	m.hub.each(func(c *Client) {
		c.enqueue(mustJSON(map[string]any{"t": "agentcaps", "agent": agentName, "caps": m.ClientCapsFor(c.UserID)[agentName]}))
	})
}

// probeSupersedes reports whether a probe's models stand in for those a
// user's agent listed (own): a newer version of the agent listed them,
// and every model the user could choose is among them, so only their
// names and descriptions change. That is a newer Claude Code on
// Anthropic's API, whichever the account (a subscription, an API key):
// the IDs are the same, and the probe's names say which model each is now
// ("Opus 5.6"). Lists with models of their own (Amazon Bedrock or Vertex
// AI IDs, which come from the account's settings, or a custom model) stay
// until the user's next session lists them again. Lists kept from before
// agents' versions were noted count as older.
func probeSupersedes(probe, own model.Caps) bool {
	if len(probe.Models) == 0 || !versionLess(own.Version, probe.Version) {
		return false
	}
	ids := make(map[string]bool, len(probe.Models))
	for _, mo := range probe.Models {
		ids[mo.ID] = true
	}
	for _, mo := range own.Models {
		if !ids[mo.ID] {
			return false
		}
	}
	return true
}

var versionNumsRe = regexp.MustCompile(`^([0-9]+)\.([0-9]+)\.([0-9]+)`)

// versionLess reports whether version a is older than b ("2.1.9" <
// "2.1.10"); "" (not known) is older than any version, and b must be one.
func versionLess(a, b string) bool {
	nb := versionNumsRe.FindStringSubmatch(b)
	if nb == nil {
		return false
	}
	if a == "" {
		return true
	}
	na := versionNumsRe.FindStringSubmatch(a)
	if na == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(na[i])
		y, _ := strconv.Atoi(nb[i])
		if x != y {
			return x < y
		}
	}
	return false
}

// claudeCheckEvery is how often the server's own Claude Code is asked its
// version where Claude's agents run on this machine (the desktop app, a
// Mac, a server without Podman): it updates itself, or is updated, while
// Collie runs.
var claudeCheckEvery = 5 * time.Minute

// watchClaude keeps Claude's models as the Claude Code that runs the
// users' agents lists them (agent.ProbeClaude), so a new model is offered
// before anyone's session has run on the new version: asked when Collie
// starts, after each build of the agent image (sandbox OnBuilt), and when
// the server's own Claude Code says it is another version.
func (m *Manager) watchClaude() {
	stop := m.bg.stopped()
	m.probeClaude()
	m.probeOpenCode() // (one after the other)
	for {
		select {
		case <-time.After(claudeCheckEvery):
		case <-stop:
			return
		}
		m.checkClaude()
	}
}

// claudeInImage: Claude's agents run in the agent image (Podman is here);
// otherwise on this machine, with its own Claude Code.
func (m *Manager) claudeInImage() bool { return m.sb != nil && m.sb.Available() }

// checkClaude probes this machine's Claude Code again once it says it is
// another version (once per version: a probe that fails is not repeated
// every few minutes). The image's changes only with a build of it.
func (m *Manager) checkClaude() {
	if m.claudeInImage() {
		return
	}
	if _, err := exec.LookPath(m.cfg.ClaudeBin); err != nil {
		return
	}
	ctx, cancel := m.bgContext()
	defer cancel()
	v, err := agent.ClaudeVersion(ctx, m.cfg.ClaudeBin)
	if err != nil {
		return
	}
	m.claudeMu.Lock()
	tried := m.claudeTried
	m.claudeTried = v
	m.claudeMu.Unlock()
	m.cmu.Lock()
	have := m.probed["claude"].Version
	m.cmu.Unlock()
	if v != have && v != tried {
		m.probeClaude()
	}
}

// bgContext ends when the Manager closes (or with cancel).
func (m *Manager) bgContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	stop := m.bg.stopped()
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

// probeClaude asks the Claude Code that runs the users' agents for its
// models, signed in to nothing (agent.ProbeClaude): the agent image's,
// once it is built, or this machine's.
func (m *Manager) probeClaude() {
	m.claudeMu.Lock()
	defer m.claudeMu.Unlock()
	ctx, cancel := m.bgContext()
	defer cancel()
	var caps model.Caps
	var err error
	if m.claudeInImage() {
		if !m.sb.Status().Ready {
			return // (asked after its build)
		}
		caps, err = m.probeClaudeImage(ctx)
	} else {
		if _, lerr := exec.LookPath(m.cfg.ClaudeBin); lerr != nil {
			return
		}
		caps, err = agent.ProbeClaude(ctx, m.cfg.ClaudeBin)
	}
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("claude model probe: %v", err)
		}
		return
	}
	caps = cleanCaps(model.Caps{Models: caps.Models, Version: caps.Version})
	if len(caps.Models) == 0 {
		return
	}
	m.claudeTried = caps.Version
	m.cmu.Lock()
	if m.probed == nil {
		m.probed = map[string]model.Caps{}
	}
	m.probed["claude"] = caps
	b, err := json.Marshal(m.probed)
	m.cmu.Unlock()
	if err == nil {
		_ = os.WriteFile(m.probedPath(), b, 0o600)
	}
	m.tellProbed("claude")
}

// probeClaudeImage runs the probe in a throwaway container of the agent
// image, which has no network: it can't reach anything.
func (m *Manager) probeClaudeImage(ctx context.Context) (model.Caps, error) {
	const home = "/tmp/collie-models"
	run, err := m.sb.RunOnce(ctx, sandbox.RunSpec{
		Cmd:   append([]string{"/bin/sh", "-c", `mkdir -p "$HOME" && exec claude "$@"`, "sh"}, agent.ClaudeProbeArgs...),
		Env:   agent.ClaudeProbeEnv(home),
		Stdin: strings.NewReader(agent.ClaudeProbeInput),
		User:  sandbox.ServerUser(), Name: "collie-claude-models-", Network: sandbox.NetNone,
		Timeout: time.Minute, MaxOutput: 4 << 20,
	})
	if err != nil {
		return model.Caps{}, err
	}
	caps, perr := agent.ParseClaudeProbe([]byte(run.Stdout))
	if perr != nil && run.Exit != 0 {
		return caps, fmt.Errorf("exit status %d: %s", run.Exit, clip(strings.TrimSpace(run.Stderr), 300))
	}
	return caps, perr
}
