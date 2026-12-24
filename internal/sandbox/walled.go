package sandbox

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/tattsun/collie/internal/model"
)

// walledPolicy is the administrator's policy that every Claude Code and
// Codex in a walled-off container obeys, however it was started: by
// Collie, from a terminal, or by another agent. Their own web tools and
// connectors run on Anthropic's and OpenAI's servers, past the container's
// proxy, so they stay off. Claude Code takes managed settings over its
// flags, --settings and the user's settings (and their env over the
// process's); Codex takes requirements over -c and the user's config.
//
// Each directory is mounted read-only and whole, so nothing in the
// container can change the policy or add to it (Claude Code's drop-ins,
// Codex's config.toml and managed_config.toml beside it).
var walledPolicy = []struct{ dir, mount, name, content string }{
	{"claude-code", "/etc/claude-code", "managed-settings.json",
		`{"permissions":{"deny":["WebSearch","WebFetch"]},"env":{"ENABLE_CLAUDEAI_MCP_SERVERS":"false"}}` + "\n"},
	{"codex", "/etc/codex", "requirements.toml",
		"allowed_web_search_modes = [\"disabled\"]\n\n[feature_requirements]\napps = false\n"},
}

// walledWebPolicy is walledPolicy for a walled container of a paddock's
// Home whose member turned connectors on there, as its owner allows
// (bring.go): only the web tools stay off.
var walledWebPolicy = []struct{ dir, mount, name, content string }{
	{"web-claude-code", "/etc/claude-code", "managed-settings.json",
		`{"permissions":{"deny":["WebSearch","WebFetch"]}}` + "\n"},
	{"web-codex", "/etc/codex", "requirements.toml",
		"allowed_web_search_modes = [\"disabled\"]\n"},
}

var walledPolicyMu sync.Mutex

func (m *Manager) walledPolicyDir(dir string) string {
	return filepath.Join(m.cfg.DataDir, "walled", dir)
}

// agentPolicies are the agents' policies by name (policyFor).
var agentPolicies = map[string][]struct{ dir, mount, name, content string }{
	"walled":     walledPolicy,
	"walled-web": walledWebPolicy,
	"paddock":    paddockPolicy,
}

// writePolicies writes the policies where policyMounts mounts them from.
func (m *Manager) writePolicies() error {
	walledPolicyMu.Lock()
	defer walledPolicyMu.Unlock()
	for _, name := range slices.Sorted(maps.Keys(agentPolicies)) {
		for _, f := range agentPolicies[name] {
			if err := writePolicyFile(m.walledPolicyDir(f.dir), f.name, f.content); err != nil {
				return err
			}
		}
	}
	return nil
}

// policyMounts mounts the policy (none for "").
func (m *Manager) policyMounts(name string) []string {
	var args []string
	for _, f := range agentPolicies[name] {
		args = append(args, "-v", m.walledPolicyDir(f.dir)+":"+f.mount+":ro")
	}
	return args
}

// writePolicyFile writes a policy's file, read-only, unless it is so
// already (the agents read it at any time: it is replaced at once).
func writePolicyFile(dir, name, content string) error {
	path := filepath.Join(dir, name)
	if b, err := os.ReadFile(path); err == nil && string(b) == content {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := path + ".new"
	os.Remove(tmp)
	if err := os.WriteFile(tmp, []byte(content), 0o444); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SetWalledOpen tells the manager which walled containers (SetWalled) may
// be on the whole internet: the Homes of a paddock whose owner chose so.
// All else of the wall holds there (the GitHub connection, connectors),
// but their agents' own web tools work: they obey the policy of the
// paddock's projects (paddockPolicy), not the walled one. Unset, none is.
func (m *Manager) SetWalledOpen(f func(projectID string) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.open = f
}

func (m *Manager) isOpen(projectID string) bool {
	m.mu.Lock()
	f := m.open
	m.mu.Unlock()
	return f != nil && f(projectID)
}

// policyFor says which of the agents' policies the user's container for
// p (as it is to be: Spec.Project) obeys: walledPolicy, walledWebPolicy,
// paddockPolicy, or none (""). A walled one gets a walled policy (no web
// tools) unless both say it is open: SetWalledOpen, and its network (the
// internet, not an allowlist nor anything else), so that neither alone
// turns the web tools on. Connectors stay off in a paddock but for a
// member who turned them on there, as its owner allows (connectorsOn).
func (m *Manager) policyFor(p model.Project, userID string) string {
	return m.policyWith(p, m.connectorsOn(p.ID, userID))
}

// policyWith is policyFor, conn saying whether connectors are on there.
func (m *Manager) policyWith(p model.Project, conn bool) string {
	switch {
	case m.isWalled(p.ID) && (p.Network != "" || !m.isOpen(p.ID)):
		if conn {
			return "walled-web"
		}
		return "walled"
	case (m.isWalled(p.ID) || m.paddock(p.ID) != "") && !conn:
		return "paddock"
	}
	return ""
}
