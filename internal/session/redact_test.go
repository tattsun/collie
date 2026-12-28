package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

const (
	ghToken  = "ghp_0123456789abcdefghijklmnopqrstuvwxyzAB"
	antToken = "sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWXYZ012345"
	awsKey   = "AKIAIOSFODNN7EXAMPLE"
	awsSec   = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
)

func TestRedactorMasksSecretsNotOrdinaryOutput(t *testing.T) {
	rd := newRedactor([][2]string{
		{"STRIPE_KEY", "rk_live_51Habc"}, {"DATABASE_URL", "postgres://app:s3cret-pw@db:5432/app"},
		{"MY_PASSWORD", "correcthorsebatterystaple"}, {"BUILD_ID", "a8f3c2e91b7d"},
		{"AWS_REGION", "ap-northeast-1"}, {"DEBUG", "true"}, {"N", "1"}, {"WORK_DIR", "/home/collie/projects/app1"},
		{"ANTHROPIC_MODEL", "claude-sonnet-4-5"}, {"SITE", "https://docs.example.com"}, {"QUOTED", `"q9W2e8R7t6Y5"`},
	})
	for in, want := range map[string]string{
		"key=rk_live_51Habc!":                                   "key=[redacted]!",
		"DATABASE_URL=postgres://app:s3cret-pw@db:5432/app":     "DATABASE_URL=[redacted]",
		"pw correcthorsebatterystaple":                          "pw [redacted]",
		"build a8f3c2e91b7d done":                               "build [redacted] done",
		"quoted q9W2e8R7t6Y5":                                   "quoted [redacted]",
		"GH_TOKEN=" + ghToken:                                   "GH_TOKEN=[redacted]",
		"export ANTHROPIC_API_KEY=" + antToken:                  "export ANTHROPIC_API_KEY=[redacted]",
		"github_pat_11ABCDEFG0123456789_abcdefghijklmnopqrstuv": "[redacted]",
		"slack xoxb-1234567890-abcdefghij":                      "slack [redacted]",
		"id " + awsKey:                                          "id [redacted]",
		"aws_secret_access_key = " + awsSec:                     "aws_secret_access_key = [redacted]",
		`"SecretAccessKey": "` + awsSec + `"`:                   `"SecretAccessKey": "[redacted]"`,
		"Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.e30.abc":    "Authorization: Bearer [redacted]",
		"authorization: token gho_short1234567890":              "authorization: token [redacted]",
		"-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE KEY-----\n": "[redacted]\n",
		// Left alone: short, plain or harmless values, and their neighbours.
		"region ap-northeast-1, DEBUG=true, N=1":              "region ap-northeast-1, DEBUG=true, N=1",
		"cd /home/collie/projects/app1 && make":               "cd /home/collie/projects/app1 && make",
		"model claude-sonnet-4-5 at https://docs.example.com": "model claude-sonnet-4-5 at https://docs.example.com",
		"bearer of bad news":                                  "bearer of bad news",
	} {
		if got := rd.text(in); got != want {
			t.Errorf("text(%q)\n got %q\nwant %q", in, got, want)
		}
	}
	// Masking twice changes nothing more.
	if s := rd.text("GH_TOKEN=" + ghToken); rd.text(s) != s {
		t.Errorf("not idempotent: %q", s)
	}
	// JSON stays JSON, also where a secret holds what JSON escapes.
	rq := newRedactor([][2]string{{"API_KEY", `ab"cd\ef0123456`}})
	for _, raw := range []string{`{"command":"echo ` + ghToken + `"}`, `{"command":"echo ab\"cd\\ef0123456"}`} {
		got := rq.json(json.RawMessage(raw))
		if !json.Valid(got) || strings.Contains(string(got), ghToken) || strings.Contains(string(got), "cd\\\\ef") || !strings.Contains(string(got), redacted) {
			t.Errorf("json(%s) = %s", raw, got)
		}
	}
}

