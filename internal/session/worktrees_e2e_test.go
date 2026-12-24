package session

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// anthropicStub answers the Messages API as a model would, "OK <n>", and
// keeps the requests.
type anthropicStub struct {
	mu     sync.Mutex
	bodies []string
}

func (st *anthropicStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	switch {
	case !strings.HasPrefix(r.URL.Path, "/v1/messages"):
		http.NotFound(w, r)
		return
	case strings.Contains(r.URL.Path, "count_tokens"):
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"input_tokens":10}`))
		return
	}
	st.mu.Lock()
	st.bodies = append(st.bodies, string(body))
	n := len(st.bodies)
	st.mu.Unlock()
	var req struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	_ = json.Unmarshal(body, &req)
	text := fmt.Sprintf("OK %d", n)
	msg := map[string]any{"id": fmt.Sprintf("msg_%d", n), "type": "message", "role": "assistant", "model": req.Model,
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": map[string]any{"input_tokens": 5, "output_tokens": 1}}
	if !req.Stream {
		msg["content"] = []any{map[string]any{"type": "text", "text": text}}
		msg["stop_reason"] = "end_turn"
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(msg)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	ev := func(name string, data map[string]any) {
		b, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
	}
	ev("message_start", map[string]any{"type": "message_start", "message": msg})
	ev("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
	ev("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": text}})
	ev("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
	ev("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 2}})
	ev("message_stop", map[string]any{"type": "message_stop"})
}

// asked is the last request with text in it.
func (st *anthropicStub) asked(text string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	for i := len(st.bodies) - 1; i >= 0; i-- {
		if strings.Contains(st.bodies[i], text) {
			return st.bodies[i]
		}
	}
	return ""
}

// The real Claude Code CLI, through Collie's driver, picks up its
// conversation after the session's worktree was removed and made again at
// the same path: the request for the second message carries the first.
// Run with COLLIE_E2E_CLAUDE=1 (needs `claude` on PATH; no account: the
// Messages API is a stub).
func TestRecreatedWorktreeResumesRealClaude(t *testing.T) {
	if os.Getenv("COLLIE_E2E_CLAUDE") == "" {
		t.Skip("set COLLIE_E2E_CLAUDE=1 to run the real Claude Code CLI")
	}
	bin, err := exec.LookPath("claude")
	if err != nil {
		t.Skip("claude is not on PATH")
	}
	stub := &anthropicStub{}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	t.Setenv("CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "1")
	t.Setenv("DISABLE_AUTOUPDATER", "1")

	m, s := tidyFixture(t, nil, "work")
	m.SetAccess(allAdmins{fakeAccess{}})
	m.toolLn = map[string]net.Listener{}
	m.cfg.ClaudeBin = bin
	alice := Actor{ID: "alice", Name: "alice", Admin: true}
	sid := s["work"].ID

	turn := func(text string) {
		t.Helper()
		if err := m.Send(alice, sid, text, nil, nil); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(2 * time.Minute); ; {
			x, _ := m.st.Session(sid)
			if x.Status == model.StatusIdle && stub.asked(text) != "" {
				return
			}
			if x.Status == model.StatusError {
				t.Fatalf("the agent failed:\n%s", notices(t, m, sid))
			}
			if time.Now().After(deadline) {
				t.Fatalf("no answer to %q (status %s)", text, x.Status)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	turn("Remember the word PELICAN.")
	m.st.UpdateSession(sid, func(x *model.Session) { x.Archived = true })
	res, err := m.RemoveWorktrees(alice, []string{sid})
	if err != nil || !res[0].Removed {
		out, _ := exec.Command("git", "-C", s["work"].Cwd, "status", "--porcelain", "--untracked-files=all").CombinedOutput()
		t.Fatalf("%v %v\n%s", res, err, out)
	}
	if _, err := os.Stat(s["work"].Cwd); !os.IsNotExist(err) {
		t.Fatalf("the worktree is still there: %v", err)
	}

	turn("Which word did I ask you to remember?")
	if req := stub.asked("Which word did I ask you to remember?"); !strings.Contains(req, "PELICAN") {
		t.Errorf("Claude Code started a new conversation; its request:\n%s", req)
	}
	if n := notices(t, m, sid); strings.Contains(n, "Could not resume") || !strings.Contains(n, "Made the worktree again") {
		t.Errorf("notices:\n%s", n)
	}
	if _, err := os.Stat(filepath.Join(s["work"].Cwd, "work.txt")); err != nil {
		t.Errorf("the worktree wasn't made again: %v", err)
	}
}
