package session

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// keepsSecret gives uid envSecret, in their env file.
func keepsSecret(t *testing.T, m *Manager, uid string) {
	t.Helper()
	if m.sb == nil {
		m.sb = sandbox.New(sandbox.Config{DataDir: t.TempDir()})
	}
	path := m.sb.UserEnvPath(uid)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("DEPLOY_TOKEN="+envSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// noSecretsOnDisk looks through everything Collie keeps.
func noSecretsOnDisk(t *testing.T, m *Manager) {
	t.Helper()
	if err := m.st.Flush(); err != nil {
		t.Fatal(err)
	}
	files := 0
	err := filepath.WalkDir(m.st.Dir(), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err == nil {
			files++
			noSecrets(t, "the disk ("+filepath.Base(path)+")", string(b))
		}
		return err
	})
	if err != nil || files == 0 {
		t.Fatalf("read %d files, %v", files, err)
	}
}

// before is n characters of plain text, for a token to come after: where a
// list cuts it, half a token wouldn't look like one anymore.
func before(n int) string { return strings.Repeat("Hello ", n/6+1)[:n-1] + " " }

// What lists show of what an agent wrote (its last words, the work it has
// running in the background) reaches nobody with a secret in it, whichever
// agent it is: nor the lists, the pages and the Home agents of everyone who
// sees the session, nor the disk.
func TestListsAreMasked(t *testing.T) {
	said := before(126) + tokenA + " and " + envSecret + "\nThe rest: " + tokenB
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	task := func(subtype, more string) string {
		return `{"type":"system","subtype":"` + subtype + `","task_id":"b1",` + more + `}` + "\n"
	}
	acp := `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":` + q(said) + `}}}}` + "\n" +
		`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"ls","kind":"other","status":"completed"}}}` + "\n"
	for _, c := range []struct {
		agent string
		make  func(agent.Config, agent.Sink) agent.Driver
		says  string
		tasks bool
	}{
		{"claude", func(cfg agent.Config, s agent.Sink) agent.Driver { return agent.NewClaude(cfg, s) },
			task("task_started", `"task_type":"local_bash","description":`+q("serve --key "+envSecret)+`,"is_backgrounded":true`) +
				task("task_progress", `"summary":`+q(before(190)+tokenA)) +
				`{"type":"assistant","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":` + q(said) + `}]}}` + "\n", true},
		{"codex", func(cfg agent.Config, s agent.Sink) agent.Driver { return agent.NewCodex(cfg, s) },
			`{"method":"item/completed","params":{"threadId":"thread","turnId":"turn","item":{"type":"agentMessage","id":"i1","text":` + q(said) + `}}}` + "\n", false},
		{"opencode", func(cfg agent.Config, s agent.Sink) agent.Driver { return agent.NewACP("opencode", cfg, s) }, acp, false},
		{"antigravity", func(cfg agent.Config, s agent.Sink) agent.Driver { return agent.NewACP("antigravity", cfg, s) }, acp, false},
	} {
		t.Run(c.agent, func(t *testing.T) {
			m := homeFixture(t)
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "asks"), []byte(c.says), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv(fakeAsksEnv, dir)
			pages := map[string]*page{"alice's page": openPage(t, m, "alice", "t-alice"), "bob's page": openPage(t, m, "bob", "t-alice")}
			_, sk := driverSink(t, m, "t-alice")
			sk.red = newRedactor([][2]string{{"DEPLOY_TOKEN", envSecret}})
			exe, _ := os.Executable()
			d := c.make(agent.Config{Bin: exe, Cwd: t.TempDir(), Ref: "ref"}, sk)
			if err := d.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(d.Close)
			if err := d.Send(agent.Input{Text: "go"}); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, "its words", func() bool { s, _ := m.st.Session("t-alice"); return s.Preview != "" })

			s, _ := m.st.Session("t-alice")
			if s.Preview != before(126)+redacted+" and…" { // 140 characters
				t.Errorf("preview: %q", s.Preview)
			}
			if c.tasks {
				if len(s.Tasks) != 1 || s.Tasks[0].Title != "serve --key [redacted]" || s.Tasks[0].Summary != before(190)+redacted {
					t.Errorf("tasks: %+v", s.Tasks)
				}
			}
			for who, p := range pages {
				noSecrets(t, who, p.all())
			}
			for uid, home := range map[string]string{"alice": "h1", "bob": "hb1"} {
				b, _ := json.Marshal(m.VisibleSessions(uid))
				noSecrets(t, uid+"'s list", string(b))
				if !strings.Contains(string(b), redacted) {
					t.Errorf("nothing was masked in %s's list: the test shows nothing", uid)
				}
				for _, tool := range []string{"list_sessions", "read_session"} {
					out, isErr := callOn(t, m, homeConn(uid, home), tool, map[string]any{"session": "t-alice"})
					if isErr || !strings.Contains(out, redacted) {
						t.Errorf("%s of %s's Home: %s", tool, uid, out)
					}
					noSecrets(t, tool+" of "+uid+"'s Home", out)
				}
			}
			noSecretsOnDisk(t, m)
		})
	}
}

