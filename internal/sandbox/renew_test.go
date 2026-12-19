package sandbox

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The planted homes below are written through the fixtures (os.Root over
// the test's data folder): nothing is written through a link.

const (
	convID  = "0f8a2c5e-1b3d-4e6f-8a9b-0c1d2e3f4a5b"
	convID2 = "7d6c5b4a-3f2e-4d1c-9b8a-7f6e5d4c3b2a"
	thread  = "01a28ce8-4261-7c91-8f57-c9937164d8c7"
	sealedH = sealedDir + "/s1/home/"
)

// carriedFiles come along when a home is made anew; leftFiles don't.
var (
	carriedFiles = []string{
		".claude/projects/-x-app/" + convID + ".jsonl",
		".claude/projects/-x-app/" + convID + "/subagents/agent-a1b2.jsonl",
		".claude/projects/-x-app/" + convID + "/subagents/agent-a1b2.meta.json",
		".claude/projects/-x-app/" + convID + "/tool-results/bz0r6uykq.txt",
		".claude/projects/-data-worktrees-px-s1/" + convID2 + ".jsonl",
		".codex/sessions/2026/12/19/rollout-2026-12-19T06-06-01-" + thread + ".jsonl",
		".codex/archived_sessions/rollout-2026-11-02T10-00-00-" + thread + ".jsonl",
		sealedH + ".claude/projects/-x-app/" + convID2 + ".jsonl",
		sealedH + ".codex/sessions/2026/12/19/rollout-2026-12-19T06-06-01-" + thread + ".jsonl",
	}
	leftFiles = []string{
		".bashrc", ".profile", ".local/bin/tool", ".npmrc", ".gitconfig", ".git-credentials", ".config/gh/hosts.yml",
		".claude.json", ".claude/settings.json", ".claude/settings.local.json", ".claude/CLAUDE.md",
		".claude/plugins/installed_plugins.json", ".claude/plugins/cache/x/hooks/hooks.json",
		".claude/projects/-x-app/memory/MEMORY.md",
		".claude/projects/-x-app/" + convID + "/other/x.txt",
		".claude/projects/-x-app/" + convID + ".jsonl.sh",
		".claude/projects/-x-app/notes.jsonl",
		".claude/projects/-x-app/" + convID + "/subagents/deeper/agent.jsonl",
		".claude/shell-snapshots/snapshot-bash.sh", ".claude/todos/x.json", ".claude/file-history/" + convID + "/a",
		".codex/config.toml", ".codex/auth.json", ".codex/shell_snapshots/" + thread + ".sh", ".codex/state_5.sqlite",
		".codex/sessions/2026/12/19/hook.sh", ".codex/sessions/evil/rollout-2026-12-19T06-06-01-" + thread + ".jsonl",
		".local/share/opencode/opencode.db", ".local/share/opencode/auth.json",
		".gemini/antigravity-cli/conversations/" + convID + ".db", ".gemini/antigravity-cli/bin/agentapi",
		".collie-uploads/a.png",
		sealedH + ".bashrc", sealedH + ".claude/settings.json", sealedDir + "/s1/tmp/x",
	}
)

func renewManager(t *testing.T, px *string) *Manager {
	t.Helper()
	m := signInsManager(t, px)
	return m
}

// plantFor writes name in the user's container home for px.
func plantFor(t *testing.T, m *Manager, uid, name, data string, mod time.Time) {
	t.Helper()
	if err := plantData(m, filepath.Join(m.HomeDir("px", uid), name), data, mod); err != nil {
		t.Fatal(err)
	}
}

// linkFor puts a link at name in the user's container home for px.
func linkFor(t *testing.T, m *Manager, uid, name, target string) {
	t.Helper()
	rel, err := inData(m, filepath.Join(m.HomeDir("px", uid), name))
	if err != nil {
		t.Fatal(err)
	}
	root, err := dataRoot(m)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(rel), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink(target, rel); err != nil {
		t.Fatal(err)
	}
}

func homeHas(m *Manager, uid, name string) (string, bool) {
	s, err := readData(m, filepath.Join(m.HomeDir("px", uid), name))
	if err != nil || s == "" {
		return "", false
	}
	return s, true
}

func plantAll(t *testing.T, m *Manager, uid string, mod time.Time) {
	t.Helper()
	for _, n := range append(append([]string{}, carriedFiles...), leftFiles...) {
		plantFor(t, m, uid, n, "of "+uid+": "+n, mod)
	}
}

// A move makes each member's container home anew: only the agents'
// conversations come along (as they were, with their times), nothing an
// agent or terminal put there besides, and nothing through a link.
func TestRenewHomesCarriesOnlyConversations(t *testing.T) {
	px := "pdA"
	m := renewManager(t, &px)
	mod := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for _, uid := range []string{"u1", "u2"} {
		plantAll(t, m, uid, mod)
		if err := m.noteHomeMade("px", uid, "pdA"); err != nil {
			t.Fatal(err)
		}
	}
	// Conversations reached only through links stay behind: a folder of
	// Claude Code's linked elsewhere in the home, a transcript that is a
	// link, a sealed home linked to the main one, and u2's whole ~/.codex.
	plantFor(t, m, "u1", ".hidden/"+convID2+".jsonl", "through a link", mod)
	linkFor(t, m, "u1", ".claude/projects/-x-linked", "../../.hidden")
	linkFor(t, m, "u1", ".claude/projects/-x-app/"+convID2+".jsonl", "../../../.bashrc")
	linkFor(t, m, "u1", sealedDir+"/s2", "../.hidden")
	linkFor(t, m, "u1", sealedDir+"/s3/home", "../..")
	if err := os.RemoveAll(filepath.Join(m.HomeDir("px", "u2"), ".codex")); err != nil {
		t.Fatal(err)
	}
	plantFor(t, m, "u2", ".elsewhere/sessions/2026/12/19/rollout-2026-12-19T06-06-01-"+thread+".jsonl", "through a link", mod)
	linkFor(t, m, "u2", ".codex", ".elsewhere")

	if err := os.MkdirAll(filepath.Join(m.NestedStorage("px", "u1"), "volumes", "acme-db"), 0o700); err != nil {
		t.Fatal(err)
	}
	// An agent made its home and storage read-only: they are put aside
	// all the same.
	for _, d := range []string{m.HomeDir("px", "u2"), m.NestedStorage("px", "u1")} {
		if err := os.Chmod(d, 0o500); err != nil {
			t.Fatal(err)
		}
	}
	px = "pdB"
	n, err := m.RenewHomes("px")
	if err != nil || n != 2 {
		t.Fatalf("RenewHomes: %d, %v", n, err)
	}
	for _, uid := range []string{"u1", "u2"} {
		for _, f := range carriedFiles {
			if uid == "u2" && strings.HasPrefix(f, ".codex/") {
				continue
			}
			got, ok := homeHas(m, uid, f)
			if !ok || got != "of "+uid+": "+f {
				t.Errorf("%s: %s didn't come along (%q)", uid, f, got)
				continue
			}
			if fi, err := os.Stat(filepath.Join(m.HomeDir("px", uid), f)); err != nil || !fi.ModTime().Equal(mod) {
				t.Errorf("%s: %s lost its time", uid, f)
			}
		}
		for _, f := range leftFiles {
			if _, ok := homeHas(m, uid, f); ok {
				t.Errorf("%s: %s came along", uid, f)
			}
		}
		if note, _ := os.ReadFile(m.homeMadePath("px", uid)); string(note) != "pdB" {
			t.Errorf("%s: home noted as made for %q", uid, note)
		}
	}
	// Nothing came through a link.
	_ = filepath.WalkDir(m.HomeDir("px", "u1"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "through a link") || d.Type()&fs.ModeSymlink != 0 {
				t.Errorf("%s came along", p)
			}
		}
		return nil
	})
	for _, uid := range []string{"u2"} {
		if _, ok := homeHas(m, uid, ".codex/sessions/2026/12/19/rollout-2026-12-19T06-06-01-"+thread+".jsonl"); ok {
			t.Errorf("%s: a thread through a linked ~/.codex came along", uid)
		}
	}
	// The inner Podman's storage was put aside too, and all of it goes.
	if _, err := os.Stat(m.NestedStorage("px", "u1")); err == nil {
		t.Error("the inner Podman's storage was kept")
	}
	if ents, _ := os.ReadDir(m.homeTrash()); len(ents) != 2 {
		t.Errorf("old homes aside: %v", ents)
	}
	m.EmptyHomeTrash()
	for _, d := range []string{m.homeTrash(), m.nestedTrash()} {
		if ents, _ := os.ReadDir(d); len(ents) != 0 {
			t.Errorf("old homes left: %v", ents)
		}
	}
}

