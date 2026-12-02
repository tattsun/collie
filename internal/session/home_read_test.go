package session

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/model"
)

// report is a long final report, Japanese and English mixed, with a
// table and headings, like the one that came back cut mid-word.
func report(paras int) string {
	var b strings.Builder
	b.WriteString("## 最終報告 / Final report\n\n| 項目 | 結果 |\n|---|---|\n| tests | pass |\n\n")
	for i := range paras {
		fmt.Fprintf(&b, "%d. 変更を確認しました (confirmed change %d): the handler now retries, テストも追加済みです。\n", i, i)
	}
	b.WriteString("\n以上です。END-OF-REPORT\n")
	return b.String()
}

func TestReadSessionShowsTheLatestMessageWhole(t *testing.T) {
	m := homeFixture(t)
	r, _ := m.runtime("a1")
	old := report(150) // ~15 KB each
	r.sinkPut(&model.Item{ID: "u1", Kind: model.KindUser, Text: "fix the login", Done: true})
	for i := range 4 {
		r.sinkPut(&model.Item{ID: fmt.Sprintf("t%d", i), Kind: model.KindText, Text: fmt.Sprintf("OLD-%d ", i) + old, Done: true})
		r.sinkPut(&model.Item{ID: fmt.Sprintf("b%d", i), Kind: model.KindTool, Done: true,
			Tool: &model.Tool{Name: "Bash", Status: "ok", Input: json.RawMessage(`{"command":"go test ./... && echo <done>"}`), Output: strings.Repeat("ok  pkg\n", 2000) + "OUTPUT-END"}})
	}
	final := report(400) // ~40 KB: more than the whole default budget
	r.sinkPut(&model.Item{ID: "fin", Kind: model.KindText, Text: final, Done: true})
	r.sinkPut(&model.Item{ID: "res", Kind: model.KindResult, Result: &model.Result{}, Done: true})

	alice := homeConn("alice", "h1")
	text, isErr := callOn(t, m, alice, "read_session", map[string]any{"session": "a1"})
	if isErr {
		t.Fatal(text)
	}
	if !strings.Contains(text, final) {
		t.Fatalf("the latest assistant message is not whole (answer %d bytes, message %d)", len(text), len(final))
	}
	for _, want := range []string{"### #10 assistant\n", "- #11 turn finished (success)", "Entries #", "of 11.", "- #9 tool Bash"} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q", want)
		}
	}
	// What did not fit whole is said so, with how to read it.
	if !strings.Contains(text, "[… shortened:") || !strings.Contains(text, "Read it whole with entry=") {
		t.Errorf("older messages neither whole nor marked as shortened:\n%s", head(text))
	}
	if len(text) > readDefault+len(final) {
		t.Errorf("answer is %d bytes", len(text))
	}

	// One entry, whole: an older message, a tool call's whole input and output.
	text, _ = callOn(t, m, alice, "read_session", map[string]any{"session": "a1", "entry": 2})
	if !strings.Contains(text, "Entry #2 of 11, whole.") || !strings.Contains(text, "OLD-0 "+old) {
		t.Errorf("entry 2:\n%s", head(text))
	}
	text, _ = callOn(t, m, alice, "read_session", map[string]any{"session": "a1", "entry": 3})
	if !strings.Contains(text, `"command": "go test ./... && echo <done>"`) || !strings.Contains(text, "OUTPUT-END") {
		t.Errorf("entry 3 lacks the tool's input or output:\n%s", head(text))
	}
	if text, isErr := callOn(t, m, alice, "read_session", map[string]any{"session": "a1", "entry": 12}); !isErr || !strings.Contains(text, "11 entries") {
		t.Errorf("entry past the end: %s", text)
	}

	// Paging back.
	text, _ = callOn(t, m, alice, "read_session", map[string]any{"session": "a1", "before": 3})
	if !strings.Contains(text, "Entries #1–#2 of 11.") || !strings.Contains(text, "### #1 user\nfix the login") || strings.Contains(text, "#3 ") {
		t.Errorf("before=3:\n%s", head(text))
	}
	if text, _ := callOn(t, m, alice, "read_session", map[string]any{"session": "a1", "before": 1}); !strings.Contains(text, "no entries before #1") {
		t.Errorf("before=1: %s", text)
	}
	text, _ = callOn(t, m, alice, "read_session", map[string]any{"session": "a1", "last": 2})
	if !strings.Contains(text, "Entries #10–#11 of 11. Earlier ones are not shown: read them with before=10.") {
		t.Errorf("last=2:\n%s", head(text))
	}
}

func TestReadSessionContinuesAnOversizedEntry(t *testing.T) {
	m := homeFixture(t)
	r, _ := m.runtime("a1")
	huge := report(900) // ~90 KB: more than any answer
	r.sinkPut(&model.Item{ID: "fin", Kind: model.KindText, Text: huge, Done: true})
	alice := homeConn("alice", "h1")

	text, _ := callOn(t, m, alice, "read_session", map[string]any{"session": "a1"})
	if len(text) > readMax+1000 || !strings.Contains(text, "[… continues: read the rest with entry=1, offset=") {
		t.Fatalf("oversized message: %d bytes\n%s", len(text), tail(text))
	}
	// Reading on from where each answer stops gives back the whole entry.
	var got strings.Builder
	off := 0
	for range 10 {
		text, isErr := callOn(t, m, alice, "read_session", map[string]any{"session": "a1", "entry": 1, "offset": off})
		if isErr {
			t.Fatal(text)
		}
		_, body, _ := strings.Cut(text, "\n\n")
		got.WriteString(body)
		var n, to, of int
		i := strings.Index(text, "characters ")
		if i < 0 {
			t.Fatalf("no range in %s", head(text))
		}
		if _, err := fmt.Sscanf(text[i:], "characters %d–%d of %d", &n, &to, &of); err != nil {
			t.Fatalf("%v: %s", err, head(text[i:]))
		}
		if to == of {
			break
		}
		if !strings.Contains(text, fmt.Sprintf("Read on with entry=1, offset=%d.", to)) {
			t.Fatalf("no way on: %s", head(text))
		}
		off = to
	}
	if want := "### #1 assistant\n" + huge + "\n"; got.String() != want {
		t.Errorf("pieces add up to %d characters, want %d", utf8.RuneCountInString(got.String()), utf8.RuneCountInString(want))
	}
}

func TestCutTextKeepsCharactersWhole(t *testing.T) {
	s := strings.Repeat("日本語", 100)
	for n := range 40 {
		if c := cutText(s, n); !utf8.ValidString(c) || len(c) > n {
			t.Fatalf("cutText(%d) = %q", n, c)
		}
	}
	if c := cutText("aaaa\nbbbbbbbbbbbbbbbbbbbb", 12); c != "aaaa\nbbbbbbb" {
		t.Errorf("a line end early on cut too much: %q", c)
	}
	if c := cutText("aaaaaaaaaa\nbb", 12); c != "aaaaaaaaaa\n" {
		t.Errorf("not at the line end: %q", c)
	}
}

func head(s string) string { return s[:min(len(s), 1500)] }
func tail(s string) string { return s[max(0, len(s)-1500):] }
