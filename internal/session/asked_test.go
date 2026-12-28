package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// Made-up secrets: one of the session starter's own, and tokens by shape.
const (
	envSecret = "correcthorsebattery"
	tokenA    = "ghp_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	tokenB    = "ghp_BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
)

func noSecrets(t *testing.T, what, s string) {
	t.Helper()
	for _, x := range []string{envSecret, "ghp_"} {
		if i := strings.Index(s, x); i >= 0 {
			t.Errorf("%s holds a secret: …%s…", what, s[max(0, i-60):min(len(s), i+60)])
		}
	}
}

// Choices that read the same once masked stay apart, and masking again
// (a timeline is, whenever it is loaded) changes nothing more.
func TestMaskedChoicesStayApart(t *testing.T) {
	rd := newRedactor([][2]string{{"DEPLOY_TOKEN", envSecret}})
	for _, c := range []struct{ in, want []string }{
		{[]string{"Yes", "No"}, []string{"Yes", "No"}},
		{[]string{"Yes", "Yes"}, []string{"Yes", "Yes"}}, // (the agent's own doing: they mean the same to it)
		{[]string{"Use " + tokenA, "Skip"}, []string{"Use [redacted]", "Skip"}},
		{[]string{"Skip", "Use " + tokenA, "Use " + tokenB}, []string{"Skip", "Use [redacted] (2)", "Use [redacted] (3)"}},
		{[]string{"Use " + tokenA, "use " + envSecret}, []string{"Use [redacted] (1)", "use [redacted] (2)"}},
		{[]string{"[redacted]", tokenA}, []string{"[redacted]", "[redacted] (2)"}},
		{[]string{"[redacted] (2)", tokenA, tokenB}, []string{"[redacted] (2)", "[redacted] (2) (2)", "[redacted] (3)"}},
	} {
		got := rd.names(c.in)
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
		if again := rd.names(got); !slices.Equal(again, got) {
			t.Errorf("%q masked twice: %q", got, again)
		}
	}

	qs := []model.Question{
		{ID: "Which?", Question: "Which?", Options: []model.QOption{{Label: "a"}}},
		{ID: "Is " + envSecret + " it?", Header: tokenA, Question: "Is " + envSecret + " it?", Options: []model.QOption{{Label: tokenA, Description: envSecret}, {Label: tokenB}}},
	}
	opts := []model.Option{{ID: "always", Label: "Allow", Adds: []model.PermAdd{{Kind: "rule", Value: "Bash(x " + envSecret + ")"}}}}
	before, _ := json.Marshal([]any{qs, opts})
	mq, mo := rd.questions(qs), rd.options(opts)
	b, _ := json.Marshal([]any{mq, mo})
	noSecrets(t, "masked", string(b))
	if mq[0].ID != "0" || mq[1].ID != "1" || mo[0].ID != "always" {
		t.Errorf("ids: %q %q %q", mq[0].ID, mq[1].ID, mo[0].ID)
	}
	if after, _ := json.Marshal([]any{qs, opts}); string(after) != string(before) {
		t.Errorf("the agent's own were changed: %s", after)
	}
	if !reflect.DeepEqual(rd.questions(mq), mq) || !reflect.DeepEqual(rd.options(mo), mo) {
		t.Error("masking twice changes them")
	}
	// Nothing to mask: as they were, ids too.
	if plain := qs[:1]; !reflect.DeepEqual(rd.questions(plain), plain) {
		t.Errorf("plain: %+v", rd.questions(plain))
	}
}

// ---- an agent that asks ----

// fakeAsksEnv names a folder: the test binary then plays an agent (Claude
// Code, Codex's app server or an ACP agent) that, given a message, writes
// the lines of its file "asks", and keeps all it is sent in "sent".
const fakeAsksEnv = "COLLIE_FAKE_ASKS"