// fakeContainer is a podman whose container for px/u1 is in a state:
// "none", "running" or "stopped", with a paddock label; rm fails when
// FAKE_RM_FAIL is set. It logs what it is asked.
func fakeContainer(t *testing.T, m *Manager, state, label string) string {
	t.Helper()
	log := filepath.Join(t.TempDir(), "podman.log")
	podman := filepath.Join(t.TempDir(), "podman")
	script := `#!/bin/sh
echo "$*" >> "` + log + `"
prev=
for a in "$@"; do
  case "$a" in
    inspect) if [ "$prev" = container ]; then
        case "$FAKE_STATE" in
          running) echo "true|x|<no value>|$FAKE_LABEL|<no value>"; exit 0 ;;
          stopped) echo "false|x|<no value>|$FAKE_LABEL|<no value>"; exit 0 ;;
          broken) echo "Error: cannot talk to the service" >&2; exit 125 ;;
        esac
        echo "Error: no such container" >&2; exit 125
      fi ;;
    rm) [ -n "$FAKE_RM_FAIL" ] && exit 1; exit 0 ;;
  esac
  prev="$a"
done
exit 0
`
	if err := os.WriteFile(podman, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_STATE", state)
	t.Setenv("FAKE_LABEL", label)
	m.cfg.Podman, m.available = podman, true
	return log
}

// Before anything starts in a home, one made for another paddock is made
// anew: also when the move couldn't make it anew (or a start came
// between), and when it was noted to make anew.
func TestEnsureRenewsAHomeOfAnotherPaddock(t *testing.T) {
	for _, c := range []struct {
		name, note, now string
		renewed         bool
	}{
		{"same paddock", "pdA", "pdA", false},
		{"moved", "pdA", "pdB", true},
		{"moved out", "pdA", "", true},
		{"moved in", "", "pdA", true},
		{"noted to make anew", homeRenew, "pdA", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			px := c.note
			m := renewManager(t, &px)
			plantAll(t, m, "u1", time.Now())
			if err := m.noteHomeMade("px", "u1", c.note); err != nil {
				t.Fatal(err)
			}
			log := fakeContainer(t, m, "stopped", paddockLabel(c.note))
			px = c.now
			if err := m.Ensure(Spec{Project: projectWith("px"), UserID: "u1"}, false); err != nil {
				t.Fatal(err)
			}
			_, kept := homeHas(m, "u1", ".bashrc")
			if kept == c.renewed {
				t.Errorf("~/.bashrc kept: %v", kept)
			}
			if _, ok := homeHas(m, "u1", carriedFiles[0]); !ok {
				t.Error("the conversation is gone")
			}
			if note, _ := os.ReadFile(m.homeMadePath("px", "u1")); string(note) != c.now {
				t.Errorf("noted %q", note)
			}
			if b, _ := os.ReadFile(log); c.renewed && !strings.Contains(string(b), "rm -f") {
				t.Errorf("the old container wasn't removed first:\n%s", b)
			}
		})
	}
}

