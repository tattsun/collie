package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tattsun/collie/internal/sandbox"
)

// An agent is available where it would run: in containers wherever Podman
// is (the image has its own claude and codex), on the host only when the
// server's PATH has it.
func TestAgentsAvailableByRuntime(t *testing.T) {
	exe := func(dir, name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	podman := exe(t.TempDir(), "podman", "#!/bin/sh\nexit 1\n") // no image yet: it is built when needed
	hostBin := t.TempDir()
	exe(hostBin, "claude", "#!/bin/sh\n")

	for _, c := range []struct {
		name               string
		podman, hostClaude bool
		container, host    bool // claude's availability
	}{
		{"podman, no host claude", true, false, true, false},
		{"podman and host claude", true, true, true, true},
		{"no podman, host claude", false, true, false, true},
		{"no podman, no host claude", false, false, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			// The service's PATH, without the test machine's own claude.
			path := t.TempDir()
			if c.hostClaude {
				path = hostBin
			}
			t.Setenv("PATH", path)
			m, _ := newTestManager(t)
			m.cfg.ClaudeBin, m.cfg.CodexBin = "claude", "codex"
			sb := sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: t.TempDir()}
			if c.podman {
				sb.Podman = podman
			}
			m.sb = sandbox.New(sb)
			if c.podman && !m.sb.Available() {
				t.Skip("isolation needs Linux")
			}
			got := m.AgentsAvailable()
			if got["container"]["claude"] != c.container || got["host"]["claude"] != c.host {
				t.Errorf("claude: container %v, host %v; want %v, %v", got["container"]["claude"], got["host"]["claude"], c.container, c.host)
			}
			// Codex is on no host here; in containers it is wherever claude is.
			if got["host"]["codex"] || got["container"]["codex"] != c.container {
				t.Errorf("codex: container %v, host %v; want %v, false", got["container"]["codex"], got["host"]["codex"], c.container)
			}
		})
	}

	// Installed while Collie runs: it counts without a restart.
	t.Run("installed later", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("PATH", dir)
		m, _ := newTestManager(t)
		m.cfg.ClaudeBin = "claude"
		if m.AgentsAvailable()["host"]["claude"] {
			t.Fatal("claude available before it was installed")
		}
		exe(dir, "claude", "#!/bin/sh\n")
		if !m.AgentsAvailable()["host"]["claude"] {
			t.Error("claude installed on the PATH is still missing")
		}
	})

	// No sandbox at all (as in tests and tools): nothing runs in containers.
	t.Run("no sandbox", func(t *testing.T) {
		m, _ := newTestManager(t)
		if got := m.AgentsAvailable(); got["container"]["claude"] || got["container"]["codex"] {
			t.Errorf("container agents without a sandbox: %v", got["container"])
		}
	})
}