func fakeAsks(dir string) {
	asks, _ := os.ReadFile(filepath.Join(dir, "asks"))
	sent, _ := os.Create(filepath.Join(dir, "sent"))
	say := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		fmt.Fprintln(sent, in.Text())
		var o struct {
			Type      string          `json:"type"`
			RequestID string          `json:"request_id"`
			ID        json.RawMessage `json:"id"`
			Method    string          `json:"method"`
		}
		_ = json.Unmarshal(in.Bytes(), &o)
		reply := func(v any) { say(map[string]any{"jsonrpc": "2.0", "id": o.ID, "result": v}) }
		switch {
		case o.Type == "control_request":
			say(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": o.RequestID, "response": map[string]any{}}})
		case o.Type == "user", o.Method == "session/prompt":
			fmt.Print(string(asks))
		case o.Method == "turn/start":
			reply(map[string]any{"turn": map[string]any{"id": "turn"}})
			fmt.Print(string(asks))
		case o.Method == "thread/start":
			reply(map[string]any{"thread": map[string]any{"id": "thread"}})
		case o.Method == "initialize":
			reply(map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{}})
		case o.Method == "session/new":
			reply(map[string]any{"sessionId": "s1"})
		case o.Method != "" && len(o.ID) > 0:
			reply(map[string]any{})
		}
	}
}

// page collects what one user's page is sent of a session.
type page struct {
	c   *Client
	got strings.Builder
}

func (p *page) all() string {
	for {
		select {
		case b := <-p.c.Send:
			p.got.Write(b)
			p.got.WriteByte('\n')
		default:
			return p.got.String()
		}
	}
}

func openPage(t *testing.T, m *Manager, uid, sid string) *page {
	t.Helper()
	p := &page{c: NewClient(uid, "", func() {})}
	m.hub.Add(p.c)
	if err := m.Subscribe(p.c, sid); err != nil {
		t.Fatal(err)
	}
	return p
}

