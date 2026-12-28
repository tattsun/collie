package agent

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

func inputOf(t *testing.T, it *model.Item) map[string]any {
	t.Helper()
	if it == nil || it.Ask == nil {
		t.Fatal("no request")
	}
	var v map[string]any
	if err := json.Unmarshal(it.Ask.Input, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Codex's approvals say all they ask for: the network's host, permissions
// besides the sandbox's, the files of a change and a folder to write to.
func TestCodexApprovalsAreWhole(t *testing.T) {
	s := &askSink{}
	c := NewCodex(Config{}, s)
	for _, x := range []struct {
		line string
		want map[string]any
	}{
		{`{"id":1,"method":"item/commandExecution/requestApproval","params":{"kind":"command","threadId":"T","turnId":"U","itemId":"i1","startedAtMs":5,"command":"/bin/bash -lc 'make\nmake check'","cwd":"/w",
			"commandActions":[{"type":"unknown"}],"networkApprovalContext":null,"additionalPermissions":{"network":{"enabled":true}}}}`,
			map[string]any{"command": "make\nmake check", "cwd": "/w", "additionalPermissions": map[string]any{"network": map[string]any{"enabled": true}}}},
		{`{"id":2,"method":"item/commandExecution/requestApproval","params":{"kind":"writeStdin","itemId":"i2","command":"y","cwd":"/w","networkApprovalContext":{"host":"example.com","protocol":"https"}}}`,
			map[string]any{"command": "y", "cwd": "/w", "kind": "writeStdin", "networkApprovalContext": map[string]any{"host": "example.com", "protocol": "https"}}},
		{`{"id":3,"method":"item/fileChange/requestApproval","params":{"itemId":"i3","grantRoot":"/srv/data"}}`,
			map[string]any{"files": []any{"a.txt", "/srv/b.txt"}, "grantRoot": "/srv/data"}},
		{`{"id":4,"method":"item/permissions/requestApproval","params":{"itemId":"i4","cwd":"/w","permissions":{"fileSystem":{"write":["/srv"]}}}}`,
			map[string]any{"cwd": "/w", "permissions": map[string]any{"fileSystem": map[string]any{"write": []any{"/srv"}}}}},
	} {
		if strings.Contains(x.line, "fileChange") {
			c.diffs["i3"] = codexPatch{files: []string{"a.txt", "/srv/b.txt"}, diff: "+x"}
		}
		c.onLine([]byte(x.line))
		if got := inputOf(t, s.asks[len(s.asks)-1]); !reflect.DeepEqual(got, x.want) {
			t.Errorf("%s\n got %v\nwant %v", x.line, got, x.want)
		}
	}

	c.onLine([]byte(`{"id":5,"method":"item/commandExecution/requestApproval","params":{"itemId":"i5","command":"x","availableDecisions":["accept",
		{"applyNetworkPolicyAmendment":{"network_policy_amendment":{"action":"allow","host":"example.com"}}},
		{"applyNetworkPolicyAmendment":{"network_policy_amendment":{"action":"deny","host":"example.com"}}},
		{"somethingNew":{"path":"/srv"}}]}}`))
	opts := s.asks[len(s.asks)-1].Ask.Options
	if opts[1].Label != "Allow network access to example.com" || opts[2].Label != "Deny network access to example.com" || opts[2].Style != "danger" {
		t.Errorf("network rules: %+v", opts)
	}
	if want := []model.PermAdd{{Kind: "other", Value: `{"somethingNew":{"path":"/srv"}}`}}; !reflect.DeepEqual(opts[3].Adds, want) {
		t.Errorf("a decision of a new kind: %+v", opts[3])
	}
}

// So do those of OpenCode and Antigravity: under the names the card knows,
// and whatever else the agent gave under its own.
func TestACPApprovalsAreWhole(t *testing.T) {
	for _, x := range []struct {
		what, call string
		want       map[string]any
		body       string
	}{
		{"a command", `{"kind":"execute","title":"make","rawInput":{"command":"make","description":"Build","workdir":"/srv","timeout":5}}`,
			map[string]any{"command": "make", "description": "Build", "workdir": "/srv", "timeout": 5.0}, ""},
		{"a wrapped command", `{"kind":"execute","rawInput":{"command":"bash -lc 'make'"}}`, map[string]any{"command": "make"}, ""},
		{"a new file", `{"kind":"edit","rawInput":{"filePath":"/w/a.txt","content":"x","mode":"0755"}}`,
			map[string]any{"file_path": "/w/a.txt", "content": "x", "mode": "0755"}, ""},
		{"an edit", `{"kind":"edit","rawInput":{"filePath":"/w/a.txt","oldString":"a","newString":"b","replaceAll":true}}`,
			map[string]any{"file_path": "/w/a.txt", "old_string": "a", "new_string": "b", "replaceAll": true}, ""},
		{"a diff", `{"kind":"edit","rawInput":{"filePath":"/w/a.txt","oldString":"a","newString":"b","replaceAll":true},"content":[{"type":"diff","path":"/w/a.txt","oldText":"a","newText":"b"}]}`,
			map[string]any{"files": []any{"/w/a.txt"}, "replaceAll": true}, "diff"},
		{"a move", `{"kind":"move","rawInput":{"path":"/w/a.txt","to":"/srv/a.txt"}}`, map[string]any{"file_path": "/w/a.txt", "to": "/srv/a.txt"}, ""},
		{"a fetch", `{"kind":"fetch","rawInput":{"url":"https://example.com","body":"x"}}`, map[string]any{"url": "https://example.com", "body": "x"}, ""},
		{"what it says itself", `{"kind":"other","title":"Go on?","rawInput":{},"content":[{"type":"content","content":{"type":"text","text":"It writes to /srv."}}]}`,
			map[string]any{}, "It writes to /srv."},
	} {
		s := &askSink{}
		c := NewACP("opencode", Config{Cwd: "/w"}, s)
		c.onRequest(json.RawMessage(`1`), "session/request_permission", json.RawMessage(`{"sessionId":"s1","toolCall":`+strings.Replace(x.call, "{", `{"toolCallId":"t1",`, 1)+`,"options":[{"optionId":"o","kind":"allow_once","name":"Allow"}]}`))
		if len(s.asks) != 1 {
			t.Fatalf("%s: %d requests", x.what, len(s.asks))
		}
		if got := inputOf(t, s.asks[0]); !reflect.DeepEqual(got, x.want) {
			t.Errorf("%s:\n got %v\nwant %v", x.what, got, x.want)
		}
		body := s.asks[0].Ask.Body
		if x.body == "diff" && s.asks[0].Ask.BodyKind == "diff" {
			body = "diff"
		}
		if body != x.body {
			t.Errorf("%s: body %q", x.what, s.asks[0].Ask.Body)
		}
	}
}
