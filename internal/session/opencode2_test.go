package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// OpenCode 2 doesn't start with a key its user removed: when Collie can't
// bring the change to its database, the session says so instead. And a
// change of the providers goes to the running containers at once.
func TestOpenCodeDoesNotStartWithOldKeys(t *testing.T) {
	m, p, f := isolatedWithPodman(t, "running")
	in := sandbox.SignIns{User: "alice"}
	answer := func(says string) {
		f.set("hook", `case "$*" in
*BUN_BE_BUN=1*) echo asked >> "$d/asked"; read -r l; echo '`+says+`'; exit 0 ;;
*"opencode acp"*) echo started >> "$d/started"; exit 1 ;;
esac`)
	}
	m.st.PutSession(model.Session{ID: "s1", ProjectID: p.ID, Owner: "alice", Agent: "opencode", Cwd: p.Path})
	r, err := m.runtime("s1")
	if err != nil {
		t.Fatal(err)
	}
	start := func() error {
		d, err := r.ensureDriver()
		if d != nil {
			r.stop()
		}
		return err
	}
	if err := m.sb.SaveOpenCodeKeyFor(in, "groq", "k1", nil); err != nil {
		t.Fatal(err)
	}
	answer(`{"version":"2.6.7","v2":true}`) // (never ran: it takes the keys in itself)
	_ = start()
	if f.get("started") != "started" {
		t.Fatalf("OpenCode didn't start: %s", f.get("log"))
	}

	db := filepath.Join(m.sb.HomeDir(p.ID, "alice"), ".local/share/opencode/opencode.db")
	if err := os.WriteFile(db, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.sb.RemoveOpenCodeProviderFor(in, "groq"); err != nil {
		t.Fatal(err)
	}
	f.set("ps", `[{"Names":["x"],"State":"running","Labels":{"collie.project":"p1","collie.user":"alice"}}]`)
	f.set("asked", "")
	answer(`{"version":"3.0.0","v2":true,"unknown":true}`)
	m.OpenCodeChanged(in)
	waitUntil(t, "the running container to be told", func() bool { return f.get("asked") != "" })
	var stale *sandbox.StaleOpenCodeError
	if err := start(); !errors.As(err, &stale) || !strings.Contains(err.Error(), "OpenCode 3.0.0") {
		t.Errorf("with a removed key still there: %v", err)
	}
	if got := f.get("started"); got != "started" {
		t.Errorf("OpenCode started: %q", got)
	}
	answer(`{"version":"2.6.7","v2":true}`)
	_ = start()
	if got := f.get("started"); got != "started\nstarted" {
		t.Errorf("OpenCode didn't start again: %q", got)
	}
}

// An OpenCode that runs is started again before the next message when only
// a value that goes with a key (an Azure resource's name, say) was added,
// changed or removed, as when the key was. Never while it works, and not
// when nothing changed.
func TestOpenCodeRenewedForAKeysValues(t *testing.T) {
	m := newHomeTestManager(t)
	m.sb = sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: m.st.Dir()})
	in := sandbox.SignIns{User: "alice"}
	save := func(auth string) {
		t.Helper()
		if err := os.MkdirAll(m.sb.OpenCodeAuthDir("alice"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(m.sb.OpenCodeAuthDir("alice"), "auth.json"), []byte(auth), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	azure := func(values string) string {
		return `{"azure":{"type":"api","key":"k"` + values + `},"groq":{"type":"api","key":"g"}}`
	}
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "p", Owner: "alice", Agent: "opencode", Status: model.StatusIdle})
	r := newRuntime(m, "s1")
	for _, c := range []struct{ what, from, to string }{
		{"added", azure(``), azure(`,"metadata":{"resourceName":"one"}`)},
		{"changed", azure(`,"metadata":{"resourceName":"one"}`), azure(`,"metadata":{"resourceName":"two"}`)},
		{"removed", azure(`,"metadata":{"resourceName":"one"}`), azure(``)},
	} {
		save(c.from)
		r.signInOwn, r.signInFP = true, m.acpSignInFP("opencode", in) // (as startDriver)
		if r.renewForSignIn() {
			t.Errorf("%s: started again before anything changed", c.what)
		}
		save(c.to)
		for _, st := range []string{model.StatusRunning, model.StatusWaiting} {
			m.updateSession("s1", func(s *model.Session) { s.Status = st })
			if r.renewForSignIn() {
				t.Errorf("%s: started again while %s", c.what, st)
			}
		}
		m.updateSession("s1", func(s *model.Session) { s.Status, s.Tasks = model.StatusIdle, []model.Task{{ID: "t1"}} })
		if r.renewForSignIn() {
			t.Errorf("%s: started again while a task runs", c.what)
		}
		m.updateSession("s1", func(s *model.Session) { s.Tasks = nil })
		if !r.renewForSignIn() {
			t.Errorf("%s: not started again", c.what)
		}
	}
}
