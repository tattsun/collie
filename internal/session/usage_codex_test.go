package session

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// codexPodman gives m a podman whose containers run a stand-in for Codex
// that reports the plan usage of the login mounted into its container: the
// windows in that login's file (codexSignIn).
func codexPodman(t *testing.T, m *Manager) {
	t.Helper()
	d := withPodman(t, m).dir
	write := func(name, script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(d, name), []byte("#!/bin/sh\nd="+d+"\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// (A container is a folder: its label, and the login it was given.)
	write("podman", `while [ $# -gt 0 ]; do case "$1" in --*) shift ;; *) break ;; esac; done
cmd=$1
case "$cmd" in
image) echo sha256:fake ;;
ps) echo '[]' ;;
run)
  name= login= config= paddock= prev=
  for a; do
    [ "$prev" = --name ] && name=$a
    case "$a" in
    --name=*) name=${a#--name=} ;;
    *:*/.codex-auth) login=${a%%:*} ;;
    collie.config=*) config=${a#collie.config=} ;;
    collie.paddock=*) paddock=${a#collie.paddock=} ;;
    esac
    prev=$a
  done
  mkdir -p "$d/c/$name"
  echo "$login" > "$d/c/$name/login"; echo "$config" > "$d/c/$name/config"; echo "${paddock:-<no value>}" > "$d/c/$name/paddock" ;;
container)
  for name; do :; done
  [ -d "$d/c/$name" ] || { echo "Error: no such container" >&2; exit 125; }
  case "$*" in *.Mounts*) echo '[]' ;; *) echo "true|$(cat "$d/c/$name/config")|<no value>|$(cat "$d/c/$name/paddock")" ;; esac ;;
rm) for name; do :; done; rm -rf "$d/c/$name" ;;
exec)
  case "$*" in *" app-server"*) ;; *) exit 0 ;; esac
  for a; do [ -d "$d/c/$a" ] && exec "$d/codex" "$(cat "$d/c/$a/login")/auth.json"; done
  echo 'Error: no such container' >&2; exit 125 ;;
esac
exit 0
`)
	write("codex", `while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/^{"id":\([0-9]*\).*/\1/p')
  case "$line" in
  *'"method":"initialize"'*) echo '{"id":'$id',"result":{}}' ;;
  *'"method":"thread/start"'*) echo '{"id":'$id',"result":{"thread":{"id":"t"}}}' ;;
  *'"method":"account/rateLimits/read"'*) echo '{"id":'$id',"result":{"rateLimits":'$(sed -n 's/^  "limits": //p' "$1")'}}' ;;
  *'"id":'*) echo '{"id":'$id',"result":{}}' ;;
  esac
done
`)
}

// codexSignIn signs the user's Codex in with ChatGPT for a paddock ("" the
// default one), with an account whose plan has these windows (as Codex
// gives them).
func codexSignIn(t *testing.T, m *Manager, uid, paddock, limits string) {
	t.Helper()
	dir := m.sb.CodexAuthDir(uid)
	if paddock != "" {
		dir = filepath.Join(m.sb.UserDir(uid), "paddocks", paddock, "codex-auth")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte("{\n  \"limits\": "+limits+"\n, \"auth_mode\": \"chatgpt\", \"tokens\": {\"id_token\": \"\"}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if l, ok := m.sb.CodexLoginFor(sandbox.SignIns{User: uid, Paddock: paddock}); !ok || l.Kind != "chatgpt" {
		t.Fatalf("the sign-in for %q: %+v, %v", paddock, l, ok)
	}
}

// startCodex starts a Codex session of alice's in a project and waits for
// its agent to report its usage.
func startCodex(t *testing.T, m *Manager, sid, project string) {
	t.Helper()
	heard := NewClient("alice", "", func() {})
	m.hub.Add(heard)
	m.st.PutSession(model.Session{ID: sid, ProjectID: project, Owner: "alice", Agent: "codex", Mode: "default", Cwd: t.TempDir()})
	r, err := m.runtime(sid)
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.startDriver(false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	for end := time.After(10 * time.Second); ; {
		select {
		case b := <-heard.Send:
			var msg struct {
				T string `json:"t"`
			}
			if json.Unmarshal(b, &msg) == nil && msg.T == "usage" {
				return
			}
		case <-end:
			t.Fatalf("%s: no usage: %+v", sid, m.UsageFor("alice"))
		}
	}
}

// pcts are how full the windows of a user's usage under key are, by id.
func pcts(m *Manager, uid, key string) map[string]float64 {
	out := map[string]float64{}
	for _, w := range m.UsageFor(uid)[key].Windows {
		out[w.ID] = w.Pct
	}
	return out
}

const (
	ownPlan  = `{"primary":{"usedPercent":20,"windowDurationMins":300},"secondary":{"usedPercent":40,"windowDurationMins":10080}}`
	acmePlan = `{"primary":{"usedPercent":70,"windowDurationMins":300}}` // (another plan: no weekly window)
)

// Codex is signed in for each paddock on its own. What its agents report
// is kept by sign-in, so that one ChatGPT account's windows neither replace
// another's nor stay among them.
func TestCodexUsageIsKeptByPaddock(t *testing.T) {
	m := paddockFixture(t)
	codexPodman(t, m)
	codexSignIn(t, m, "alice", "", ownPlan)
	codexSignIn(t, m, "alice", "pdA", acmePlan)
	inA := UsageKey("codex", "pdA")
	own, acme := map[string]float64{"primary": 20, "secondary": 40}, map[string]float64{"primary": 70}

	// Only the default paddock's: as for anyone without paddocks.
	startCodex(t, m, "c1", "pa")
	u := m.UsageFor("alice")
	if len(u) != 1 || !maps.Equal(pcts(m, "alice", "codex"), own) || u["codex"].Paddock != "" || u["codex"].Name != "" || u["codex"].Agent != "codex" {
		t.Fatalf("the default paddock's: %+v", u)
	}
	// A project in the paddock, then alice's Home there.
	for sid, pid := range map[string]string{"c2": "pb", "c3": "hA"} {
		startCodex(t, m, sid, pid)
		u = m.UsageFor("alice")
		if len(u) != 2 || !maps.Equal(pcts(m, "alice", "codex"), own) || !maps.Equal(pcts(m, "alice", inA), acme) {
			t.Fatalf("after %s: %+v", pid, u)
		}
		if v := u[inA]; v.Agent != "codex" || v.Paddock != "pdA" || v.Account != "" {
			t.Errorf("whose it is said to be: %+v", v)
		}
	}
	for sid, want := range map[string]string{"c1": "codex", "c2": inA, "c3": inA} {
		s, _ := m.st.Session(sid)
		if s.UsageKey != want {
			t.Errorf("%s: usage key %q, want %q", sid, s.UsageKey, want)
		}
		if got := s.ForUser("bob").UsageKey; got != "" {
			t.Errorf("%s: bob sees %q", sid, got)
		}
	}
	// It survives a restart.
	m.forgetUsage("alice")
	if !maps.Equal(pcts(m, "alice", "codex"), own) || !maps.Equal(pcts(m, "alice", inA), acme) {
		t.Errorf("read back: %+v", m.UsageFor("alice"))
	}
	// On the host, Codex runs with the server user's sign-in; the other
	// agents that have sign-ins for each paddock report no usage.
	if k := m.usageKeyFor(model.Project{ID: "pa", Runtime: "host"}, "alice", "codex"); k != "codex" {
		t.Errorf("on the host: %q", k)
	}
}

// Before, all of it was kept as "codex". What a paddock's Codex mixed in
// there goes once, for those whose did; for the others it stays.
func TestMixedCodexUsageIsSplit(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	old := model.Usage{UpdatedAt: 1, Windows: []model.UsageWindow{{ID: "primary", Pct: 70}, {ID: "secondary", Pct: 40}}}
	for _, uid := range []string{"alice", "bob"} {
		m.reportUsage(uid, "codex", old)
		m.reportUsage(uid, "claude", old)
	}
	put := func(sid, pid, uid, agentName, key string) {
		m.st.PutSession(model.Session{ID: sid, ProjectID: pid, Owner: uid, Agent: agentName, UsageKey: key})
	}
	put("a1", "pa", "alice", "codex", "codex")
	put("a2", "pb", "alice", "codex", "codex")
	put("a3", "pb", "alice", "claude", "claude")
	put("a4", "pb", "alice", "codex", "") // (never started)
	put("b1", "pt", "bob", "codex", "codex")
	m.splitCodexUsage()
	for sid, want := range map[string]string{"a1": "codex", "a2": "codex:pdA", "a3": "claude", "a4": "", "b1": "codex"} {
		if s, _ := m.st.Session(sid); s.UsageKey != want {
			t.Errorf("%s: %q, want %q", sid, s.UsageKey, want)
		}
	}
	m.forgetUsage("alice") // (it is gone from her file too)
	if u := m.UsageFor("alice"); len(u) != 1 || len(u["claude"].Windows) != 2 {
		t.Errorf("alice's: %+v", u)
	}
	if u := m.UsageFor("bob"); len(u) != 2 || len(u["codex"].Windows) != 2 {
		t.Errorf("bob's, who has none in a paddock: %+v", u)
	}
	// Not again: what comes in from now on is the default paddock's.
	m.reportUsage("alice", "codex", old)
	m.splitCodexUsage()
	if u := m.UsageFor("alice"); len(u["codex"].Windows) != 2 {
		t.Errorf("dropped again: %+v", u)
	}
}

// A project's Codex sessions go by the sign-in of the paddock it moves to,
// which their agents start with next. A paddock's usage goes with it.
func TestCodexUsageOfAMovedProject(t *testing.T) {
	m := paddockFixture(t)
	withPodman(t, m)
	alice := Actor{ID: "alice", Name: "alice", Admin: true}
	inA := UsageKey("codex", "pdA")
	m.reportUsage("alice", inA, model.Usage{UpdatedAt: 1, Windows: []model.UsageWindow{{ID: "primary", Pct: 70}}})
	m.st.PutSession(model.Session{ID: "c1", ProjectID: "pa", Owner: "alice", Agent: "codex", UsageKey: "codex"})
	m.st.PutSession(model.Session{ID: "c2", ProjectID: "pa", Owner: "alice", Agent: "codex"})
	for _, c := range []struct{ to, key string }{{"pdA", inA}, {"", "codex"}} {
		if _, err := m.MoveToPaddock(alice, "pa", c.to, MoveReq{}); err != nil {
			t.Fatal(err)
		}
		if s, _ := m.st.Session("c1"); s.UsageKey != c.key {
			t.Errorf("moved to %q: %q, want %q", c.to, s.UsageKey, c.key)
		}
		if s, _ := m.st.Session("c2"); s.UsageKey != "" {
			t.Errorf("one that never started: %q", s.UsageKey)
		}
	}
	if _, err := m.MoveToPaddock(alice, "pb", "", MoveReq{}); err != nil {
		t.Fatal(err)
	}
	if err := m.DeletePaddock(alice, "pdA"); err != nil {
		t.Fatal(err)
	}
	m.umu.Lock()
	defer m.umu.Unlock()
	if all := m.usageLocked("alice"); len(all) != 0 {
		t.Errorf("kept of the deleted paddock: %+v", all)
	}
}

// Who leaves a group no longer has the usage of their Codex sign-in for its
// paddock, also once they join again; the others keep theirs.
func TestCodexUsageOfWhoLeft(t *testing.T) {
	f := newLeaveFixture(t)
	m := f.m
	inT := UsageKey("codex", "pdT")
	for _, uid := range []string{"alice", "bob"} {
		m.reportUsage(uid, inT, model.Usage{UpdatedAt: 1, Windows: []model.UsageWindow{{ID: "primary", Pct: 70}}})
		m.reportUsage(uid, "codex", model.Usage{UpdatedAt: 1, Windows: []model.UsageWindow{{ID: "primary", Pct: 20}}})
	}
	f.leave()
	f.rejoin()
	if u := m.UsageFor("bob"); len(u) != 1 || pctOf(u["codex"]) != 20 {
		t.Errorf("bob's: %+v", u)
	}
	if u := m.UsageFor("alice"); len(u) != 2 || pctOf(u[inT]) != 70 {
		t.Errorf("alice's: %+v", u)
	}
}

// Another server's report of Codex in a paddock goes to that paddock's; one
// of a paddock the user doesn't see (here) isn't shown.
func TestCodexUsageElsewhereByPaddock(t *testing.T) {
	m := paddockFixture(t)
	m.reportUsage("alice", "codex", model.Usage{UpdatedAt: 1, Windows: []model.UsageWindow{{ID: "primary", Pct: 20}}})
	for _, uid := range []string{"alice", "bob"} {
		for _, k := range []string{"codex:pdA", "codex:gone", "codex:../x"} {
			m.UsageElsewhere(uid, k, model.Usage{UpdatedAt: 5, Windows: []model.UsageWindow{{ID: "primary", Pct: 70}}})
		}
	}
	if u := m.UsageFor("alice"); len(u) != 2 || pctOf(u["codex"]) != 20 || pctOf(u["codex:pdA"]) != 70 {
		t.Errorf("alice's: %+v", u)
	}
	if u := m.UsageFor("bob"); len(u) != 0 {
		t.Errorf("bob's, who doesn't see alice's paddock: %+v", u)
	}
}
