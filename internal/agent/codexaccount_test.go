package agent

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// A stand-in for `codex app-server`: answers initialize, and
// account/login/start with start (a JSON reply after the id), then
// prints after.
func fakeAppServer(t *testing.T, start, after string) string {
	return script(t, `while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/^{"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*) echo '{"id":'$id',"result":{"userAgent":"x"}}';;
    *'"method":"account/login/start"'*) echo '{"id":'$id',`+start+`}'; `+after+`;;
    *'"method":"account/login/cancel"'*) echo '{"id":'$id',"result":{"status":"canceled"}}'; echo '{"method":"account/login/completed","params":{"loginId":"L1","success":false,"error":"Login was not completed"}}';;
  esac
done
`)
}

func TestCodexAccountDeviceCode(t *testing.T) {
	bin := fakeAppServer(t, `"result":{"type":"chatgptDeviceCode","loginId":"L1","verificationUrl":"https://auth.openai.com/codex/device","userCode":"ABCD-12345"}`,
		`echo '{"method":"account/login/completed","params":{"loginId":"L1","success":true,"error":null}}'`)
	a, err := StartCodexAccount(Config{Bin: bin, Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	dc, err := a.DeviceCode()
	if err != nil {
		t.Fatal(err)
	}
	if dc != (CodexDeviceCode{LoginID: "L1", URL: "https://auth.openai.com/codex/device", Code: "ABCD-12345"}) {
		t.Fatalf("device code: %+v", dc)
	}
	select {
	case d := <-a.Done():
		if !d.OK || d.LoginID != "L1" {
			t.Fatalf("done: %+v", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no account/login/completed")
	}
}

func TestCodexAccountCancel(t *testing.T) {
	bin := fakeAppServer(t, `"result":{"type":"chatgptDeviceCode","loginId":"L1","verificationUrl":"https://auth.openai.com/codex/device","userCode":"ABCD-12345"}`, `:`)
	a, err := StartCodexAccount(Config{Bin: bin, Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.DeviceCode(); err != nil {
		t.Fatal(err)
	}
	a.Cancel("L1")
	select {
	case d := <-a.Done():
		if d.OK || d.Error == "" {
			t.Fatalf("done: %+v", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no account/login/completed")
	}
}

// A Codex from before device codes for apps says so in a way Collie can
// tell the person ("rebuild the image").
func TestCodexAccountTooOld(t *testing.T) {
	bin := fakeAppServer(t, `"error":{"code":-32600,"message":"Invalid request: unknown variant chatgptDeviceCode, expected apiKey or chatgpt"}`, `:`)
	a, err := StartCodexAccount(Config{Bin: bin, Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.DeviceCode(); !errors.Is(err, ErrCodexNoDeviceCode) {
		t.Fatalf("err = %v", err)
	}
}

func TestCodexAccountExited(t *testing.T) {
	a, err := StartCodexAccount(Config{Bin: script(t, "echo nope >&2; exit 3\n"), Cwd: t.TempDir()})
	if err == nil {
		a.Close()
		t.Fatal("started")
	}
	if !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v", err)
	}
}

func TestCodexAuthRefused(t *testing.T) {
	cases := []struct {
		e    map[string]any
		want bool
	}{
		{map[string]any{"codexErrorInfo": "unauthorized"}, true},
		{map[string]any{"codexErrorInfo": map[string]any{"httpConnectionFailed": map[string]any{"httpStatusCode": 401.0}},
			"message": "unexpected status 401 Unauthorized: Missing bearer or basic authentication in header, url: https://api.openai.com/v1/responses, cf-ray: x"}, true},
		{map[string]any{"codexErrorInfo": map[string]any{"responseStreamDisconnected": map[string]any{"httpStatusCode": 401.0}},
			"message": "Reconnecting... 2/5", "additionalDetails": "unexpected status 401 Unauthorized: …, url: wss://chatgpt.com/backend-api/codex/responses, cf-ray: x"}, true},
		// Another provider of the user's own config refusing its key.
		{map[string]any{"codexErrorInfo": map[string]any{"httpConnectionFailed": map[string]any{"httpStatusCode": 401.0}},
			"message": "unexpected status 401 Unauthorized, url: https://gateway.example.com/v1/responses"}, false},
		{map[string]any{"codexErrorInfo": map[string]any{"httpConnectionFailed": map[string]any{"httpStatusCode": 500.0}},
			"message": "unexpected status 500, url: https://api.openai.com/v1/responses"}, false},
		{map[string]any{"codexErrorInfo": "usageLimitExceeded"}, false},
		{map[string]any{}, false},
		// Nothing after "url: ".
		{map[string]any{"codexErrorInfo": "unauthorized", "message": "unexpected status 401 Unauthorized, url: "}, false},
	}
	for i, c := range cases {
		if got := codexAuthRefused(c.e); got != c.want {
			t.Errorf("%d: codexAuthRefused(%v) = %v", i, c.e, got)
		}
	}
}

// OpenAI refusing the login shows what to do, once, instead of every
// retry and the raw 401.
func TestCodexRefusedTurn(t *testing.T) {
	retry := `{"method":"error","params":{"error":{"message":"Reconnecting... 2/5","codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":401}},"additionalDetails":"unexpected status 401 Unauthorized: Missing bearer, url: wss://api.openai.com/v1/responses"},"willRetry":true}}`
	warn := `{"method":"warning","params":{"message":"Falling back from WebSockets to HTTPS transport. unexpected status 401 Unauthorized: Missing bearer"}}`
	final := `{"method":"error","params":{"error":{"message":"unexpected status 401 Unauthorized: Missing bearer, url: https://api.openai.com/v1/responses","codexErrorInfo":{"httpConnectionFailed":{"httpStatusCode":401}}},"willRetry":false}}`
	done := `{"method":"turn/completed","params":{"turn":{"id":"t1","status":"failed","error":{"message":"unexpected status 401 Unauthorized: Missing bearer, url: https://api.openai.com/v1/responses","codexErrorInfo":{"httpConnectionFailed":{"httpStatusCode":401}}}}}}`
	wrap := func(a []string, _ string) ([]string, func(string)) { return a, nil }

	run := func(cfg Config) []*model.Item {
		s := &timelineSink{}
		c := NewCodex(cfg, s)
		for _, l := range []string{retry, warn, final, done} {
			c.onLine([]byte(l))
		}
		return s.items
	}
	errorsOf := func(items []*model.Item) []*model.Item {
		var out []*model.Item
		for _, it := range items {
			if it.Kind == model.KindError || it.Kind == model.KindNotice {
				out = append(out, it)
			}
		}
		return out
	}

	asked := 0
	got := errorsOf(run(Config{Wrap: wrap, CodexRefused: func() string { asked++; return "" }}))
	if len(got) != 1 || got[0].Text != noticeCodexRefused || got[0].Code != "codex-login" || asked != 1 {
		t.Fatalf("container: %d asked, items %+v", asked, got)
	}
	got = errorsOf(run(Config{Wrap: wrap, CodexRefused: func() string { return "not signed in" }}))
	if len(got) != 1 || got[0].Text != "not signed in" || got[0].Code != "codex-login" {
		t.Fatalf("not signed in: %+v", got)
	}
	got = errorsOf(run(Config{}))
	if len(got) != 1 || got[0].Text != noticeCodexRefusedHost || got[0].Code != "" {
		t.Fatalf("host: %+v", got)
	}
	// Another server's 401 is still told.
	s := &timelineSink{}
	NewCodex(Config{}, s).onLine([]byte(`{"method":"warning","params":{"message":"MCP server docs: unexpected status 401 Unauthorized, url: https://mcp.example.com/"}}`))
	if len(s.items) != 1 {
		t.Fatalf("another server's 401: %+v", s.items)
	}
}
