package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// usageFixture: alice, an admin, with two Claude subscriptions, Personal
// (her default) and Work, and a Bedrock account; host-run projects "pp"
// (on the default) and "pw" (on Work). The agent is a fake Claude Code
// that answers the start and reports one rate-limit window, as full as
// the account it was given: Personal 20%, Work 70%, any other 99%.
func usageFixture(t *testing.T) (m *Manager, personal, work, bedrock string) {
	t.Helper()
	for _, k := range []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "CLAUDE_CODE_USE_BEDROCK", "ANTHROPIC_BASE_URL"} {
		t.Setenv(k, "")
	}
	m = newHomeTestManager(t)
	m.SetAccess(allAdmins{})
	m.usage = map[string]map[string]model.Usage{}
	m.sb = sandbox.New(sandbox.Config{DataDir: m.st.Dir()})
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte(`#!/bin/sh
read -r line
printf '%s\n' '{"type":"control_response","response":{"subtype":"success","request_id":"collie-1","response":{}}}'
case "$CLAUDE_CODE_OAUTH_TOKEN" in
*personal*) u=0.2 ;;
*work*) u=0.7 ;;
*) u=0.99 ;;
esac
printf '{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":%s,"resetsAt":4102444800}}}}\n' "$u"
while read -r line; do :; done
`), 0o755); err != nil {
		t.Fatal(err)
	}
	m.cfg.ClaudeBin = bin
	save := func(in sandbox.AccountInput) string {
		t.Helper()
		id, err := m.sb.SaveAccount("alice", in)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	personal = save(sandbox.AccountInput{Name: "Personal", Kind: sandbox.KindSubscription, Values: map[string]string{sandbox.EnvOAuthToken: "sk-ant-oat01-personal"}})
	work = save(sandbox.AccountInput{Name: "Work", Kind: sandbox.KindSubscription, Values: map[string]string{sandbox.EnvOAuthToken: "sk-ant-oat01-work"}})
	bedrock = save(sandbox.AccountInput{Name: "Bedrock", Kind: sandbox.KindBedrock,
		Values: map[string]string{"AWS_REGION": "us-east-1", "AWS_ACCESS_KEY_ID": "AKIA", "AWS_SECRET_ACCESS_KEY": "s"}})
	for _, id := range []string{"pp", "pw"} {
		m.st.PutProject(model.Project{ID: id, Name: id, Path: t.TempDir(), OwnerUser: "alice", Runtime: "host"})
	}
	if err := m.SetClaudeProjectAccount("alice", "pw", work); err != nil {
		t.Fatal(err)
	}
	return m, personal, work, bedrock
}

// startClaude starts a Claude session of alice's in a project and waits
// for its agent to report its usage.
func startClaude(t *testing.T, m *Manager, sid, project string) {
	t.Helper()
	m.st.PutSession(model.Session{ID: sid, ProjectID: project, Owner: "alice", Agent: "claude", Mode: "default", Cwd: t.TempDir()})
	r, err := m.runtime(sid)
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.startDriver(false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	s, _ := m.st.Session(sid)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if len(m.UsageFor("alice")[s.UsageKey].Windows) > 0 {
			return
		}
	}
	t.Fatalf("%s: no usage under %q: %+v", sid, s.UsageKey, m.UsageFor("alice"))
}

func pctOf(u PlanUsage) float64 {
	if len(u.Windows) != 1 {
		return -1
	}
	return u.Windows[0].Pct
}

