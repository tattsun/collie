package session

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// What a waiting session asks, in a line, for its owner's list: the
// question, or what an approval is for.
func TestAsking(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "p", Name: "p", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "p", Owner: "alice", Agent: "claude", Cwd: "/work/shop", Status: model.StatusRunning})
	_, sk := driverSink(t, m, "s")
	sk.red = newRedactor([][2]string{{"DEPLOY_TOKEN", "correcthorsebattery"}})
	sess := func() model.Session {
		s, _ := m.st.Session("s")
		return s
	}
	n := 0
	ask := func(kind string, a model.Ask) string {
		t.Helper()
		n++
		id := "ask-" + string(rune('a'+n))
		a.State = "pending"
		sk.Put(&model.Item{ID: id, Kind: kind, Ask: &a})
		sk.Status(model.StatusWaiting)
		if sess().Asking == nil {
			t.Fatalf("%s %+v: nothing asked", kind, a)
		}
		return id
	}
	answer := func(id string) {
		sk.Update(id, func(it *model.Item) { it.Ask.State = "answered" })
	}
	in := func(kv ...string) json.RawMessage {
		o := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			o[kv[i]] = kv[i+1]
		}
		b, _ := json.Marshal(o)
		return b
	}
	long := strings.Repeat("とても長い質問", 60)
	for _, c := range []struct {
		what string
		kind string
		ask  model.Ask
		want model.Asking
	}{
		{"a command with its purpose", model.KindApproval, model.Ask{Tool: "Bash", Input: in("command", "npm test", "description", "Run the test suite")}, model.Asking{Tool: "Bash", Text: "Run the test suite"}},
		{"a command alone", model.KindApproval, model.Ask{Tool: "Bash", Input: in("command", "npm test\nnpm run build")}, model.Asking{Tool: "Bash", Detail: "npm test …"}},
		{"the agent's reason", model.KindApproval, model.Ask{Tool: "Bash", Title: "Needs the network", Input: in("command", "npm ci")}, model.Asking{Tool: "Bash", Text: "Needs the network"}},
		{"a file of the session's", model.KindApproval, model.Ask{Tool: "Write", Input: in("content", "x", "file_path", "/work/shop/src/cart.ts")}, model.Asking{Tool: "Write", Detail: "src/cart.ts"}},
		{"a file elsewhere", model.KindApproval, model.Ask{Tool: "Write", Input: in("content", "x", "file_path", "/work/other/a.ts")}, model.Asking{Tool: "Write", Detail: "/work/other/a.ts"}},
		{"a plan", model.KindApproval, model.Ask{Tool: "ExitPlanMode", Title: "Plan ready — start implementing?", Body: "# The plan"}, model.Asking{Tool: "ExitPlanMode"}},
		{"questions", model.KindQuestion, model.Ask{Tool: "AskUserQuestion", Questions: []model.Question{{Question: "Which colors?"}, {Question: "How to switch it on?"}, {Question: "Since when?"}}}, model.Asking{Text: "Which colors?", More: 2}},
		{"a token in a command", model.KindApproval, model.Ask{Tool: "Bash", Input: in("command", "curl -H 'X-Key: correcthorsebattery' https://example.com")}, model.Asking{Tool: "Bash", Detail: "curl -H 'X-Key: [redacted]' https://example.com"}},
		{"a token in a question", model.KindQuestion, model.Ask{Questions: []model.Question{{Question: "Is correcthorsebattery the right token?"}}}, model.Asking{Text: "Is [redacted] the right token?"}},
		{"a long one, with a token where it is cut", model.KindQuestion, model.Ask{Questions: []model.Question{{Question: strings.Repeat("a ", 75) + "correcthorsebattery " + long}}}, model.Asking{Text: strings.Repeat("a ", 75) + "[redacted…"}},
		{"what would garble the row", model.KindQuestion, model.Ask{Questions: []model.Question{{Question: "\n  Go\x1b[31m\ton\u202e 👩‍💻?  \n"}}}, model.Asking{Text: "Go⟨U+001B⟩[31m on⟨U+202E⟩ 👩‍💻?"}},
		{"characters without a width", model.KindApproval, model.Ask{Tool: "Bash", Input: in("command", "np\u200bm te\u00adst ❤️ 1️⃣")}, model.Asking{Tool: "Bash", Detail: "np⟨U+200B⟩m te⟨U+00AD⟩st ❤️ 1️⃣"}},
	} {
		id := ask(c.kind, c.ask)
		got := *sess().Asking
		if got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.what, got, c.want)
		}
		if l := len([]rune(got.Text + got.Detail)); l > askingMax {
			t.Errorf("%s: %d characters", c.what, l)
		}
		answer(id)
		sk.Status(model.StatusRunning)
		if a := sess().Asking; a != nil {
			t.Errorf("%s: still asking once answered: %+v", c.what, a)
		}
	}

	// Two at once (sub-agents): the latest, and how many more. That one
	// answered, the other shows, with its kind.
	first := ask(model.KindApproval, model.Ask{Tool: "Bash", Input: in("command", "make")})
	second := ask(model.KindQuestion, model.Ask{Questions: []model.Question{{Question: "Which port?"}}})
	if s := sess(); s.Waits != model.WaitsQuestion || *s.Asking != (model.Asking{Text: "Which port?", More: 1}) {
		t.Errorf("two at once: %s %+v", s.Waits, s.Asking)
	}
	answer(second)
	if s := sess(); s.Status != model.StatusWaiting || s.Waits != model.WaitsApproval || *s.Asking != (model.Asking{Tool: "Bash", Detail: "make"}) {
		t.Errorf("one left: %s %s %+v", s.Status, s.Waits, s.Asking)
	}

	// Whoever only reads the session along isn't sent it.
	b, _ := json.Marshal(sess().ForUser("bob"))
	if strings.Contains(string(b), "asking") || strings.Contains(string(b), "make") {
		t.Errorf("sent to bob: %s", b)
	}
	if a := sess().ForUser("alice").Asking; a == nil || a.Detail != "make" {
		t.Errorf("sent to alice: %+v", a)
	}
	answer(first)
	sk.Status(model.StatusIdle)
	if a := sess().Asking; a != nil {
		t.Errorf("after the turn: %+v", a)
	}
}