// Collie's notifications to a Home agent, and what the session says of the
// background work Collie stopped, name that work without its secrets; and
// the driver's own list of it stays as it was.
func TestBackgroundWorkIsMasked(t *testing.T) {
	fastNotes(t, 20*time.Millisecond, 0, 30)
	fastBackground(t, 20*time.Millisecond, 50*time.Millisecond)
	m := homeFixture(t)
	keepsSecret(t, m, "alice")
	home := attach(t, m, "h1")
	if _, err := watchAs(m, "h1", "a1"); err != nil {
		t.Fatal(err)
	}
	r, sk := driverSink(t, m, "a1")
	sk.red = m.redactorFor(model.Session{ProjectID: "pa", Owner: "alice"})
	list := []model.Task{{ID: "b1", Kind: "local_bash", Title: "serve --key " + envSecret, Summary: "with " + tokenA, Started: model.NowMs()}}
	sk.Status(model.StatusRunning)
	sk.Meta(func(s *model.Session) { s.Tasks = list })
	sk.Put(&model.Item{ID: "x", Kind: model.KindText, Text: "It runs with " + envSecret, Done: true})
	sk.Status(model.StatusIdle)
	in := received(t, home, 5*time.Second)
	noSecrets(t, "the notification", in.Text)
	if !strings.Contains(in.Text, "serve --key [redacted]") {
		t.Errorf("the notification: %s", in.Text)
	}
	if list[0].Title != "serve --key "+envSecret || list[0].Summary != "with "+tokenA {
		t.Errorf("the driver's own list was changed: %+v", list)
	}

	// Collie stops it, along with its container.
	r.mu.Lock()
	r.closing, r.stopWhy = true, whyIdle
	r.mu.Unlock()
	sk.Exited(nil)
	if it := lastItem(t, m, "a1"); it.Kind != model.KindNotice || !strings.Contains(it.Text, "serve --key [redacted]") {
		t.Errorf("the notice: %s %q", it.Kind, it.Text)
	}
	noSecretsOnDisk(t, m)

	// Or Collie itself stopped, before it masked these.
	m.st.UpdateSession("a2", func(s *model.Session) { s.Tasks = list })
	m.interruptedByRestart()
	items, _, _ := m.st.LoadItems("a2")
	if len(items) != 1 || !strings.Contains(items[0].Text, "serve --key [redacted]") {
		t.Errorf("after a restart: %+v", items)
	}
	noSecretsOnDisk(t, m)
}

// What an agent printed before it stopped, or before it failed to start,
// is in the error the session shows.
func TestAgentErrorsAreMasked(t *testing.T) {
	fastNotes(t, 20*time.Millisecond, 0, 30)
	m := homeFixture(t)
	home := attach(t, m, "h1")
	if _, err := watchAs(m, "h1", "t-alice"); err != nil {
		t.Fatal(err)
	}
	bob := openPage(t, m, "bob", "t-alice")
	printed := "refused: key " + envSecret + ", token " + tokenA
	r, sk := driverSink(t, m, "t-alice")
	sk.red = newRedactor([][2]string{{"DEPLOY_TOKEN", envSecret}})
	for _, c := range []struct {
		what string
		stop func()
	}{
		{"stopped", func() { sk.Status(model.StatusRunning); sk.Exited(&agent.ExitError{Code: 1, Stderr: printed}) }},
		{"never started", func() {
			keepsSecret(t, m, "alice")
			m.setStatus("t-alice", model.StatusRunning)
			r.fail(errors.New(printed))
		}},
	} {
		c.stop()
		it := lastItem(t, m, "t-alice")
		if it.Kind != model.KindError || !strings.Contains(it.Text, "refused: key [redacted], token [redacted]") {
			t.Errorf("%s: %s %q", c.what, it.Kind, it.Text)
		}
		in := received(t, home, 5*time.Second)
		noSecrets(t, c.what+": the notification", in.Text)
		if !strings.Contains(in.Text, "refused: key [redacted]") {
			t.Errorf("%s: the notification: %s", c.what, in.Text)
		}
	}
	noSecrets(t, "bob's page", bob.all())
	noSecretsOnDisk(t, m)
}

// The title and captions of what an agent shows are its words as well.
func TestShownMediaIsMasked(t *testing.T) {
	m := newHomeTestManager(t)
	keepsSecret(t, m, "root")
	work := t.TempDir()
	m.st.PutProject(model.Project{ID: "p1", Name: "web", Path: work, OwnerUser: "root"})
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "p1", Owner: "root", Cwd: work})
	if err := os.WriteFile(filepath.Join(work, "a.png"), tinyPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	tc := &toolConn{scope: toolScope{uid: "root", project: "p1"}, session: "s1"}
	if out, isErr := callOn(t, m, tc, "show_media", map[string]any{"title": before(490) + tokenA, "files": []any{
		map[string]any{"path": "a.png", "caption": "signed in with " + envSecret},
		map[string]any{"path": "a.png", "caption": before(290) + tokenA}}}); isErr {
		t.Fatal(out)
	}
	it := lastItem(t, m, "s1")
	if it.Text != before(490)+redacted || it.Media[0].Caption != "signed in with [redacted]" || it.Media[1].Caption != before(290)+redacted {
		t.Errorf("shown: %q, %+v", it.Text, it.Media)
	}
	noSecretsOnDisk(t, m)
}

