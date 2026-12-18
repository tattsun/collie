package sandbox

import (
	"os"
	"path/filepath"
	"sync"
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
		dir := m.walledPolicyDir(f.dir)
		path := filepath.Join(dir, f.name)
		if b, err := os.ReadFile(path); err == nil && string(b) == f.content {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		tmp := path + ".new"
		os.Remove(tmp)
		if err := os.WriteFile(tmp, []byte(f.content), 0o444); err != nil {
			return err
		}
		if err := os.Rename(tmp, path); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) walledMounts() []string {
	var args []string
	for _, f := range walledPolicy {
		args = append(args, "-v", m.walledPolicyDir(f.dir)+":"+f.mount+":ro")
	}
	return args
}
