package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// A sealed session's agent gets its own tools and none of the issue
// tools, on its own socket, which serves it whatever session the bridge
// names.
func TestSealedTools(t *testing.T) {
	m := newHomeTestManager(t)
	m.st.PutProject(model.Project{ID: "p1", Name: "app", Path: t.TempDir(), OwnerUser: "bob", Runtime: "container"})
	sealed := model.Session{ID: "s1", Owner: "bob", ProjectID: "p1", Title: "trial", Sealed: true}
	m.st.PutSession(sealed)
	m.st.PutSession(model.Session{ID: "s2", Owner: "bob", ProjectID: "p1", Title: "other"})
	if err := m.AddTool(Tool{
		Def:  map[string]any{"name": "submit", "description": "Submit", "inputSchema": obj(map[string]any{})},
		For:  func(s model.Session) bool { return s.Title == "trial" },
		Call: func(s model.Session, _ json.RawMessage) (string, error) { return "submitted " + s.ID, nil },
	}); err != nil {
		t.Fatal(err)
	}
	scope := toolScope{uid: "bob", project: "p1"}
	names := func(tc *toolConn) string {
		res := rpcOn(t, m, tc, "tools/list", nil)["result"].(map[string]any)
		var out []string
		for _, d := range res["tools"].([]any) {
			out = append(out, d.(map[string]any)["name"].(string))
		}
		return fmt.Sprint(out)
	}

	own := &toolConn{scope: scope, session: "s1", sealed: true}
	// The bridge naming another session changes nothing.
	rpcOn(t, m, own, "collie/session", map[string]any{"id": "s2"})
	if own.session != "s1" {
		t.Fatalf("now serves %s", own.session)
	}
	if got := names(own); got != "[show_media submit]" {
		t.Errorf("its tools: %s", got)
	}
	if text, isErr := callOn(t, m, own, "submit", nil); isErr || text != "submitted s1" {
		t.Errorf("submit: %q (error %v)", text, isErr)
	}
	// Not on the shared socket either.
	shared := &toolConn{scope: scope, session: "s1"}
	if got := names(shared); got != "[show_media submit]" {
		t.Errorf("its tools on the shared socket: %s", got)
	}
	for _, tc := range []*toolConn{own, shared} {
		if text, isErr := callOn(t, m, tc, "issue_list", nil); !isErr {
			t.Errorf("issue_list went through: %q", text)
		}
	}

	// The socket itself.
	if err := m.sealedToolSocket(sealed); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(m.toolDir(scope), "s1", toolSockName)
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintln(c, `{"jsonrpc":"2.0","method":"collie/session","params":{"id":"s2"}}`)
	fmt.Fprintln(c, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"submit","arguments":{}}}`)
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result struct {
			Content []struct{ Text string } `json:"content"`
		} `json:"result"`
	}
	if json.Unmarshal([]byte(line), &resp) != nil || len(resp.Result.Content) == 0 || resp.Result.Content[0].Text != "submitted s1" {
		t.Errorf("over the socket: %s", line)
	}
	if err := m.sealedToolSocket(sealed); err != nil {
		t.Errorf("again: %v", err)
	}

	m.dropSealed(model.Project{ID: "p1"}, sealed)
	if _, err := os.Stat(filepath.Dir(sock)); !os.IsNotExist(err) {
		t.Errorf("its folder is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.toolDir(scope), toolSockName)); err != nil {
		t.Errorf("the shared socket went: %v", err)
	}
}

// Only a worktree session in a container with Claude Code, Codex or
// Antigravity is sealed off.
func TestSealedSessionNeeds(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "pc", Name: "c", Path: t.TempDir(), OwnerUser: "bob", Runtime: "container"})
	m.st.PutProject(model.Project{ID: "ph", Name: "h", Path: t.TempDir(), OwnerUser: "bob"})
	a := Actor{ID: "bob", Admin: true}
	for name, req := range map[string]CreateSessionReq{
		"no worktree":   {ProjectID: "pc", Agent: "claude", Seal: true},
		"on the server": {ProjectID: "ph", Agent: "claude", Seal: true, Worktree: true},
		"another agent": {ProjectID: "pc", Agent: "opencode", Seal: true, Worktree: true},
	} {
		if _, err := m.CreateSession(a, req); err == nil || !strings.Contains(err.Error(), "seal") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