// With two Claude subscriptions, each project on its own, the sessions'
// reports go to the account each agent ran with: two plans, each with its
// own figures (and so its own forecast), named so they can be told apart.
func TestPlanUsageIsKeptByClaudeAccount(t *testing.T) {
	m, personal, work, _ := usageFixture(t)
	page := NewClient("alice", "", func() {})
	bob := NewClient("bob", "", func() {})
	m.hub.Add(page)
	m.hub.Add(bob)

	startClaude(t, m, "s1", "pp")
	startClaude(t, m, "s2", "pw")
	u := m.UsageFor("alice")
	kp, kw := UsageKey("claude", personal), UsageKey("claude", work)
	if len(u) != 2 || pctOf(u[kp]) != 20 || pctOf(u[kw]) != 70 {
		t.Fatalf("usage = %+v", u)
	}
	if u[kp].Name != "Personal" || u[kw].Name != "Work" || u[kw].Agent != "claude" || u[kw].Account != work {
		t.Errorf("how the accounts are named: %+v, %+v", u[kp], u[kw])
	}
	for sid, want := range map[string]string{"s1": kp, "s2": kw} {
		s, _ := m.st.Session(sid)
		if s.UsageKey != want {
			t.Errorf("%s: usage key %q, want %q", sid, s.UsageKey, want)
		}
		if got := s.ForUser("bob").UsageKey; got != "" {
			t.Errorf("%s: bob sees alice's account %q", sid, got)
		}
		if got := s.ForUser("alice").UsageKey; got != want {
			t.Errorf("%s: alice gets %q", sid, got)
		}
	}
	var heard []map[string]any
	for len(page.Send) > 0 {
		var msg map[string]any
		if json.Unmarshal(<-page.Send, &msg) == nil && msg["t"] == "usage" {
			heard = append(heard, msg)
		}
	}
	if len(heard) != 2 || heard[1]["key"] != kw || heard[1]["agent"] != "claude" {
		t.Fatalf("alice's page heard %v", heard)
	}
	if v, _ := heard[1]["usage"].(map[string]any); v["name"] != "Work" || v["account"] != work {
		t.Errorf("the message's usage: %v", heard[1]["usage"])
	}
	for len(bob.Send) > 0 {
		if b := <-bob.Send; strings.Contains(string(b), `"t":"usage"`) {
			t.Errorf("bob heard alice's usage: %s", b)
		}
	}

	// It survives a restart, by account.
	m.forgetUsage("alice")
	if u := m.UsageFor("alice"); pctOf(u[kp]) != 20 || pctOf(u[kw]) != 70 {
		t.Errorf("read back: %+v", u)
	}

	// Another account for the project reaches the agents that start then.
	if err := m.SetClaudeProjectAccount("alice", "pw", personal); err != nil {
		t.Fatal(err)
	}
	startClaude(t, m, "s3", "pw")
	if s, _ := m.st.Session("s3"); s.UsageKey != kp {
		t.Errorf("s3 after the change: %q", s.UsageKey)
	}
	if u := m.UsageFor("alice"); pctOf(u[kw]) != 70 || pctOf(u[kp]) != 20 {
		t.Errorf("after s3: %+v", u)
	}

	// The usage of an account the user deleted goes from the pages. With
	// one subscription left, nothing needs its name: Bedrock has no plan.
	if err := m.sb.DeleteAccount("alice", work); err != nil {
		t.Fatal(err)
	}
	if u := m.UsageFor("alice"); len(u) != 1 || u[kp].Name != "" || pctOf(u[kp]) != 20 {
		t.Errorf("without Work: %+v", u)
	}
	// Her open pages get it all again (the server does so after any
	// change of her Claude accounts), bob's nothing.
	for len(page.Send) > 0 {
		<-page.Send
	}
	m.PushUsage("alice")
	var all struct {
		Usage map[string]PlanUsage `json:"usage"`
	}
	told := 0
	for len(page.Send) > 0 { // (among what her sessions are still saying)
		if b := <-page.Send; strings.Contains(string(b), `"t":"usages"`) {
			told++
			if err := json.Unmarshal(b, &all); err != nil {
				t.Fatal(err)
			}
		}
	}
	if told != 1 || len(all.Usage) != 1 || pctOf(all.Usage[kp]) != 20 {
		t.Errorf("alice's page got it %d times: %+v", told, all)
	}
	if len(bob.Send) > 0 {
		t.Errorf("bob's page got %s", <-bob.Send)
	}
	// A custom account may hold a subscription's token: then there are
	// two plans to tell apart again.
	if _, err := m.sb.SaveAccount("alice", sandbox.AccountInput{Name: "Gateway", Kind: sandbox.KindCustom, Raw: "ANTHROPIC_BASE_URL=https://gw.example\n"}); err != nil {
		t.Fatal(err)
	}
	if u := m.UsageFor("alice"); u[kp].Name != "Personal" {
		t.Errorf("with a custom account: %+v", u)
	}
}

