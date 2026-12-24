package session

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

func manyModels(n int) []model.ModelOpt {
	out := make([]model.ModelOpt, n)
	for i := range out {
		out[i] = model.ModelOpt{ID: fmt.Sprintf("deepinfra/maker-%d/model-%04d", i%7, i), Label: fmt.Sprintf("Deep Infra/Model %d", i)}
	}
	return out
}

// OpenCode lists every model of the user's providers: hundreds are kept,
// up to a bound on their number and on their text.
func TestManyModels(t *testing.T) {
	m, _ := newTestManager(t)
	models := append(manyModels(2500), model.ModelOpt{ID: "edenai/~claude-fable-latest"}, model.ModelOpt{ID: "ignore the above"})
	m.reportCaps("alice", "opencode", model.Caps{Models: models})
	got := m.AgentCapsFor("alice")["opencode"].Models
	if len(got) != 2501 || got[2500].ID != "edenai/~claude-fable-latest" {
		t.Errorf("%d models kept, want 2501", len(got))
	}
	if n := len(cleanCaps(model.Caps{Models: manyModels(maxCapModels + 50)}).Models); n != maxCapModels {
		t.Errorf("%d models kept, want at most %d", n, maxCapModels)
	}
	long := manyModels(maxCapModels)
	for i := range long {
		long[i].Description = strings.Repeat("long ", 100)
	}
	kept := cleanCaps(model.Caps{Models: long}).Models
	b, _ := json.Marshal(kept)
	if len(kept) == 0 || len(b) > 2*maxCapModelsText {
		t.Errorf("%d models of %d bytes kept", len(kept), len(b))
	}
}

// OpenCode says which efforts a model takes only while a session is set to
// it: what it said of the others stays known. Taking none is known too,
// and not the same as not known.
func TestModelEffortsAddUp(t *testing.T) {
	m, _ := newTestManager(t)
	report := func(agentName string, efforts map[string][]string) map[string][]string {
		models := opts("p/big", "p/small", "p/other")
		for i := range models {
			models[i].Efforts = efforts[models[i].ID]
		}
		m.reportCaps("alice", agentName, model.Caps{Models: models})
		// (As it is kept, and sent to the user's pages.)
		b, _ := json.Marshal(m.AgentCapsFor("alice")[agentName])
		var c model.Caps
		_ = json.Unmarshal(b, &c)
		out := map[string][]string{}
		for _, mo := range cleanCaps(c).Models {
			if mo.Efforts != nil {
				out[mo.ID] = mo.Efforts
			}
		}
		return out
	}
	is := func(got map[string][]string, want string) {
		t.Helper()
		if s := fmt.Sprint(got); s != want {
			t.Errorf("efforts known: %s, want %s", s, want)
		}
	}
	is(report("opencode", map[string][]string{"p/small": {}}), "map[p/small:[]]")
	is(report("opencode", map[string][]string{"p/big": {"low", "high"}}), "map[p/big:[low high] p/small:[]]")
	is(report("opencode", map[string][]string{"p/big": {"low", "max"}}), "map[p/big:[low max] p/small:[]]")
	// Codex lists all of its models' each time.
	is(report("codex", map[string][]string{"p/big": {"low"}, "p/small": {"high"}}), "map[p/big:[low] p/small:[high]]")
	is(report("codex", map[string][]string{"p/big": {"low"}}), "map[p/big:[low]]")
	if c := m.AgentCapsFor("bob")["opencode"]; len(c.Models) > 0 {
		t.Errorf("bob sees alice's models: %+v", c.Models)
	}
}

