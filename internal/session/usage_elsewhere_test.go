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
	m.reportUsage("alice", "claude", model.Usage{UpdatedAt: 5, Windows: []model.UsageWindow{{ID: "five_hour", Pct: 10}, {ID: "seven_day", Pct: 30}}})
	m.UsageElsewhere("alice", "claude", model.Usage{UpdatedAt: 7, Windows: []model.UsageWindow{{ID: "five_hour", Pct: 60, At: 7}, {ID: "seven_day", Pct: 20, At: 1}}})
	got := m.UsageFor("alice")["claude"]
	if len(got.Windows) != 2 || got.Windows[0].Pct != 60 || got.Windows[1].Pct != 30 || got.UpdatedAt != 7 {
		t.Fatalf("usage = %+v", got)
	}
	// What was already known changes nothing.
	m.UsageElsewhere("alice", "claude", got)
	if again := m.UsageFor("alice")["claude"]; again.UpdatedAt != 7 || again.Windows[0].Pct != 60 {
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
