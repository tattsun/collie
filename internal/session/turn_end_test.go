package session

import (
	"fmt"
	"slices"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// At a turn's end, tool calls still running were cut off, except those of
// work the agent goes on with in the background: a background sub-agent's
// (at any depth) run on, as one does after its request is answered.
func TestTurnEndLeavesBackgroundWorkRunning(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "p", Name: "p", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "p", Owner: "alice", Agent: "claude", Status: model.StatusRunning,
		Tasks: []model.Task{{ID: "a1", Kind: "local_agent", Title: "Audit", ToolID: "agent-1"}}})
	r, s := driverSink(t, m, "s")
	running := func(id, parent, name string) {
		s.Put(&model.Item{ID: id, Kind: model.KindTool, Parent: parent, Tool: &model.Tool{Name: name, Status: "running"}})
	}
	s.Put(&model.Item{ID: "agent-1", Kind: model.KindTool, Done: true, Tool: &model.Tool{Name: "Agent", Status: "ok"}})
	running("bash-1", "agent-1", "Bash")
	running("agent-2", "agent-1", "Agent")
	running("bash-2", "agent-2", "Bash")
	running("own", "", "Bash")
	s.Status(model.StatusIdle)
	for id, want := range map[string]string{"bash-1": "running", "agent-2": "running", "bash-2": "running", "own": "interrupted"} {
		if it := item(r, id); it == nil || it.Tool.Status != want {
			t.Errorf("%s: %+v, want %s", id, it.Tool, want)
		}
	}

	// Once the work is over, a turn's end cuts them off as before.
	m.updateSession("s", func(x *model.Session) { x.Tasks = nil; x.Status = model.StatusRunning })
	s.Status(model.StatusIdle)
	if it := item(r, "bash-2"); it.Tool.Status != "interrupted" {
		t.Errorf("after the task: %+v", it.Tool)
	}
}

// A request still open from before the last items a session opens with
// comes along with them, first (the web app shows it by the composer).
func TestSnapshotBringsOpenAsks(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "p", Name: "p", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "p", Owner: "alice", Agent: "claude"})
	r, s := driverSink(t, m, "s")
	s.Put(&model.Item{ID: "agent-1", Kind: model.KindTool, Done: true, Tool: &model.Tool{Name: "Agent", Status: "ok"}})
	s.Put(&model.Item{ID: "ask-old", Kind: model.KindApproval, Parent: "agent-1", Ask: &model.Ask{Tool: "Bash", State: "pending"}})
	s.Put(&model.Item{ID: "ask-done", Kind: model.KindApproval, Ask: &model.Ask{Tool: "Bash", State: "answered"}, Done: true})
	s.Put(&model.Item{ID: "done-old", Kind: model.KindDoneAsk, DoneAsk: &model.DoneAsk{State: model.DoneAskPending}, Done: true})
	s.Put(&model.Item{ID: "done-confirmed", Kind: model.KindDoneAsk, DoneAsk: &model.DoneAsk{State: model.DoneAskConfirmed}, Done: true})
	s.Put(&model.Item{ID: "done-declined", Kind: model.KindDoneAsk, DoneAsk: &model.DoneAsk{State: model.DoneAskDeclined}, Done: true})
	for i := range 5 {
		s.Put(&model.Item{ID: fmt.Sprintf("t%d", i), Kind: model.KindText, Text: "x", Done: true})
	}
	r.mu.Lock()
	snap := r.snapshot(3)
	r.mu.Unlock()
	var ids []string
	for _, it := range snap["items"].([]*model.Item) {
		ids = append(ids, it.ID)
	}
	if want := []string{"ask-old", "done-old", "t2", "t3", "t4"}; !slices.Equal(ids, want) || snap["start"] != 8 || snap["early"] != 2 {
		t.Errorf("snapshot %v from %v, %v early, want %v from 8, 2 early", ids, snap["start"], snap["early"], want)
	}
}
