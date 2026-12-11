package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// A Claude model named by its Amazon Bedrock ID runs, in a project whose
// Claude account isn't Bedrock, under the name Anthropic's API knows it
// by; Claude Code would fail with "There's an issue with the selected
// model" otherwise. Collie keeps one list of models per user, so a
// schedule, a default or Home can pick one from a Bedrock account's list
// for a project with a subscription.
func TestBedrockModelIDsFollowTheAccount(t *testing.T) {
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "")
	t.Setenv("ANTHROPIC_BASE_URL", "")
	m := newHomeTestManager(t)
	m.SetAccess(allAdmins{})
	m.sb = sandbox.New(sandbox.Config{DataDir: m.st.Dir()})
	log := filepath.Join(t.TempDir(), "args")
	m.cfg.ClaudeBin = fakeAgent(t, "claude", log)
	if _, err := m.sb.SaveSubscriptionToken("alice", "", "", "sk-ant-oat01-alice", false); err != nil {
		t.Fatal(err)
	}
	bedrock, err := m.sb.SaveAccount("alice", sandbox.AccountInput{Name: "Bedrock", Kind: sandbox.KindBedrock,
		Values: map[string]string{"AWS_REGION": "ap-northeast-1", "AWS_ACCESS_KEY_ID": "AKIA", "AWS_SECRET_ACCESS_KEY": "s"}})
	if err != nil {
		t.Fatal(err)
	}
	gateway, err := m.sb.SaveAccount("alice", sandbox.AccountInput{Name: "Gateway", Kind: sandbox.KindAPIKey,
		Values: map[string]string{"ANTHROPIC_API_KEY": "k", "ANTHROPIC_BASE_URL": "https://gateway.example"}})
	if err != nil {
		t.Fatal(err)
	}
	// ps: the default account (the subscription); pb: Bedrock; pg: an
	// endpoint of its own, which may name models the Bedrock way.
	for id, account := range map[string]string{"ps": "", "pb": bedrock, "pg": gateway} {
		m.st.PutProject(model.Project{ID: id, Name: id, Path: t.TempDir(), OwnerUser: "alice", Runtime: "host"})
		if account != "" {
			if err := m.SetClaudeProjectAccount("alice", id, account); err != nil {
				t.Fatal(err)
			}
		}
	}
	const bedrockID = "global.anthropic.claude-sonnet-5-5"
	started := func(sid, project, mdl string) (string, model.Session) {
		t.Helper()
		_ = os.Remove(log)
		m.st.PutSession(model.Session{ID: sid, ProjectID: project, Owner: "alice", Agent: "claude", Model: mdl, Cwd: t.TempDir()})
		r, err := m.runtime(sid)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.startDriver(false); err == nil {
			t.Fatal("the fake agent started")
		}
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatalf("%s: the agent did not run: %v", sid, err)
		}
		s, _ := m.st.Session(sid)
		return string(b), s
	}
	for _, c := range []struct{ sid, project, model, want string }{
		{"s1", "ps", bedrockID, "claude-sonnet-5-5"},
		{"s2", "ps", "global.anthropic.claude-opus-4-1-20250805-v1:0", "claude-opus-4-1-20250805"},
		{"s3", "ps", "sonnet", "sonnet"},
		{"s4", "pb", bedrockID, bedrockID},
		{"s5", "pg", bedrockID, bedrockID},
	} {
		args, s := started(c.sid, c.project, c.model)
		if !strings.Contains(args, "--model\n"+c.want+"\n") || s.Model != c.want {
			t.Errorf("%s in %s: session model %q, started with:\n%s", c.model, c.project, s.Model, args)
		}
	}
	// Without a model, none is given.
	if args, s := started("s6", "ps", ""); strings.Contains(args, "--model") || s.Model != "" {
		t.Errorf("no model: %q, started with:\n%s", s.Model, args)
	}

	// A model chosen in the session goes the same way.
	m.st.PutSession(model.Session{ID: "s7", ProjectID: "ps", Owner: "alice", Agent: "claude", Model: "opus", Cwd: t.TempDir()})
	if s, err := m.Patch(Actor{ID: "alice"}, "s7", PatchSessionReq{Model: ptr(bedrockID)}); err != nil || s.Model != "claude-sonnet-5-5" {
		t.Errorf("chose %s in a subscription project: %q %v", bedrockID, s.Model, err)
	}
	m.st.PutSession(model.Session{ID: "s8", ProjectID: "pb", Owner: "alice", Agent: "claude", Model: "opus", Cwd: t.TempDir()})
	if s, err := m.Patch(Actor{ID: "alice"}, "s8", PatchSessionReq{Model: ptr(bedrockID)}); err != nil || s.Model != bedrockID {
		t.Errorf("chose %s in a Bedrock project: %q %v", bedrockID, s.Model, err)
	}

	// A scheduled run: the schedule keeps what was chosen.
	clk := &testClock{}
	clk.set(clockAt(t, "2026-12-05 08:00"))
	m.clock = clk.now
	sc, err := m.CreateSchedule(Actor{ID: "alice", Admin: true}, ScheduleReq{ProjectID: ptr("ps"), Prompt: ptr("news"),
		Cron: ptr("0 9 * * *"), TZ: ptr("Asia/Tokyo"), Model: ptr(bedrockID)})
	if err != nil {
		t.Fatal(err)
	}
	clk.add(2 * time.Hour)
	m.runDue(clk.now())
	got := waitRuns(t, m, sc.ID)
	deadline := time.Now().Add(5 * time.Second)
	for {
		s, _ := m.st.Session(got.Runs[0].SessionID)
		if s.Model == "claude-sonnet-5-5" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the scheduled run's session has model %q", s.Model)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if sc, _ := m.st.Schedule(sc.ID); sc.Model != bedrockID {
		t.Errorf("the schedule's model became %q", sc.Model)
	}

	// The server's own environment counts for agents that run on it, not
	// for those in a container.
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "1")
	if got := m.claudeModel(model.Project{ID: "ps", Runtime: "host"}, "alice", bedrockID); got != bedrockID {
		t.Errorf("host-run on a Bedrock server: %q", got)
	}
	if got := m.claudeModel(model.Project{ID: "ps", Runtime: "container"}, "alice", bedrockID); got != "claude-sonnet-5-5" {
		t.Errorf("in a container: %q", got)
	}
}