// While the old container can't be removed, its home isn't made anew, and
// nothing starts in it: it stays noted to make anew.
func TestRenewHomeNeedsTheContainerGone(t *testing.T) {
	px := "pdA"
	m := renewManager(t, &px)
	plantAll(t, m, "u1", time.Now())
	if err := m.noteHomeMade("px", "u1", "pdA"); err != nil {
		t.Fatal(err)
	}
	fakeContainer(t, m, "running", paddockLabel("pdA"))
	t.Setenv("FAKE_RM_FAIL", "1")
	px = "pdB"
	if n, err := m.RenewHomes("px"); err == nil || n != 0 {
		t.Fatalf("RenewHomes with the container there: %d, %v", n, err)
	}
	if note, _ := os.ReadFile(m.homeMadePath("px", "u1")); string(note) != homeRenew {
		t.Errorf("noted %q", note)
	}
	if err := m.Ensure(Spec{Project: projectWith("px"), UserID: "u1"}, false); err == nil {
		t.Fatal("Ensure started with the old home")
	}
	// Nor while podman can't say whether it is there.
	t.Setenv("FAKE_STATE", "broken")
	if err := m.Ensure(Spec{Project: projectWith("px"), UserID: "u1"}, false); err == nil {
		t.Fatal("Ensure started with the old home while podman failed")
	}
	if _, ok := homeHas(m, "u1", ".bashrc"); !ok {
		t.Error("the home was made anew while its container may still run")
	}
	t.Setenv("FAKE_STATE", "running")
	t.Setenv("FAKE_RM_FAIL", "")
	if err := m.Ensure(Spec{Project: projectWith("px"), UserID: "u1"}, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := homeHas(m, "u1", ".bashrc"); ok {
		t.Error("the old home is still used")
	}
}

// Homes from before Collie made them anew on a move (no note): one of a
// project that never moved stays; one that moved is made anew once its
// container isn't at work.
func TestSettleHomeFromBefore(t *testing.T) {
	for _, c := range []struct {
		name    string
		moved   bool
		state   string
		renewed bool
	}{
		{"never moved", false, "stopped", false},
		{"moved as it started", false, "stopped", true},
		{"moved, at work", true, "running", false},
		{"moved, stopped", true, "stopped", true},
		{"moved, no container", true, "none", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			px := "pdA"
			m := renewManager(t, &px)
			plantAll(t, m, "u1", time.Now())
			fakeContainer(t, m, c.state, paddockLabel("pdA"))
			p := projectWith("px")
			p.Paddock = "pdA"
			p.CreatedAt = 1000
			p.PaddockAt = 1000
			if c.moved {
				p.PaddockAt = 2000
			}
			if c.name == "moved as it started" {
				// p is from before it moved to pdA, as a start that
				// waited for its image has it.
				p.Paddock = ""
			}
			if err := m.Ensure(Spec{Project: p, UserID: "u1"}, false); err != nil {
				t.Fatal(err)
			}
			if _, kept := homeHas(m, "u1", ".bashrc"); kept == c.renewed {
				t.Errorf("~/.bashrc kept: %v", kept)
			}
			note, err := os.ReadFile(m.homeMadePath("px", "u1"))
			if c.state == "running" {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("noted %q while at work", note)
				}
			} else if string(note) != "pdA" {
				t.Errorf("noted %q", note)
			}
		})
	}
}

