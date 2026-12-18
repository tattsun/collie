package sandbox

import (
	"encoding/json"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Inside a paddock other than the default one, the user's agents and
// shells (in its Home and in its projects) get only what was chosen for
// that paddock. What the user set for all of their projects doesn't come
// in, as it may reach another customer's things:
//
//   - My environment: only the agents' own sign-in and model settings from
//     it (agentKey), which reach the agents' services, as the Claude
//     account does. The rest of it is set for the paddock instead
//     (PaddockEnvPath).
//   - Of the personal profile, all but its instructions and skills, and
//     the few settings named in paddockClaudeKeys, paddockCodexKeys and
//     paddockGitKeys (paddockProfile); and the personal and group plugins
//     (PluginLevels).
//   - claude.ai's connectors and Codex's apps, which reach the user's
//     accounts through Anthropic's and OpenAI's servers: off in every
//     container there, by a policy the agents obey (paddockPolicy), as in
//     a walled Home.

// agentPrefixes are the variables that sign the agents in and say where
// their requests go (as project secrets may not set: projectenv.go).
var agentPrefixes = []string{"ANTHROPIC_", "CLAUDE_CODE_", "OPENAI_", "CODEX_", "GEMINI_", "GOOGLE_GEMINI_", "AGY_", "OPENCODE_", "OPENROUTER_"}

// agentKey reports whether key, in My environment, is one of the agents'
// sign-in or model settings, which reach inside a paddock too. Not those
// that bring in configuration (OpenCode's, say, with its MCP servers and
// plugins), point the agents at other folders, or wrap their commands.
func agentKey(key string) bool {
	k := strings.ToUpper(strings.TrimSpace(key))
	if k == "ENABLE_CLAUDEAI_MCP_SERVERS" || k == "CLAUDE_CODE_SHELL_PREFIX" ||
		strings.Contains(k, "CONFIG") || strings.HasSuffix(k, "_HOME") || strings.HasSuffix(k, "_DIR") {
		return false
	}
	for _, p := range agentPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	for _, kv := range openCodeKeyVars {
		if k == kv[0] {
			return true
		}
	}
	return false
}

// AgentKeys lists the keys of KEY=VALUE text that reach inside paddocks
// from My environment, sorted.
func AgentKeys(content string) []string {
	var out []string
	for k := range ParseEnv(content) {
		if agentKey(k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

var paddockIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// paddockLabel is a container's collie.paddock label for a project in
// paddock pd ("" for the default one; "unknown" for one Collie can't
// place), with the paddock layout it was made for.
func paddockLabel(pd string) string {
	switch {
	case pd == "":
		return ""
	case paddockIDRe.MatchString(pd):
		return pd + "/" + paddockLayout
	}
	return "unknown/" + paddockLayout
}

// paddockLayout changes when what Collie mounts into the containers of a
// paddock's projects changes in a way that can't wait until nothing is at
// work in them: their next start makes them anew (Ensure). 2: their own
// agent sign-ins (signins.go).
const paddockLayout = "2"

// paddockDir holds what the user has for the paddock ("" for an id that
// can't be one).
func (m *Manager) paddockDir(userID, paddock string) string {
	if !paddockIDRe.MatchString(paddock) {
		return ""
	}
	return filepath.Join(m.UserDir(userID), "paddocks", paddock)
}

// PaddockEnvPath holds the user's own variables for the paddock: what
// their agents and shells there get instead of My environment ("" for an
// id that can't be a paddock's).
func (m *Manager) PaddockEnvPath(userID, paddock string) string {
	d := m.paddockDir(userID, paddock)
	if d == "" {
		return ""
	}
	return filepath.Join(d, "env")
}

// RemovePaddock forgets what every user had for the paddock (it was
// deleted).
func (m *Manager) RemovePaddock(paddock string) {
	if !paddockIDRe.MatchString(paddock) {
		return
	}
	dirs, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "users", "*", "paddocks", paddock))
	for _, d := range dirs {
		_ = os.RemoveAll(d)
	}
}

var signInMu sync.Mutex

// signInEnvFile is a copy of the user's My environment with only the
// agents' keys (agentKey), for their processes in paddocks ("" for none).
// Should the copy fail, they get none of it rather than all of it.
func (m *Manager) signInEnvFile(userID string) string {
	vals := readEnv(m.UserEnvPath(userID))
	maps.DeleteFunc(vals, func(k, _ string) bool { return !agentKey(k) })
	out := filepath.Join(m.UserDir(userID), "paddock-env", "agents.env")
	signInMu.Lock()
	defer signInMu.Unlock()
	if len(vals) == 0 {
		_ = os.Remove(out)
		return ""
	}
	if maps.Equal(readEnv(out), vals) {
		return out
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		log.Printf("the agents' keys of %s for paddocks: %v", userID, err)
		return ""
	}
	if err := writeEnvAtomic(out, vals); err != nil {
		log.Printf("the agents' keys of %s for paddocks: %v", userID, err)
		return ""
	}
	return out
}

// ownEnvFiles are the user's own env files for their processes in the
// project: My environment, or in a paddock, the agents' keys from it and
// what they set for that paddock. A project the manager can't place in a
// paddock gets the agents' keys alone.
func (m *Manager) ownEnvFiles(projectID, userID string) []string {
	pd := m.paddock(projectID)
	if pd == "" {
		return []string{m.UserEnvPath(userID)}
	}
	return []string{m.signInEnvFile(userID), m.PaddockEnvPath(userID, pd)}
}

// ---- the policy in every container of a paddock ----

// paddockPolicy is walledPolicy for the containers of a paddock's
// projects, whose network is the project's own: their agents keep their
// web tools, but not claude.ai's connectors and Codex's apps.
var paddockPolicy = []struct{ dir, mount, name, content string }{
	{"paddock-claude-code", "/etc/claude-code", "managed-settings.json",
		`{"env":{"ENABLE_CLAUDEAI_MCP_SERVERS":"false"}}` + "\n"},
	{"paddock-codex", "/etc/codex", "requirements.toml",
		"[feature_requirements]\napps = false\n"},
}

// paddockEnv is what every process in a paddock's project container gets,
// over the env files (the GitHub tokens are gitHubEnv's).
var paddockEnv = []string{"ENABLE_CLAUDEAI_MCP_SERVERS=false"}

func (m *Manager) writePaddockPolicy() error {
	walledPolicyMu.Lock()
	defer walledPolicyMu.Unlock()
	for _, f := range paddockPolicy {
		if err := writePolicyFile(m.walledPolicyDir(f.dir), f.name, f.content); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) paddockMounts() []string {
	var args []string
	for _, f := range paddockPolicy {
		args = append(args, "-v", m.walledPolicyDir(f.dir)+":"+f.mount+":ro")
	}
	return args
}

// ---- the profile in a paddock ----

// PaddockEffectiveDir is the merged profile mounted into the user's
// containers in the paddock ("" for an id that can't be a paddock's).
func (m *Manager) PaddockEffectiveDir(userID, paddock string) string {
	d := m.paddockDir(userID, paddock)
	if d == "" {
		return ""
	}
	return filepath.Join(d, "effective")
}

// effectiveFor is the merged profile the user's containers for the
// project mount: the paddock's for a project in one.
func (m *Manager) effectiveFor(projectID, userID string) string {
	pd := m.paddock(projectID)
	if pd == "" {
		return m.EffectiveDir(userID)
	}
	if d := m.PaddockEffectiveDir(userID, pd); d != "" {
		return d
	}
	// No paddock Collie knows: a profile with nothing personal.
	return filepath.Join(m.UserDir(userID), "paddocks", "unknown", "effective")
}

// Of the personal profile, a paddock gets the instructions and skills, and
// of the settings only those named below, which say how the agents and git
// behave: any other may carry a credential, or run a command that prints
// one (and the agents add new ones with each version).

// paddockClaudeKeys are the keys of the personal Claude Code settings that
// reach inside a paddock.
var paddockClaudeKeys = []string{"model", "permissions", "outputStyle", "alwaysThinkingEnabled",
	"includeCoAuthoredBy", "cleanupPeriodDays", "language", "spinnerTipsEnabled"}

// paddockCodexKeys are the top-level keys of the personal Codex config
// that reach inside a paddock, with plain values.
var paddockCodexKeys = []string{"model", "model_reasoning_effort", "model_reasoning_summary", "model_verbosity",
	"approval_policy", "sandbox_mode", "hide_agent_reasoning", "show_raw_agent_reasoning", "file_opener"}

// paddockGitKeys are the settings of the personal gitconfig that reach
// inside a paddock (section.key in lower case; none with a subsection).
var paddockGitKeys = []string{"user.name", "user.email", "init.defaultbranch",
	"pull.rebase", "pull.ff", "push.default", "push.autosetupremote", "fetch.prune",
	"merge.conflictstyle", "merge.ff", "rebase.autostash", "rebase.autosquash", "rerere.enabled",
	"color.ui", "core.autocrlf", "core.quotepath", "diff.algorithm", "diff.colormoved", "commit.verbose", "log.date"}

// paddockProfile is the personal profile's part that reaches inside a
// paddock (see the top of this file).
func paddockProfile(rel, content string) string {
	switch rel {
	case "claude/mcp.json":
		return ""
	case "claude/settings.json":
		v, err := parseJSONObject(content)
		if err != nil {
			return ""
		}
		out := map[string]any{}
		for _, k := range paddockClaudeKeys {
			if x, ok := v[k]; ok {
				out[k] = x
			}
		}
		if len(out) == 0 {
			return ""
		}
		b, _ := json.Marshal(out)
		return string(b)
	case "codex/config.toml":
		return paddockCodexConfig(content)
	case "gitconfig":
		return paddockGitconfig(content)
	}
	return content
}

// codexLine is a top-level TOML key with a plain value: a string without
// escapes, a boolean or a number.
var codexLine = regexp.MustCompile(`^\s*([A-Za-z0-9_]+)\s*=\s*("[^"\\]*"|'[^']*'|true|false|-?[0-9][0-9_]*(?:\.[0-9_]+)?)\s*(?:#.*)?$`)

// paddockCodexConfig keeps of a Codex config only the top-level keys of
// paddockCodexKeys (each once), and no table: whatever the text means,
// nothing else comes out of it.
func paddockCodexConfig(s string) string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			break // the tables, none of which reach in
		}
		mm := codexLine.FindStringSubmatch(line)
		if mm == nil || !slices.Contains(paddockCodexKeys, mm[1]) || seen[mm[1]] {
			continue
		}
		seen[mm[1]] = true
		out = append(out, mm[1]+" = "+mm[2])
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

var (
	gitHeader = regexp.MustCompile(`^\[\s*([A-Za-z0-9-]+)\s*\]\s*(?:[#;].*)?$`)
	gitKey    = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9-]*)\s*(?:=\s*("[^"\\]*"|[^"\\;#]*?))?\s*(?:[#;].*)?$`)
)

// paddockGitconfig keeps of git configuration text only the settings of
// paddockGitKeys, written anew. A line it can't read for certain (a
// header with a subsection or with more after it, a value continued on
// the next line, quotes or escapes) is left out, with what follows it
// under an unread header.
func paddockGitconfig(s string) string {
	var order []string
	vals := map[string][]string{}
	sec, cont := "", false
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		next := strings.HasSuffix(t, `\`)
		if cont || next {
			cont = next
			continue
		}
		if t == "" || t[0] == '#' || t[0] == ';' {
			continue
		}
		if t[0] == '[' {
			sec = ""
			if mm := gitHeader.FindStringSubmatch(t); mm != nil {
				sec = strings.ToLower(mm[1])
			}
			continue
		}
		mm := gitKey.FindStringSubmatch(t)
		if sec == "" || mm == nil {
			continue
		}
		key := strings.ToLower(mm[1])
		if !slices.Contains(paddockGitKeys, sec+"."+key) {
			continue
		}
		v := "true"
		if strings.Contains(t, "=") {
			v = strings.Trim(mm[2], `"`)
		}
		if _, ok := vals[sec]; !ok {
			order = append(order, sec)
		}
		vals[sec] = append(vals[sec], "\t"+key+" = \""+v+"\"")
	}
	var b strings.Builder
	for _, sec := range order {
		b.WriteString("[" + sec + "]\n" + strings.Join(vals[sec], "\n") + "\n")
	}
	return b.String()
}
