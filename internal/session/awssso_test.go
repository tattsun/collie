package session

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/awssso"
	"github.com/tattsun/collie/internal/awssso/ssotest"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// newAWSTestManager has alice's project pa (her SSO account), her Home (the
// same account by default) and a group project pt where bob uses an API
// key; IAM Identity Center is a fake.
func newAWSTestManager(t *testing.T) (*Manager, *ssotest.Fake, string) {
	t.Helper()
	m := newHomeTestManager(t)
	m.sb = sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: m.st.Dir()})
	f := ssotest.New(t)
	m.aws = &awssso.Broker{Client: &awssso.Client{Endpoint: f.Endpoint}, Store: m.sb}
	m.st.PutProject(model.Project{ID: "pa", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container"})
	m.st.PutProject(model.Project{ID: "home-a", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container", Home: true})
	m.st.PutProject(model.Project{ID: "pt", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container"})
	cfg := awssso.Config{StartURL: "https://d-1234567890.awsapps.com/start", Region: ssotest.Region, AccountID: "123456789012", RoleName: "BedrockUser"}
	id, err := m.sb.SaveAccount("alice", sandbox.AccountInput{Name: "Work", Kind: sandbox.KindBedrock, SSO: &cfg, Values: map[string]string{"AWS_REGION": "us-east-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.sb.SaveAccount("bob", sandbox.AccountInput{Name: "Key", Kind: sandbox.KindAPIKey, Values: map[string]string{"ANTHROPIC_API_KEY": "sk"}}); err != nil {
		t.Fatal(err)
	}
	return m, f, id
}

func awsSignIn(t *testing.T, m *Manager, uid, id string) {
	t.Helper()
	in, err := m.aws.Begin(context.Background(), uid, id)
	if err != nil {
		t.Fatal(err)
	}
	in.Device.Interval = time.Millisecond
	if err := in.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestAWSCredentialsOverTheToolsSocket(t *testing.T) {
	m, f, id := newAWSTestManager(t)
	// Not signed in yet.
	out := rpcOn(t, m, &toolConn{scope: toolScope{uid: "alice", project: "pa"}}, awsCredentialsMethod, nil)
	if out["error"] == nil {
		t.Fatalf("answered before the sign-in: %v", out)
	}
	awsSignIn(t, m, "alice", id)
	st, _ := m.sb.LoadSSO("alice", id)

	// The helper's way: a connection to the project's socket.
	dir, err := m.toolSocket(toolScope{uid: "alice", project: "pa"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("unix", filepath.Join(dir, toolSockName))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// Whatever the request names, the socket decides.
	_, _ = c.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"collie/aws-credentials","params":{"uid":"bob","project":"pt","account":"x"}}` + "\n"))
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(line), st.Token.AccessToken) || strings.Contains(string(line), st.Token.RefreshToken) {
		t.Fatalf("the SSO token reached the agent: %s", line)
	}
	var resp struct {
		Result json.RawMessage `json:"result"`
	}
	_ = json.Unmarshal(line, &resp)
	cr, err := awssso.ParseExport(resp.Result)
	if err != nil || !strings.HasPrefix(cr.AccessKeyID, "ASIA") || cr.Expiration.Before(time.Now().Add(30*time.Minute)) {
		t.Fatalf("credentials: %s (%v)", line, err)
	}

	// Home uses alice's default account too.
	if out := rpc(t, m, "alice", awsCredentialsMethod, nil); out["result"] == nil {
		t.Fatalf("home: %v", out)
	}
	// Bob's container in the group project: his account isn't SSO.
	if out := rpcOn(t, m, &toolConn{scope: toolScope{uid: "bob", project: "pt"}}, awsCredentialsMethod, nil); out["error"] == nil {
		t.Fatalf("bob got credentials: %v", out)
	}
	// A project alice can't see.
	if out := rpcOn(t, m, &toolConn{scope: toolScope{uid: "alice", project: "pt-other"}}, awsCredentialsMethod, nil); out["error"] == nil {
		t.Fatalf("unknown project: %v", out)
	}
	// A user who lost access.
	m.UserActive = func(uid string) bool { return uid != "alice" }
	if out := rpcOn(t, m, &toolConn{scope: toolScope{uid: "alice", project: "pa"}}, awsCredentialsMethod, nil); out["error"] == nil {
		t.Fatalf("disabled user: %v", out)
	}
	m.UserActive = nil

	// The sign-in ends: an error that says what to do, and the notice.
	f.Lock()
	f.RefreshEnded = true
	f.Unlock()
	f.Revoke()
	m.aws.Forget("alice", id)
	out = rpcOn(t, m, &toolConn{scope: toolScope{uid: "alice", project: "pa"}}, awsCredentialsMethod, nil)
	msg, _ := out["error"].(map[string]any)["message"].(string)
	if !strings.Contains(msg, "Settings → Agent accounts") || strings.Contains(msg, ssotest.Leak) {
		t.Fatalf("ended: %v", out)
	}
	if got := m.awsSignInNotice("pa", "alice"); got != noticeAWSSignInEnded {
		t.Fatalf("notice: %q", got)
	}
	if got := m.awsSignInNotice("pt", "bob"); got != "" {
		t.Fatalf("bob's notice: %q", got)
	}
}

func TestAWSClaudeSettings(t *testing.T) {
	m, _, id := newAWSTestManager(t)
	pa, _ := m.st.Project("pa")
	pt, _ := m.st.Project("pt")
	args := []string{"mcp-bridge", "/run/collie/collie.sock", "s1"}
	// Not signed in: the session can't start, and says why.
	if _, err := m.awsClaudeSettings(pa, "alice", "/usr/local/lib/collie/collie", args); err == nil || err.Error() != noticeAWSSignedOut {
		t.Fatalf("signed out: %v", err)
	}
	awsSignIn(t, m, "alice", id)
	s, err := m.awsClaudeSettings(pa, "alice", "/usr/local/lib/collie/collie", args)
	if err != nil {
		t.Fatal(err)
	}
	if got := s["awsCredentialExport"]; got != "'/usr/local/lib/collie/collie' aws-credentials '/run/collie/collie.sock'" {
		t.Fatalf("command: %v", got)
	}
	// On the host, paths are quoted for the shell Claude Code runs it in.
	s, _ = m.awsClaudeSettings(pa, "alice", "/opt/it's here/collie", []string{"mcp-bridge", "/data/run/a b/collie.sock", "s1"})
	if got := s["awsCredentialExport"]; got != `'/opt/it'\''s here/collie' aws-credentials '/data/run/a b/collie.sock'` {
		t.Fatalf("quoting: %v", got)
	}
	// Without Collie's tools in the container.
	if _, err := m.awsClaudeSettings(pa, "alice", "", nil); err == nil || err.Error() != noticeAWSNoTools {
		t.Fatalf("no tools: %v", err)
	}
	// Other accounts: nothing to add.
	if s, err := m.awsClaudeSettings(pt, "bob", "/c", args); s != nil || err != nil {
		t.Fatalf("api key account: %v %v", s, err)
	}
	// The settings reach Claude Code next to the user's own, in a file of
	// the profile (not on the command line, where ps shows them).
	if err := m.sb.BuildEffective("alice"); err != nil {
		t.Fatal(err)
	}
	personal := filepath.Join(m.sb.PersonalDir("alice"), "claude", "settings.json")
	_ = os.MkdirAll(filepath.Dir(personal), 0o700)
	if err := os.WriteFile(personal, []byte(`{"env":{"MY_SECRET":"s3cret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = m.sb.BuildEffective("alice")
	cli := m.sb.ClaudeArgsWith("pa", "alice", map[string]any{"awsCredentialExport": "x"})
	i := len(cli) - 2
	if i < 0 || cli[i] != "--settings" || cli[i+1] != sandbox.ProfileDir+"/claude/settings-collie.json" || strings.Contains(strings.Join(cli, " "), "s3cret") {
		t.Fatalf("args: %v", cli)
	}
	b, _ := os.ReadFile(filepath.Join(m.sb.EffectiveDir("alice"), "claude", "settings-collie.json"))
	var merged map[string]any
	if json.Unmarshal(b, &merged) != nil || merged["awsCredentialExport"] != "x" || merged["env"] == nil {
		t.Fatalf("merged settings: %s", b)
	}
	if got := m.sb.ClaudeArgs("pa", "alice"); slices.Contains(got, sandbox.ProfileDir+"/claude/settings-collie.json") {
		t.Fatalf("other accounts keep the plain settings: %v", got)
	}
}

func TestRenewAgentAfterAWSSignIn(t *testing.T) {
	m, f, id := newAWSTestManager(t)
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "pa", Owner: "alice", Agent: "claude"})
	r := newRuntime(m, "s1")
	awsSignIn(t, m, "alice", id)
	if r.renewForAWS() {
		t.Fatal("nothing failed")
	}
	// A turn failed while the sign-in was over …
	f.Lock()
	f.RefreshEnded = true
	f.Unlock()
	f.Revoke()
	if out := rpcOn(t, m, &toolConn{scope: toolScope{uid: "alice", project: "pa"}}, awsCredentialsMethod, nil); out["error"] == nil {
		t.Fatal("expected the sign-in to end")
	}
	r.awsStale = true
	if r.renewForAWS() {
		t.Fatal("still not signed in: a restart wouldn't help")
	}
	// … then alice signed in again: the agent starts afresh, once.
	f.Lock()
	f.RefreshEnded = false
	f.Unlock()
	awsSignIn(t, m, "alice", id)
	m.updateSession("s1", func(s *model.Session) { s.Tasks = []model.Task{{ID: "t1"}} })
	if r.renewForAWS() {
		t.Fatal("background tasks would end with the agent")
	}
	m.updateSession("s1", func(s *model.Session) { s.Tasks = nil })
	if !r.renewForAWS() || r.renewForAWS() {
		t.Fatal("restart once")
	}
}

// The role credentials Collie hands out never pass through env files, and
// they come after the agent started: still, whatever the helper returned
// is masked where the agent prints it, alone or in its JSON.
func TestAWSCredentialsAreMaskedInTheTimeline(t *testing.T) {
	m, _, id := newAWSTestManager(t)
	awsSignIn(t, m, "alice", id)
	m.st.PutSession(model.Session{ID: "s", ProjectID: "pa", Owner: "alice", Agent: "claude"})
	r, err := m.runtime("s")
	if err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.gen++
	sk := newSink(r, r.gen)
	sk.red = m.redactorFor(model.Session{ID: "s", ProjectID: "pa", Owner: "alice"}) // as the agent starts
	r.cur = sk
	r.mu.Unlock()

	out := rpcOn(t, m, &toolConn{scope: toolScope{uid: "alice", project: "pa"}}, awsCredentialsMethod, nil)
	b, _ := json.Marshal(out["result"])
	cr, err := awssso.ParseExport(b)
	if err != nil {
		t.Fatal(err)
	}
	printed := string(b) + "\nsecret only: " + cr.SecretAccessKey + "\ntoken only: " + cr.SessionToken + "\nid: " + cr.AccessKeyID
	sk.Put(&model.Item{ID: "t1", Kind: model.KindTool, Tool: &model.Tool{Name: "Bash", Status: "ok",
		Input: json.RawMessage(`{"command":"collie aws-credentials /run/collie/collie.sock"}`), Output: printed}})
	sk.Put(&model.Item{ID: "x1", Kind: model.KindText, Text: "The key is " + cr.SecretAccessKey + "."})

	items, _, err := m.Items(Actor{ID: "alice"}, "s", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(items)
	for _, secret := range []string{cr.AccessKeyID, cr.SecretAccessKey, cr.SessionToken} {
		if strings.Contains(string(got), secret) {
			t.Errorf("the timeline holds %q: %s", secret, got)
		}
	}
	if !strings.Contains(string(got), "secret only: [redacted]") || !strings.Contains(string(got), "The key is [redacted].") {
		t.Fatalf("not masked as expected: %s", got)
	}
	// Bob's agents (another container) don't get alice's values to mask:
	// he never had them.
	if pairs := m.awsSecretPairs("bob"); len(pairs) != 0 {
		t.Fatalf("bob: %v", pairs)
	}
}

func TestScheduledRunsWaitForAnAWSSignIn(t *testing.T) {
	m, _, id := newAWSTestManager(t)
	clk := &testClock{}
	clk.set(clockAt(t, "2026-12-03 08:00"))
	m.clock = clk.now
	told := make(chan string, 4)
	m.aws.OnEnded = func(uid, acct string) { told <- uid + "/" + acct }
	sc := newSchedule(t, m, alice, "pa", "0 9 * * *")

	// Not signed in: skipped, not failed, and alice hears once.
	for _, day := range []string{"2026-12-03 09:00", "2026-12-04 09:00"} {
		clk.set(clockAt(t, day))
		m.runDue(clk.now())
	}
	got, _ := m.st.Schedule(sc.ID)
	if len(got.Runs) == 0 || got.Runs[0].Status != model.RunSkipped || got.Runs[0].Error != scheduleAWSSkipped || got.Failures != 0 || got.Paused {
		t.Fatalf("runs: %+v", got)
	}
	if who := <-told; who != "alice/"+id {
		t.Fatal(who)
	}
	select {
	case who := <-told:
		t.Fatalf("told twice: %s", who)
	case <-time.After(50 * time.Millisecond):
	}

	// Signed in: the next run starts.
	awsSignIn(t, m, "alice", id)
	clk.set(clockAt(t, "2026-12-05 09:00"))
	m.runDue(clk.now())
	got, _ = m.st.Schedule(sc.ID)
	if got.Runs[0].Status == model.RunSkipped {
		t.Fatalf("still skipped: %+v", got.Runs[0])
	}
	waitRuns(t, m, sc.ID)
}

// farAWS is an AWSElsewhere: the sign-ins of copied accounts are another
// server's.
type farAWS struct {
	status   string
	ok       bool
	cr       awssso.Credentials
	err      error
	asked    []string
	reminded []string
}

func (f *farAWS) Status(uid, id string) (string, bool) { return f.status, f.ok }

func (f *farAWS) Credentials(_ context.Context, uid, id string) (awssso.Credentials, error) {
	f.asked = append(f.asked, uid+"/"+id)
	return f.cr, f.err
}

func (f *farAWS) Remind(uid, id string) { f.reminded = append(f.reminded, uid+"/"+id) }

// A copy of an account whose sign-in lives on another server: its agents
// ask there for the role's credentials, through this server.
func TestAWSSignInElsewhere(t *testing.T) {
	m, _, id := newAWSTestManager(t)
	// The copy has the account, not its sign-in.
	if err := os.Remove(m.sb.AccountSSOPath("alice", id)); err != nil {
		t.Fatal(err)
	}
	pa, _ := m.st.Project("pa")
	args := []string{"/run/collie/collie.sock", "s1"}
	if s, err := m.awsClaudeSettings(pa, "alice", "/collie", args); s != nil || err != nil {
		t.Fatalf("without a way to ask: %v %v", s, err)
	}
	far := &farAWS{status: awssso.StatusEnded, ok: true}
	m.SetAWSElsewhere(far)
	if got := m.awsSignInNotice("pa", "alice"); got != noticeAWSSignInEnded {
		t.Fatalf("notice: %q", got)
	}
	if _, err := m.awsClaudeSettings(pa, "alice", "/collie", args); err == nil || err.Error() != noticeAWSSignInEnded {
		t.Fatalf("ended: %v", err)
	}
	// A scheduled run is skipped, and the owner is reminded there.
	sc := model.Schedule{ID: "sc1", ProjectID: "pa", Owner: "alice", Agent: "claude"}
	if !m.awsSkip(sc) || !slices.Equal(far.reminded, []string{"alice/" + id}) {
		t.Fatalf("skip: %v", far.reminded)
	}

	far.status = awssso.StatusSignedIn
	s, err := m.awsClaudeSettings(pa, "alice", "/collie", args)
	if err != nil || s["awsCredentialExport"] != "'/collie' aws-credentials 's1'" {
		t.Fatalf("signed in: %v %v", s, err)
	}
	far.cr = awssso.Credentials{AccessKeyID: "ASIAFAR", SecretAccessKey: "far-secret", SessionToken: "far-token", Expiration: time.Now().Add(time.Hour)}
	out := rpcOn(t, m, &toolConn{scope: toolScope{uid: "alice", project: "pa"}}, awsCredentialsMethod, nil)
	b, _ := json.Marshal(out["result"])
	if cr, err := awssso.ParseExport(b); err != nil || cr.AccessKeyID != "ASIAFAR" || !slices.Equal(far.asked, []string{"alice/" + id}) {
		t.Fatalf("credentials: %v %v %v", out, err, far.asked)
	}
	// Masked here, where the agent runs.
	if pairs := m.awsSecretPairs("alice"); !slices.Contains(pairs, [2]string{"AWS_SECRET_ACCESS_KEY", "far-secret"}) {
		t.Fatalf("masked: %v", pairs)
	}

	// There it has to sign in again.
	far.err = awssso.ErrSignIn
	if out := rpcOn(t, m, &toolConn{scope: toolScope{uid: "alice", project: "pa"}}, awsCredentialsMethod, nil); out["error"] == nil {
		t.Fatalf("answered without a sign-in: %v", out)
	}
	// An account that doesn't sign in there either.
	far.ok = false
	if s, err := m.awsClaudeSettings(pa, "alice", "/collie", args); s != nil || err != nil || m.awsSignInNotice("pa", "alice") != "" {
		t.Fatalf("not signing in: %v %v", s, err)
	}
	// Bob's API key isn't asked about.
	far.ok, far.asked = true, nil
	if s, err := m.awsClaudeSettings(model.Project{ID: "pt"}, "bob", "/collie", args); s != nil || err != nil {
		t.Fatalf("bob: %v %v", s, err)
	}
}
