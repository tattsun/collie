package sandbox

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SignInFingerprint tells the account that the user's agents (agentName)
// in a project's container are signed in with from any other: the Claude
// account chosen for the project, its paddock or by default, with what it
// holds, or the paddock's sign-in of another agent. It stays the same
// while the agent only renews the tokens of its sign-in, and is the hash
// of it: nothing of the sign-in can be read from it.
//
// (Not all of OpenCode's sign-ins from the browser say whose they are:
// ChatGPT's do, others may look the same for another account.)
func (m *Manager) SignInFingerprint(agentName, projectID, uid string) string {
	s := m.SignInsOf(projectID, uid)
	var v string
	switch agentName {
	case "claude":
		v = m.claudeFingerprint(projectID, uid)
	case "codex":
		b, _, _ := m.readCodexAuth(s)
		v = codexAccount(b)
	case "antigravity":
		if l, ok := m.AntigravityLoginFor(s); ok {
			v = l.version()
		}
	case "opencode":
		v = m.openCodeAccounts(s)
	}
	return fingerprint(agentName, s.Paddock, v)
}

// HostSignInFingerprint is SignInFingerprint for agents that run on the
// server itself: Claude Code with the user's account for the project, if
// they have one, else, as Codex always, signed in as the server's user.
// (What Antigravity and OpenCode are signed in with there isn't known.)
func (m *Manager) HostSignInFingerprint(agentName, projectID, uid string) string {
	var v string
	home, _ := os.UserHomeDir()
	switch agentName {
	case "claude":
		if v = m.claudeFingerprint(projectID, uid); v == "" {
			var f struct {
				Account struct {
					ID string `json:"accountUuid"`
				} `json:"oauthAccount"`
			}
			b, _ := os.ReadFile(filepath.Join(orText(os.Getenv("CLAUDE_CONFIG_DIR"), home), ".claude.json"))
			_ = json.Unmarshal(b, &f)
			v = f.Account.ID
		}
	case "codex":
		b, _ := os.ReadFile(filepath.Join(orText(os.Getenv("CODEX_HOME"), filepath.Join(home, ".codex")), "auth.json"))
		v = codexAccount(b)
	}
	return fingerprint(agentName, "host", v)
}

// claudeFingerprint is the Claude account the user's agents use in the
// project ("" for none), with its env file.
func (m *Manager) claudeFingerprint(projectID, uid string) string {
	a, ok := m.ProjectAccount(projectID, uid)
	if !ok {
		return ""
	}
	b, _ := os.ReadFile(m.AccountEnvPath(uid, a.ID))
	return a.ID + "\n" + string(b)
}

// openCodeAccounts is what OpenCode's sign-ins say of whose they are, by
// provider: the key with the values that go with it (an Azure resource,
// say), or the account of a sign-in from the browser. (Unlike
// OpenCodeAuthFingerprintFor, which tells when OpenCode has to be started
// again.)
func (m *Manager) openCodeAccounts(s SignIns) string {
	all, _ := m.readOpenCodeAuth(s)
	of := map[string]openCodeEntryV1{}
	for id, raw := range all {
		var e openCodeEntryV1
		_ = json.Unmarshal(raw, &e)
		of[id] = openCodeEntryV1{Type: e.Type, Key: e.Key, Token: e.Token, AccountID: e.AccountID, Enterprise: e.Enterprise, Metadata: e.Metadata}
	}
	b, _ := json.Marshal(of) // (in the order of the providers)
	return string(b)
}

// codexAccount is whose login a Codex auth.json holds: the ChatGPT
// account and workspace, or the API key ("" for none).
func codexAccount(b []byte) string {
	var f struct {
		Key    *string `json:"OPENAI_API_KEY"`
		Tokens *struct {
			AccountID string `json:"account_id"`
		} `json:"tokens"`
	}
	if json.Unmarshal(b, &f) != nil {
		return ""
	}
	l := parseCodexAuth(b)
	switch {
	case l.Kind == "chatgpt" && f.Tokens != nil:
		return l.Email + "\n" + f.Tokens.AccountID
	case l.Kind == "apiKey" && f.Key != nil:
		return strings.TrimSpace(*f.Key)
	}
	return l.Kind
}

func fingerprint(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%q\n", p)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