// What an agent asks reaches nobody with a secret in it: not its owner's
// page, nor another member's, nor the owner's Home agent; and the answer
// reaches the agent as if nothing had been masked, whichever agent it is.
func TestAnswersReachTheAgentInItsOwnWords(t *testing.T) {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	claude := func(id, tool, input, more string) string {
		return `{"type":"control_request","request_id":"` + id + `","request":{"subtype":"can_use_tool","tool_name":"` + tool + `","input":` + input + more + `}}`
	}
	// pick answers with what the timeline shows at a place in the list.
	type pick struct {
		options []int
		text    string
	}
	type ask struct {
		what   string
		line   string
		option string // an approval: the choice, by its place
		picks  []pick
		answer string   // on the timeline
		got    []string // what the agent got, in one line
	}
	claudeQuestions := `{"questions":[
		{"question":` + q("Where does "+envSecret+" go?") + `,"header":` + q(tokenA) + `,"multiSelect":false,"options":[{"label":` + q("Use "+tokenA) + `,"description":` + q("as "+envSecret) + `},{"label":` + q("Use "+tokenB) + `,"description":""}]},
		{"question":` + q("Revoke which: "+tokenA+"?") + `,"header":"Old","multiSelect":true,"options":[{"label":` + q(tokenB) + `,"description":""},{"label":"None","description":""},{"label":` + q(tokenA) + `,"description":""}]}]}`
	claudeQuestions = strings.NewReplacer("\n", "", "\t", "").Replace(claudeQuestions)
	form := func(id, props string) string {
		return `{"jsonrpc":"2.0","id":"` + id + `","method":"elicitation/create","params":{"mode":"form","sessionId":"s1","message":` + q("About "+envSecret) + `,"requestedSchema":{"type":"object","properties":{` + props + `}}}}`
	}
	acp := []ask{
		{what: "a choice", line: form("f1", `"q0":{"type":"string","title":`+q("Use "+envSecret+"?")+`,"oneOf":[{"const":"1","title":`+q(tokenA)+`,"description":`+q(tokenB)+`},{"const":"2","title":`+q(tokenB)+`}]},"q0_other":{"type":"string","title":"Other"}`),
			picks: []pick{{options: []int{1}}}, answer: "[redacted] (2)", got: []string{`"id":"f1"`, `"content":{"q0":"2"}`}},
		{what: "one's own words", line: form("f2", `"q0":{"type":"string","title":"Which?","oneOf":[{"const":"1","title":`+q(tokenA)+`},{"const":"2","title":`+q(tokenB)+`}]},"q0_other":{"type":"string","title":"Other"}`),
			picks: []pick{{text: "take " + tokenA}}, answer: "take [redacted]", got: []string{`"id":"f2"`, `"content":{"q0_other":"take ` + tokenA + `"}`}},
		{what: "several, and a password", line: form("f3", `"a":{"type":"array","title":"Which?","items":{"enum":[`+q("x "+tokenA)+`,"y",`+q("x "+tokenB)+`]}},"b":{"type":"string","format":"password","title":`+q("The one after "+envSecret)+`}`),
			picks: []pick{{options: []int{2, 0}}, {text: "open sesame"}}, answer: "x [redacted] (3), x [redacted] (1) / (hidden)",
			got: []string{`"id":"f3"`, `"a":["x ` + tokenB + `","x ` + tokenA + `"]`, `"b":"open sesame"`}},
		{what: "a permission", line: `{"jsonrpc":"2.0","id":"p1","method":"session/request_permission","params":{"sessionId":"s1","toolCall":{"toolCallId":"t1","title":` + q("send "+tokenA) + `,"kind":"other"},"options":[` +
			`{"optionId":` + q("once "+tokenA) + `,"kind":"allow_once","name":` + q("Allow "+tokenA) + `},{"optionId":` + q("always "+tokenB) + `,"kind":"allow_always","name":` + q("Allow "+tokenB) + `},{"optionId":"no","kind":"reject_once","name":"Reject"}]}}`,
			option: "1", answer: "Allow [redacted]", got: []string{`"id":"p1"`, `"optionId":"always ` + tokenB + `"`}},
	}
	for _, c := range []struct {
		agent string
		make  func(agent.Config, agent.Sink) agent.Driver
		asks  []ask
	}{
		{"claude", func(cfg agent.Config, s agent.Sink) agent.Driver { return agent.NewClaude(cfg, s) }, []ask{
			{what: "choices", line: claude("r1", "AskUserQuestion", claudeQuestions, ""),
				picks: []pick{{options: []int{1}}, {options: []int{2, 0}}}, answer: "Use [redacted] (2) / [redacted] (3), [redacted] (1)",
				got: []string{`"request_id":"r1"`, q("Where does "+envSecret+" go?") + `:"Use ` + tokenB + `"`, q("Revoke which: "+tokenA+"?") + `:"` + tokenA + `, ` + tokenB + `"`}},
			{what: "one's own words", line: claude("r2", "AskUserQuestion", claudeQuestions, ""),
				picks: []pick{{text: "neither, " + tokenA}, {options: []int{1}, text: "and mine"}}, answer: "neither, [redacted] / None, and mine",
				got: []string{`"request_id":"r2"`, `:"neither, ` + tokenA + `"`, `:"None, and mine"`}},
			{what: "allowed for the session", line: claude("r3", "Bash", `{"command":`+q("curl -H 'X-Key: "+envSecret+"' https://example.com")+`}`,
				`,"permission_suggestions":[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":`+q("curl -H 'X-Key: "+envSecret+"':*")+`}],"behavior":"allow","destination":"localSettings"},{"type":"addDirectories","directories":[`+q("/srv/"+tokenA)+`],"destination":"session"}]`),
				option: "always", answer: "Always allowed", got: []string{`"request_id":"r3"`, `"updatedPermissions":[`, `X-Key: ` + envSecret + `':*"`, `"/srv/` + tokenA + `"`}},
		}},
		{"codex", func(cfg agent.Config, s agent.Sink) agent.Driver { return agent.NewCodex(cfg, s) }, []ask{
			{what: "choices", line: `{"id":"c1","method":"item/tool/requestUserInput","params":{"threadId":"thread","turnId":"turn","itemId":"i1","questions":[` +
				`{"id":` + q("about "+envSecret) + `,"header":` + q(tokenA) + `,"question":` + q("Use "+envSecret+"?") + `,"isOther":true,"options":[{"label":` + q(tokenA) + `,"description":` + q(envSecret) + `},{"label":` + q(tokenB) + `,"description":""}]},` +
				`{"id":"pw","header":"","question":` + q("The password after "+envSecret+"?") + `,"isSecret":true}]}}`,
				picks: []pick{{options: []int{1}}, {text: "open sesame"}}, answer: "[redacted] (2) / (hidden)",
				got: []string{`"id":"c1"`, q("about "+envSecret) + `:{"answers":["` + tokenB + `"]}`, `"pw":{"answers":["open sesame"]}`}},
			{what: "always allowed", line: `{"id":"c2","method":"item/commandExecution/requestApproval","params":{"threadId":"thread","turnId":"turn","itemId":"i2","command":` + q("curl "+envSecret) + `,"availableDecisions":["accept",` +
				`{"acceptWithExecpolicyAmendment":{"execpolicy_amendment":["curl",` + q(tokenA) + `]}},{"acceptWithExecpolicyAmendment":{"execpolicy_amendment":["curl",` + q(tokenB) + `]}},"decline"]}}`,
				option: "2", answer: "Always allow `curl [redacted]`", got: []string{`"id":"c2"`, `"execpolicy_amendment":["curl","` + tokenB + `"]`}},
		}},
		{"opencode", func(cfg agent.Config, s agent.Sink) agent.Driver { return agent.NewACP("opencode", cfg, s) }, acp},
		{"antigravity", func(cfg agent.Config, s agent.Sink) agent.Driver { return agent.NewACP("antigravity", cfg, s) }, acp},
	} {
		for _, a := range c.asks {
			t.Run(c.agent+"/"+a.what, func(t *testing.T) {
				m := homeFixture(t)
				dir := t.TempDir()
				if err := os.WriteFile(filepath.Join(dir, "asks"), []byte(a.line+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				t.Setenv(fakeAsksEnv, dir)
				r, sk := driverSink(t, m, "t-alice")
				sk.red = newRedactor([][2]string{{"DEPLOY_TOKEN", envSecret}})
				exe, _ := os.Executable()
				d := c.make(agent.Config{Bin: exe, Cwd: t.TempDir(), Ref: "ref"}, sk)
				if err := d.Start(); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(d.Close)
				r.mu.Lock()
				r.drv = d
				r.mu.Unlock()

				seen := map[string]*page{"alice's page": openPage(t, m, "alice", "t-alice"), "bob's page": openPage(t, m, "bob", "t-alice")}
				check := func(when string) {
					t.Helper()
					for who, p := range seen {
						noSecrets(t, who+", "+when, p.all())
					}
					for _, uid := range []string{"alice", "bob"} { // opened anew
						noSecrets(t, uid+"'s new page, "+when, openPage(t, m, uid, "t-alice").all())
						b, _ := json.Marshal(m.VisibleSessions(uid))
						noSecrets(t, uid+"'s list, "+when, string(b))
						home := map[string]string{"alice": "h1", "bob": "hb1"}[uid]
						for _, args := range []map[string]any{{"session": "t-alice"}, {"session": "t-alice", "entry": 1}} {
							out, isErr := callOn(t, m, homeConn(uid, home), "read_session", args)
							if isErr {
								t.Fatal(out)
							}
							noSecrets(t, uid+"'s Home, "+when, out)
						}
					}
					stored, _, _ := m.st.LoadItems("t-alice")
					b, _ := json.Marshal(stored)
					noSecrets(t, "the disk, "+when, string(b))
				}

				if err := d.Send(agent.Input{Text: "go"}); err != nil {
					t.Fatal(err)
				}
				var it *model.Item
				waitUntil(t, "the question", func() bool {
					r.mu.Lock()
					defer r.mu.Unlock()
					for _, x := range r.items {
						if x.Ask != nil && x.Ask.State == "pending" {
							it = x.Clone()
						}
					}
					return it != nil
				})
				check("asked")
				if !strings.Contains(seen["bob's page"].got.String(), redacted) {
					t.Error("nothing was masked: the test shows nothing")
				}

				rep := agent.Reply{Option: a.option}
				if a.option == "" {
					rep = agent.Reply{Option: "answer", Answers: map[string][]string{}}
					for k, p := range a.picks {
						qu := it.Ask.Questions[k]
						var v []string
						for _, j := range p.options {
							v = append(v, qu.Options[j].Label)
						}
						if p.text != "" {
							v = append(v, p.text)
						}
						rep.Answers[qu.ID] = v
					}
				}
				if err := m.Reply(Actor{ID: "alice"}, "t-alice", it.ID, rep); err != nil {
					t.Fatal(err)
				}
				var got string
				waitUntil(t, "the answer", func() bool {
					b, _ := os.ReadFile(filepath.Join(dir, "sent"))
					for _, l := range strings.Split(string(b), "\n") {
						if strings.Contains(l, a.got[0]) {
							got = l
						}
					}
					return got != ""
				})
				for _, want := range a.got {
					if !strings.Contains(got, want) {
						t.Errorf("the agent got\n%s\nwithout %s", got, want)
					}
				}
				if strings.Contains(got, redacted) && !strings.Contains(a.line, redacted) {
					t.Errorf("the agent got masked words: %s", got)
				}
				if x := item(r, it.ID); x.Ask.State != "answered" || x.Ask.Answer != a.answer || x.By != "alice" {
					t.Errorf("on the timeline: %s %q by %q, want %q", x.Ask.State, x.Ask.Answer, x.By, a.answer)
				}
				check("answered")
				r.mu.Lock()
				if n := len(sk.asked); n != 0 {
					t.Errorf("%d requests kept once answered", n)
				}
				r.mu.Unlock()
			})
		}
	}
}

// Home answers from what it sees, and the agent gets its own words; what is
// masked still counts for what Home may not answer; and the user's
// correction says which choice they meant.
func TestHomeAnswersAMaskedQuestion(t *testing.T) {
	m := homeFixture(t)
	rule := alicesRule(t, m)
	question := func(id, text string) *model.Item {
		return &model.Item{ID: id, Kind: model.KindQuestion, Ask: &model.Ask{Tool: "AskUserQuestion", State: "pending", Questions: []model.Question{
			{ID: text, Question: text, Other: true, Options: []model.QOption{{Label: "Host " + tokenA}, {Label: "host " + tokenB}}}}}}
	}
	d := asking(t, m, "a1", protocolQuestion("q0"))
	r, _ := m.runtime("a1")
	d.sk.red = newRedactor([][2]string{{"DEPLOY_KEY", "production-main"}, {"DEPLOY_TOKEN", envSecret}})
	if err := m.Reply(Actor{ID: "alice"}, "a1", "q0", agent.Reply{Option: "answer"}); err != nil {
		t.Fatal(err)
	}
	<-d.replies
	home := func(tool string, args map[string]any) (string, bool) {
		return callOn(t, m, homeConn("alice", "h1"), tool, args)
	}

	text := "Which number for " + envSecret + "?"
	d.ask(question("q1", text))
	out, _ := home("read_session", map[string]any{"session": "a1", "entry": 2})
	noSecrets(t, "read_session", out)
	for _, want := range []string{"Which number for [redacted]?", "- Host [redacted] (1)", "- host [redacted] (2)"} {
		if !strings.Contains(out, want) {
			t.Errorf("read_session: no %q in %s", want, out)
		}
	}
	if out, isErr := home("answer_question", answerArgs("a1", rule.ID, map[string]any{"choose": []string{"Host [redacted]"}})); !isErr || !strings.Contains(out, "no option") {
		t.Errorf("a choice that could be either: %s", out)
	}
	if out, isErr := home("answer_question", answerArgs("a1", rule.ID, map[string]any{"choose": []string{"host [redacted] (2)"}})); isErr {
		t.Fatal(out)
	}
	if rep := <-d.replies; !reflect.DeepEqual(rep.Answers, map[string][]string{text: {"host " + tokenB}}) || rep.Note == "" {
		t.Errorf("the agent got %+v", rep)
	}

	// The user takes it back, for the other one. (The agent may have been
	// started again meanwhile: what it asked is known masked only.)
	r.mu.Lock()
	d.sk.asked = nil
	r.mu.Unlock()
	shown := item(r, "q1").Ask.Questions[0]
	if err := m.RevokeHomeAnswer(Actor{ID: "alice"}, "a1", "q1", RevokeReq{Answers: map[string][]string{shown.ID: {shown.Options[0].Label}}}); err != nil {
		t.Fatal(err)
	}
	in := received(t, d.fakeDriver, time.Second)
	noSecrets(t, "the correction", in.Text)
	if !strings.Contains(in.Text, `- "Which number for [redacted]?": Host [redacted] (1) (option 1 of your question)`) {
		t.Errorf("the correction: %s", in.Text)
	}
	if h := item(r, "q1").HomeAnswer; h.Answer != "Host [redacted] (1)" {
		t.Errorf("the user's answer on the card: %q", h.Answer)
	}

	// "production" is masked here, and Home still isn't to answer about it.
	r.mu.Lock()
	d.sk.asked = map[string]model.Ask{}
	r.mu.Unlock()
	d.ask(question("q2", "Which number on production-main?"))
	out, isErr := home("answer_question", answerArgs("a1", rule.ID, map[string]any{"text": "14"}))
	if !isErr || !strings.Contains(out, "to the user") || strings.Contains(out, "production") {
		t.Errorf("a masked word Home may not answer about: %s", out)
	}
}

// Conversations kept from before questions were masked: masked as they are
// opened, on the disk too, and still there to read and answer again.
func TestStoredQuestionsAreMasked(t *testing.T) {
	m := homeFixture(t)
	keepsSecret(t, m, "alice")
	text := "Where does " + envSecret + " go?"
	old := []*model.Item{
		{ID: "q", Kind: model.KindQuestion, Done: true, By: "alice", Via: "home", HomeAnswer: &model.HomeAnswer{Conv: "h1", RuleText: "Hosts", Reason: "as for " + envSecret}, Ask: &model.Ask{Tool: "AskUserQuestion", State: "answered", Answer: "[redacted]",
			Questions: []model.Question{{ID: text, Header: envSecret, Question: text, Options: []model.QOption{{Label: tokenA, Description: envSecret}, {Label: tokenB}}}}}},
		{ID: "p", Kind: model.KindApproval, Ask: &model.Ask{Tool: "Bash", State: "pending", Options: []model.Option{{ID: "allow", Label: "Allow"},
			{ID: "always", Label: "Allow for this session", Adds: []model.PermAdd{{Kind: "rule", Value: "Bash(curl " + envSecret + ")"}}}}}},
		{ID: "plain", Kind: model.KindQuestion, Done: true, Ask: &model.Ask{State: "answered", Answer: "13", Questions: []model.Question{{ID: "Which number?", Question: "Which number?", Options: []model.QOption{{Label: "13"}}}}}},
		{ID: "done", Kind: model.KindDoneAsk, Done: true, DoneAsk: &model.DoneAsk{Reason: "it takes " + tokenA, State: model.DoneAskPending}},
	}
	for _, it := range old {
		if err := m.st.AppendItem("a1", it); err != nil {
			t.Fatal(err)
		}
	}
	m.st.UpdateSession("a1", func(s *model.Session) { s.Preview = "It is " + envSecret })
	items, _, err := m.Items(Actor{ID: "alice"}, "a1", 0, 10)
	if err != nil || len(items) != 4 {
		t.Fatalf("%d items, %v", len(items), err)
	}
	b, _ := json.Marshal(items)
	noSecrets(t, "the timeline", string(b))
	q := items[0].Ask.Questions[0]
	if q.ID != "0" || q.Question != "Where does [redacted] go?" || q.Options[0].Label != "[redacted] (1)" || q.Options[1].Label != "[redacted] (2)" {
		t.Errorf("the question: %+v", q)
	}
	if a := items[1].Ask; a.Options[1].Adds[0].Value != "Bash(curl [redacted])" || a.State != "cancelled" {
		t.Errorf("the approval: %+v", a)
	}
	if why := items[0].HomeAnswer.Reason; why != "as for [redacted]" || items[3].DoneAsk.Reason != "it takes [redacted]" {
		t.Errorf("Home's reasons: %q, %q", why, items[3].DoneAsk.Reason)
	}
	if got := items[2].Ask.Questions[0].ID; got != "Which number?" {
		t.Errorf("a question with no secret: id %q", got)
	}
	if s, _ := m.st.Session("a1"); s.Preview != "It is [redacted]" {
		t.Errorf("the list's line: %q", s.Preview)
	}
	noSecretsOnDisk(t, m)

	d := attach(t, m, "a1")
	if err := m.RevokeHomeAnswer(Actor{ID: "alice"}, "a1", "q", RevokeReq{Answers: map[string][]string{q.ID: {q.Options[1].Label}}}); err != nil {
		t.Fatal(err)
	}
	if in := received(t, d, time.Second); !strings.Contains(in.Text, "[redacted] (2) (option 2 of your question)") {
		t.Errorf("the correction: %s", in.Text)
	}
}
