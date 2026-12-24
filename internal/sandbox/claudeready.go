package sandbox

import (
	"os"
	"path/filepath"
	"strings"
)

// claudeAuthVars are the variables that give Claude Code a way to reach
// Claude (a token, a key, a gateway or a cloud provider).
var claudeAuthVars = []string{
	EnvOAuthToken, "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL",
	EnvUseBedrock, "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "AWS_BEARER_TOKEN_BEDROCK",
}

// claudeSettingsHints, found in a Claude settings file, mean it may give
// Claude Code its credentials (an apiKeyHelper, or env entries).
var claudeSettingsHints = []string{"apiKeyHelper", "ANTHROPIC_", "CLAUDE_CODE_USE_"}

// ClaudeReady reports whether the user's agents in a project that runs in a
// container have something to reach Claude with: an agent account of
// theirs, a token or key in an environment file the container gets (global,
// personal, the account's, the project's), a login made inside the
// container (claude, then /login, in a terminal there), or Claude settings
// in the profile that may supply one. It errs on the side of yes: it only
// says no when Claude Code would surely find nothing, or when Collie
// wouldn't start it (AccountLost).
func (m *Manager) ClaudeReady(projectID, uid string) bool {
	if m.AccountLost(projectID, uid) {
		return false
	}
	accountsMu.Lock()
	f, err := m.loadAccounts(uid)
	accountsMu.Unlock()
	if err != nil || len(f.Accounts) > 0 {
		return true
	}
	for _, path := range m.envFiles(projectID, uid) {
		vals := readEnv(path)
		for _, k := range claudeAuthVars {
			if strings.TrimSpace(strings.Trim(strings.TrimSpace(vals[k]), `"'`)) != "" {
				return true
			}
		}
	}
	if fileNonEmpty(filepath.Join(m.HomeDir(projectID, uid), ".claude", ".credentials.json")) {
		return true
	}
	for _, dir := range []string{m.EffectiveDir(uid), m.SharedPath(), m.PersonalDir(uid)} {
		b, err := os.ReadFile(filepath.Join(dir, "claude", "settings.json"))
		if err != nil {
			continue
		}
		for _, h := range claudeSettingsHints {
			if strings.Contains(string(b), h) {
				return true
			}
		}
	}
	return false
}
