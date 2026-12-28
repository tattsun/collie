package session

import "github.com/tattsun/collie/internal/sandbox"

// GitHubUse says what a user's agents use on GitHub somewhere: which
// connection is chosen there, and whether that is what they get, or a
// token in a variable instead. By name of the place only: neither the
// token nor the variable's name is told here.
type GitHubUse struct {
	// From: "connection", where the variable is (sandbox.GitHubVarMine and
	// so on), or "" for no token from Collie.
	From string `json:"from"`
	// Conn is the connection chosen ("" none), used where From says so.
	Conn string `json:"conn,omitempty"`
	// Off is why the connection chosen can't be used: "broken" (GitHub no
	// longer takes it) or "fit" (the paddock takes only ones that reach
	// nothing but its repositories).
	Off string `json:"off,omitempty"`
}

// GitHubUsed is GitHubUse for each of the projects and paddocks the user
// sees, and for the projects with no choice of their own.
type GitHubUsed struct {
	Default  GitHubUse            `json:"default"`
	Projects map[string]GitHubUse `json:"projects"`
	// Paddocks: for the projects there with nothing of their own.
	Paddocks map[string]GitHubUse `json:"paddocks"`
}

// GitHubUsedFrom: the agents use the connection chosen.
const GitHubUsedFrom = "connection"

// GitHubUsed is what the user's own agents use on GitHub. It asks GitHub
// nothing: a connection is as Collie last found it.
func (m *Manager) GitHubUsed(a Actor) (GitHubUsed, error) {
	g, ok := m.ghPaddocks()
	if !ok {
		return GitHubUsed{}, errNoGitHub
	}
	if m.sb == nil {
		return GitHubUsed{}, errNoSandbox
	}
	view := g.Connections(a.ID)
	broken := map[string]bool{}
	for _, c := range view.Conns {
		broken[c.ID] = c.Broken != ""
	}
	use := func(conn string, given bool, own, server string) GitHubUse {
		u := GitHubUse{Conn: conn}
		switch {
		case conn == "" || given:
		case broken[conn]:
			u.Off = "broken"
		default:
			u.Off = "fit"
		}
		switch {
		case own != "":
			u.From = own
		case conn != "" && given:
			u.From = GitHubUsedFrom
		default:
			u.From = server
		}
		return u
	}
	src := m.sb.GitHubTokens()
	home, _ := src.(sandbox.PaddockHomeTokens)
	out := GitHubUsed{Projects: map[string]GitHubUse{}, Paddocks: map[string]GitHubUse{}}
	own, server := m.sb.GitHubVar("", "", a.ID)
	out.Default = use(view.Default, src != nil && !broken[view.Default], own, server)
	for _, p := range m.VisibleProjects(a.ID) {
		if p.Home {
			continue
		}
		token := ""
		if src != nil {
			_, token = src.ForProject(a.ID, p.ID)
		}
		own, server := m.sb.GitHubVar(p.ID, "", a.ID)
		out.Projects[p.ID] = use(g.UsedIn(a.ID, p.ID), token != "", own, server)
	}
	for _, pd := range m.ClientPaddocks(a.ID) {
		token := ""
		if home != nil {
			_, token = home.ForPaddockHome(a.ID, pd.ID)
		}
		own, server := m.sb.GitHubVar("", pd.ID, a.ID)
		out.Paddocks[pd.ID] = use(view.Paddocks[pd.ID], token != "", own, server)
	}
	return out, nil
}
