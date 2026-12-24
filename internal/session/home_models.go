package session

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// The models Home may start sessions with. The tools' descriptions, which
// every Home conversation carries, name those of an agent that has a few;
// OpenCode may have hundreds, which Home looks up with list_models.
//
// Only ids and efforts go to Home, as cleanCaps lets them through: a
// model's name and description are free text from an agent.

const (
	// maxToldModels is how many models of an agent the tools' descriptions
	// name; of an agent with more, they say how many there are.
	maxToldModels = 24
	// maxListedModels is how many models one answer of list_models has.
	maxListedModels = 100
)

var listModelsDef = map[string]any{
	"name": "list_models",
	"description": "Find the models an agent offers the user, for `model` and `effort` of start_session and create_schedule: their ids and the reasoning efforts each takes. " +
		fmt.Sprintf("At most %d an answer: narrow a long list with `search`. ", maxListedModels) +
		"OpenCode's are those of the providers the user has keys for in this Home (a project may add its own); another agent's are known once the user has run a session with it. An id an agent accepts works without being listed",
	"inputSchema": obj(map[string]any{
		"agent":  map[string]any{"type": "string", "enum": agent.Names, "description": "Which agent (default: all of them)"},
		"search": prop("string", `Only models whose id has all of these words, e.g. "deepinfra qwen"`),
	}),
}

// modelNotes says which efforts a model takes, where that isn't what the
// effort's description says of its agent (effortHelp), and its default one.
func modelNotes(agentName string, mo model.ModelOpt) string {
	var notes []string
	if agent.IsACP(agentName) {
		switch {
		case len(mo.Efforts) > 0:
			notes = append(notes, "effort "+strings.Join(mo.Efforts, ", "))
		case mo.Efforts != nil:
			notes = append(notes, "no effort")
		}
	} else {
		var more []string
		for _, e := range mo.Efforts {
			if !slices.Contains(agent.Efforts[agentName], e) {
				more = append(more, e)
			}
		}
		if len(more) > 0 {
			notes = append(notes, "also effort "+strings.Join(more, ", "))
		}
	}
	if mo.DefaultEffort != "" {
		notes = append(notes, "default effort "+mo.DefaultEffort)
	}
	if len(notes) == 0 {
		return mo.ID
	}
	return mo.ID + " (" + strings.Join(notes, "; ") + ")"
}

// withModels returns the tool definitions with the models each agent
// offers (as last reported) added to the model descriptions of
// start_session and create_schedule: by id, or, of an agent with many
// (maxToldModels), how many.
func withModels(defs []map[string]any, caps map[string]model.Caps) []map[string]any {
	var known []string
	for _, name := range agent.Names {
		models := caps[name].Models
		if len(models) > maxToldModels {
			known = append(known, fmt.Sprintf("%s: %d models, such as %s (find the others with `list_models`)", name, len(models), models[0].ID))
			continue
		}
		var ids []string
		for _, mo := range models {
			ids = append(ids, modelNotes(name, mo))
		}
		if len(ids) > 0 {
			known = append(known, name+": "+strings.Join(ids, ", "))
		}
	}
	out := slices.Clone(defs)
	for i, d := range out {
		if (d["name"] != "start_session" && d["name"] != "create_schedule") || len(known) == 0 {
			continue
		}
		schema := maps.Clone(d["inputSchema"].(map[string]any))
		props := maps.Clone(schema["properties"].(map[string]any))
		mp := maps.Clone(props["model"].(map[string]any))
		mp["description"] = mp["description"].(string) + ". Offered now: " + strings.Join(known, "; ")
		props["model"], schema["properties"] = mp, props
		def := maps.Clone(d)
		def["inputSchema"] = schema
		out[i] = def
	}
	return out
}

// homeCaps is AgentCapsFor for the user's Home in a paddock, with the models
// its OpenCode offers there; with wait, asked for again if they may be out
// of date.
func (m *Manager) homeCaps(uid, paddock string, wait bool) map[string]model.Caps {
	caps := m.AgentCapsFor(uid)
	h, ok := m.homeOf(uid, paddock)
	if !ok {
		return caps
	}
	var l *openCodeList
	if wait {
		l = m.awaitOpenCodeModels(h, uid, 20*time.Second)
	} else {
		l, _ = m.openCodeListOr(uid, h)
	}
	if len(l.Models) > 0 {
		c := caps["opencode"]
		c.Models, c.Cut = l.Models, l.Cut
		caps["opencode"] = c
	}
	return caps
}

func (m *Manager) toolListModels(a Actor, raw json.RawMessage) (string, error) {
	var p struct {
		Agent  string `json:"agent"`
		Search string `json:"search"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", err
	}
	names := agent.Names
	if p.Agent = strings.TrimSpace(p.Agent); p.Agent != "" {
		if !agent.Known(p.Agent) {
			return "", errUnknownAgent
		}
		names = []string{p.Agent}
	}
	words := strings.Fields(strings.ToLower(p.Search))
	caps := m.homeCaps(a.ID, a.Paddock, slices.Contains(names, "opencode"))
	var b strings.Builder
	left := maxListedModels
	for _, name := range names {
		var found []model.ModelOpt
		for _, mo := range caps[name].Models {
			id := strings.ToLower(mo.ID)
			if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(id, w) }) {
				found = append(found, mo)
			}
		}
		all := len(caps[name].Models)
		switch {
		case all == 0:
			fmt.Fprintf(&b, "%s: its models aren't known yet. Its sessions list them, and an id it accepts works without being listed.\n", name)
			continue
		case len(words) > 0:
			fmt.Fprintf(&b, "%s: %d of its %d models match.\n", name, len(found), all)
		default:
			fmt.Fprintf(&b, "%s: %d models.\n", name, all)
		}
		if n := caps[name].Cut; n > 0 {
			fmt.Fprintf(&b, "(%s has %d more that Collie doesn't list: an id it accepts works without being listed.)\n", name, n)
		}
		shown := found[:min(len(found), left)]
		left -= len(shown)
		for _, mo := range shown {
			fmt.Fprintf(&b, "- %s\n", modelNotes(name, mo))
		}
		if n := len(found) - len(shown); n > 0 {
			fmt.Fprintf(&b, "(%d more: narrow them down with `search`)\n", n)
		}
	}
	return b.String(), nil
}