// What renewals put aside goes, also what other ids own read-only
// folders in: all but what a renewal still copies from.
func TestEmptyHomeTrash(t *testing.T) {
	m := newTestManager(t)
	done := filepath.Join(m.homeTrash(), "1-px-u1")
	busy := filepath.Join(m.homeTrash(), "2-px-u2")
	nested := filepath.Join(m.nestedTrash(), "1-px-u1")
	for _, d := range []string{done, busy, nested} {
		if err := os.MkdirAll(filepath.Join(d, "ro", "x"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(d, "ro"), 0o500); err != nil {
			t.Fatal(err)
		}
	}
	m.renewing(busy, true)
	m.EmptyHomeTrash()
	for _, d := range []string{done, nested} {
		if _, err := os.Stat(d); err == nil {
			t.Errorf("%s is left", d)
		}
	}
	if _, err := os.Stat(busy); err != nil {
		t.Error("one being made anew now went")
	}
	m.renewing(busy, false)
	m.EmptyHomeTrash()
	if _, err := os.Stat(busy); err == nil {
		t.Error("one made anew since is left")
	}
}

// A home's conversations come along up to carryMaxFiles and
// carryMaxBytes: not a file mostly of holes, nor all of very many.
func TestCarryLimits(t *testing.T) {
	px := "pdA"
	m := renewManager(t, &px)
	wasBytes := carryMaxBytes
	carryMaxBytes = 1 << 20
	t.Cleanup(func() { carryMaxBytes = wasBytes })
	mod := time.Now()
	plantFor(t, m, "u1", carriedFiles[0], "a conversation", mod)
	big := ".claude/projects/-x-app/" + convID2 + ".jsonl"
	plantFor(t, m, "u1", big, "", mod)
	if err := os.Truncate(filepath.Join(m.HomeDir("px", "u1"), big), carryMaxBytes+1); err != nil {
		t.Fatal(err)
	}
	px = "pdB"
	if _, err := m.RenewHomes("px"); err != nil {
		t.Fatal(err)
	}
	if _, ok := homeHas(m, "u1", carriedFiles[0]); !ok {
		t.Error("the conversation is gone")
	}
	if _, err := os.Stat(filepath.Join(m.HomeDir("px", "u1"), big)); err == nil {
		t.Error("a file over the limit came along")
	}
	was := carryMaxFiles
	carryMaxFiles = 2
	t.Cleanup(func() { carryMaxFiles = was })
	for i := range 5 {
		plantFor(t, m, "u1", ".claude/projects/-x-many/"+convID[:35]+strconv.Itoa(i)+".jsonl", "one of many", mod)
	}
	px = "pdA"
	if _, err := m.RenewHomes("px"); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(filepath.Join(m.HomeDir("px", "u1"), ".claude/projects/-x-many"))
	if n, _ := os.ReadDir(filepath.Join(m.HomeDir("px", "u1"), ".claude/projects/-x-app")); len(ents)+len(n) > 2 {
		t.Errorf("%d files came along", len(ents)+len(n))
	}
}

// The server user's Claude Code state (memory, conversations it had on
// the server) goes into a home of the default paddock only: not into a
// paddock, nor into a home made anew for one.
func TestNoHostStateInAPaddock(t *testing.T) {
	for _, c := range []struct {
		name, paddock string
		want          bool
	}{{"default paddock", "", true}, {"in a paddock", "pdA", false}} {
		t.Run(c.name, func(t *testing.T) {
			host := t.TempDir()
			t.Setenv("HOME", host)
			p := projectWith("px")
			p.Paddock = c.paddock
			mem := filepath.Join(host, ".claude", "projects", claudeKey(p.Path), "memory", "MEMORY.md")
			if err := os.MkdirAll(filepath.Dir(mem), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(mem, []byte("the server's"), 0o600); err != nil {
				t.Fatal(err)
			}
			px := c.paddock
			m := renewManager(t, &px)
			fakeContainer(t, m, "none", "")
			if err := m.Ensure(Spec{Project: p, UserID: "u1", MigrateHostState: true}, false); err != nil {
				t.Fatal(err)
			}
			if _, ok := homeHas(m, "u1", ".claude/projects/"+claudeKey(p.Path)+"/memory/MEMORY.md"); ok != c.want {
				t.Errorf("the server's memory there: %v", ok)
			}
		})
	}
}

// carried and mayHold each keep to the agents' conversations: the one the
// files, the other the folders a walk goes into (each holds without the
// other).
func TestCarriedNames(t *testing.T) {
	rollout := "rollout-2026-12-19T06-06-01-" + thread + ".jsonl"
	files := map[string]bool{
		".claude/projects/-x-app/" + convID + ".jsonl":                    true,
		".claude/projects/-x-app/" + convID + "/subagents/agent-a1.jsonl": true,
		".claude/projects/-x-app/" + convID + "/tool-results/t1.txt":      true,
		".codex/sessions/2026/12/19/" + rollout:                           true,
		".codex/archived_sessions/" + rollout:                             true,
		".claude/projects/-x-app/memory/MEMORY.md":                        false,
		".claude/projects/-x-app/" + convID + "/other/x.txt":              false,
		".claude/projects/-x-app/" + convID + "/subagents/.hidden":        false,
		".claude/projects/-x-app/" + convID + "/subagents/deeper/a.jsonl": false,
		".claude/projects/-x-app/notes.jsonl":                             false,
		".claude/projects/-x-app/" + convID + ".jsonl.sh":                 false,
		".claude/projects/x y/" + convID + ".jsonl":                       false,
		".claude/settings.json":                                           false,
		".codex/sessions/2026/12/19/hook.sh":                              false,
		".codex/sessions/evil/" + rollout:                                 false,
		".codex/sessions/2026/12/19/20/" + rollout:                        false,
		".codex/config.toml":                                              false,
		".codex/shell_snapshots/" + thread + ".sh":                        false,
	}
	for f, want := range files {
		if got := carried(f); got != want {
			t.Errorf("carried(%q) = %v", f, got)
		}
	}
	dirs := map[string]bool{
		".claude/projects":                                     true,
		".claude/projects/-x-app":                              true,
		".claude/projects/-x-app/" + convID:                    true,
		".claude/projects/-x-app/" + convID + "/subagents":     true,
		".claude/projects/-x-app/" + convID + "/tool-results":  true,
		".codex/sessions/2026/12/19":                           true,
		".claude/projects/-x-app/memory":                       false,
		".claude/projects/-x-app/" + convID + "/other":         false,
		".claude/projects/-x-app/" + convID + "/subagents/sub": false,
		".claude/projects/x y":                                 false,
		".claude/plugins":                                      false,
		".codex/sessions/evil":                                 false,
		".codex/sessions/2026/12/19/20":                        false,
		".codex/shell_snapshots":                               false,
	}
	for d, want := range dirs {
		if got := mayHold(d); got != want {
			t.Errorf("mayHold(%q) = %v", d, got)
		}
	}
}
