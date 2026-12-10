package session

import (
	"errors"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// Keeping an MCP server that waits for a sign-in (Session.MCPAuth, see
// mcpauth.go) out of a project, from the session that lists it. A plugin's
// server ("plugin:<plugin>:<server>", as Claude Code names them) goes with
// its plugin, which the project's plugin level turns off (Project →
// Settings → Plugins), as the project's managers may. That applies to the
// agents started afterwards: the session's agent has the server loaded, so
// the session stops listing it until its agent starts again (without it).
//
// Other servers have no level of the project's to turn them off at: the
// global and personal profiles' (one MCP config for all of a user's
// projects) and the repository's .mcp.json (the repository's own files).

var errMCPNotPlugin = errors.New("this MCP server doesn't come from a plugin that can be turned off for the project")

// mcpServerPlugin is the name of the plugin a plugin's MCP server comes
// from.
func mcpServerPlugin(server string) (string, bool) {
	rest, ok := strings.CutPrefix(server, "plugin:")
	if !ok {
		return "", false
	}
	name, srv, ok := strings.Cut(rest, ":")
	return name, ok && name != "" && srv != ""
}

// offablePlugins maps plugin names to the plugins of that name that turning
// off for the project keeps out of the session owner's agents there:
// plugins Collie installed for them, turned on at a level the project's
// overrides. A name the repository turns on (its settings win over the
// project's), or one installed by hand (Collie leaves it), has none.
func (m *Manager) offablePlugins(p model.Project, sess model.Session) map[string][]string {
	out := map[string][]string{}
	// A sealed session's agent has a home of its own, without plugins.
	if m.sb == nil || !p.Isolated() || sess.Sealed || sess.Agent != "claude" {
		return out
	}
	levels, _ := m.sb.PluginLevels(p, sess.Owner, sess.Cwd)
	eff, _ := sandbox.MergePlugins(levels)
	ours := m.sb.InstalledByCollie(p.ID, sess.Owner)
	stays := map[string]bool{}
	for _, e := range eff {
		if !e.Enabled {
			continue
		}
		name := sandbox.PluginName(e.ID)
		if e.From == sandbox.LevelRepo || !ours[e.ID] {
			stays[name] = true
			continue
		}
		out[name] = append(out[name], e.ID)
	}
	for name := range stays {
		delete(out, name)
	}
	return out
}

// MCPOffable lists the servers in the session's sign-in list that a may
// keep out of its project by turning their plugin off there.
func (m *Manager) MCPOffable(a Actor, sid string) ([]string, error) {
	sess, err := m.ownSession(a.ID, sid)
	if err != nil {
		return nil, err
	}
	out := []string{}
	p, ok := m.st.Project(sess.ProjectID)
	if !ok || !m.ProjectManageable(a.ID, p) || len(sess.MCPAuth) == 0 {
		return out, nil
	}
	plugins := m.offablePlugins(p, sess)
	for _, server := range sess.MCPAuth {
		if name, ok := mcpServerPlugin(server); ok && len(plugins[name]) > 0 {
			out = append(out, server)
		}
	}
	return out, nil
}

// MCPOff is what turning a server off for a session's project turns off.
type MCPOff struct {
	Project model.Project
	Plugins []string
}

// MCPOffPlan checks that a may turn server off for the session's project,
// and returns what that turns off. (A group project's plugins reach every
// member's agents: the caller asks for a recent passkey check first.)
func (m *Manager) MCPOffPlan(a Actor, sid, server string) (MCPOff, error) {
	sess, err := m.ownSession(a.ID, sid)
	if err != nil {
		return MCPOff{}, err
	}
	p, ok := m.st.Project(sess.ProjectID)
	if !ok {
		return MCPOff{}, ErrNotFound
	}
	if !m.ProjectManageable(a.ID, p) {
		return MCPOff{}, ErrForbidden
	}
	name, ok := mcpServerPlugin(strings.TrimSpace(server))
	if !ok {
		return MCPOff{}, errMCPNotPlugin
	}
	ids := m.offablePlugins(p, sess)[name]
	if len(ids) == 0 {
		return MCPOff{}, errMCPNotPlugin
	}
	return MCPOff{Project: p, Plugins: ids}, nil
}

// MCPTurnOff turns the plugin that brings server off for the session's
// project, and takes the server off the session's list (see hideMCP). It
// returns the plugins turned off.
func (m *Manager) MCPTurnOff(a Actor, sid, server string) ([]string, error) {
	server = strings.TrimSpace(server)
	plan, err := m.MCPOffPlan(a, sid, server)
	if err != nil {
		return nil, err
	}
	path := m.sb.ProjectPluginsPath(plan.Project.ID)
	m.projPluginsMu.Lock()
	set, err := sandbox.ReadPluginSet(path)
	if err == nil {
		if set.EnabledPlugins == nil {
			set.EnabledPlugins = map[string]bool{}
		}
		for _, id := range plan.Plugins {
			set.EnabledPlugins[id] = false
		}
		err = sandbox.WritePluginSet(path, set)
	}
	m.projPluginsMu.Unlock()
	if err != nil {
		return nil, err
	}
	m.record(a, m.projectEntry(plan.Project, audit.Entry{Action: audit.PluginsProject, Detail: set.Summary()}))
	m.hideMCP(sid, server)
	return plan.Plugins, nil
}

// hideMCP takes server off the session's sign-in list for as long as its
// agent runs: each turn's init message lists it again (see sink.Meta).
func (m *Manager) hideMCP(sid, server string) {
	if r := m.loadedRuntime(sid); r != nil {
		r.mu.Lock()
		cur := r.cur
		r.mu.Unlock()
		if cur != nil {
			cur.hideMCP(server)
		}
	}
	m.updateSession(sid, func(s *model.Session) {
		if i := slices.Index(s.MCPAuth, server); i >= 0 {
			s.MCPAuth = slices.Delete(slices.Clone(s.MCPAuth), i, i+1)
			if len(s.MCPAuth) == 0 {
				s.MCPAuth = nil
			}
		}
	})
}

// hideMCP keeps server off the sign-in lists this run reports.
func (s *sink) hideMCP(server string) {
	s.mcpMu.Lock()
	defer s.mcpMu.Unlock()
	if s.mcpOff == nil {
		s.mcpOff = map[string]bool{}
	}
	s.mcpOff[server] = true
}

// shownMCP is a sign-in list this run reports, without what was hidden.
func (s *sink) shownMCP(names []string) []string {
	s.mcpMu.Lock()
	defer s.mcpMu.Unlock()
	if len(s.mcpOff) == 0 || !slices.ContainsFunc(names, func(n string) bool { return s.mcpOff[n] }) {
		return names
	}
	out := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return s.mcpOff[n] })
	if len(out) == 0 {
		return nil
	}
	return out
}
