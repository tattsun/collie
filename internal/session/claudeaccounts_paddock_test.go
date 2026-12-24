package session

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// twoAccounts gives the user a subscription, "<uid> personal" (their
// default), and another, "<uid> acme"; their tokens end in those names.
func twoAccounts(t *testing.T, m *Manager, uid string) (personal, acme string) {
	t.Helper()
	save := func(name string) string {
		t.Helper()
		id, err := m.sb.SaveAccount(uid, sandbox.AccountInput{Name: uid + " " + name, Kind: sandbox.KindSubscription,
			Values: map[string]string{sandbox.EnvOAuthToken: "sk-ant-oat01-" + uid + "-" + name}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	return save("personal"), save("acme")
}

// runsAs checks that the user's Claude agents in the project get the token
// of account name ("" for none), and that the plan usage they report goes
// to that same account.
func runsAs(t *testing.T, m *Manager, uid, pid, name string) {
	t.Helper()
	argv, _ := m.sb.Exec(pid, uid, "/x", "id", false, nil, []string{"claude"})
	token := ""
	for i, a := range argv[:len(argv)-1] {
		if a != "--env-file" {
			continue
		}
		b, _ := os.ReadFile(argv[i+1])
		if v, ok := sandbox.ParseEnv(string(b))[sandbox.EnvOAuthToken]; ok {
			token = v
		}
	}
	want, key := "", "claude"
	if name != "" {
		want = "sk-ant-oat01-" + uid + "-" + name
		v, err := m.sb.Accounts(uid)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range v.Accounts {
			if a.Name == uid+" "+name {
				key = UsageKey("claude", a.ID)
			}
		}
	}
	if token != want {
		t.Errorf("%s's agents in %s get %q, want %q", uid, pid, token, want)
	}
	if got := m.usageKeyFor(mustProject(t, m, pid), uid, "claude"); got != key {
		t.Errorf("%s's usage in %s goes to %q, want %q", uid, pid, got, key)
	}
}

// startsClaude tries to start a Claude agent of alice's in the project, and
// returns why it didn't. (Only where it is refused: the podman of these
// tests runs none, and one that is started waits for it for minutes.)
func startsClaude(t *testing.T, m *Manager, sid, pid string) error {
	t.Helper()
	m.st.PutSession(model.Session{ID: sid, ProjectID: pid, Owner: "alice", Agent: "claude", Mode: "default", Cwd: t.TempDir()})
	r, err := m.runtime(sid)
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.startDriver(false)
	if err == nil {
		d.Close()
	}
	return err
}

// The account a member chose for a paddock is what their agents run on, and
// whose usage counts, in their Home there and in its projects: theirs
// alone.
func TestClaudeAccountForAPaddock(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	withAudit(t, m)
	m.st.PutProject(model.Project{ID: "ptT", Name: "client app", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container", Paddock: "pdT"})
	alice, bob := Actor{ID: "alice", Name: "alice"}, Actor{ID: "bob", Name: "bob"}
	_, aliceAcme := twoAccounts(t, m, "alice")
	_, bobAcme := twoAccounts(t, m, "bob")
	for _, pid := range []string{"pa", "ha", "pb", "hA", "ptT"} {
		runsAs(t, m, "alice", pid, "personal")
	}

	if err := m.SetClaudePaddockAccount(alice, "pdA", aliceAcme); err != nil {
		t.Fatal(err)
	}
	for pid, name := range map[string]string{"pa": "personal", "ha": "personal", "pb": "acme", "hA": "acme", "ptT": "personal"} {
		runsAs(t, m, "alice", pid, name)
	}
	// In a group's paddock, each member's is their own.
	if err := m.SetClaudePaddockAccount(bob, "pdT", bobAcme); err != nil {
		t.Fatal(err)
	}
	runsAs(t, m, "bob", "ptT", "acme")
	runsAs(t, m, "alice", "ptT", "personal")

	// Not another's account, nor for a paddock one doesn't see.
	if err := m.SetClaudePaddockAccount(alice, "pdT", bobAcme); err == nil {
		t.Error("alice chose bob's account")
	}
	if err := m.SetClaudePaddockAccount(bob, "pdA", bobAcme); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob chose one for alice's paddock: %v", err)
	}
	if err := m.SetClaudePaddockAccount(alice, "", aliceAcme); !errors.Is(err, ErrNotFound) {
		t.Errorf("one for the default paddock: %v", err)
	}
	// A Home goes by its paddock's, or the default.
	for _, h := range []string{"hA", "ha"} {
		if err := m.SetClaudeProjectAccount("alice", h, aliceAcme); !errors.Is(err, errHomeClaude) {
			t.Errorf("one for the Home %s: %v", h, err)
		}
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.PaddockClaudeAccount}})
	if len(got) != 2 || got[1].User != "alice" || got[1].Scope != audit.ScopePersonal || got[1].TargetName != "Acme" || got[1].Detail["accountName"] != "alice acme" {
		t.Errorf("audit: %+v", got)
	}
}

// Claude Code doesn't start where the account chosen was deleted, rather
// than going on with the default.
func TestClaudeAccountDeletedInAPaddock(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	_, acme := twoAccounts(t, m, "alice")
	alice := Actor{ID: "alice", Name: "alice"}
	if err := m.SetClaudePaddockAccount(alice, "pdA", acme); err != nil {
		t.Fatal(err)
	}
	if err := m.sb.DeleteAccount("alice", acme); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{"pb", "hA"} {
		runsAs(t, m, "alice", pid, "")
		if err := startsClaude(t, m, "s-"+pid, pid); !errors.Is(err, errClaudeAccountLost) {
			t.Errorf("a Claude agent in %s: %v", pid, err)
		}
	}
	runsAs(t, m, "alice", "pa", "personal")

	// Its default, once she chooses it.
	if err := m.SetClaudePaddockAccount(alice, "pdA", ""); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []string{"pb", "hA"} {
		runsAs(t, m, "alice", pid, "personal")
		if m.sb.AccountLost(pid, "alice") {
			t.Errorf("%s still has no account", pid)
		}
	}
}

// A project that moves takes a choice of its own along; without one, its
// agents run on what is chosen for the paddock it went to.
func TestClaudeAccountOfAMovedProject(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	m.st.PutPaddock(model.Paddock{ID: "pdB", Name: "Beta", OwnerUser: "alice"})
	_, acme := twoAccounts(t, m, "alice")
	alice := Actor{ID: "alice", Name: "alice", Admin: true}
	move := func(pid, to string) {
		t.Helper()
		if _, err := m.MoveToPaddock(alice, pid, to, MoveReq{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.SetClaudePaddockAccount(alice, "pdA", acme); err != nil {
		t.Fatal(err)
	}
	move("pa", "pdA")
	runsAs(t, m, "alice", "pa", "acme")
	move("pa", "pdB")
	runsAs(t, m, "alice", "pa", "personal")

	if err := m.SetClaudeProjectAccount("alice", "pa", acme); err != nil {
		t.Fatal(err)
	}
	move("pa", "")
	runsAs(t, m, "alice", "pa", "acme")
	move("pa", "pdB")
	runsAs(t, m, "alice", "pa", "acme")
	// Its account deleted in pdB, which has none: also moved out, it waits
	// for her to choose.
	if err := m.sb.DeleteAccount("alice", acme); err != nil {
		t.Fatal(err)
	}
	move("pa", "")
	runsAs(t, m, "alice", "pa", "")
	if err := m.SetClaudeProjectAccount("alice", "pa", ""); err != nil {
		t.Fatal(err)
	}
	runsAs(t, m, "alice", "pa", "personal")
}

// Who leaves the group of a paddock loses what they chose for it and its
// projects, also when that is all they had there; joining again brings
// nothing back.
func TestClaudeAccountOfWhoLeft(t *testing.T) {
	f := newLeaveFixture(t)
	m := f.m
	_, bobAcme := twoAccounts(t, m, "bob")
	_, aliceAcme := twoAccounts(t, m, "alice")
	if err := m.SetClaudePaddockAccount(Actor{ID: "bob", Name: "bob"}, "pdT", bobAcme); err != nil {
		t.Fatal(err)
	}
	if err := m.SetClaudePaddockAccount(Actor{ID: "alice", Name: "alice"}, "pdT", aliceAcme); err != nil {
		t.Fatal(err)
	}
	if err := m.SetClaudeProjectAccount("bob", "pt", bobAcme); err != nil { // (not the paddock's)
		t.Fatal(err)
	}
	f.leave()
	f.rejoin()
	runsAs(t, m, "bob", "ptT", "personal")
	runsAs(t, m, "bob", "pt", "acme")
	runsAs(t, m, "alice", "ptT", "acme")

	// Only a choice, for the paddock's project.
	if err := m.SetClaudeProjectAccount("bob", "ptT", bobAcme); err != nil {
		t.Fatal(err)
	}
	f.leave()
	f.rejoin()
	runsAs(t, m, "bob", "ptT", "personal")
}

// A deleted paddock leaves no choice behind.
func TestClaudeAccountOfADeletedPaddock(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	_, acme := twoAccounts(t, m, "alice")
	alice := Actor{ID: "alice", Name: "alice"}
	if err := m.SetClaudePaddockAccount(alice, "pdA", acme); err != nil {
		t.Fatal(err)
	}
	if _, err := m.MoveToPaddock(alice, "pb", "", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	runsAs(t, m, "alice", "pb", "personal")
	if err := m.DeletePaddock(alice, "pdA"); err != nil {
		t.Fatal(err)
	}
	if v, err := m.sb.Accounts("alice"); err != nil || len(v.Paddocks) != 0 {
		t.Errorf("the choices: %+v (%v)", v, err)
	}
}

// An account that signs in to AWS gives its role's credentials where it is
// chosen, for a project or its paddock, and nowhere else.
func TestAWSAccountForAPaddock(t *testing.T) {
	m, _, id := newAWSTestManager(t)
	m.sb.SetPaddockOf(m.ProjectPaddock)
	m.sb.SetWalled(m.walledHome)
	awsSignIn(t, m, "alice", id)
	other, err := m.sb.SaveAccount("alice", sandbox.AccountInput{Name: "Personal", Kind: sandbox.KindSubscription, Values: map[string]string{sandbox.EnvOAuthToken: "t"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.sb.SetDefaultAccount("alice", other); err != nil {
		t.Fatal(err)
	}
	m.st.PutPaddock(model.Paddock{ID: "pdA", Name: "Acme", OwnerUser: "alice"})
	m.st.PutProject(model.Project{ID: "pb", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container", Paddock: "pdA"})
	m.st.PutProject(model.Project{ID: "hA", Path: t.TempDir(), OwnerUser: "alice", Runtime: "container", Home: true, Paddock: "pdA"})
	inPd, inHome, outside := toolScope{uid: "alice", project: "pb"}, toolScope{uid: "alice", paddock: "pdA"}, toolScope{uid: "alice", project: "pa"}
	for _, sc := range []toolScope{inPd, inHome, outside} {
		if _, err := m.awsCredentials(sc); err == nil || !strings.Contains(err.Error(), "doesn't sign in to AWS") {
			t.Errorf("%+v before it is chosen: %v", sc, err)
		}
	}
	if err := m.SetClaudePaddockAccount(Actor{ID: "alice", Name: "alice"}, "pdA", id); err != nil {
		t.Fatal(err)
	}
	for _, sc := range []toolScope{inPd, inHome} {
		if c, err := m.awsCredentials(sc); err != nil || len(c) == 0 {
			t.Errorf("%+v: %v", sc, err)
		}
	}
	if _, err := m.awsCredentials(outside); err == nil {
		t.Error("the default paddock's project got the paddock's role")
	}
	if k := m.usageKeyFor(mustProject(t, m, "hA"), "alice", "claude"); k != UsageKey("claude", id) {
		t.Errorf("the Home's usage goes to %q", k)
	}
}