// A token streamed in bits never goes out (to browsers, or into the
// timeline) unmasked, not even in part.
func TestStreamedSecretsAreMaskedWhole(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "p", Name: "p", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "p", Owner: "alice", Agent: "codex"})
	c := NewClient("alice", "", func() {})
	m.hub.Add(c)
	if err := m.Subscribe(c, "s"); err != nil {
		t.Fatal(err)
	}
	r, sk := driverSink(t, m, "s")
	sk.red = newRedactor([][2]string{{"SESSION_SECRET", "Zq81nVe0pLm4Kx7w"}})
	sk.Put(&model.Item{ID: "cmd", Kind: model.KindTool, Tool: &model.Tool{Name: "Bash", Status: "running"}})
	sk.Put(&model.Item{ID: "msg", Kind: model.KindText})

	parts := []string{"token: ghp_0123456789", "abcdefghijklmnopqrstuvwxyzAB", "\nAuthorization: Bearer ", "eyJhbGciOiJIUzI1NiJ9", ".e30.abc\n-----BEGIN RSA PRIVATE KEY-----\nMIIEow",
		"IBAAKCAQEA1\nxyzzy0123456789\n", "-----END RSA PRIVATE KEY-----\nsecret Zq81", "nVe0pLm4Kx7w done\nlast"}
	secrets := []string{"ghp_0", "abcdefghijklmnopqrstuvwxyzAB", "eyJhbGci", "MIIEow", "IBAAKCAQEA1", "xyzzy0123", "Zq81", "nVe0pLm4"}
	check := func(where, s string) {
		t.Helper()
		for _, x := range secrets {
			if strings.Contains(s, x) {
				t.Fatalf("%s holds %q: %q", where, x, s)
			}
		}
	}
	for _, p := range parts {
		sk.Append("cmd", "output", p)
		sk.Append("msg", "text", p)
		check("the timeline", item(r, "cmd").Tool.Output+item(r, "msg").Text)
	}
	sk.Update("cmd", func(it *model.Item) { it.Tool.Status, it.Done = "ok", true })
	sk.Status(model.StatusIdle)
	want := "token: [redacted]\nAuthorization: Bearer [redacted]\n[redacted]\nsecret [redacted] done\nlast"
	if got := item(r, "cmd").Tool.Output; got != want {
		t.Errorf("output:\n got %q\nwant %q", got, want)
	}
	if got := item(r, "msg").Text; got != want {
		t.Errorf("text:\n got %q\nwant %q", got, want)
	}
	// What the browser got adds up to the same, and never held a secret.
	text := map[string]string{}
	for len(c.Send) > 0 {
		b := <-c.Send
		check("a message to the browser", string(b))
		var msg struct {
			T, ID, F, D string
			Item        *model.Item
		}
		_ = json.Unmarshal(b, &msg)
		switch {
		case msg.T == "delta":
			text[msg.ID+"/"+msg.F] += msg.D
		case msg.T == "item" && msg.Item.ID == "cmd" && msg.Item.Tool != nil:
			text["cmd/output"] = msg.Item.Tool.Output
		case msg.T == "item" && msg.Item.ID == "msg":
			text["msg/text"] = msg.Item.Text
		}
	}
	if text["cmd/output"] != want || text["msg/text"] != want {
		t.Errorf("the browser has %q", text)
	}
}

// Text without spaces (Japanese) still streams as it comes.
func TestStreamingJapaneseIsNotHeldBack(t *testing.T) {
	m, _ := newTestManager(t)
	m.st.PutProject(model.Project{ID: "p", Name: "p", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "p", Owner: "alice", Agent: "claude"})
	r, sk := driverSink(t, m, "s")
	sk.Put(&model.Item{ID: "msg", Kind: model.KindText})
	sk.Append("msg", "text", "変更を確認しました。")
	sk.Append("msg", "text", "テストも通っています")
	if got := item(r, "msg").Text; got != "変更を確認しました。テストも通っています" {
		t.Errorf("text so far: %q", got)
	}
	sk.Append("msg", "text", "。トークンは"+ghToken[:10])
	sk.Append("msg", "text", ghToken[10:]+"です")
	if got := item(r, "msg").Text; got != "変更を確認しました。テストも通っています。トークンは[redacted]です" {
		t.Errorf("text: %q", got)
	}
}

