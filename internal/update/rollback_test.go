package update

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scriptService runs the installed "binary" (a script printing its
// version) and marks that version running.
type scriptService struct {
	t      *testing.T
	exe    string
	data   string
	events []string
}

func (s *scriptService) Stop(string) error { s.events = append(s.events, "stop"); return nil }
func (s *scriptService) Start(string) error {
	out, err := exec.Command(s.exe, "--version").Output()
	if err != nil {
		s.t.Fatal(err)
	}
	v := strings.TrimSpace(string(out))
	s.events = append(s.events, "start "+v)
	return MarkRunning(s.data, v)
}
func (s *scriptService) State(string) (bool, int, error) { return true, 0, nil }

func versionScript(t *testing.T, path, v string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho "+v+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestRollbackPutsThePreviousVersionBack(t *testing.T) {
	dir := t.TempDir()
	o := rollbackOpts{data: filepath.Join(dir, "data"), exe: filepath.Join(dir, "bin", "collie"), unit: "collie.service", current: "0.3.0", out: io.Discard}
	versionScript(t, o.exe, "0.3.0")
	svc := &scriptService{t: t, exe: o.exe, data: o.data}
	if _, err := rollback(o, svc, fastTiming); err == nil || !strings.Contains(err.Error(), "no previous version") {
		t.Fatalf("without .prev: %v", err)
	}
	versionScript(t, o.exe+".prev", "0.2.0")
	for path, content := range map[string]string{
		filepath.Join(o.data, "state.json"):                     "new state",
		filepath.Join(o.data, "update", "backup", "state.json"): "old state",
	} {
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		_ = os.WriteFile(path, []byte(content), 0o600)
	}
	to, err := rollback(o, svc, fastTiming)
	if err != nil || to != "0.2.0" {
		t.Fatalf("rollback: %q %v", to, err)
	}
	if got := strings.Join(svc.events, ", "); got != "stop, start 0.2.0" {
		t.Fatalf("events: %s", got)
	}
	if !strings.Contains(read(t, o.exe+".rolled-back"), "0.3.0") {
		t.Fatal("the version rolled back from wasn't kept")
	}
	if read(t, filepath.Join(o.data, "state.json")) != "new state" {
		t.Fatal("data restored without --restore-data")
	}
	r := readResult(filepath.Join(o.data, "update"))
	if r == nil || !r.Rollback || r.From != "0.3.0" || r.To != "0.2.0" || !r.OK {
		t.Fatalf("result %+v", r)
	}
	// Automatic updates leave the version rolled back from alone.
	u := &Updater{last: r}
	if !u.failedLocked("v0.3.0") || u.failedLocked("v0.3.1") {
		t.Fatal("automatic updates would install the rolled-back version again")
	}

	// With --restore-data; and the previous version is now the one running.
	o.current, o.restoreData = "0.2.0", true
	versionScript(t, o.exe+".prev", "0.1.0")
	if _, err := rollback(o, svc, fastTiming); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(o.data, "state.json")) != "old state" {
		t.Fatal("data not restored")
	}
}
