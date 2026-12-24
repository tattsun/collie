package agent

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// mcpSink keeps the session's metadata (Meta may come from more than one
// goroutine).
type mcpSink struct {
	capsSink
	mu   sync.Mutex
	sess model.Session
}

func (s *mcpSink) Meta(fn func(*model.Session)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.sess)
}

func (s *mcpSink) auth() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sess.MCPAuth
}

// The servers waiting for a sign-in come with each turn's init message.
func TestClaudeInitListsServersToSignIn(t *testing.T) {
	s := &mcpSink{}
	c := NewClaude(Config{}, s)
	c.onLine([]byte(`{"type":"system","subtype":"init","model":"claude-x","mcp_servers":[
		{"name":"playwright","status":"connected"},
		{"name":"plugin:linear:linear","status":"needs-auth"},
		{"name":"broken","status":"failed"}]}`))
	if got := s.auth(); !slices.Equal(got, []string{"plugin:linear:linear"}) {
		t.Fatalf("MCPAuth = %q", got)
	}
	// Signed in (in a terminal, say): the next turn says so.
	c.onLine([]byte(`{"type":"system","subtype":"init","mcp_servers":[{"name":"plugin:linear:linear","status":"connected"}]}`))
	if got := s.auth(); got != nil {
		t.Fatalf("MCPAuth = %q, want none", got)
	}
}

// Connectors of the user's claude.ai account are told apart by where Claude
// Code says a server came from, not by a name a user may have given theirs.
func TestClaudeConnectorsToSignIn(t *testing.T) {
	for name, c := range map[string]struct {
		line              string
		names, connectors []string
	}{
		"init": {`{"type":"system","subtype":"init","mcp_servers":[
			{"name":"own","status":"needs-auth","source":"user"},
			{"name":"claude.ai Mine","status":"needs-auth","source":"user"},
			{"name":"plugin:x:x","status":"needs-auth","source":"plugin"},
			{"name":"claude.ai Drive","status":"needs-auth","source":"claudeai"},
			{"name":"claude.ai Mail","status":"connected","source":"claudeai"},
			{"name":"claude.ai Late","status":"pending","source":"claudeai"}]}`,
			[]string{"own", "claude.ai Mine", "plugin:x:x", "claude.ai Drive"}, []string{"claude.ai Drive"}},
		"an init that doesn't say where from": {`{"type":"system","subtype":"init","mcp_servers":[
			{"name":"own","status":"needs-auth"},
			{"name":"claude.ai Drive","status":"needs-auth"}]}`,
			[]string{"own", "claude.ai Drive"}, []string{"claude.ai Drive"}},
	} {
		// (What an earlier init said is replaced.)
		s := &mcpSink{sess: model.Session{MCPAuth: []string{"old"}, MCPConnectors: []string{"old"}}}
		NewClaude(Config{}, s).onLine([]byte(strings.Join(strings.Fields(c.line), " ")))
		if got := s.sess.MCPAuth; !slices.Equal(got, c.names) {
			t.Errorf("%s: MCPAuth = %q", name, got)
		}
		if got := s.sess.MCPConnectors; !slices.Equal(got, c.connectors) {
			t.Errorf("%s: MCPConnectors = %q", name, got)
		}
	}
	// mcp_status has it as the scope too, and had before it had source.
	if _, got := claudeNeedsAuth([]any{
		map[string]any{"name": "claude.ai Mine", "status": "needs-auth", "scope": "project"},
		map[string]any{"name": "claude.ai Drive", "status": "needs-auth", "scope": "claudeai"},
	}); !slices.Equal(got, []string{"claude.ai Drive"}) {
		t.Errorf("by scope: %q", got)
	}
}

// A connector is signed in to on claude.ai: nothing comes back, and Claude
// Code connects to it once told to.
func TestClaudeConnectorSignIn(t *testing.T) {
	dir := t.TempDir()
	s := &mcpSink{}
	c := NewClaude(Config{Bin: script(t, fakeClaudeConnector), Cwd: dir, Ref: "ref", Env: []string{"FAKE_DONE=" + filepath.Join(dir, "done")}}, s)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)

	a, err := c.MCPSignIn("claude.ai Drive", "https://collie.example/mcp/callback")
	if err != nil || a.URL != "https://claude.example/start" || !a.NoCallback || a.Local {
		t.Fatalf("sign-in: %+v %v", a, err)
	}
	if err := c.MCPReconnect("claude.ai Drive"); !errors.Is(err, ErrMCPSignedOut) {
		t.Fatalf("reconnected before it was done: %v", err)
	}
	if got := s.auth(); !slices.Equal(got, []string{"claude.ai Drive"}) {
		t.Fatalf("not done: MCPAuth = %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "done"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.MCPReconnect("claude.ai Drive"); err != nil {
		t.Fatal(err)
	}
	if got := s.auth(); got != nil {
		t.Fatalf("done: MCPAuth = %q", got)
	}
}

