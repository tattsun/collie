package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// sentTo starts a process that keeps what the driver writes to it, and
// returns where.
func sentTo(t *testing.T, onLine func([]byte)) (*proc, string) {
	t.Helper()
	sent := filepath.Join(t.TempDir(), "sent")
	p, err := startProc(Config{Cwd: t.TempDir()}, script(t, "cat > '"+sent+"'\n"), nil, onLine)
	if err != nil {
		t.Fatal(err)
	}
	return p, sent
}

// A note on an answer (that the user's Home agent gave it) reaches Claude
// as the annotations' notes, which Claude Code tells the model next to the
// answer (`"question"="13" notes: …`, checked with Claude Code 2.1.337);
// an answer of its own for it would be left out. The timeline shows the
// answer only.
func TestClaudeAnswerNoteGoesInAnnotations(t *testing.T) {
	s := &itemSink{items: map[string]*model.Item{}}
	c := NewClaude(Config{}, s)
	p, sent := sentTo(t, c.onLine)
	if err := c.proc.set(p); err != nil {
		t.Fatal(err)
	}
	c.onLine([]byte(`{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":"AskUserQuestion",
		"input":{"questions":[{"question":"Which number?","header":"Protocol","multiSelect":false,"options":[{"label":"13","description":""},{"label":"20","description":""}]}]}}}`))
	if err := c.Reply("ask-r1", Reply{Option: "answer", Answers: map[string][]string{"Which number?": {"13"}}, Note: "answered by the user's Home agent"}); err != nil {
		t.Fatal(err)
	}
	p.close()
	b, _ := os.ReadFile(sent)
	var out struct {
		Response struct {
			Response struct {
				Behavior     string `json:"behavior"`
				UpdatedInput struct {
					Answers     map[string]string            `json:"answers"`
					Annotations map[string]map[string]string `json:"annotations"`
				} `json:"updatedInput"`
			} `json:"response"`
		} `json:"response"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	in := out.Response.Response.UpdatedInput
	if out.Response.Response.Behavior != "allow" || in.Answers["Which number?"] != "13" || len(in.Answers) != 1 ||
		in.Annotations["Which number?"]["notes"] != "answered by the user's Home agent" {
		t.Errorf("sent: %s", b)
	}
	if got := s.items["ask-r1"].Ask.Answer; got != "13" {
		t.Errorf("answer on the timeline: %q", got)
	}

	// Without a note, no annotations.
	c.onLine([]byte(`{"type":"control_request","request_id":"r2","request":{"subtype":"can_use_tool","tool_name":"AskUserQuestion",
		"input":{"questions":[{"question":"Which?","header":"x","multiSelect":false,"options":[{"label":"a","description":""},{"label":"b","description":""}]}]}}}`))
	p2, sent2 := sentTo(t, c.onLine)
	c.proc.p = p2
	if err := c.Reply("ask-r2", Reply{Option: "answer", Answers: map[string][]string{"Which?": {"a"}}}); err != nil {
		t.Fatal(err)
	}
	p2.close()
	if b, _ := os.ReadFile(sent2); strings.Contains(string(b), "annotations") {
		t.Errorf("annotations without a note: %s", b)
	}
}

// Codex hands the answers to the model as they are (codex 0.174): the
// note goes as one more answer to the first question, never onto the
// timeline.
func TestCodexAnswerNoteGoesWithTheAnswers(t *testing.T) {
	s := &itemSink{items: map[string]*model.Item{}}
	c := NewCodex(Config{}, s)
	p, sent := sentTo(t, c.onLine)
	if err := c.proc.set(p); err != nil {
		t.Fatal(err)
	}
	c.pending["ask-8"] = &codexAsk{rpcID: []byte("8"), kind: "question", questions: []model.Question{
		{ID: "proto", Question: "Which number?", Options: []model.QOption{{Label: "13"}, {Label: "20"}}}, {ID: "why", Question: "Why?", Other: true}}}
	s.items["ask-8"] = &model.Item{ID: "ask-8", Kind: model.KindQuestion, Ask: &model.Ask{State: "pending"}}
	if err := c.Reply("ask-8", Reply{Option: "answer", Answers: map[string][]string{"proto": {"13"}, "why": {"next free"}}, Note: "answered by Home"}); err != nil {
		t.Fatal(err)
	}
	p.close()
	b, _ := os.ReadFile(sent)
	var out struct {
		Result struct {
			Answers map[string]struct {
				Answers []string `json:"answers"`
			} `json:"answers"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	if a := out.Result.Answers["proto"].Answers; len(a) != 2 || a[0] != "13" || a[1] != "user_note: answered by Home" {
		t.Errorf("first answer: %v", a)
	}
	if a := out.Result.Answers["why"].Answers; len(a) != 1 || a[0] != "next free" {
		t.Errorf("second answer: %v", a)
	}
	if got := s.items["ask-8"].Ask.Answer; got != "13 / next free" {
		t.Errorf("answer on the timeline: %q", got)
	}
}
