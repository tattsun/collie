package audit

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecordAndQuery(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	clock := time.UnixMilli(1_000_000)
	l.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	l.Record(Entry{Action: SignIn, Scope: ScopeUsers, Actor: "u1", ActorName: "alice", IP: "203.0.113.1"})
	l.Record(Entry{Action: EnvPersonal, Actor: "u1", Detail: map[string]any{"keys": []string{"GH_TOKEN"}}})
	l.Record(Entry{Action: RecoveryLink, Scope: ScopeUsers, Actor: "admin", User: "u1"})
	l.Record(Entry{Action: EnvPersonal, Actor: "u2"})
	l.Record(Entry{Action: PasskeyAdd, Scope: ScopeUsers, Actor: "u1"})

	// The file is private, one JSON object per line.
	st, err := os.Stat(filepath.Join(dir, "audit", fileName))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("audit file: %v %v", st.Mode(), err)
	}
	if st, _ := os.Stat(filepath.Join(dir, "audit")); st.Mode().Perm() != 0o700 {
		t.Fatalf("audit dir: %v", st.Mode())
	}

	mine, more := l.Query(Filter{About: "u1"})
	if more || len(mine) != 4 || mine[0].Action != PasskeyAdd || mine[3].Action != SignIn {
		t.Fatalf("u1's entries: %+v %v", mine, more)
	}
	if mine[2].Detail["keys"] == nil || mine[2].Scope != ScopePersonal {
		t.Errorf("entry: %+v", mine[2])
	}
	admin, _ := l.Query(Filter{Scopes: AdminScopes})
	for _, e := range admin {
		if e.Scope == ScopePersonal {
			t.Errorf("admins see a personal entry: %+v", e)
		}
	}
	if len(admin) != 3 {
		t.Errorf("admin entries: %d", len(admin))
	}
	sec, _ := l.Query(Filter{About: "u1", Actions: SecurityActions})
	if len(sec) != 3 {
		t.Errorf("security entries: %+v", sec)
	}
	// Paging: newest first, Before is exclusive.
	page, more := l.Query(Filter{About: "u1", Limit: 2})
	if !more || len(page) != 2 {
		t.Fatalf("page 1: %v %v", page, more)
	}
	rest, more := l.Query(Filter{About: "u1", Before: page[1].Time})
	if more || len(rest) != 2 || rest[0].Time >= page[1].Time {
		t.Fatalf("page 2: %v %v", rest, more)
	}
	since, _ := l.Query(Filter{Since: mine[1].Time})
	if len(since) != 3 {
		t.Errorf("since: %d", len(since))
	}
}

func TestRotation(t *testing.T) {
	dir := t.TempDir()
	l, _ := Open(dir)
	l.maxSize = 2000
	n := 0
	for range 400 {
		n++
		l.Record(Entry{Action: SignIn, Actor: fmt.Sprint(n), Detail: map[string]any{"pad": strings.Repeat("x", 100)}})
	}
	files, _ := filepath.Glob(filepath.Join(dir, "audit", fileName+"*"))
	if len(files) != keep+1 {
		t.Fatalf("files: %v", files)
	}
	for _, f := range files {
		st, _ := os.Stat(f)
		if st.Size() > l.maxSize {
			t.Errorf("%s: %d bytes", f, st.Size())
		}
	}
	// The newest entries come first, across files, in order.
	got, more := l.Query(Filter{Limit: 50})
	if !more || len(got) != 50 || got[0].Actor != "400" || got[49].Actor != "351" {
		t.Fatalf("across files: first %v last %v", got[0].Actor, got[len(got)-1].Actor)
	}
	// Lines are never cut.
	f, _ := os.Open(filepath.Join(dir, "audit", fileName+".1"))
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("broken line %q", sc.Text())
		}
	}
}

func TestNilLogRecordsNothing(t *testing.T) {
	var l *Log
	l.Record(Entry{Action: SignIn})
	if got, _ := l.Query(Filter{}); len(got) != 0 {
		t.Fatal(got)
	}
}

