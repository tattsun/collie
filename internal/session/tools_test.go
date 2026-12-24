package session

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// Tools added with AddTool reach the agents of the sessions they are for.
func TestAddedTools(t *testing.T) {
	m := newHomeTestManager(t)
	m.st.PutProject(model.Project{ID: "p1", Name: "app", Path: t.TempDir(), OwnerUser: "bob", Runtime: "container"})
	m.st.PutSession(model.Session{ID: "s1", Owner: "bob", ProjectID: "p1", Title: "worker"})
	m.st.PutSession(model.Session{ID: "s2", Owner: "bob", ProjectID: "p1", Title: "other"})

	echo := Tool{
		Def: map[string]any{"name": "echo", "description": "Echo", "inputSchema": obj(map[string]any{"x": prop("string", "")})},
		For: func(s model.Session) bool { return s.Title == "worker" },
		Call: func(s model.Session, args json.RawMessage) (string, error) {
			return fmt.Sprintf("%s %s", s.ID, args), nil
		},
	}
	if err := m.AddTool(echo); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Tool{
		{Def: map[string]any{"name": "echo"}, Call: echo.Call},
		{Def: map[string]any{"name": "show_media"}, Call: echo.Call},
		{Def: map[string]any{"name": "start_session"}, Call: echo.Call},
		{Def: map[string]any{}, Call: echo.Call},
		{Def: map[string]any{"name": "nocall"}},
	} {
		if err := m.AddTool(bad); err == nil {
			t.Errorf("accepted %v", bad.Def)
		}
	}

	names := func(tc *toolConn) []string {
		res := rpcOn(t, m, tc, "tools/list", nil)["result"].(map[string]any)
		var out []string
		for _, d := range res["tools"].([]any) {
			out = append(out, d.(map[string]any)["name"].(string))
		}
		return out
	}
	call := func(tc *toolConn, args any) (string, bool) {
		res := rpcOn(t, m, tc, "tools/call", map[string]any{"name": "echo", "arguments": args})["result"].(map[string]any)
		return res["content"].([]any)[0].(map[string]any)["text"].(string), res["isError"].(bool)
	}
	scope := toolScope{uid: "bob", project: "p1"}

	worker := &toolConn{scope: scope, session: "s1"}
	// (Every session in a project gets the issue tools of its project.)
	if got := fmt.Sprint(names(worker)); got != "[show_media attach_files issue_get issue_list issue_create issue_revise echo]" {
		t.Errorf("the worker's tools: %s", got)
	}
	if text, isErr := call(worker, map[string]any{"x": "hi"}); isErr || text != `s1 {"x":"hi"}` {
		t.Errorf("call: %q (error %v)", text, isErr)
	}
	if text, isErr := call(worker, nil); isErr || text != "s1 {}" {
		t.Errorf("call without arguments: %q (error %v)", text, isErr)
	}

	for name, c := range map[string]struct {
		tc   *toolConn
		want string
	}{
		"another session":    {&toolConn{scope: scope, session: "s2"}, "[show_media attach_files issue_get issue_list issue_create issue_revise]"},
		"no session named":   {&toolConn{scope: scope}, "[show_media]"},
		"a session now gone": {&toolConn{scope: scope, session: "s9"}, "[show_media]"},
	} {
		tc := c.tc
		if got := fmt.Sprint(names(tc)); got != c.want {
			t.Errorf("%s: tools %s", name, got)
		}
		if _, isErr := call(tc, nil); !isErr {
			t.Errorf("%s: the call went through", name)
		}
	}
}
