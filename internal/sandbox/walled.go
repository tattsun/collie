package sandbox

import (
	"os"
	"path/filepath"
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

var walledPolicyMu sync.Mutex

func (m *Manager) walledPolicyDir(dir string) string {
	return filepath.Join(m.cfg.DataDir, "walled", dir)
}

// writeWalledPolicy writes the policy where walledMounts mounts it from.
func (m *Manager) writeWalledPolicy() error {
	walledPolicyMu.Lock()
	defer walledPolicyMu.Unlock()
	for _, f := range walledPolicy {
		if err := writePolicyFile(m.walledPolicyDir(f.dir), f.name, f.content); err != nil {
			return err
		}
	}
	return nil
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

func (m *Manager) walledMounts() []string {
	var args []string
	for _, f := range walledPolicy {
		args = append(args, "-v", m.walledPolicyDir(f.dir)+":"+f.mount+":ro")
	}
	return args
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

// policyFor says which of the agents' policies the containers of p (as
// they are to be: Spec.Project) obey: walledPolicy, paddockPolicy, or
// none. A walled one gets the walled policy (no web tools) unless both
// say it is open: SetWalledOpen, and its network (the internet, not an
// allowlist nor anything else), so that neither alone turns the web tools
// on.
func (m *Manager) policyFor(p model.Project) string {
	switch {
	case m.isWalled(p.ID) && (p.Network != "" || !m.isOpen(p.ID)):
		return "walled"
	case m.isWalled(p.ID) || m.paddock(p.ID) != "":
		return "paddock"
	}
	return ""
}
