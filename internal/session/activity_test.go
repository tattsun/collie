package session

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

func TestToolActivity(t *testing.T) {
	in := func(v map[string]any) json.RawMessage { b, _ := json.Marshal(v); return b }
	for _, c := range []struct {
		name  string
		input json.RawMessage
		kind  string
		label string
	}{
		{"Edit", in(map[string]any{"file_path": "/work/app/internal/auth.go"}), "edit", "auth.go"},
		{"Write", in(map[string]any{"file_path": `C:\work\README.md`}), "edit", "README.md"},
		{"Patch", in(map[string]any{"files": []string{"web/src/App.tsx", "go.mod"}}), "edit", "App.tsx"},
		{"Read", in(map[string]any{"file_path": "/etc/hosts"}), "read", "hosts"},
		{"Grep", in(map[string]any{"pattern": "func  main"}), "read", "func main"},
		{"Bash", in(map[string]any{"command": "cd web && npm test -- --watch"}), "run", "npm test"},
		{"Bash", in(map[string]any{"command": "GOFLAGS=-race /usr/local/go/bin/go test ./..."}), "run", "go test"},
		{"Bash", in(map[string]any{"command": `curl -H "Authorization: Bearer abc" https://x`}), "run", "curl"},
		{"Bash", in(map[string]any{"command": "mysql -pS3cr3t db"}), "run", "mysql"},
		{"Bash", in(map[string]any{"command": "export TOKEN=abcdef"}), "run", "export"},
		{"Bash", in(map[string]any{"command": "echo 'a secret'\nrm -rf /"}), "run", "echo"},
		{"WebSearch", in(map[string]any{"query": "playwright timeout"}), "web", "playwright timeout"},
		{"WebFetch", in(map[string]any{"url": "https://docs.example.com/a/b?c=d"}), "web", "docs.example.com"},
		{"Task", in(map[string]any{"description": "Find the flaky test"}), "agent", "Find the flaky test"},
		{"TodoWrite", nil, "think", ""},
		{"mcp__collie__show_media", in(map[string]any{}), "tool", "show_media"},
		{"Edit", nil, "edit", ""},
		{"Read", json.RawMessage(`"not an object"`), "read", ""},
	} {
		got := toolActivity(c.name, c.input)
		if got.kind != c.kind || got.label != c.label {
			t.Errorf("%s %s: got %q %q, want %q %q", c.name, c.input, got.kind, got.label, c.kind, c.label)
		}
	}
	long := toolActivity("WebSearch", in(map[string]any{"query": "a very long search query that goes on and on and on"}))
	if n := len([]rune(long.label)); n > 41 {
		t.Errorf("label not clipped: %q", long.label)
	}
}

func TestActivityOfItems(t *testing.T) {
	for _, c := range []struct {
		it   model.Item
		kind string
		ok   bool
	}{
		{model.Item{Kind: model.KindThinking}, "think", true},
		{model.Item{Kind: model.KindThinking, Done: true}, "", false},
		{model.Item{Kind: model.KindText}, "write", true},
		{model.Item{Kind: model.KindText, Done: true}, "", false},
		{model.Item{Kind: model.KindTool, Tool: &model.Tool{Name: "Bash", Status: "running", Input: json.RawMessage(`{"command":"ls"}`)}}, "run", true},
		// streaming in: wait for the whole call
		{model.Item{Kind: model.KindTool, Tool: &model.Tool{Name: "Bash", Status: "running"}}, "", false},
		{model.Item{Kind: model.KindTool, Tool: &model.Tool{Name: "Bash", Status: "running", Input: json.RawMessage(`{}`)}}, "", false},
		{model.Item{Kind: model.KindTool, Tool: &model.Tool{Name: "Bash", Status: "ok"}}, "", false},
		{model.Item{Kind: model.KindUser, Text: "hi"}, "", false},
		{model.Item{Kind: model.KindApproval, Ask: &model.Ask{Tool: "Bash"}}, "", false},
	} {
		a, ok := activityOf(&c.it)
		if ok != c.ok || a.kind != c.kind {
			t.Errorf("%s %+v: got %q %v", c.it.Kind, c.it.Tool, a.kind, ok)
		}
	}
}

// The agent's tools go on the session (at most every activityGap, the
// latest winning), and the turn's end clears them.
func TestActivityGoesOnTheSession(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "p", Name: "p", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "p", Owner: "alice", Agent: "claude", Status: model.StatusRunning})
	_, sk := driverSink(t, m, "s")
	wait := func(kind, label string) {
		t.Helper()
		deadline := time.Now().Add(activityGap + 2*time.Second)
		for {
			s, _ := m.st.Session("s")
			if s.Activity == kind && s.ActivityLabel == label {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("activity %q %q, want %q %q", s.Activity, s.ActivityLabel, kind, label)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	tool := func(id, name string, input map[string]any) *model.Item {
		b, _ := json.Marshal(input)
		return &model.Item{ID: id, Kind: model.KindTool, Tool: &model.Tool{Name: name, Input: b, Status: "running"}}
	}
	sk.Put(tool("t1", "Bash", map[string]any{"command": "npm test"}))
	wait("run", "npm test")
	// Two in a row: the latest goes out.
	sk.Put(tool("t2", "Read", map[string]any{"file_path": "/w/a.go"}))
	sk.Put(tool("t3", "Edit", map[string]any{"file_path": "/w/b.go"}))
	wait("edit", "b.go")
	// A finished tool says nothing new.
	sk.Update("t3", func(it *model.Item) { it.Tool.Status = "ok"; it.Done = true })
	sk.Status(model.StatusIdle)
	wait("", "")
	// Noted just before the end, sent after it: the ended turn stays clear.
	sk.Status(model.StatusRunning)
	sk.Put(tool("t4", "Bash", map[string]any{"command": "go vet"}))
	m.setStatus("s", model.StatusIdle)
	time.Sleep(activityGap + 300*time.Millisecond)
	if s, _ := m.st.Session("s"); s.Activity != "" {
		t.Fatalf("activity after the turn: %q", s.Activity)
	}
}
