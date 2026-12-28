package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
)

// questionAgent is a fake agent that takes answers as a driver does:
// the question is answered once, and the agent goes on.
type questionAgent struct {
	*fakeDriver
	sk      *sink
	replies chan agent.Reply
}

func (d *questionAgent) Reply(id string, r agent.Reply) error {
	ok := false
	d.sk.Update(id, func(it *model.Item) {
		if it.Ask.State == "pending" {
			ok = true
			var parts []string
			for _, q := range it.Ask.Questions {
				parts = append(parts, strings.Join(r.Answers[q.ID], ", "))
			}
			it.Ask.State, it.Ask.Answer, it.Done = "answered", strings.Join(parts, " / "), true
		}
	})
	if !ok {
		return errors.New("this request is no longer pending")
	}
	d.replies <- r
	d.sk.Status(model.StatusRunning)
	return nil
}

// asking gives a session a fake agent, which asks it (a question, unless
// it says otherwise) and waits.
func asking(t *testing.T, m *Manager, sid string, it *model.Item) *questionAgent {
	t.Helper()
	r, err := m.runtime(sid)
	if err != nil {
		t.Fatal(err)
	}
	d := &questionAgent{fakeDriver: newFakeDriver(), replies: make(chan agent.Reply, 8)}
	r.mu.Lock()
	r.gen++
	d.sk = newSink(r, r.gen)
	r.cur, r.drv = d.sk, d
	r.mu.Unlock()
	d.ask(it)
	return d
}

func (d *questionAgent) ask(it *model.Item) {
	if it.Kind == "" {
		it.Kind = model.KindQuestion
	}
	d.sk.Status(model.StatusRunning)
	d.sk.Put(it)
	d.sk.Status(model.StatusWaiting)
}

func protocolQuestion(id string) *model.Item {
	return &model.Item{ID: id, Kind: model.KindQuestion, Ask: &model.Ask{Tool: "AskUserQuestion", State: "pending", Questions: []model.Question{
		{ID: "Which protocol number?", Question: "Which protocol number should the new message use?", Other: true,
			Options: []model.QOption{{Label: "13", Description: "the next free one"}, {Label: "20"}}}}}}
}