// What the starter's env files hold is masked in what their agent writes,
// for everyone who reads it; and a timeline from before is masked when it
// is read.
func TestTimelineMasksTheStartersSecrets(t *testing.T) {
	m, _ := newTestManager(t)
	m.sb = sandbox.New(sandbox.Config{DataDir: t.TempDir()})
	m.st.PutProject(model.Project{ID: "pt", Name: "team", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "pt", Owner: "bob", Agent: "claude", Shared: true})
	write := func(path, content string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(m.sb.UserEnvPath("bob"), "NPM_TOKEN=npm_Abc123Def456Ghi789\n")
	write(m.sb.ProjectEnvPath("pt"), "DATABASE_PASSWORD=hunter2hunter2hunter2\n")
	// Written before Collie masked anything.
	if err := m.st.AppendItem("s", &model.Item{ID: "old", Kind: model.KindTool, Done: true, Tool: &model.Tool{Name: "Bash", Status: "ok",
		Input: json.RawMessage(`{"command":"env"}`), Output: "NPM_TOKEN=npm_Abc123Def456Ghi789\nGH_TOKEN=" + ghToken}}); err != nil {
		t.Fatal(err)
	}
	if err := m.st.AppendItem("s", &model.Item{ID: "u", Kind: model.KindUser, Done: true, By: "bob", Text: "my own message: npm_Abc123Def456Ghi789"}); err != nil {
		t.Fatal(err)
	}
	r, err := m.runtime("s")
	if err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.gen++
	sk := newSink(r, r.gen)
	sk.red = m.redactorFor(model.Session{ID: "s", ProjectID: "pt", Owner: "bob"})
	r.cur = sk
	r.mu.Unlock()
	sk.Put(&model.Item{ID: "new", Kind: model.KindTool, Tool: &model.Tool{Name: "Bash", Status: "ok",
		Input:  json.RawMessage(`{"command":"psql postgres://app:hunter2hunter2hunter2@db/app"}`),
		Output: "connected with hunter2hunter2hunter2"}})
	// (An ACP agent's tool without a name goes by its title.)
	sk.Put(&model.Item{ID: "titled", Kind: model.KindTool, Tool: &model.Tool{Name: "Log in with hunter2hunter2hunter2", Status: "ok"}})
	sk.Put(&model.Item{ID: "ask", Kind: model.KindApproval, Ask: &model.Ask{Tool: "Bash", State: "pending",
		Input: json.RawMessage(`{"command":"curl -H 'Authorization: Bearer ` + antToken + `' https://x"}`)}})

	items, _, err := m.Items(Actor{ID: "alice"}, "s", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(items)
	for _, x := range []string{"npm_Abc123Def456Ghi789\\nGH", ghToken, "hunter2hunter2hunter2", antToken} {
		if strings.Contains(string(b), x) {
			t.Errorf("the timeline holds %q: %s", x, b)
		}
	}
	if !strings.Contains(string(b), "my own message: npm_Abc123Def456Ghi789") {
		t.Error("the user's own message was changed")
	}
	// The masked timeline is what is stored now.
	stored, _, _ := m.st.LoadItems("s")
	b, _ = json.Marshal(stored)
	if strings.Contains(string(b), ghToken) || strings.Contains(string(b), "hunter2hunter2hunter2") {
		t.Errorf("stored: %s", b)
	}
}

// A background command's output is masked too.
func TestTaskOutputIsMasked(t *testing.T) {
	m, _ := newTestManager(t)
	work := t.TempDir()
	out := filepath.Join(work, "tasks", "b1.output")
	_ = os.MkdirAll(filepath.Dir(out), 0o700)
	if err := os.WriteFile(out, []byte("token "+ghToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.st.PutProject(model.Project{ID: "p1", Name: "web", Path: work, OwnerUser: "root"})
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "p1", Owner: "root", Cwd: work, Tasks: []model.Task{{ID: "b1", Kind: "local_bash", ToolID: "toolu_1"}}})
	if err := m.st.AppendItem("s1", &model.Item{ID: "toolu_1", Kind: model.KindTool, Done: true, Tool: &model.Tool{Name: "Bash", Status: "ok",
		Output: fmt.Sprintf("Command running in background with ID: b1. Output is being written to: %s.", out)}}); err != nil {
		t.Fatal(err)
	}
	got, err := m.TaskOutput(Actor{ID: "root", Admin: true}, "s1", "b1")
	if err != nil || got.Text != "token [redacted]\n" {
		t.Errorf("TaskOutput = %+v, %v", got, err)
	}
}

// Project secrets: only whoever manages the project writes them, never
// keys that steer the members' agents; every member sees the names.
func TestProjectSecretsAPI(t *testing.T) {
	m, _ := newTestManager(t)
	m.sb = sandbox.New(sandbox.Config{DataDir: t.TempDir()})
	m.st.PutProject(model.Project{ID: "pt", Name: "team", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container"})
	alice, bob := Actor{ID: "alice"}, Actor{ID: "bob"}
	err := m.SetProjectEnv(alice, "pt", "GH_TOKEN=x\nANTHROPIC_BASE_URL=https://gw\nhttps_proxy=http://p:1\n", nil)
	if err == nil || !strings.Contains(err.Error(), "ANTHROPIC_BASE_URL, https_proxy") {
		t.Errorf("reserved keys: %v", err)
	}
	if _, err := os.Stat(m.sb.ProjectEnvPath("pt")); err == nil {
		t.Error("saved anyway")
	}
	if err := m.SetProjectEnv(bob, "pt", "GH_TOKEN=x\n", nil); !errors.Is(err, ErrForbidden) {
		t.Errorf("a member writes them: %v", err)
	}
	if err := m.SetProjectEnv(alice, "pt", "GH_TOKEN=x\nS3_BUCKET=b\n", nil); err != nil {
		t.Fatal(err)
	}
	// An older file may hold keys that are refused now: they are ignored.
	if f, err := os.OpenFile(m.sb.ProjectEnvPath("pt"), os.O_APPEND|os.O_WRONLY, 0); err == nil {
		_, _ = f.WriteString("NODE_OPTIONS=--require /x\n")
		f.Close()
	}
	sec, err := m.ProjectEnv(bob, "pt")
	if err != nil || sec.Env != "" || sec.Manage || !slices.Equal(sec.Keys, []string{"GH_TOKEN", "S3_BUCKET"}) {
		t.Errorf("a member sees %+v, %v", sec, err)
	}
	sec, err = m.ProjectEnv(alice, "pt")
	if err != nil || !sec.Manage || !strings.Contains(sec.Env, "GH_TOKEN=x") || !slices.Equal(sec.Ignored, []string{"NODE_OPTIONS"}) {
		t.Errorf("the group's owner sees %+v, %v", sec, err)
	}
	if _, err := m.ProjectEnv(Actor{ID: "mallory"}, "pt"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an outsider: %v", err)
	}
}

// A session in a paddock masks the Gemini and OpenCode keys its owner
// has anywhere: its paddock's, their own (a container made before
// paddocks had sign-ins of their own may have seen those), and other
// paddocks' (what the home kept from where the project was before, such
// as a sealed session's /tmp, may show them). The same in the default
// paddock.
func TestTimelineMasksThePaddocksSignIns(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	own, inA, inB := sandbox.SignIns{User: "alice"}, sandbox.SignIns{User: "alice", Paddock: "pdA"}, sandbox.SignIns{User: "alice", Paddock: "0123456789abcdef"}
	keys := map[string]string{"own-gemini": "AIzaOwnOwnOwnOwnOwnOwn0", "pd-gemini": "AIzaPaddockPaddockPadd0", "pd-opencode": "sk-or-v1-PaddockOpenCodeKey0", "other-gemini": "AIzaOtherPaddockKeyKey0"}
	if err := m.sb.SaveAntigravityKeyFor(own, keys["own-gemini"]); err != nil {
		t.Fatal(err)
	}
	if err := m.sb.SaveAntigravityKeyFor(inA, keys["pd-gemini"]); err != nil {
		t.Fatal(err)
	}
	if err := m.sb.SaveOpenCodeKeyFor(inA, "openrouter", keys["pd-opencode"], nil); err != nil {
		t.Fatal(err)
	}
	if err := m.sb.SaveAntigravityKeyFor(inB, keys["other-gemini"]); err != nil {
		t.Fatal(err)
	}
	for _, sess := range []model.Session{{ID: "sess-beta", ProjectID: "pb", Owner: "alice"}, {ID: "a1", ProjectID: "pa", Owner: "alice"}} {
		rd := m.redactorFor(sess)
		for what, k := range keys {
			if out := rd.text("printed " + k); strings.Contains(out, k) {
				t.Errorf("%s not masked in %s's session: %s", what, sess.ProjectID, out)
			}
		}
	}
}