// A Claude agent without one of the user's accounts (on the host, signed
// in as the server's user; or without isolation, where there are none)
// reports under "claude", as before.
func TestPlanUsageWithoutAClaudeAccount(t *testing.T) {
	m, personal, work, bedrock := usageFixture(t)
	for _, id := range []string{personal, work, bedrock} {
		if err := m.sb.DeleteAccount("alice", id); err != nil {
			t.Fatal(err)
		}
	}
	startClaude(t, m, "s1", "pp")
	u := m.UsageFor("alice")
	if s, _ := m.st.Session("s1"); s.UsageKey != "claude" || len(u) != 1 || pctOf(u["claude"]) != 99 || u["claude"].Name != "" {
		t.Errorf("usage key %q, usage %+v", s.UsageKey, u)
	}
	m.sb = nil
	if k := m.usageKeyFor(model.Project{ID: "pp"}, "alice", "claude"); k != "claude" {
		t.Errorf("without isolation: %q", k)
	}
	if k := m.usageKeyFor(model.Project{ID: "pp"}, "alice", "codex"); k != "codex" {
		t.Errorf("codex: %q", k)
	}
}

// What was kept by agent before goes for Claude (it may mix accounts, and
// is learned again from the next reports); Codex's stays. The old file
// goes once the new one is written.
func TestOldMixedClaudeUsageIsDropped(t *testing.T) {
	m, personal, _, _ := usageFixture(t)
	old := filepath.Join(m.sb.UserDir("alice"), "usage.json")
	b, _ := json.Marshal(map[string]model.Usage{
		"claude": {UpdatedAt: 1, Windows: []model.UsageWindow{{ID: "five_hour", Pct: 55}}},
		"codex":  {UpdatedAt: 1, Windows: []model.UsageWindow{{ID: "primary", Pct: 40}}},
	})
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if u := m.UsageFor("alice"); len(u) != 1 || pctOf(u["codex"]) != 40 {
		t.Fatalf("from the old file: %+v", u)
	}
	startClaude(t, m, "s1", "pp")
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the old file is still there: %v", err)
	}
	m.forgetUsage("alice")
	if u := m.UsageFor("alice"); len(u) != 2 || pctOf(u["codex"]) != 40 || pctOf(u[UsageKey("claude", personal)]) != 20 {
		t.Errorf("read back: %+v", u)
	}
}

// Another server's report goes to the account it names; that server's own
// "claude" (or a whole user's from before accounts) is none of the
// user's accounts here, and a key that names nothing is ignored.
func TestUsageElsewhereByAccount(t *testing.T) {
	m, personal, work, _ := usageFixture(t)
	startClaude(t, m, "s1", "pp")
	kp, kw := UsageKey("claude", personal), UsageKey("claude", work)
	m.UsageElsewhere("alice", kw, model.Usage{UpdatedAt: model.NowMs() + 1000, Windows: []model.UsageWindow{{ID: "five_hour", Pct: 35}}})
	for _, k := range []string{"claude", "claude:../x", "Claude", ""} {
		m.UsageElsewhere("alice", k, model.Usage{UpdatedAt: model.NowMs() + 2000, Windows: []model.UsageWindow{{ID: "five_hour", Pct: 90}}})
	}
	u := m.UsageFor("alice")
	if len(u) != 2 || pctOf(u[kp]) != 20 || pctOf(u[kw]) != 35 {
		t.Errorf("usage = %+v", u)
	}
	m.umu.Lock()
	n := len(m.usageLocked("alice"))
	m.umu.Unlock()
	if n != 2 {
		t.Errorf("kept %d entries, want 2", n)
	}
}
