package sandbox

import (
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/model"
)

// Project secrets (ProjectEnvPath) reach the agents and shells of every
// member of the project. Whoever manages the project writes them, and the
// other members can't read them, so they may not set what steers a
// member's agent itself:
//
//   - which account it uses and where its requests go (ANTHROPIC_*,
//     CLAUDE_*, OPENAI_*, CODEX_*, GEMINI_*, AGY_*, OPENCODE_*,
//     OPENROUTER_*, proxies): someone else's key, or a gateway or proxy
//     that reads every request and token (OpenCode's configuration, which
//     also loads plugins, can come in an OPENCODE_ variable);
//   - which certificates it trusts (SSL_CERT_*, NODE_EXTRA_CA_CERTS, …),
//     which lets a proxy read its TLS traffic;
//   - code it loads or runs on the side (NODE_OPTIONS, LD_*, BASH_ENV,
//     PATH, git's ssh command, askpass and configuration, gh's
//     configuration, …).
//
// Such keys are refused when saved (ReservedProjectKeys), and left out
// where an older file still has them. The member's own Claude account
// comes after the project's secrets (envFiles), so its variables win; for
// a member whose account is Bedrock, the project's AWS_* variables are
// left out altogether, so that their account's AWS settings decide what
// Claude connects with (an AWS_ACCESS_KEY_ID would otherwise win over
// their AWS_PROFILE).

var reservedPrefixes = []string{
	"ANTHROPIC_", "CLAUDE_", "OPENAI_", "CODEX_",
	"GEMINI_", "GOOGLE_GEMINI_", "AGY_", "OPENCODE_", "OPENROUTER_",
	"LD_", "SSL_CERT_", "GIT_SSL_", "GIT_CONFIG", "GIT_SSH", "SSH_ASKPASS",
}

var reservedKeys = map[string]bool{
	"NODE_OPTIONS": true, "NODE_EXTRA_CA_CERTS": true, "NODE_TLS_REJECT_UNAUTHORIZED": true, "NODE_PATH": true,
	"REQUESTS_CA_BUNDLE": true, "CURL_CA_BUNDLE": true,
	"GIT_ASKPASS": true, "GIT_EXEC_PATH": true, "GIT_PROXY_COMMAND": true, "GH_CONFIG_DIR": true,
	"PATH": true, "HOME": true, "SHELL": true, "BASH_ENV": true, "ENV": true, "PROMPT_COMMAND": true, "XDG_CONFIG_HOME": true,
}

// ReservedProjectKey reports whether project secrets may not set key (in
// any case: curl reads https_proxy, say).
func ReservedProjectKey(key string) bool {
	k := strings.ToUpper(strings.TrimSpace(key))
	if strings.HasSuffix(k, "_PROXY") || reservedKeys[k] {
		return true
	}
	for _, p := range reservedPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}

// ReservedProjectKeys lists the keys of KEY=VALUE text that project
// secrets may not set, sorted.
func ReservedProjectKeys(content string) []string {
	var out []string
	for k := range ParseEnv(content) {
		if ReservedProjectKey(k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// usesBedrock reports whether the user's agents in the project reach
// Claude through AWS Bedrock (their account for it, or their own
// variables, says so; in a paddock, the global environment too, whose AWS
// keys the paddock's or the project's secrets would otherwise override
// for every member).
func (m *Manager) usesBedrock(projectID, userID string) bool {
	files := append(m.ownEnvFiles(projectID, userID), m.accountFile(projectID, userID))
	if m.paddock(projectID) != "" {
		files = append(files, m.SharedEnvPath())
	}
	for _, f := range files {
		if f == "" {
			continue
		}
		switch v := strings.ToLower(strings.Trim(strings.TrimSpace(readEnv(f)[EnvUseBedrock]), `"'`)); v {
		case "", "0", "false":
		default:
			return true
		}
	}
	return false
}

// projectVars is what of the project's secrets vals the user's processes
// get: without the reserved keys, and without AWS_* for a Bedrock user.
func (m *Manager) projectVars(projectID, userID string, vals map[string]string) map[string]string {
	bedrock := m.usesBedrock(projectID, userID)
	keep := make(map[string]string, len(vals))
	for k, v := range vals {
		if ReservedProjectKey(k) || bedrock && strings.HasPrefix(strings.ToUpper(k), "AWS_") {
			continue
		}
		keep[k] = v
	}
	return keep
}

// projectEnvFile is the env file of the project's secrets for the user's
// processes: the project's own, or a copy of it without what they don't
// get ("" for none). Should the copy fail, they get none of them rather
// than what they may not.
func (m *Manager) projectEnvFile(projectID, userID string) string {
	path := m.ProjectEnvPath(projectID)
	if !fileNonEmpty(path) {
		return ""
	}
	vals := readEnv(path)
	keep := m.projectVars(projectID, userID, vals)
	if len(keep) == len(vals) {
		return path
	}
	if len(keep) == 0 {
		return ""
	}
	out := filepath.Join(m.UserDir(userID), "project-env", projectID+".env")
	if err := writeEnvAtomic(out, keep); err != nil {
		log.Printf("project %s: the secrets for %s: %v", projectID, userID, err)
		return ""
	}
	return out
}

// writeEnvAtomic writes vals as writeEnv does, through a temporary file,
// so that a process starting meanwhile reads the old file or the new one.
func writeEnvAtomic(path string, vals map[string]string) error {
	tmp := path + ".tmp-" + model.NewID()
	if err := writeEnv(tmp, vals, nil); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ProjectEnvKeys names the project's secrets: those the user's processes
// get, and those nobody gets (reserved keys an older file still has).
func (m *Manager) ProjectEnvKeys(projectID, userID string) (keys, ignored []string) {
	vals := readEnv(m.ProjectEnvPath(projectID))
	for k := range m.projectVars(projectID, userID, vals) {
		keys = append(keys, k)
	}
	for k := range vals {
		if ReservedProjectKey(k) {
			ignored = append(ignored, k)
		}
	}
	slices.Sort(keys)
	slices.Sort(ignored)
	return keys, ignored
}
