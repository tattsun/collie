package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/store"
	"github.com/tattsun/collie/internal/term"
)

// The new-session form learns which agents it can offer by where the
// project's agents run. A quick-installed server has Podman and no claude
// of its own: Claude Code must be offered for its containers (Home too),
// not for host-run projects.
func TestStateAgentsByRuntime(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no claude or codex on the server
	for _, withPodman := range []bool{true, false} {
		data := t.TempDir()
		st, err := store.Open(data)
		if err != nil {
			t.Fatal(err)
		}
		users, err := auth.Open(data)
		if err != nil {
			t.Fatal(err)
		}
		owner, err := users.EnsureBootstrapAdmin("admin")
		if err != nil {
			t.Fatal(err)
		}
		podman := filepath.Join(t.TempDir(), "podman")
		if withPodman {
			if err := os.WriteFile(podman, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		sb := sandbox.New(sandbox.Config{Podman: podman, DataDir: data})
		if withPodman && !sb.Available() {
			t.Skip("isolation needs Linux")
		}
		mgr := session.NewManager(session.Config{ClaudeBin: "claude", CodexBin: "codex", ProjectRoot: t.TempDir(), HostOwner: owner}, st, session.NewHub(), sb)
		t.Cleanup(mgr.Close)
		mgr.SetAccess(users)
		s := New(mgr, term.NewManager(), users, Options{Owner: owner, Token: "the-setup-token"})
		u, _ := users.User(owner)

		b, _ := json.Marshal(s.stateFor(u, false)["agents"])
		var got struct{ Container, Host map[string]bool }
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		for _, a := range []string{"claude", "codex"} {
			if got.Container[a] != withPodman || got.Host[a] {
				t.Errorf("podman %v: %s in containers %v, on the host %v; want %v, false (%s)", withPodman, a, got.Container[a], got.Host[a], withPodman, b)
			}
		}
	}
}
