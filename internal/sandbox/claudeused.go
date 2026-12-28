package sandbox

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Where what the user's Claude agents run on comes from (ClaudeUse.From).
const (
	ClaudeFromAccount     = "account"      // the account chosen
	ClaudeFromServer      = "server"       // the global environment
	ClaudeFromMine        = "mine"         // My environment
	ClaudeFromMyVariables = "my-variables" // the user's variables for the paddock
	ClaudeFromPaddock     = "paddock"      // the paddock's secrets
	ClaudeFromProject     = "project"      // the project's secrets
	ClaudeFromSettings    = "settings"     // Claude Code's settings.json, the user's or everyone's
	ClaudeFromLogin       = "login"        // a login made in the project's container (claude, then /login)
	ClaudeFromHost        = "host"         // for a project that runs on the server itself: the server user's own
)

// ClaudeUse says what the user's Claude agents run on somewhere: which of
// their accounts is chosen there, and whether that is what they get, or a
// key found elsewhere instead. By name of the place only: neither a value
// nor a variable's name is told here.
type ClaudeUse struct {
	// From: ClaudeFrom…, or "" for nothing Collie knows of.
	From string `json:"from"`
	// Account is the account chosen ("" none), used where From says so.
	Account string `json:"account,omitempty"`
	// Lost: the account chosen was deleted, and Claude Code doesn't start
	// until the user chooses again (AccountLost).
	Lost bool `json:"lost,omitempty"`
}

// ClaudeUsed is what the user's Claude agents run on in the project, or
// with projectID "" in the projects in the paddock ("" the default one)
// that have no choice of their own. It follows what their processes get
// (envFiles) and the order Claude Code goes by when it finds more than one
// (code.claude.com/docs/en/authentication): a cloud provider, then
// ANTHROPIC_AUTH_TOKEN, ANTHROPIC_API_KEY, apiKeyHelper, a plan's token, a
// login.
//
// It only reads: the copies that processes get aren't made for somebody
// who looks at a page.
func (m *Manager) ClaudeUsed(projectID, paddock, userID string) ClaudeUse {
	return m.claudeUsed(projectID, paddock, userID, false)
}

// ClaudeUsedOnHost is ClaudeUsed for a project that runs on the server
// itself, outside paddocks: what the env files give comes on top of what
// the server was started with (HostEnv).
func (m *Manager) ClaudeUsedOnHost(projectID, userID string) ClaudeUse {
	return m.claudeUsed(projectID, "", userID, true)
}

func (m *Manager) claudeUsed(projectID, paddock, userID string, host bool) ClaudeUse {
	if projectID != "" {
		paddock = m.paddock(projectID)
	}
	accountsMu.Lock()
	f, err := m.loadAccounts(userID)
	accountsMu.Unlock()
	if err != nil {
		return ClaudeUse{}
	}
	a, lost := f.pick(projectID, paddock)
	if lost {
		return ClaudeUse{Lost: true}
	}
	env := m.claudeEnv(projectID, paddock, userID, a.ID, host)
	use := ClaudeUse{Account: a.ID}
	switch {
	case envOn(env[EnvUseBedrock].val):
		switch {
		case env["AWS_BEARER_TOKEN_BEDROCK"].val != "":
			use.From = env["AWS_BEARER_TOKEN_BEDROCK"].from
		case m.accountSignsIn(userID, a.ID): // (its role's credentials: ssoBlank)
			use.From = ClaudeFromAccount
		case env["AWS_ACCESS_KEY_ID"].val != "":
			use.From = env["AWS_ACCESS_KEY_ID"].from
		default:
			use.From = env[EnvUseBedrock].from
		}
	case envOn(env["CLAUDE_CODE_USE_VERTEX"].val):
		use.From = env["CLAUDE_CODE_USE_VERTEX"].from
	case envOn(env["CLAUDE_CODE_USE_FOUNDRY"].val):
		use.From = env["CLAUDE_CODE_USE_FOUNDRY"].from
	case env["ANTHROPIC_AUTH_TOKEN"].val != "":
		use.From = env["ANTHROPIC_AUTH_TOKEN"].from
	case env["ANTHROPIC_API_KEY"].val != "":
		use.From = env["ANTHROPIC_API_KEY"].from
	case env["apiKeyHelper"].val != "":
		use.From = ClaudeFromSettings
	case env[EnvOAuthToken].val != "":
		use.From = env[EnvOAuthToken].from
	case a.ID != "":
		use.From = ClaudeFromAccount // (a gateway without a key, say)
	case env["ANTHROPIC_BASE_URL"].val != "":
		use.From = env["ANTHROPIC_BASE_URL"].from
	case host:
		use.From = ClaudeFromHost
	case projectID != "" && fileNonEmpty(filepath.Join(m.HomeDir(projectID, userID), ".claude", ".credentials.json")):
		use.From = ClaudeFromLogin
	}
	return use
}