// alicesRule gives alice a rule for her project alpha (pa), and returns it.
func alicesRule(t *testing.T, m *Manager) AnswerRule {
	t.Helper()
	got, err := m.SetAnswerRules("alice", "", []AnswerRuleIn{{Text: "Protocol numbers: take the next free one", Project: "pa"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	return got.Rules[0]
}

func answerArgs(sid, rule string, answers ...map[string]any) map[string]any {
	if len(answers) == 0 {
		answers = []map[string]any{{"choose": []string{"13"}}}
	}
	return map[string]any{"session": sid, "rule": rule, "reason": "it assigns a protocol number", "answers": answers}
}

func TestAnswerRulesAreTheUsersToWiden(t *testing.T) {
	m := homeFixture(t)
	set := func(checked bool, list ...AnswerRuleIn) (AnswerRules, error) {
		return m.SetAnswerRules("alice", "", list, checked)
	}
	// Adding takes a passkey check.
	if _, err := set(false, AnswerRuleIn{Text: "Protocol numbers"}); !errors.Is(err, ErrRulesNeedCheck) {
		t.Fatalf("adding without a check: %v", err)
	}
	got, err := set(true, AnswerRuleIn{Text: "  Protocol numbers  "}, AnswerRuleIn{Text: "CI: rerun a flaky job once", Project: "pa"})
	if err != nil || len(got.Rules) != 2 || got.Added != 2 || !got.Widened {
		t.Fatalf("adding: %+v %v", got, err)
	}
	all, ci := got.Rules[0], got.Rules[1]
	if all.Text != "Protocol numbers" || all.Project != "" || ci.Project != "pa" || all.ID == "" || all.ID == ci.ID {
		t.Fatalf("rules: %+v", got.Rules)
	}
	path := filepath.Join(m.st.Dir(), "users", "alice", "home-answers.json")
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("rules file: %v %v", fi, err)
	}
	keep := func(r AnswerRule) AnswerRuleIn { return AnswerRuleIn{ID: r.ID, Text: r.Text, Project: r.Project} }
	widens := []struct {
		why  string
		list []AnswerRuleIn
	}{
		{"new words", []AnswerRuleIn{{ID: all.ID, Text: "Protocol numbers, and ports"}, keep(ci)}},
		{"one project to all", []AnswerRuleIn{keep(all), {ID: ci.ID, Text: ci.Text}}},
		{"one project to another", []AnswerRuleIn{keep(all), {ID: ci.ID, Text: ci.Text, Project: "pt"}}},
		{"one more", []AnswerRuleIn{keep(all), keep(ci), {Text: "Names of test files"}}},
	}
	for _, c := range widens {
		if _, err := set(false, c.list...); !errors.Is(err, ErrRulesNeedCheck) {
			t.Errorf("%s without a check: %v", c.why, err)
		}
	}
	if rules := m.AnswerRules("alice"); len(rules) != 2 || rules[0].Text != "Protocol numbers" {
		t.Fatalf("changed without a check: %+v", rules)
	}
	// Narrowing all projects to one, reordering and deleting need none.
	got, err = set(false, keep(ci), AnswerRuleIn{ID: all.ID, Text: all.Text, Project: "pt"})
	if err != nil || got.Widened || got.Changed != 1 || got.Rules[0].ID != ci.ID || got.Rules[1].Project != "pt" {
		t.Fatalf("narrowing: %+v %v", got, err)
	}
	got, err = set(false, keep(ci))
	if err != nil || got.Removed != 1 || len(got.Rules) != 1 {
		t.Fatalf("deleting: %+v %v", got, err)
	}
	// Nothing changed: nothing to check either.
	if got, err = set(false, keep(ci)); err != nil || got.Added+got.Changed+got.Removed != 0 {
		t.Fatalf("saving as it was: %+v %v", got, err)
	}
	for _, c := range []struct {
		list []AnswerRuleIn
		want string
	}{
		{[]AnswerRuleIn{{Text: " "}}, "empty"},
		{[]AnswerRuleIn{{Text: strings.Repeat("あ", maxAnswerRuleText+1)}}, "too long"},
		{[]AnswerRuleIn{{Text: "x", Project: "nosuch"}}, "no project"},
		{[]AnswerRuleIn{{Text: "x", Project: "hb"}}, "no project"}, // bob's Home
		{[]AnswerRuleIn{{ID: "gone", Text: "x"}}, "no rule"},
		{[]AnswerRuleIn{keep(ci), keep(ci)}, "twice"},
		{make([]AnswerRuleIn, maxAnswerRules+1), "at most"},
	} {
		if _, err := set(true, c.list...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.list, err, c.want)
		}
	}
	// A rule about what Home never answers is saved, with a warning.
	got, err = set(true, AnswerRuleIn{Text: "本番へのデプロイ"})
	if err != nil || len(got.Warnings) != 1 || got.Warnings[0].Word == "" {
		t.Fatalf("warning: %+v %v", got, err)
	}
	if m.AnswerRules("bob") == nil || len(m.AnswerRules("bob")) != 0 {
		t.Errorf("bob's rules: %+v", m.AnswerRules("bob"))
	}
}

func TestHomeAnswersAQuestionUnderARule(t *testing.T) {
	m := homeFixture(t)
	withAudit(t, m)
	rule := alicesRule(t, m)
	d := asking(t, m, "a1", protocolQuestion("q1"))
	// alice had seen it; bob (who can't see a1) doesn't matter here.
	m.updateSession("a1", func(s *model.Session) { s.SeenBy = map[string]int64{"alice": s.UnreadAt, "carol": s.UnreadAt} })

	out, isErr := callOn(t, m, homeConn("alice", "h1"), "answer_question", answerArgs("a1", rule.ID))
	if isErr || !strings.Contains(out, "under which rule") {
		t.Fatalf("answer_question: %s", out)
	}
	rep := <-d.replies
	if rep.Option != "answer" || strings.Join(rep.Answers["Which protocol number?"], ",") != "13" || !strings.Contains(rep.Note, rule.Text) || !strings.Contains(rep.Note, "Home agent") {
		t.Errorf("reply: %+v", rep)
	}
	it := lastItem(t, m, "a1")
	h := it.HomeAnswer
	if it.ID != "q1" || it.By != "alice" || it.Via != "home" || h == nil || h.Rule != rule.ID || h.RuleText != rule.Text || h.Conv != "h1" || h.Reason == "" || it.Ask.Answer != "13" {
		t.Fatalf("question after: %+v %+v", it, h)
	}
	s, _ := m.st.Session("a1")
	if !s.UnreadFor("alice") || s.UnreadFor("carol") || s.HomeMayAnswer != 0 || s.Status != model.StatusRunning {
		t.Errorf("session after: %+v", s)
	}
	// Unread for alice, but Home tells her: no news of the session's own.
	if !s.HomeTells || NeedsYou(s.ForUser("alice"), "alice") {
		t.Errorf("Home tells alice what it answered: %+v", s)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.QuestionHome}})
	if len(got) != 1 || got[0].Actor != "alice" || got[0].Via != "home" || got[0].Target != "session:a1" || got[0].Detail["rule"] != rule.ID || got[0].Detail["answer"] != "option" {
		t.Errorf("audit: %+v", got)
	}
	// read_session tells it.
	if out, _ := callOn(t, m, homeConn("alice", "h1"), "read_session", map[string]any{"session": "a1"}); !strings.Contains(out, "answered by the user's Home agent") {
		t.Errorf("read_session: %s", out)
	}
	// Answered: nothing more to answer, by Home or the user.
	if out, isErr := callOn(t, m, homeConn("alice", "h1"), "answer_question", answerArgs("a1", rule.ID)); !isErr {
		t.Errorf("answered twice: %s", out)
	}
	if err := m.Reply(Actor{ID: "alice"}, "a1", "q1", agent.Reply{Option: "answer", Answers: map[string][]string{"Which protocol number?": {"20"}}}); err == nil {
		t.Error("the user answered after Home")
	}
	// Agents can't make their questions look answered by Home.
	d.ask(&model.Item{ID: "q2", Kind: model.KindQuestion, By: "alice", Via: "home", HomeAnswer: &model.HomeAnswer{Rule: "x"}, Corrects: "q1",
		Ask: &model.Ask{State: "pending", Questions: []model.Question{{ID: "a", Question: "Name?", Other: true}}}})
	if it := lastItem(t, m, "a1"); it.By != "" || it.Via != "" || it.HomeAnswer != nil || it.Corrects != "" {
		t.Errorf("an agent's question: %+v", it)
	}
}

