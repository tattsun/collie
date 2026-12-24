package session

import (
	"errors"
	"os"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
)

// ClaudeLoginShell prepares a process in the user's Home container for the
// guided Claude sign-in: the argv to run (with a pty) and a function that
// signals it. Variables that would change how `claude setup-token` behaves
// (an existing token, a Bedrock switch) are blanked.
func (m *Manager) ClaudeLoginShell(a Actor, id string, command []string) (model.Project, []string, func(string), error) {
	if m.sb == nil || !m.sb.Available() {
		return model.Project{}, nil, nil, errors.New("signing in from here needs podman on the server — run `claude setup-token` yourself and paste the token")
	}
	home, err := m.EnsureHome(a)
	if err != nil {
		return home, nil, nil, err
	}
	if err := m.EnsureContainer(home, a.ID); err != nil {
		return home, nil, nil, err
	}
	env := []string{"CLAUDE_CODE_OAUTH_TOKEN=", "ANTHROPIC_API_KEY=", "CLAUDE_CODE_USE_BEDROCK=", "BROWSER=true"}
	argv, kill := m.sb.Exec(home.ID, a.ID, home.Path, id, true, env, command)
	return home, argv, kill, nil
}

// errHomeClaude: a Home has no choice of its own.
var errHomeClaude = errors.New("a Home uses the Claude account chosen for its paddock (the default paddock's: your default)")

// errClaudeAccountLost: the account chosen for a session's project, or for
// its paddock, was deleted. Its agent doesn't go on with another: the work
// of one customer would count as, and be paid by, another's.
var errClaudeAccountLost = errors.New("The Claude account you chose here was deleted, and Claude Code doesn't go on with another one by itself. Choose one in the project's Settings, or for the whole paddock on its page.")

// SetClaudeProjectAccount picks the user's Claude account for a project
// they can see ("": its paddock's, or their default).
func (m *Manager) SetClaudeProjectAccount(uid, projectID, accountID string) error {
	if m.sb == nil {
		return errors.New("isolation is not available")
	}
	p, ok := m.st.Project(projectID)
	if !ok || !m.ProjectVisible(uid, p) {
		return ErrNotFound
	}
	if p.Home && accountID != "" {
		return errHomeClaude
	}
	return m.sb.SetProjectAccount(uid, projectID, accountID)
}

// SetClaudePaddockAccount picks the Claude account the user's agents use in
// a paddock they see: in their Home there and in its projects without a
// choice of their own ("": their default). Each member of a group chooses
// theirs. Like the choice for a project, it reaches the agents and shells
// started from now on, and takes no passkey check: adding an account did.
func (m *Manager) SetClaudePaddockAccount(a Actor, id, accountID string) error {
	if m.sb == nil {
		return errors.New("isolation is not available")
	}
	// (Held: the paddock isn't deleted, nor does the user leave its group,
	// before the choice is there to be forgotten with the rest.)
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return err
	}
	if err := m.sb.SetPaddockAccount(a.ID, pd.ID, accountID); err != nil {
		return err
	}
	m.record(a, audit.Entry{Action: audit.PaddockClaudeAccount, Scope: audit.ScopePersonal, User: a.ID, Target: "paddock:" + pd.ID, TargetName: pd.Name,
		Detail: map[string]any{"account": accountID, "accountName": m.sb.AccountName(a.ID, accountID)}})
	return nil
}

// claudeModel is the model a Claude agent of uid's in project p runs: id,
// or, for a model's Amazon Bedrock ID (global.anthropic.claude-sonnet-5-5),
// the name Anthropic's API knows it by when the agent's account doesn't
// take those IDs. Collie keeps one list of Claude's models per user, from
// whichever account their agents last reported it with, so a schedule, a
// default or a session can name a Bedrock model where another account is
// in use. The other way needs nothing: Claude Code on Bedrock takes
// Anthropic's names.
func (m *Manager) claudeModel(p model.Project, uid, id string) string {
	name := agent.AnthropicModel(id)
	if name == id || m.sb == nil {
		return id
	}
	var base []string
	if !p.Isolated() {
		base = os.Environ() // the server's own, under Collie's (see HostEnv)
	}
	if m.sb.TakesBedrockModelIDs(p.ID, uid, base) {
		return id
	}
	return name
}
