package session

import "github.com/tattsun/collie/internal/sandbox"

// ClaudeUsed says what the user's own Claude agents run on, by default and
// in each project and paddock they see: the account chosen, or a key found
// elsewhere instead.
type ClaudeUsed struct {
	// Default: in the projects with no choice of their own, and in Home.
	Default  sandbox.ClaudeUse            `json:"default"`
	Projects map[string]sandbox.ClaudeUse `json:"projects"`
	// Paddocks: in the projects there with nothing of their own.
	Paddocks map[string]sandbox.ClaudeUse `json:"paddocks"`
}

// ClaudeUsed asks nobody, and starts nothing. Projects on another server
// aren't told: they have the accounts there.
func (m *Manager) ClaudeUsed(a Actor) (ClaudeUsed, error) {
	if m.sb == nil {
		return ClaudeUsed{}, errNoSandbox
	}
	out := ClaudeUsed{Projects: map[string]sandbox.ClaudeUse{}, Paddocks: map[string]sandbox.ClaudeUse{}}
	if m.sb.Available() {
		out.Default = m.sb.ClaudeUsed("", "", a.ID)
	} else {
		out.Default = m.sb.ClaudeUsedOnHost("", a.ID)
	}
	for _, p := range m.VisibleProjects(a.ID) {
		switch {
		case p.Home || p.Elsewhere != nil:
		case p.Isolated():
			out.Projects[p.ID] = m.sb.ClaudeUsed(p.ID, "", a.ID)
		case m.PaddockOf(p) == "": // (one from before that is in a paddock runs no agents)
			out.Projects[p.ID] = m.sb.ClaudeUsedOnHost(p.ID, a.ID)
		}
	}
	for _, pd := range m.ClientPaddocks(a.ID) {
		out.Paddocks[pd.ID] = m.sb.ClaudeUsed("", pd.ID, a.ID)
	}
	return out, nil
}
