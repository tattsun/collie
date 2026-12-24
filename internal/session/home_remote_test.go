package session

import (
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// toolsRemote is a Remote whose Home tools are another server's, as a
// build would relay them.
type toolsRemote struct {
	fakeRemote
	other *Manager
	down  bool
}

func (r *toolsRemote) ToolLists(a Actor, tool string, args json.RawMessage) []RemoteList {
	if r.down {
		return []RemoteList{{Where: "far", Err: "not connected"}}
	}
	text, _, err := r.other.CallToolHere(a.ID, tool, args)
	if err != nil {
		return []RemoteList{{Where: "far", Err: err.Error()}}
	}
	return []RemoteList{{Where: "far", Text: text}}
}

func (r *toolsRemote) CallTool(a Actor, tool string, args json.RawMessage) (string, bool, error) {
	return r.other.CallToolHere(a.ID, tool, args)
}

// Home's tools reach the projects, sessions and schedules of another
// server too, which goes by its own rules for the user.
func TestHomeToolsElsewhere(t *testing.T) {
	m := newHomeTestManager(t)
	m.st.PutProject(model.Project{ID: "pa", Name: "alpha", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	m.st.PutProject(model.Project{ID: "ha", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container"})
	m.st.PutSession(model.Session{ID: "a1", ProjectID: "pa", Owner: "alice", Title: "fix login", Status: model.StatusIdle, UpdatedAt: model.NowMs()})
	m.st.PutSession(model.Session{ID: "h1", ProjectID: "ha", Owner: "alice", Title: "chat"})

	far, _ := newTestManager(t)
	far.toolLn = map[string]net.Listener{}
	far.st.PutProject(model.Project{ID: "fp", Name: "beta", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	far.st.PutProject(model.Project{ID: "fh", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container"})
	far.st.PutSession(model.Session{ID: "f1", ProjectID: "fp", Owner: "alice", Title: "far work", Status: model.StatusIdle, UpdatedAt: model.NowMs()})
	far.st.PutSession(model.Session{ID: "fhc", ProjectID: "fh", Owner: "alice", Title: "far chat"})
	r := &toolsRemote{other: far}
	m.SetRemote(r)

	text, isErr := call(t, m, "alice", "list_projects", nil)
	var projects []map[string]any
	if err := json.Unmarshal([]byte(text), &projects); isErr || err != nil || len(projects) != 2 || projects[0]["name"] != "alpha" || projects[0]["server"] != nil ||
		projects[1]["name"] != "beta" || projects[1]["server"] != "far" {
		t.Fatalf("list_projects: %s", text)
	}
	text, _ = call(t, m, "alice", "list_sessions", nil)
	if !strings.Contains(text, `"id": "a1"`) || !strings.Contains(text, `"id": "h1"`) || !strings.Contains(text, `"server": "far",`+"\n"+`    "id": "f1"`) || strings.Contains(text, "fhc") {
		t.Errorf("list_sessions (the other server's Home conversations stay out): %s", text)
	}
	if text, _ := call(t, m, "alice", "list_sessions", map[string]any{"project": "beta"}); !strings.Contains(text, `"f1"`) || strings.Contains(text, `"a1"`) {
		t.Errorf("list_sessions of a project there: %s", text)
	}
	if text, isErr := call(t, m, "alice", "read_session", map[string]any{"session": "f1"}); isErr || !strings.Contains(text, "far work") {
		t.Errorf("read_session there: %s", text)
	}
	if text, isErr := call(t, m, "alice", "read_session", map[string]any{"session": "fhc"}); !isErr || !strings.Contains(text, "no session") {
		t.Errorf("a Home conversation there: %s", text)
	}
	if text, isErr := call(t, m, "alice", "read_session", map[string]any{"session": "nope"}); !isErr || !strings.Contains(text, "no session") {
		t.Errorf("a session nowhere: %s", text)
	}
	if text, isErr := call(t, m, "alice", "watch_session", map[string]any{"session": "f1"}); !isErr || !strings.Contains(text, "another server") {
		t.Errorf("watching there: %s", text)
	}
	// Someone the other server doesn't let see it.
	if _, found, err := far.CallToolHere("bob", "read_session", json.RawMessage(`{"session":"f1"}`)); !found || err == nil {
		t.Errorf("bob read alice's session there: %v %v", found, err)
	}
	if _, _, err := far.CallToolHere("alice", "show_media", nil); err == nil {
		t.Error("ran a tool that isn't one of Home's")
	}

	// Archiving here and there in one call.
	if text, isErr := call(t, m, "alice", "archive_session", map[string]any{"sessions": []string{"a1", "f1"}}); isErr {
		t.Fatalf("archive: %s", text)
	}
	if s, _ := m.st.Session("a1"); !s.Archived {
		t.Error("a1 not archived")
	}
	if s, _ := far.st.Session("f1"); !s.Archived {
		t.Error("f1 not archived there")
	}

	// Schedules: made, listed and deleted there.
	text, isErr = call(t, m, "alice", "create_schedule", map[string]any{"project": "beta", "prompt": "sum up the week", "cron": "0 18 * * 5", "timezone": "UTC"})
	if isErr || len(far.Schedules("alice")) != 1 || len(m.Schedules("alice")) != 0 {
		t.Fatalf("create_schedule there: %s", text)
	}
	id := far.Schedules("alice")[0].ID
	if text, _ := call(t, m, "alice", "list_schedules", nil); !strings.Contains(text, `"server": "far"`) || !strings.Contains(text, id) {
		t.Errorf("list_schedules: %s", text)
	}
	if text, isErr := call(t, m, "alice", "delete_schedule", map[string]any{"schedule": id}); isErr || len(far.Schedules("alice")) != 0 {
		t.Errorf("delete_schedule there: %s", text)
	}

	// A server that doesn't answer says so in the lists.
	r.down = true
	if text, _ := call(t, m, "alice", "list_projects", nil); !strings.Contains(text, `"unreachable": "not connected"`) || !strings.Contains(text, "alpha") {
		t.Errorf("list_projects with the other server down: %s", text)
	}
}

func TestNotWatched(t *testing.T) {
	got := notWatched("{\n  \"id\": \"s1\",\n  \"title\": \"x\"\n}")
	if !strings.HasPrefix(got, "{\n  \"id\": \"s1\",\n  \"title\": \"x\",\n  \"watched\": false,\n  \"watchError\": \"that session runs on another server") {
		t.Errorf("%s", got)
	}
	if notWatched("odd") != "odd" {
		t.Error("not JSON")
	}
}

func TestWithServer(t *testing.T) {
	for in, want := range map[string]string{
		`{"id":"x"}`: `{"server":"far","id":"x"}`,
		` {} `:       `{"server":"far"}`,
		`[1]`:        `[1]`,
	} {
		if got := string(withServer(json.RawMessage(in), "far")); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
