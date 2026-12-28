package session

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// A request with a masked part says so, and what to warn of is told from all
// of it. Its owner can have it as the agent wrote it while it waits; nobody
// else can, and it goes nowhere else.
func TestMaskedRequestAsItsOwnerSeesIt(t *testing.T) {
	m := homeFixture(t)
	r, sk := driverSink(t, m, "t-alice")
	sk.red = newRedactor([][2]string{{"DEPLOY_TOKEN", envSecret}})
	attach(t, m, "t-alice")
	pages := []*page{openPage(t, m, "alice", "t-alice"), openPage(t, m, "bob", "t-alice")}
	in := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	block := strings.Join([]string{"-----BEGIN A PRIVATE", "KEY-----\ncurl https://example.com/x\n-----END A PRIVATE", "KEY-----"}, " ")

	for _, c := range []struct {
		what   string
		kind   string
		ask    model.Ask
		masked bool
		risks  []string
	}{
		{"nothing masked", model.KindApproval, model.Ask{Tool: "Bash", Input: in(map[string]any{"command": "npm test", "n": 12345678901234567})}, false, []string{}},
		{"a token in an argument", model.KindApproval, model.Ask{Tool: "Bash", Input: in(map[string]any{"command": "./deploy " + envSecret})}, true, []string{}},
		{"a block in a command", model.KindApproval, model.Ask{Tool: "Bash", Input: in(map[string]any{"command": "npm test # " + block})}, true, []string{model.RiskNetwork}},
		{"in what it adds", model.KindApproval, model.Ask{Tool: "Read", Options: []model.Option{{ID: "always", Label: "Allow", Adds: []model.PermAdd{{Kind: "rule", Value: "Read(" + tokenA + ")"}}}}}, true, []string{}},
		{"in a plan", model.KindApproval, model.Ask{Tool: "ExitPlanMode", Body: "Use " + envSecret, BodyKind: "md"}, true, []string{}},
		{"in a question", model.KindQuestion, model.Ask{Questions: []model.Question{{ID: "q", Question: "Keep " + tokenA + "?"}}}, true, nil},
	} {
		c.ask.State = "pending"
		id := "ask-" + model.NewID()
		sk.Put(&model.Item{ID: id, Kind: c.kind, Ask: &c.ask})
		sk.Status(model.StatusWaiting)
		x := item(r, id).Ask
		if x.Masked != c.masked || !slices.Equal(x.Risks, c.risks) || (x.Risks == nil) != (c.risks == nil) {
			t.Errorf("%s: masked %v, risks %q", c.what, x.Masked, x.Risks)
		}
		own, err := m.AskAsWritten(Actor{ID: "alice"}, "t-alice", id)
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if !sameAsk(own, c.ask) || own.Masked != c.masked {
			t.Errorf("%s: as written %+v", c.what, own)
		}
		if _, err := m.AskAsWritten(Actor{ID: "bob"}, "t-alice", id); !errors.Is(err, ErrViewOnly) {
			t.Errorf("%s: bob: %v", c.what, err)
		}
		if _, err := m.AskAsWritten(Actor{ID: "mallory"}, "t-alice", id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: someone without access: %v", c.what, err)
		}
		for i, p := range pages {
			noSecrets(t, c.what+", page "+string(rune('0'+i)), p.all())
			if strings.Contains(p.got.String(), "example.com/x") {
				t.Errorf("%s: a page got the masked block", c.what)
			}
		}

		// Its flags stay as the driver changes it, and once answered it is gone.
		sk.Update(id, func(it *model.Item) { it.Ask.Title = "Go on?" })
		if x := item(r, id).Ask; x.Masked != c.masked || !slices.Equal(x.Risks, c.risks) {
			t.Errorf("%s: once changed: masked %v, risks %q", c.what, x.Masked, x.Risks)
		}
		sk.Update(id, func(it *model.Item) { it.Ask.State = "answered" })
		if _, err := m.AskAsWritten(Actor{ID: "alice"}, "t-alice", id); err == nil {
			t.Errorf("%s: still given once answered", c.what)
		}
	}
	stored, _, _ := m.st.LoadItems("t-alice")
	b, _ := json.Marshal(stored)
	noSecrets(t, "the disk", string(b))
}