// Nothing anyone sends makes an entry large, and a long line (from an
// older version) hides nothing after it.
func TestEntriesStaySmall(t *testing.T) {
	dir := t.TempDir()
	l, _ := Open(dir)
	huge := strings.Repeat("m", 3<<20)
	l.Record(Entry{Action: "session.model", Actor: "u1", Detail: map[string]any{"model": huge, "was": huge,
		"keys": []string{huge, "B"}, "nested": map[string]any{"x": huge}}, TargetName: huge})
	b, _ := os.ReadFile(filepath.Join(dir, "audit", fileName))
	if len(b) > maxLine {
		t.Fatalf("entry of %d bytes", len(b))
	}
	got, _ := l.Query(Filter{})
	if len(got) != 1 || len(got[0].Detail["model"].(string)) > maxText+4 {
		t.Fatalf("clipped entry: %d", len(got))
	}
	// A 2 MB line written by an older version, then more entries.
	f, _ := os.OpenFile(filepath.Join(dir, "audit", fileName), os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"t":1,"action":"x","scope":"personal","detail":{"v":"` + strings.Repeat("y", 2<<20) + `"}}` + "\n")
	f.Close()
	l.Record(Entry{Action: SignIn, Actor: "u2"})
	l.Record(Entry{Action: SignIn, Actor: "u3"})
	if got, _ := l.Query(Filter{Actions: []string{SignIn}}); len(got) != 2 {
		t.Fatalf("entries after a long line: %d", len(got))
	}
}

// One actor can't flood the log (and rotate older entries out), nor can
// failed sign-ins from everywhere; what was left out is counted.
func TestBudgets(t *testing.T) {
	l, _ := Open(t.TempDir())
	clock := time.UnixMilli(1_000_000)
	l.now = func() time.Time { return clock }
	l.Record(Entry{Action: UserAdmin, Actor: "admin"})
	for range 5000 {
		l.Record(Entry{Action: SessionArchive, Actor: "mallory"})
		l.Record(Entry{Action: SignInFailed})
	}
	if got, _ := l.Query(Filter{About: "mallory", Limit: 500}); len(got) > actorBurst {
		t.Fatalf("mallory wrote %d", len(got))
	}
	if got, _ := l.Query(Filter{Actions: []string{SignInFailed}, Limit: 500}); len(got) > anonBurst {
		t.Fatalf("failed sign-ins: %d", len(got))
	}
	if got, _ := l.Query(Filter{Actions: []string{UserAdmin}}); len(got) != 1 {
		t.Fatal("the admin's entry is gone")
	}
	// A steady trickle still gets its share: refusals don't push it back.
	for i := range 60 {
		clock = clock.Add(4 * time.Second) // 15 a minute, under the 30 allowed
		before, _ := l.Query(Filter{Actions: []string{SignInFailed}, Limit: 500})
		l.Record(Entry{Action: SignInFailed})
		after, _ := l.Query(Filter{Actions: []string{SignInFailed}, Limit: 500})
		if i > 1 && len(after) == len(before) {
			t.Fatalf("a trickle of failures is still left out (%d)", i)
		}
	}
	// What was left out shows up.
	l.Flush()
	got, _ := l.Query(Filter{Actions: []string{LeftOut}})
	if len(got) != 1 || got[0].Actor != "mallory" {
		t.Fatalf("left out: %+v", got)
	}
	if n, _ := got[0].Detail["leftOut"].(float64); n < 4000 {
		t.Errorf("mallory's count: %v", got[0].Detail)
	}
	// Each entry has a time of its own (paging never skips one).
	all, _ := l.Query(Filter{Limit: 500})
	for i := 1; i < len(all); i++ {
		if all[i].Time >= all[i-1].Time {
			t.Fatalf("times not strictly decreasing at %d", i)
		}
	}
}

// A sign-in an agent keeps using after a device is signed out is among the
// changes to look over then: every agent's, as a Claude account's.
func TestSecurityActionsHaveAgentSignIns(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	signIns := []string{ClaudeAccount, ClaudeAWSSignIn, GitHubConnect, CodexSignIn, CodexSignOut,
		AntigravitySignIn, AntigravitySignOut, OpenCodeKey, OpenCodeRemove}
	for _, a := range signIns {
		l.Record(Entry{Action: a, Scope: ScopePersonal, Actor: "u1"})
	}
	got, _ := l.Query(Filter{About: "u1", Actions: SecurityActions})
	listed := map[string]bool{}
	for _, e := range got {
		listed[e.Action] = true
	}
	for _, a := range signIns {
		if !listed[a] {
			t.Errorf("%s isn't among the recent changes to the account", a)
		}
	}
}