func TestHomeCannotAnswerEverything(t *testing.T) {
	m := homeFixture(t)
	rule := alicesRule(t, m)
	all, err := m.SetAnswerRules("alice", "", []AnswerRuleIn{{ID: rule.ID, Text: rule.Text, Project: "pa"}, {Text: "Anything at all"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	anything := all.Rules[1].ID
	home := homeConn("alice", "h1")
	q := func(id string, qs ...model.Question) *model.Item {
		return &model.Item{ID: id, Kind: model.KindQuestion, Ask: &model.Ask{State: "pending", Questions: qs}}
	}
	choice := model.Question{ID: "c", Question: "Which one?", Options: []model.QOption{{Label: "a"}, {Label: "b"}}}
	cases := []struct {
		why  string
		sid  string
		it   *model.Item
		args map[string]any
		want string
	}{
		{"an approval", "a1", &model.Item{ID: "ap", Kind: model.KindApproval, Ask: &model.Ask{Tool: "Bash", State: "pending",
			Options: []model.Option{{ID: "allow", Label: "Allow"}}}}, answerArgs("a1", rule.ID), "approval"},
		{"a plan", "a1", &model.Item{ID: "pl", Kind: model.KindApproval, Ask: &model.Ask{Tool: "ExitPlanMode", State: "pending"}}, answerArgs("a1", rule.ID), "approval"},
		{"a secret", "a1", q("s", model.Question{ID: "pw", Question: "Which value?", Secret: true}), answerArgs("a1", rule.ID, map[string]any{"text": "x"}), "secret"},
		{"a risky question", "a1", q("r", model.Question{ID: "r", Question: "Delete the old branch?", Options: []model.QOption{{Label: "Yes"}, {Label: "No"}}}),
			answerArgs("a1", anything, map[string]any{"choose": "No"}), `"delete"`},
		{"a risky option", "a1", q("r2", model.Question{ID: "r", Question: "What next?", Options: []model.QOption{{Label: "本番にデプロイ"}, {Label: "待つ"}}}),
			answerArgs("a1", anything, map[string]any{"choose": "待つ"}), "デプロイ"},
		{"a risky answer", "a1", q("r3", model.Question{ID: "r", Question: "What next?", Other: true}),
			answerArgs("a1", anything, map[string]any{"text": "push it to main"}), `"push"`},
		{"no rule for the project", "t-alice", protocolQuestion("p1"), answerArgs("t-alice", rule.ID), "no rule"},
		{"an unknown rule", "a1", protocolQuestion("p2"), answerArgs("a1", "nosuch"), "no rule"},
		{"no reason", "a1", protocolQuestion("p3"), map[string]any{"session": "a1", "rule": rule.ID, "answers": []map[string]any{{"choose": "13"}}}, "reason"},
		{"an option it hasn't", "a1", q("o1", choice), answerArgs("a1", rule.ID, map[string]any{"choose": "c"}), "no option"},
		{"two options for one", "a1", q("o2", choice), answerArgs("a1", rule.ID, map[string]any{"choose": []string{"a", "b"}}), "one answer"},
		{"text where only options go", "a1", q("o3", choice), answerArgs("a1", rule.ID, map[string]any{"text": "c"}), "only its options"},
		{"too few answers", "a1", q("o4", choice, choice), answerArgs("a1", rule.ID, map[string]any{"choose": "a"}), "one answer for each"},
		{"no answer", "a1", q("o5", choice), answerArgs("a1", rule.ID, map[string]any{}), "no answer"},
		{"another member's session", "t-bob", nil, answerArgs("t-bob", rule.ID), "someone else"},
		{"a Home conversation", "h2", nil, answerArgs("h2", rule.ID), "Home conversation"},
	}
	for _, c := range cases {
		var d *questionAgent
		if c.it != nil {
			d = asking(t, m, c.sid, c.it)
		}
		out, isErr := callOn(t, m, home, "answer_question", c.args)
		if !isErr || !strings.Contains(out, c.want) {
			t.Errorf("%s: %v %s, want %q", c.why, isErr, out, c.want)
		}
		if d != nil {
			select {
			case r := <-d.replies:
				t.Errorf("%s: the agent got %+v", c.why, r)
			default:
			}
			if it := lastItem(t, m, c.sid); it.Ask.State != "pending" || it.HomeAnswer != nil {
				t.Errorf("%s: %+v", c.why, it)
			}
			d.sk.Update(c.it.ID, func(it *model.Item) { it.Ask.State = "cancelled" })
		}
	}
	// Answers may name options by label in any case, and go with a text
	// answer where the question takes several.
	multi := model.Question{ID: "m", Question: "Which ones?", Multi: true, Other: true, Options: []model.QOption{{Label: "Alpha"}, {Label: "Beta"}}}
	d := asking(t, m, "a1", q("ok", multi))
	if out, isErr := callOn(t, m, home, "answer_question", answerArgs("a1", anything, map[string]any{"question": 1, "choose": []string{"alpha", "Beta"}, "text": "Gamma"})); isErr {
		t.Fatalf("a multiple answer: %s", out)
	}
	if r := <-d.replies; strings.Join(r.Answers["m"], ",") != "Alpha,Beta,Gamma" {
		t.Errorf("multiple answer: %+v", r)
	}

	// A Home that runs on the server could rewrite its own rules.
	m.st.UpdateProject("ha", func(p *model.Project) { p.Runtime = "host" })
	asking(t, m, "a1", protocolQuestion("h"))
	if out, isErr := callOn(t, m, home, "answer_question", answerArgs("a1", rule.ID)); !isErr || !strings.Contains(out, "directly on the server") {
		t.Errorf("host-run Home: %s", out)
	}
	if out, _ := callOn(t, m, home, "list_answer_rules", map[string]any{}); !strings.Contains(out, `"off"`) {
		t.Errorf("list_answer_rules on a host-run Home: %s", out)
	}
}

// Three in a row, then the user; anything of theirs starts the count
// afresh.
func TestHomeAnswersAtMostThreeInARow(t *testing.T) {
	m := homeFixture(t)
	rule := alicesRule(t, m)
	home := homeConn("alice", "h1")
	d := asking(t, m, "a1", protocolQuestion("q1"))
	for i := 2; i <= homeAnswerStreak+1; i++ {
		if out, isErr := callOn(t, m, home, "answer_question", answerArgs("a1", rule.ID)); isErr {
			t.Fatalf("answer %d: %s", i-1, out)
		}
		<-d.replies
		d.ask(protocolQuestion("q" + string(rune('0'+i))))
	}
	if out, isErr := callOn(t, m, home, "answer_question", answerArgs("a1", rule.ID)); !isErr || !strings.Contains(out, "in a row") {
		t.Fatalf("a fourth: %s", out)
	}
	// The user answers this one themselves: Home may answer the next.
	if err := m.Reply(Actor{ID: "alice"}, "a1", "q4", agent.Reply{Option: "answer", Answers: map[string][]string{"Which protocol number?": {"20"}}}); err != nil {
		t.Fatal(err)
	}
	<-d.replies
	d.ask(protocolQuestion("q5"))
	if out, isErr := callOn(t, m, home, "answer_question", answerArgs("a1", rule.ID)); isErr {
		t.Fatalf("after the user's answer: %s", out)
	}
}

func TestQuestionNotificationWaitsForHome(t *testing.T) {
	fastNotes(t, 10*time.Millisecond, 0, 30)
	was := homeHeadStart
	homeHeadStart = 400 * time.Millisecond
	t.Cleanup(func() { homeHeadStart = was })
	m := homeFixture(t)
	rule := alicesRule(t, m)
	homeAgent := attach(t, m, "h1")
	if _, err := watchAs(m, "h1", "a1"); err != nil {
		t.Fatal(err)
	}
	got := pushes(m)

	// Nobody answers: the user hears of it once the head start is over.
	d := asking(t, m, "a1", protocolQuestion("q1"))
	if s, _ := m.st.Session("a1"); s.HomeMayAnswer == 0 || s.ForUser("bob").HomeMayAnswer != 0 {
		t.Fatalf("not held: %+v", s)
	}
	told(t, homeAgent, rule.ID)
	notPushed(t, got)
	pushed(t, got, "a1:question")
	if s, _ := m.st.Session("a1"); s.HomeMayAnswer != 0 {
		t.Errorf("still held: %d", s.HomeMayAnswer)
	}
	// Home may still answer, the user not having.
	if out, isErr := callOn(t, m, homeConn("alice", "h1"), "answer_question", answerArgs("a1", rule.ID)); isErr {
		t.Fatalf("answering late: %s", out)
	}
	<-d.replies

	// Home answers in time: nothing is pushed, then or later.
	d.ask(protocolQuestion("q2"))
	told(t, homeAgent, "answer_question")
	if out, isErr := callOn(t, m, homeConn("alice", "h1"), "answer_question", answerArgs("a1", rule.ID)); isErr {
		t.Fatalf("answering: %s", out)
	}
	<-d.replies
	time.Sleep(homeHeadStart)
	notPushed(t, got)

	// The user answers first: nothing pushed either.
	d.ask(protocolQuestion("q3"))
	if err := m.Reply(Actor{ID: "alice"}, "a1", "q3", agent.Reply{Option: "answer", Answers: map[string][]string{"Which protocol number?": {"20"}}}); err != nil {
		t.Fatal(err)
	}
	<-d.replies
	time.Sleep(homeHeadStart)
	notPushed(t, got)

	// Approvals, and questions Home may not answer, go out at once.
	d.ask(&model.Item{ID: "ap", Kind: model.KindApproval, Ask: &model.Ask{Tool: "Bash", State: "pending"}})
	pushed(t, got, "a1:approval")
	d.sk.Update("ap", func(it *model.Item) { it.Ask.State = "answered" })
	d.ask(&model.Item{ID: "rq", Kind: model.KindQuestion, Ask: &model.Ask{State: "pending", Questions: []model.Question{{ID: "x", Question: "Release it now?", Other: true}}}})
	pushed(t, got, "a1:question")
	d.sk.Update("rq", func(it *model.Item) { it.Ask.State = "answered" })
	// Sessions Home doesn't watch, and projects no rule covers.
	d2 := asking(t, m, "a2", protocolQuestion("u1"))
	pushed(t, got, "a2:question")
	_ = d2
	if _, err := watchAs(m, "h1", "t-alice"); err != nil {
		t.Fatal(err)
	}
	asking(t, m, "t-alice", protocolQuestion("t1"))
	pushed(t, got, "t-alice:question")
}

func TestRevokeHomeAnswer(t *testing.T) {
	m := homeFixture(t)
	withAudit(t, m)
	rule := alicesRule(t, m)
	d := asking(t, m, "a1", protocolQuestion("q1"))
	if out, isErr := callOn(t, m, homeConn("alice", "h1"), "answer_question", answerArgs("a1", rule.ID)); isErr {
		t.Fatal(out)
	}
	<-d.replies
	again := RevokeReq{Answers: map[string][]string{"Which protocol number?": {"20"}}}
	// Only the session's owner, with an answer to each question.
	if err := m.RevokeHomeAnswer(Actor{ID: "bob"}, "a1", "q1", again); err == nil {
		t.Error("bob revoked alice's")
	}
	if err := m.RevokeHomeAnswer(Actor{ID: "alice"}, "a1", "q1", RevokeReq{}); err == nil || !strings.Contains(err.Error(), "every question") {
		t.Errorf("no answer: %v", err)
	}
	if err := m.RevokeHomeAnswer(Actor{ID: "alice"}, "a1", "q1", again); err != nil {
		t.Fatal(err)
	}
	in := received(t, d.fakeDriver, time.Second)
	for _, want := range []string{"Correction", rule.Text, "13", "Which protocol number should the new message use?", "20"} {
		if !strings.Contains(in.Text, want) {
			t.Errorf("the agent was told %q, want %q in it", in.Text, want)
		}
	}
	items, _, _ := m.Items(Actor{ID: "alice"}, "a1", 0, 100)
	var q, msg *model.Item
	for _, it := range items {
		switch {
		case it.ID == "q1":
			q = it
		case it.Kind == model.KindUser && it.Corrects == "q1":
			msg = it
		}
	}
	if q == nil || msg == nil || q.HomeAnswer.RevokedAt == 0 || q.HomeAnswer.Answer != "20" || q.HomeAnswer.Message != msg.ID || msg.By != "alice" || msg.Via != "" {
		t.Fatalf("after revoking: %+v %+v", q, msg)
	}
	if err := m.RevokeHomeAnswer(Actor{ID: "alice"}, "a1", "q1", again); err == nil {
		t.Error("revoked twice")
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.QuestionRevoke}})
	if len(got) != 1 || got[0].Actor != "alice" || got[0].Via != "" || got[0].Detail["rule"] != rule.ID {
		t.Errorf("audit: %+v", got)
	}
	if out, _ := callOn(t, m, homeConn("alice", "h1"), "read_session", map[string]any{"session": "a1"}); !strings.Contains(out, "revoked that answer") {
		t.Errorf("read_session: %s", out)
	}
	// A question the user answered isn't Home's to revoke.
	d.ask(protocolQuestion("q2"))
	if err := m.Reply(Actor{ID: "alice"}, "a1", "q2", agent.Reply{Option: "answer", Answers: map[string][]string{"Which protocol number?": {"13"}}}); err != nil {
		t.Fatal(err)
	}
	if err := m.RevokeHomeAnswer(Actor{ID: "alice"}, "a1", "q2", again); err == nil || !strings.Contains(err.Error(), "didn't answer") {
		t.Errorf("revoking the user's own: %v", err)
	}
}

func TestRiskyWords(t *testing.T) {
	for _, s := range []string{"Delete the old branch?", "Should I remove it?", "rm the cache", "Release v2?", "deploy to production", "force-push the fix",
		"Pay for the plan", "Add a permission", "Paste the API key", "本番に反映しますか", "ブランチを削除", "課金プランを変更", "権限を追加", "マージしてよいか"} {
		if riskyWord(s) == "" {
			t.Errorf("%q passed", s)
		}
	}
	for _, s := range []string{"Which protocol number should the new message use?", "Rerun the flaky job?", "Name the test file", "unpublished draft", "pushover",
		"プロトコル番号を13に上げてよいか", "テストファイルの名前"} {
		if w := riskyWord(s); w != "" {
			t.Errorf("%q stopped on %q", s, w)
		}
	}
}

func TestMarkUnreadForOneUser(t *testing.T) {
	s := model.Session{UnreadAt: 100, SeenBy: map[string]int64{"alice": 100, "bob": 150, "carol": 50}}
	markUnreadFor(&s, "alice")
	if !s.UnreadFor("alice") || s.UnreadFor("bob") || !s.UnreadFor("carol") || !s.UnreadFor("dave") {
		t.Errorf("%+v", s)
	}
}

// One rule saved on its own does what saving the whole list with it does,
// and asks for a passkey check when that does; every other rule, those of
// other paddocks and what covers which project stay as they were, whatever
// another device changed meanwhile.
func TestOneAnswerRuleAtATime(t *testing.T) {
	type rule struct{ ID, Text, Project, Paddock string }
	const id, client = "pd1", "pc"
	fixture := func(t *testing.T) *Manager {
		m := homeFixture(t)
		m.st.PutPaddock(model.Paddock{ID: id, Name: "Client A", OwnerUser: "alice"})
		m.st.PutProject(model.Project{ID: client, Name: "client", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container", Paddock: id})
		for pd, list := range map[string][]AnswerRuleIn{
			"": {{Text: "Port numbers"}, {Text: "Names of test files", Project: "pa"}, {Text: "Which branch", Project: "pt"}},
			id: {{Text: "Wording of messages"}, {Text: "Protocol numbers", Project: client}},
		} {
			if _, err := m.SetAnswerRules("alice", pd, list, true); err != nil {
				t.Fatal(err)
			}
		}
		return m
	}
	all := func(m *Manager) (out []rule) {
		for _, r := range m.AnswerRules("alice") {
			out = append(out, rule{r.ID, r.Text, r.Project, r.Paddock})
		}
		return out
	}
	find := func(m *Manager, text string) rule {
		for _, r := range all(m) {
			if r.Text == text {
				return r
			}
		}
		t.Fatalf("no rule %q", text)
		return rule{}
	}
	covers := func(m *Manager) map[string][]string {
		out := map[string][]string{}
		for _, p := range []string{"pa", "pt", client} {
			for _, r := range m.rulesFor("alice", p) {
				out[p] = append(out[p], r.Text)
			}
			slices.Sort(out[p])
		}
		return out
	}
	const every, one, other = "Port numbers", "Names of test files", "Which branch"
	for _, c := range []struct {
		why, rule string // the rule changed ("" a new one, in paddock)
		paddock   string
		to        *AnswerRuleIn // nil: deleted
		check     bool
		covers    map[string][]string
	}{
		{why: "new words", rule: one, to: &AnswerRuleIn{Text: "Names of files", Project: "pa"}, check: true,
			covers: map[string][]string{"pa": {"Names of files", every}, "pt": {every, other}, client: {"Protocol numbers", "Wording of messages"}}},
		{why: "one project to all", rule: one, to: &AnswerRuleIn{Text: one}, check: true,
			covers: map[string][]string{"pa": {one, every}, "pt": {one, every, other}, client: {"Protocol numbers", "Wording of messages"}}},
		{why: "one project to another", rule: one, to: &AnswerRuleIn{Text: one, Project: "pt"}, check: true,
			covers: map[string][]string{"pa": {every}, "pt": {one, every, other}, client: {"Protocol numbers", "Wording of messages"}}},
		{why: "all projects to one", rule: every, to: &AnswerRuleIn{Text: every, Project: "pa"},
			covers: map[string][]string{"pa": {one, every}, "pt": {other}, client: {"Protocol numbers", "Wording of messages"}}},
		{why: "nothing changed", rule: every, to: &AnswerRuleIn{Text: "  " + every + " "},
			covers: map[string][]string{"pa": {one, every}, "pt": {every, other}, client: {"Protocol numbers", "Wording of messages"}}},
		{why: "deleted", rule: every,
			covers: map[string][]string{"pa": {one}, "pt": {other}, client: {"Protocol numbers", "Wording of messages"}}},
		{why: "a new one", to: &AnswerRuleIn{Text: "Colors"}, check: true,
			covers: map[string][]string{"pa": {"Colors", one, every}, "pt": {"Colors", every, other}, client: {"Protocol numbers", "Wording of messages"}}},
		{why: "a new one for a project", to: &AnswerRuleIn{Text: "Colors", Project: "pt"}, check: true,
			covers: map[string][]string{"pa": {one, every}, "pt": {"Colors", every, other}, client: {"Protocol numbers", "Wording of messages"}}},
		{why: "a paddock's, one project to all", rule: "Protocol numbers", to: &AnswerRuleIn{Text: "Protocol numbers"}, check: true,
			covers: map[string][]string{"pa": {one, every}, "pt": {every, other}, client: {"Protocol numbers", "Wording of messages"}}},
		{why: "a paddock's, deleted", rule: "Wording of messages",
			covers: map[string][]string{"pa": {one, every}, "pt": {every, other}, client: {"Protocol numbers"}}},
		{why: "a new one in a paddock", paddock: id, to: &AnswerRuleIn{Text: "Colors"}, check: true,
			covers: map[string][]string{"pa": {one, every}, "pt": {every, other}, client: {"Colors", "Protocol numbers", "Wording of messages"}}},
	} {
		t.Run(c.why, func(t *testing.T) {
			m := fixture(t)
			before := all(m)
			var was rule
			if c.rule != "" {
				was = find(m, c.rule)
			}
			save := func(checked bool) (AnswerRules, error) {
				switch {
				case c.to == nil:
					return m.DeleteAnswerRule("alice", was.ID)
				case c.rule == "":
					return m.AddAnswerRule("alice", c.paddock, *c.to, checked)
				}
				in := *c.to
				in.ID = was.ID
				return m.ChangeAnswerRule("alice", in, AnswerRuleIn{Text: was.Text, Project: was.Project}, checked)
			}
			// As the whole list with it, saved without a check.
			var list []AnswerRuleIn
			for _, r := range before {
				switch {
				case r.Paddock != c.paddock && c.rule == "" || c.rule != "" && r.Paddock != was.Paddock:
				case r.ID == was.ID && c.to == nil:
				case r.ID == was.ID:
					list = append(list, AnswerRuleIn{ID: r.ID, Text: c.to.Text, Project: c.to.Project})
				default:
					list = append(list, AnswerRuleIn{ID: r.ID, Text: r.Text, Project: r.Project})
				}
			}
			if c.rule == "" {
				list = append(list, *c.to)
			}
			if c.check {
				if _, err := m.SetAnswerRules("alice", was.Paddock+c.paddock, list, false); !errors.Is(err, ErrRulesNeedCheck) {
					t.Fatalf("the whole list takes no check: %v", err)
				}
				if _, err := save(false); !errors.Is(err, ErrRulesNeedCheck) {
					t.Fatalf("without a check: %v", err)
				}
				if !reflect.DeepEqual(all(m), before) {
					t.Fatalf("changed without a check: %+v", all(m))
				}
			}
			got, err := save(c.check)
			if err != nil || got.Widened != c.check || got.Paddock != was.Paddock+c.paddock {
				t.Fatalf("%+v %v", got, err)
			}
			// Only that one is another.
			after := all(m)
			for _, r := range before {
				if r.ID != was.ID && !slices.Contains(after, r) {
					t.Errorf("another rule isn't as it was: %+v in %+v", r, after)
				}
			}
			want := len(before)
			switch {
			case c.to == nil:
				want--
			case c.rule == "":
				want++
			}
			if len(after) != want {
				t.Errorf("%d rules, not %d: %+v", len(after), want, after)
			}
			if got := covers(m); !reflect.DeepEqual(got, c.covers) {
				t.Errorf("it covers\n%v, not\n%v", got, c.covers)
			}
			// And the whole list is the same.
			twin := fixture(t)
			ids := map[string]string{}
			for i, r := range all(twin) {
				for _, b := range before {
					if b.Text == r.Text {
						ids[b.ID] = all(twin)[i].ID
					}
				}
			}
			for i := range list {
				list[i].ID = ids[list[i].ID]
			}
			if _, err := twin.SetAnswerRules("alice", was.Paddock+c.paddock, list, c.check); err != nil {
				t.Fatal(err)
			}
			plain := func(m *Manager) (out []rule) {
				for _, pd := range []string{"", id} {
					for _, r := range all(m) {
						if r.Paddock == pd {
							out = append(out, rule{"", r.Text, r.Project, r.Paddock})
						}
					}
				}
				return out
			}
			if a, b := plain(m), plain(twin); !reflect.DeepEqual(a, b) {
				t.Errorf("one:\n%+v\nthe whole list:\n%+v", a, b)
			}
		})
	}

	// Changed on another device since the page had it: not saved over.
	m := fixture(t)
	r := find(m, one)
	asTyped := AnswerRuleIn{ID: r.ID, Text: "Names of files", Project: "pa"}
	if _, err := m.ChangeAnswerRule("alice", AnswerRuleIn{ID: r.ID, Text: r.Text, Project: "pt"}, AnswerRuleIn{Text: r.Text, Project: "pa"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ChangeAnswerRule("alice", asTyped, AnswerRuleIn{Text: r.Text, Project: "pa"}, true); !errors.Is(err, ErrRuleChanged) {
		t.Errorf("saved over another device's: %v", err)
	}
	if got := find(m, one); got.Project != "pt" {
		t.Errorf("saved over another device's: %+v", got)
	}
	// Gone, somebody else's, or in a paddock I don't see.
	if _, err := m.DeleteAnswerRule("alice", r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ChangeAnswerRule("alice", asTyped, AnswerRuleIn{Text: r.Text, Project: "pt"}, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("a deleted rule: %v", err)
	}
	mine := find(m, every)
	if _, err := m.DeleteAnswerRule("bob", mine.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob deletes alice's: %v", err)
	}
	if _, err := m.ChangeAnswerRule("bob", AnswerRuleIn{ID: mine.ID, Text: "x"}, AnswerRuleIn{Text: mine.Text}, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob changes alice's: %v", err)
	}
	if _, err := m.AddAnswerRule("bob", id, AnswerRuleIn{Text: "x"}, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob adds one in alice's paddock: %v", err)
	}
	// No more than there may be.
	for i := len(rulesIn(m.AnswerRules("alice"), "")); i < maxAnswerRules; i++ {
		if _, err := m.AddAnswerRule("alice", "", AnswerRuleIn{Text: fmt.Sprint("rule ", i)}, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.AddAnswerRule("alice", "", AnswerRuleIn{Text: "one more"}, true); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Errorf("one more than there may be: %v", err)
	}
}