// accountSignsIn reports whether the account signs in to AWS (sso.go).
func (m *Manager) accountSignsIn(uid, id string) bool {
	_, err := readSSO(m.AccountSSOPath(uid, id))
	return err == nil
}

type claudeVar struct{ val, from string }

// claudeEnv is the environment the user's agents get, as envFiles has it,
// each variable with where it is from, and over it what Claude Code's
// settings set themselves (their "env", and "apiKeyHelper" by that name:
// the profile's, which is mounted into containers).
func (m *Manager) claudeEnv(projectID, paddock, userID, account string, host bool) map[string]claudeVar {
	inPaddock := func(ok func(string) bool, vals map[string]string) map[string]string {
		if paddock != "" {
			maps.DeleteFunc(vals, func(k, _ string) bool { return !ok(k) })
		}
		return vals
	}
	server := readEnv(m.SharedEnvPath())
	mine := inPaddock(agentKey, readEnv(m.UserEnvPath(userID)))
	var there, own, secrets, project map[string]string
	if paddock != "" {
		there, secrets = readEnv(m.PaddockEnvPath(userID, paddock)), readEnv(m.PaddockSecretsPath(paddock))
	}
	if projectID != "" {
		project = readEnv(m.ProjectEnvPath(projectID))
	}
	if account != "" {
		own = readEnv(m.AccountEnvPath(userID, account))
		bedrock := envOn(own[EnvUseBedrock])
		own = inPaddock(func(k string) bool { return accountKey(k, bedrock) }, own)
	}
	// (As usesBedrock.)
	bedrock := envOn(mine[EnvUseBedrock]) || envOn(there[EnvUseBedrock]) || envOn(own[EnvUseBedrock]) || paddock != "" && envOn(server[EnvUseBedrock])
	aws := func(k string) bool { return bedrock && strings.HasPrefix(strings.ToUpper(k), "AWS_") }
	maps.DeleteFunc(secrets, func(k, _ string) bool { return PaddockSecretReserved(k) || aws(k) })
	maps.DeleteFunc(project, func(k, _ string) bool { return ReservedProjectKey(k) || aws(k) })

	out := map[string]claudeVar{}
	add := func(from string, vals map[string]string) {
		for k, v := range vals {
			out[k] = claudeVar{strings.TrimSpace(strings.Trim(strings.TrimSpace(v), `"'`)), from}
		}
	}
	if host {
		vals := map[string]string{}
		for _, k := range slices.Concat(claudeAuthVars, []string{"AWS_ACCESS_KEY_ID"}) {
			vals[k] = os.Getenv(k)
		}
		add(ClaudeFromHost, vals)
	}
	add(ClaudeFromServer, server)
	add(ClaudeFromMine, mine)
	add(ClaudeFromPaddock, secrets)
	add(ClaudeFromMyVariables, there)
	add(ClaudeFromProject, project)
	add(ClaudeFromAccount, own)
	if host {
		return out
	}
	dirs := []string{m.SharedPath()}
	if paddock == "" {
		dirs = append(dirs, m.PersonalDir(userID)) // (neither setting of it reaches a paddock: paddockClaudeKeys)
	}
	for _, dir := range dirs {
		var s struct {
			Helper string         `json:"apiKeyHelper"`
			Env    map[string]any `json:"env"`
		}
		b, err := os.ReadFile(filepath.Join(dir, "claude", "settings.json"))
		if err != nil || json.Unmarshal(b, &s) != nil {
			continue
		}
		vals := map[string]string{}
		for k, v := range s.Env {
			vals[k], _ = v.(string)
		}
		if s.Helper != "" {
			vals["apiKeyHelper"] = s.Helper
		}
		add(ClaudeFromSettings, vals)
	}
	return out
}