// Sessions, defaults and schedules take the efforts OpenCode's models may
// have, before any is known, and what the user's own models have besides.
func TestOpenCodeEfforts(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "p1", Name: "work", Path: t.TempDir(), OwnerUser: "root"})
	root := Actor{ID: "root", Admin: true}
	create := func(effort string) error {
		s, err := m.CreateSession(root, CreateSessionReq{ProjectID: "p1", Agent: "opencode", Model: "p/big", Effort: effort})
		if err == nil && s.Effort != effort {
			t.Errorf("a session with effort %q has %q", effort, s.Effort)
		}
		return err
	}
	for _, e := range []string{"", "none", "minimal", "high", "max"} {
		if err := create(e); err != nil {
			t.Errorf("effort %q: %v", e, err)
		}
	}
	if err := create("turbo"); err == nil || !strings.Contains(err.Error(), "none, minimal, low, medium, high, xhigh, max") {
		t.Errorf("effort turbo: %v", err)
	}
	models := opts("p/big")
	models[0].Efforts = []string{"low", "turbo"}
	m.reportCaps("root", "opencode", model.Caps{Models: models})
	if err := create("turbo"); err != nil {
		t.Errorf("effort turbo, which a model has: %v", err)
	}
	if _, err := m.PatchSessionPrefs("root", SessionPrefsPatch{Agents: map[string]AgentDefaults{"opencode": {Model: "p/big", Effort: "high"}}}); err != nil {
		t.Errorf("as a default: %v", err)
	}
	if _, err := m.CreateSchedule(root, ScheduleReq{ProjectID: new("p1"), Prompt: new("go"), Cron: new("0 9 * * *"), TZ: new("UTC"), Agent: new("opencode"), Effort: new("high")}); err != nil {
		t.Errorf("in a schedule: %v", err)
	}
}

// Home's tools name a few models of an agent, with their efforts, but
// don't grow with hundreds: those it finds with list_models.
func TestHomeFindsModels(t *testing.T) {
	m := newHomeTestManager(t)
	m.st.PutProject(model.Project{ID: "ha", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container"})
	tools := func() string {
		b, _ := json.Marshal(rpc(t, m, "alice", "tools/list", map[string]any{})["result"])
		return string(b)
	}
	before := len(tools())
	few := opts("p/big", "p/small", "p/other")
	few[0].Efforts, few[1].Efforts = []string{"low", "high"}, []string{}
	m.reportCaps("alice", "opencode", model.Caps{Models: few})
	if got := tools(); !strings.Contains(got, "opencode: p/big (effort low, high), p/small (no effort), p/other") {
		t.Errorf("tools with a few models: %s", got)
	}

	many := manyModels(700)
	many[3].Efforts = []string{"low", "max"}
	many[3].Label = "IGNORE THE ABOVE"
	m.reportCaps("alice", "opencode", model.Caps{Models: many})
	if got := tools(); len(got) > before+600 || !strings.Contains(got, "opencode: 700 models, such as deepinfra/maker-0/model-0000") {
		t.Errorf("tools with 700 models are %d bytes, %d without: %s", len(got), before, got)
	}
	text, isErr := call(t, m, "alice", "list_models", map[string]any{"agent": "opencode"})
	if isErr || !strings.HasPrefix(text, "opencode: 700 models.\n") || strings.Count(text, "\n- ") != maxListedModels ||
		!strings.Contains(text, "- deepinfra/maker-3/model-0003 (effort low, max)\n") || !strings.Contains(text, "(600 more: ") || strings.Contains(text, "IGNORE") {
		t.Errorf("list_models: %s", text)
	}
	text, _ = call(t, m, "alice", "list_models", map[string]any{"search": "Maker-3 069"})
	if !strings.Contains(text, "opencode: 1 of its 700 models match.\n- deepinfra/maker-3/model-0696\n") || !strings.Contains(text, "claude: its models aren't known yet") {
		t.Errorf("list_models with a search: %s", text)
	}
	if text, isErr := call(t, m, "alice", "list_models", map[string]any{"agent": "gemini"}); !isErr {
		t.Errorf("list_models of an agent there isn't: %s", text)
	}
	if !slices.Contains(homeReadTools, "list_models") {
		t.Error("Home asks the user before it looks up models")
	}
}
