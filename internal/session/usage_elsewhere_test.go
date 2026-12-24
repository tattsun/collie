package session

import (
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// Usage another server saw of a user's account counts here, window by
// window, by when it was reported; the user's pages hear of it.
func TestUsageElsewhere(t *testing.T) {
	m, _ := newTestManager(t)
	m.usage = map[string]map[string]model.Usage{}
	c := NewClient("alice", "", func() {})
	m.hub.Add(c)
	m.reportUsage("alice", "codex", model.Usage{UpdatedAt: 5, Windows: []model.UsageWindow{{ID: "primary", Pct: 10}, {ID: "secondary", Pct: 30}}})
	m.UsageElsewhere("alice", "codex", model.Usage{UpdatedAt: 7, Windows: []model.UsageWindow{{ID: "primary", Pct: 60, At: 7}, {ID: "secondary", Pct: 20, At: 1}}})
	got := m.UsageFor("alice")["codex"]
	if len(got.Windows) != 2 || got.Windows[0].Pct != 60 || got.Windows[1].Pct != 30 || got.UpdatedAt != 7 || got.Agent != "codex" {
		t.Fatalf("usage = %+v", got)
	}
	// What was already known changes nothing.
	m.UsageElsewhere("alice", "codex", got.Usage)
	if again := m.UsageFor("alice")["codex"]; again.UpdatedAt != 7 || again.Windows[0].Pct != 60 {
		t.Fatalf("again = %+v", again)
	}
	n := 0
	for len(c.Send) > 0 {
		if b := <-c.Send; strings.Contains(string(b), `"t":"usage"`) {
			n++
		}
	}
	if n != 2 {
		t.Errorf("the page heard %d usage messages, want 2", n)
	}
}
