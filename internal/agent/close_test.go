package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A session can be stopped while its agent is starting (Collie shutting
// down, its container restarting): Close then comes from another goroutine
// while Start runs, or before Start has the process at all. Start must not
// leave the process running, and the two must not race over it (go test
// -race).
func TestCloseWhileStarting(t *testing.T) {
	// An agent that never answers: Start waits for it until Close.
	bin := script(t, "echo started >>\"$FAKE_LOG\"\ncat >/dev/null\necho exited >>\"$FAKE_LOG\"\n")
	for name, newDriver := range map[string]func(Config) Driver{
		"claude": func(cfg Config) Driver { return NewClaude(cfg, &capsSink{}) },
		"codex":  func(cfg Config) Driver { return NewCodex(cfg, &capsSink{}) },
	} {
		t.Run(name, func(t *testing.T) {
			log := filepath.Join(t.TempDir(), "log")
			cfg := Config{Bin: bin, Cwd: t.TempDir(), Ref: "ref", Env: []string{"FAKE_LOG=" + log}}

			d := newDriver(cfg)
			d.Close()
			if err := startOrFail(t, d); !errors.Is(err, ErrClosed) {
				t.Errorf("Start after Close: %v", err)
			}
			for range 20 {
				d := newDriver(cfg)
				closed := make(chan struct{})
				go func() { d.Close(); close(closed) }()
				if err := startOrFail(t, d); err == nil {
					t.Error("Start succeeded although Close came")
				}
				<-closed
			}

			b, _ := os.ReadFile(log)
			started, exited := strings.Count(string(b), "started"), strings.Count(string(b), "exited")
			if started == 0 || exited != started {
				t.Errorf("%d agent processes started, %d exited", started, exited)
			}
		})
	}
}

// startOrFail runs d.Start, which must not wait for the agent once Close
// has come.
func startOrFail(t *testing.T, d Driver) error {
	t.Helper()
	t.Cleanup(d.Close)
	res := make(chan error, 1)
	go func() { res <- d.Start() }()
	select {
	case err := <-res:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("Start went on after Close: the agent was left running")
		return nil
	}
}