// What Home writes where others read it: why it answered a question, why
// issues are done, issues and epics; and what a session's agent writes on
// issues.
func TestWhatHomeAndAgentsWriteElsewhereIsMasked(t *testing.T) {
	m := homeFixture(t)
	keepsSecret(t, m, "alice")
	rule := alicesRule(t, m)
	home := homeConn("alice", "h1")
	must := func(tc *toolConn, tool string, args map[string]any) string {
		t.Helper()
		out, isErr := callOn(t, m, tc, tool, args)
		if isErr {
			t.Fatalf("%s: %s", tool, out)
		}
		noSecrets(t, "the answer of "+tool, out)
		return out
	}

	d := asking(t, m, "a1", protocolQuestion("q1"))
	args := answerArgs("a1", rule.ID)
	args["reason"] = before(490) + tokenA + " " + envSecret
	must(home, "answer_question", args)
	<-d.replies
	if h := lastItem(t, m, "a1").HomeAnswer; h == nil || h.Reason != before(490)+redacted[:10]+"…" {
		t.Errorf("Home's reason: %+v", h)
	}

	words := "send " + envSecret + " with " + tokenA
	masked := "send [redacted] with [redacted]"
	must(home, "create_issue", map[string]any{"project": "alpha", "title": "One: " + words, "description": words, "checklist": []string{words}})
	x, err := m.visibleIssue(Actor{ID: "alice"}, m.st.Issues()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if x.Title != "One: "+masked || x.Description != masked || len(x.Checklist) != 1 || x.Checklist[0].Text != masked {
		t.Errorf("Home's issue: %+v", x)
	}
	must(home, "update_issue", map[string]any{"issue": x.Key, "comment": words})
	must(home, "propose_done", map[string]any{"issues": []string{x.Key}, "reason": words})
	if it := lastItem(t, m, "h1"); it.DoneAsk == nil || it.DoneAsk.Reason != masked {
		t.Errorf("the request to mark it Done: %+v", it.DoneAsk)
	}
	must(home, "create_epic", map[string]any{"name": "Two: " + words, "description": words, "contract": words, "note": words, "projects": []string{"alpha"}})
	must(home, "update_issue", map[string]any{"issue": x.Key, "epic": m.st.Epics()[0].ID})

	m.st.UpdateSession("a2", func(s *model.Session) { s.Issue = x.ID })
	tc := &toolConn{scope: toolScope{uid: "alice", project: "pa"}, session: "a2"}
	must(tc, "issue_update", map[string]any{"comment": "Found: " + words})
	must(tc, "epic_note", map[string]any{"text": "Note: " + words})
	must(tc, "issue_create", map[string]any{"title": "Three: " + words, "description": words})
	for tool, want := range map[string]string{"issue_get": "Found: " + masked, "issue_list": "Three: " + masked} {
		if out := must(tc, tool, map[string]any{}); !strings.Contains(out, want) {
			t.Errorf("%s: no %q in %s", tool, want, out)
		}
	}
	noSecretsOnDisk(t, m)
}

// Names in a tool's input are masked like its values, where the JSON has to
// be masked string by string: a value of the user's holds characters JSON
// escapes, or masking the document as text would break it.
func TestNamesInToolInputsAreMasked(t *testing.T) {
	for what, c := range map[string]struct {
		vars  [][2]string
		input string
	}{
		"a value with a quote":  {[][2]string{{"DEPLOY_TOKEN", envSecret}, {"DB_PASSWORD", `quoted"password"1`}}, `{"tokens":{"` + tokenA + `":{"` + envSecret + `":"quoted\"password\"1"}},"n":[1]}`},
		"a number for a secret": {[][2]string{{"DEPLOY_TOKEN", envSecret}}, `{"session_token":12345678901234567890,"tokens":{"` + tokenA + `":"` + envSecret + `"}}`},
	} {
		m := homeFixture(t)
		_, sk := driverSink(t, m, "t-alice")
		sk.red = newRedactor(c.vars)
		sk.Put(&model.Item{ID: "x", Kind: model.KindTool, Done: true, Tool: &model.Tool{Name: "mcp__vault__rename", Status: "ok", Input: json.RawMessage(c.input)}})
		in := lastItem(t, m, "t-alice").Tool.Input
		noSecrets(t, what, string(in))
		if !json.Valid(in) || strings.Contains(string(in), "quoted") || !strings.Contains(string(in), `"tokens":{"[redacted]":`) {
			t.Errorf("%s: %s", what, in)
		}
	}
}
