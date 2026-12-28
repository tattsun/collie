package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/fsutil"
)

// Session preferences: what the sessions a user starts get unless they
// choose otherwise, i.e. a model and reasoning effort per agent, and
// instructions for every agent. They belong to that user alone: kept in
// their data directory, shown only to them, and given only to the agents of
// the sessions they started (only they act on those, see access.go). The
// color theme of the web UI is kept with them, so it follows the user to
// every device.

// AgentDefaults is the model and reasoning effort a user's new sessions of
// one agent start with ("" = the agent's own default).
type AgentDefaults struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// SessionPrefs are a user's preferences for the sessions they start.
type SessionPrefs struct {
	// Agents holds the defaults by agent ("claude", "codex").
	Agents map[string]AgentDefaults `json:"agents"`
	// Instructions go to every agent the user starts, added to its system
	// prompt (agent.Config.Instructions).
	Instructions string `json:"instructions,omitempty"`
	// Theme is the web UI's color theme ("" = follow the device's light or
	// dark mode). The UI knows the themes; an unknown one shows the default.
	Theme string `json:"theme,omitempty"`
	// TimeZone is the IANA time zone of the user's browser, as it last
	// told (the web app sends it): schedules made without one, by the Home
	// agent say, are read in it.
	TimeZone string `json:"timezone,omitempty"`
	// NoCommentPush: no Web Push about comments (the open page still
	// shows them).
	NoCommentPush bool `json:"noCommentPush,omitempty"`
	// Room: the web UI shows the room, where the agents of the sessions
	// the user can see are drawn at work. Nil until they choose: then the
	// server's setting (model.Settings.RoomOn) decides.
	Room *bool `json:"room,omitempty"`
	// Avatar is the character the room draws the user's agents as (the
	// web UI's ids; "" = its default, the sheep). Everyone who sees the
	// user's sessions in a room sees it, so it goes in the user directory.
	Avatar string `json:"avatar,omitempty"`
	// Bedtime is the user's bedtime mode (bedtime.go; nil: never set).
	Bedtime *Bedtime `json:"bedtime,omitempty"`
	// AutoContinue: Collie goes on by itself with a session of theirs that
	// hit the plan's usage limit, once that resets (autocontinue.go).
	AutoContinue bool `json:"autoContinue,omitempty"`
	// Projects is what the user chose when they last started a session in
	// each project, where that isn't the default: the web UI's form starts
	// from it there, and only there.
	Projects map[string]ProjectPrefs `json:"projects,omitempty"`
}

// ProjectPrefs is what a user chose in one project, by its difference from
// the defaults: a default that changes reaches everyone who never chose
// otherwise.
type ProjectPrefs struct {
	// Modes holds the permission mode by agent, where it isn't the agent's
	// default one.
	Modes map[string]string `json:"modes,omitempty"`
	// NoWorktree: they turned the worktree off.
	NoWorktree bool `json:"noWorktree,omitempty"`
}

// SessionPrefsPatch changes the defaults of the agents it lists, what was
// chosen in the projects it lists, and the instructions, theme, time zone,
// comment notifications, the room, bedtime mode and going on after a usage
// limit when given.
type SessionPrefsPatch struct {
	Agents       map[string]AgentDefaults `json:"agents"`
	Instructions *string                  `json:"instructions"`
	// InstructionsWas is what the instructions said when the user began to
	// change them: if they no longer do, ErrInstructionsChanged. (Without
	// it, as from a page of an older version, whatever they say goes.)
	InstructionsWas *string `json:"instructionsWas"`
	Theme           *string `json:"theme"`
	TimeZone        *string `json:"timezone"`
	// NoCommentPush turns Web Push about comments off (true) or on.
	NoCommentPush *bool `json:"noCommentPush"`
	// Room shows the room in the web UI (true) or not.
	Room *bool `json:"room"`
	// Avatar: the room's character for the user's agents ("" = default).
	Avatar *string `json:"avatar"`
	// Bedtime turns bedtime mode on or off, or changes its times.
	Bedtime *BedtimePatch `json:"bedtime"`
	// AutoContinue turns going on by itself after a usage limit on or off.
	AutoContinue *bool `json:"autoContinue"`
	// Projects: what the user chose in these projects.
	Projects map[string]ProjectPrefsPatch `json:"projects"`
}

