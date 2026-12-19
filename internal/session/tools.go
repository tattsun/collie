package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/tattsun/collie/internal/model"
)

// Tool is an MCP tool offered to the agents of some sessions (AddTool),
// next to Collie's own.
type Tool struct {
	// Def is its definition as tools/list gives it: name, description and
	// inputSchema.
	Def map[string]any
	// For says whether the agent of s gets the tool (nil: every session's).
	// The session is the one the agent's MCP bridge names; another session
	// of the same user in the same project could name it too, so tools
	// that must keep such sessions apart need them in containers of their
	// own.
	For func(s model.Session) bool
	// Call runs the tool for the agent of s with the arguments it sent ({}
	// if none). The text goes back to the agent; an error goes back as a
	// failed call.
	Call func(s model.Session, args json.RawMessage) (string, error)
	// Paddocks: the tool keeps to the paddock of the Home calling it
	// (SessionPaddock(s)): what it reads, changes or sends stays within
	// that paddock's projects and its Home. Without it, the tool is
	// offered to no Home in a paddock other than the default one, nor to
	// the agents of their sessions. Either way, in the default paddock's
	// Home a tool must leave out the projects of other paddocks
	// (PaddockOf(p) != ""), as Collie's own tools do.
	Paddocks bool
}

// AddTool offers t to agents from now on. Running agents see it when they
// next list their tools (most do when they start).
func (m *Manager) AddTool(t Tool) error {
	name, _ := t.Def["name"].(string)
	if name == "" || t.Call == nil {
		return errors.New("a tool needs a name and a Call")
	}
	if slices.Contains(ownToolNames(), name) {
		return fmt.Errorf("%q is one of Collie's own tools", name)
	}
	m.toolsMu.Lock()
	defer m.toolsMu.Unlock()
	for _, o := range m.tools {
		if o.Def["name"] == name {
			return fmt.Errorf("a tool %q is offered already", name)
		}
	}
	m.tools = append(m.tools, t)
	return nil
}

// ownToolNames are the names of the tools Collie itself offers.
func ownToolNames() []string {
	names := []string{"show_media", "attach_files"}
	for _, d := range slices.Concat(homeToolDefs, scheduleToolDefs, homeFollowToolDefs, homeIssueToolDefs, agentIssueToolDefs, homeFileToolDefs, homeAnswerToolDefs) {
		names = append(names, d["name"].(string))
	}
	return names
}

// addedTools are the tools AddTool gave the session tc serves (none
// before the bridge has named it).
func (m *Manager) addedTools(tc *toolConn) (model.Session, []Tool) {
	if tc.session == "" {
		return model.Session{}, nil
	}
	s, ok := m.st.Session(tc.session)
	if !ok {
		return model.Session{}, nil
	}
	m.toolsMu.Lock()
	all := slices.Clone(m.tools)
	m.toolsMu.Unlock()
	pd, _ := m.SessionPaddock(s)
	if tc.scope.paddock != "" {
		pd = tc.scope.paddock
	}
	var out []Tool
	for _, t := range all {
		if pd != "" && !t.Paddocks {
			continue // behind a paddock's wall: only tools that keep to it
		}
		if t.For == nil || t.For(s) {
			out = append(out, t)
		}
	}
	return s, out
}

// addedTool is the added tool called name that tc's session gets.
func (m *Manager) addedTool(tc *toolConn, name string) (model.Session, *Tool) {
	s, tools := m.addedTools(tc)
	for i := range tools {
		if tools[i].Def["name"] == name {
			return s, &tools[i]
		}
	}
	return s, nil
}