// fakeClaudeConnector answers as Claude Code does for a claude.ai
// connector, which is signed in to once $FAKE_DONE is there.
const fakeClaudeConnector = `while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"request_id":"\([^"]*\)".*/\1/p')
  status=needs-auth
  [ -e "$FAKE_DONE" ] && status=connected
  resp='"subtype":"success","response":{}'
  case "$line" in
  *'"subtype":"mcp_authenticate"'*) resp='"subtype":"success","response":{"authUrl":"https://claude.example/start","requiresUserAction":true,"callbackExpected":false}' ;;
  *'"subtype":"mcp_reconnect"'*) [ $status = connected ] || resp='"subtype":"error","error":"Server status: needs-auth"' ;;
  *'"subtype":"mcp_status"'*) resp='"subtype":"success","response":{"mcpServers":[{"name":"claude.ai Drive","status":"'$status'","scope":"claudeai","source":"claudeai"}]}' ;;
  esac
  printf '{"type":"control_response","response":{"request_id":"%s",%s}}\n' "$id" "$resp"
done
`

// fakeClaudeMCP answers Claude Code's control requests: mcp_authenticate
// by the server's name (linear: comes back to the redirect asked for;
// local: to localhost; done: signed in already), mcp_status with linear
// connected. It writes what it gets to $FAKE_LOG.
const fakeClaudeMCP = `while IFS= read -r line; do
  printf '%s\n' "$line" >>"$FAKE_LOG"
  id=$(printf '%s' "$line" | sed -n 's/.*"request_id":"\([^"]*\)".*/\1/p')
  resp='{}'
  case "$line" in
  *'"subtype":"mcp_authenticate"'*)
    case "$line" in
    *'"serverName":"local"'*) resp='{"authUrl":"https://auth.example/authorize?s=2","requiresUserAction":true,"callbackExpected":true,"redirectScheme":"localhost","state":"st2","callbackPort":4567}' ;;
    *'"serverName":"done"'*) resp='{"requiresUserAction":false,"callbackExpected":false}' ;;
    *) resp='{"authUrl":"https://auth.example/authorize?s=1","requiresUserAction":true,"callbackExpected":true,"redirectScheme":"custom","state":"st1"}' ;;
    esac ;;
  *'"subtype":"mcp_status"'*) resp='{"mcpServers":[{"name":"linear","status":"connected"},{"name":"other","status":"needs-auth"}]}' ;;
  esac
  printf '{"type":"control_response","response":{"subtype":"success","request_id":"%s","response":%s}}\n' "$id" "$resp"
done
`

func TestClaudeMCPSignIn(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	s := &mcpSink{sess: model.Session{MCPAuth: []string{"linear", "other"}}}
	c := NewClaude(Config{Bin: script(t, fakeClaudeMCP), Cwd: t.TempDir(), Ref: "ref", Env: []string{"FAKE_LOG=" + log}}, s)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)

	a, err := c.MCPSignIn("linear", "https://collie.example/mcp/callback")
	if err != nil {
		t.Fatal(err)
	}
	if a.URL != "https://auth.example/authorize?s=1" || a.State != "st1" || a.Local || a.NoCallback {
		t.Fatalf("linear: %+v", a)
	}
	if a, err := c.MCPSignIn("local", "https://collie.example/mcp/callback"); err != nil || !a.Local || a.State != "st2" {
		t.Fatalf("local: %+v %v", a, err)
	}
	if a, err := c.MCPSignIn("done", ""); err != nil || a.URL != "" {
		t.Fatalf("done: %+v %v", a, err)
	}

	// Not an address a sign-in comes back to: Claude Code isn't asked.
	if err := c.MCPFinish("linear", "https://collie.example/mcp/callback?state=st1"); err == nil {
		t.Fatal("finished without a code")
	}
	if err := c.MCPFinish("linear", "https://collie.example/mcp/callback?code=abc&state=st1"); err != nil {
		t.Fatal(err)
	}
	if got := s.auth(); !slices.Equal(got, []string{"other"}) {
		t.Fatalf("after signing in, MCPAuth = %q", got)
	}

	b, _ := os.ReadFile(log)
	got := string(b)
	for _, want := range [][]string{
		{`"subtype":"mcp_authenticate"`, `"serverName":"linear"`, `"redirectUri":"https://collie.example/mcp/callback"`},
		{`"subtype":"mcp_oauth_callback_url"`, `"serverName":"linear"`, `"callbackUrl":"https://collie.example/mcp/callback?code=abc\u0026state=st1"`},
		{`"subtype":"mcp_reconnect"`, `"serverName":"linear"`},
	} {
		if !slices.ContainsFunc(strings.Split(got, "\n"), func(line string) bool {
			return !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(line, w) })
		}) {
			t.Errorf("claude was not sent %s:\n%s", strings.Join(want, ","), got)
		}
	}
	if strings.Index(got, "mcp_oauth_callback_url") > strings.Index(got, "mcp_reconnect") {
		t.Error("reconnected before the sign-in was finished")
	}
	if strings.Count(got, "mcp_oauth_callback_url") != 1 {
		t.Errorf("an address without a code went to claude:\n%s", got)
	}
}