// ProjectPrefsPatch changes the modes of the agents it lists ("" = the
// default) and the worktree when given.
type ProjectPrefsPatch struct {
	Modes      map[string]string `json:"modes"`
	NoWorktree *bool             `json:"noWorktree"`
}

// maxInstructions keeps the instructions well within what one command-line
// argument may hold.
const maxInstructions = 32 << 10

// themeName is what a theme (or an avatar) may be called: the UI's own ids.
var themeName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// prefsMu serializes changes to the preference files.
var prefsMu sync.Mutex

func (m *Manager) prefsPath(uid string) string {
	if uid == "" || uid == "." || uid == ".." || strings.ContainsAny(uid, `/\`) {
		return ""
	}
	return filepath.Join(m.st.Dir(), "users", uid, "session-prefs.json")
}

// SessionPrefs returns the user's preferences.
func (m *Manager) SessionPrefs(uid string) SessionPrefs {
	p := SessionPrefs{}
	if path := m.prefsPath(uid); path != "" {
		b, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(b, &p)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("session preferences of %s: %v", uid, err)
		}
	}
	if p.Agents == nil {
		p.Agents = map[string]AgentDefaults{}
	}
	return p
}

// ErrInstructionsChanged: they aren't any more what the user changed them
// from.
var ErrInstructionsChanged = errors.New("the instructions were changed on another device meanwhile")

// InstructionsText is the instructions as they are kept: without the
// surrounding space, with plain line breaks.
func InstructionsText(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

// PatchSessionPrefs changes the user's preferences and returns them.
func (m *Manager) PatchSessionPrefs(uid string, req SessionPrefsPatch) (SessionPrefs, error) {
	var seen map[string]bool
	if len(req.Projects) > 0 {
		seen = map[string]bool{}
		for _, p := range m.ClientProjects(uid) {
			seen[p.ID] = true
		}
	}
	p, err := m.changePrefs(uid, func(p *SessionPrefs) error {
		if err := m.applyPrefs(uid, p, req); err != nil {
			return err
		}
		return p.patchProjects(req.Projects, seen)
	})
	if err == nil && req.AutoContinue != nil {
		// Off, it takes back what it booked.
		m.goBg(func() { m.continueDue(m.now()) })
	}
	return p, err
}

// changePrefs changes the user's preferences with change, saves them and
// tells the user's pages.
func (m *Manager) changePrefs(uid string, change func(*SessionPrefs) error) (SessionPrefs, error) {
	path := m.prefsPath(uid)
	if path == "" {
		return SessionPrefs{}, ErrNotFound
	}
	prefsMu.Lock()
	defer prefsMu.Unlock()
	p := m.SessionPrefs(uid)
	if err := change(&p); err != nil {
		return SessionPrefs{}, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return SessionPrefs{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return SessionPrefs{}, err
	}
	if err := fsutil.WriteFile(path, b, 0o600); err != nil {
		return SessionPrefs{}, err
	}
	m.hub.BroadcastWhere(map[string]any{"t": "sessionPrefs", "prefs": p}, func(id string) bool { return id == uid })
	return p, nil
}

func (m *Manager) applyPrefs(uid string, p *SessionPrefs, req SessionPrefsPatch) error {
	for name, d := range req.Agents {
		if _, ok := agent.Modes[name]; !ok {
			return fmt.Errorf("unknown agent %q", name)
		}
		d.Model, d.Effort = pickSetting(d.Model, ""), pickSetting(d.Effort, "")
		if err := m.checkEffort(uid, name, d.Effort); err != nil {
			return err
		}
		if d == (AgentDefaults{}) {
			delete(p.Agents, name)
		} else {
			p.Agents[name] = d
		}
	}
	if req.Instructions != nil {
		text := InstructionsText(*req.Instructions)
		if was := req.InstructionsWas; was != nil && InstructionsText(*was) != p.Instructions && text != p.Instructions {
			return ErrInstructionsChanged
		}
		if len(text) > maxInstructions {
			return fmt.Errorf("the instructions are too long (at most %d KB)", maxInstructions>>10)
		}
		if strings.ContainsRune(text, 0) {
			return errors.New("the instructions contain a NUL character")
		}
		p.Instructions = text
	}
	if req.Theme != nil {
		switch v := *req.Theme; {
		case v == "" || v == "system":
			p.Theme = ""
		case themeName.MatchString(v):
			p.Theme = v
		default:
			return fmt.Errorf("unknown theme %q", v)
		}
	}
	if req.TimeZone != nil {
		tz := strings.TrimSpace(*req.TimeZone)
		if tz != "" {
			if _, _, err := parseSchedule("0 9 * * *", tz); err != nil || len(tz) > 64 {
				return fmt.Errorf("unknown time zone %q", tz)
			}
		}
		p.TimeZone = tz
	}
	if req.NoCommentPush != nil {
		p.NoCommentPush = *req.NoCommentPush
	}
	if req.Room != nil {
		p.Room = new(*req.Room)
	}
	if req.Avatar != nil {
		if v := *req.Avatar; v != "" && !themeName.MatchString(v) {
			return fmt.Errorf("unknown avatar %q", v)
		}
		p.Avatar = *req.Avatar
	}
	if req.Bedtime != nil {
		b, err := patchBedtime(p.Bedtime, *req.Bedtime)
		if err != nil {
			return err
		}
		p.Bedtime = b
	}
	if req.AutoContinue != nil {
		p.AutoContinue = *req.AutoContinue
	}
	return nil
}

// patchProjects changes what was chosen in the projects of req. seen are
// the projects the user sees: only those are kept.
func (p *SessionPrefs) patchProjects(req map[string]ProjectPrefsPatch, seen map[string]bool) error {
	if len(req) == 0 {
		return nil
	}
	if p.Projects == nil {
		p.Projects = map[string]ProjectPrefs{}
	}
	for pid, ch := range req {
		if !seen[pid] {
			return ErrNotFound
		}
		pp := p.Projects[pid]
		if pp.Modes == nil {
			pp.Modes = map[string]string{}
		}
		for name, mode := range ch.Modes {
			switch {
			case !agent.Known(name):
				return fmt.Errorf("unknown agent %q", name)
			case mode == "" || mode == agent.DefaultMode(name):
				delete(pp.Modes, name)
			case !validMode(name, mode):
				return fmt.Errorf("unknown mode %q", mode)
			default:
				pp.Modes[name] = mode
			}
		}
		if ch.NoWorktree != nil {
			pp.NoWorktree = *ch.NoWorktree
		}
		p.Projects[pid] = pp
	}
	// What says nothing any more goes, and so do projects that are gone.
	maps.DeleteFunc(p.Projects, func(pid string, pp ProjectPrefs) bool {
		return !seen[pid] || len(pp.Modes) == 0 && !pp.NoWorktree
	})
	return nil
}

// ResolveModelEffort is the model and reasoning effort a new session of
// agentName starts with for user uid: the ones asked for, else the user's
// defaults for that agent ("default" asks for the agent's own). Everything
// that starts sessions for a user without the new-session form (the Home
// agent, schedules) goes through here, so they all follow the same defaults.
func (m *Manager) ResolveModelEffort(uid, agentName, modelID, effort string) (string, string) {
	d := m.SessionPrefs(uid).Agents[agentName]
	return pickSetting(modelID, d.Model), pickSetting(effort, d.Effort)
}

// pickSetting is the value asked for, or def when none is; "default" is
// the agent's own default ("").
func pickSetting(asked, def string) string {
	switch v := strings.TrimSpace(asked); v {
	case "":
		return def
	case "default":
		return ""
	default:
		return v
	}
}

// checkEffort refuses a reasoning effort the agent does not take: neither
// one all its models take nor one the user's agent says a model of its
// takes (Codex's "ultra", say).
func (m *Manager) checkEffort(uid, agentName, effort string) error {
	list := slices.Clone(agent.Efforts[agentName])
	if effort == "" || slices.Contains(list, effort) {
		return nil
	}
	for _, mo := range m.AgentCapsFor(uid)[agentName].Models {
		if slices.Contains(mo.Efforts, effort) {
			return nil
		}
		for _, e := range mo.Efforts {
			if !slices.Contains(list, e) {
				list = append(list, e)
			}
		}
	}
	return fmt.Errorf("unknown effort %q for %s (one of: %s)", effort, agentName, strings.Join(list, ", "))
}
