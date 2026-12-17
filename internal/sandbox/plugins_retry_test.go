package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// testdata/plugin-cli holds what Claude Code 2.1.337 printed for
// `claude plugin … --json` (<name>.json on stdout, <name>.stderr): with a
// proxy that refused connections (as when the bridge to Collie's proxy
// isn't listening), one that answered CONNECT with 403 (a host off the
// allowlist) or 502 (Collie's proxy couldn't reach the host), with no
// network at all, with a proxy that answered as api.anthropic.com with 503
// (install-directory-busy; 429 gives the same), and with the internet for
// answers that aren't about connections (a plugin or repository that
// doesn't exist).

func pluginFixture(t *testing.T, name string) *cliError {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "plugin-cli", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var res cliResult
	if err := json.Unmarshal(b, &res); err != nil {
		t.Fatal(err)
	}
	stderr, _ := os.ReadFile(filepath.Join("testdata", "plugin-cli", name+".stderr"))
	return &cliError{res: res, stderr: string(stderr), msg: res.Message}
}

func TestWhyFailed(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		why  failure
		host string
	}{
		{name: "install-directory-unreachable", why: failedConnect},
		{name: "marketplace-github-refused", why: failedConnect, host: "github.com"},
		{name: "marketplace-github-no-network", why: failedConnect, host: "github.com"},
		{name: "marketplace-url-refused", why: failedConnect, host: "example.com"},
		{name: "marketplace-url-proxy-refused", why: failedConnect, host: "example.com"},
		{name: "install-directory-busy", why: failedBusy},
		// Collie's proxy turned github.com away: not on the allowlist.
		{name: "marketplace-github-proxy-403"},
		// Reached GitHub, which wants credentials (or there is no such repository).
		{name: "marketplace-github-no-access"},
		{name: "install-not-found"},
		{name: "install-unknown-marketplace"},
		{name: "step timed out", err: errStepTimedOut},
		{name: "podman failed", err: errors.New("exit status 125")},
		{name: "no JSON, Node's error on stderr", why: failedConnect, host: "api.anthropic.com",
			err: &cliError{msg: "exit status 1", stderr: "Error: getaddrinfo EAI_AGAIN api.anthropic.com\n"}},
		{name: "the bridge to the proxy refused", why: failedConnect,
			err: &cliError{msg: "exit status 1", stderr: "Error: connect ECONNREFUSED 127.0.0.1:3128\n"}},
		{name: "invalid name", err: &cliError{msg: `Invalid plugin name "a b"`}},
	} {
		err := c.err
		if err == nil {
			err = pluginFixture(t, c.name)
		}
		why, host := whyFailed(err)
		if why != c.why || host != c.host {
			t.Errorf("%s: failure %d, host %q; want %d, %q", c.name, why, host, c.why, c.host)
		}
	}
}

// pluginFake makes m's podman answer each `claude plugin` step with the
// next of replies: a fixture name (exit 1 unless it ends in -ok), or
// "sleep" for one that doesn't end.
type pluginFake struct{ dir string }

func newPluginFake(t *testing.T, m *Manager, replies ...string) *pluginFake {
	t.Helper()
	dir := t.TempDir()
	fixtures, err := filepath.Abs(filepath.Join("testdata", "plugin-cli"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "replies"), []byte(strings.Join(replies, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`#!/bin/sh
dir=%q; fixtures=%q
case " $* " in *" collie-kill "*) exit 0;; esac
n=$(( $(cat "$dir/count" 2>/dev/null || echo 0) + 1 )); echo $n > "$dir/count"
echo "$*" >> "$dir/calls"
r=$(sed -n "${n}p" "$dir/replies")
case "$r" in
  "") echo "no reply for call $n" >&2; exit 125;;
  sleep) exec sleep 60;;
esac
cat "$fixtures/$r.json"
[ -f "$fixtures/$r.stderr" ] && cat "$fixtures/$r.stderr" >&2
case "$r" in *-ok) exit 0;; esac
exit 1
`, dir, fixtures)
	podman := filepath.Join(dir, "podman")
	if err := os.WriteFile(podman, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	m.cfg.Podman = podman
	return &pluginFake{dir: dir}
}

// calls lists the `claude plugin` steps run, as "install x@m", say.
func (f *pluginFake) calls() []string {
	b, _ := os.ReadFile(filepath.Join(f.dir, "calls"))
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if _, step, ok := strings.Cut(l, " claude plugin "); ok {
			out = append(out, strings.TrimSuffix(step, " --json"))
		}
	}
	return out
}

func shortRetryWait(t *testing.T, d time.Duration) {
	old := pluginRetryWait
	pluginRetryWait = d
	t.Cleanup(func() { pluginRetryWait = old })
}

func TestSyncPluginsTriesOnceMoreAfterAConnectionFailure(t *testing.T) {
	const dirPlugin = "frontend-design@anthropic-plugin-directory"
	const missing = "no-such-plugin-col18-xyz@anthropic-plugin-directory"
	unreachable := `Could not look up "frontend-design". Anthropic Directory is unavailable: it could not be reached; check your network connection`
	busy := `Could not look up "frontend-design". Anthropic Directory is unavailable: it is temporarily unavailable; try again shortly`
	install := func(id string) string { return "install " + id + " --scope user" }
	plugin := func(ids ...string) []Level {
		s := PluginSet{EnabledPlugins: map[string]bool{}}
		for _, id := range ids {
			s.EnabledPlugins[id] = true
		}
		return []Level{{Name: LevelProject, Set: s}}
	}
	fromGitHub := func(id, mkt, repo string) []Level {
		return []Level{{Name: LevelProject, Set: PluginSet{
			EnabledPlugins:         map[string]bool{id: true},
			ExtraKnownMarketplaces: map[string]Marketplace{mkt: {Source: MarketplaceSource{Source: "github", Repo: repo}}},
		}}}
	}
	for _, c := range []struct {
		name      string
		levels    []Level
		replies   []string
		calls     []string
		installed bool
		problem   string // the last notice, "" for none
	}{{
		name:      "a connection failure, then the install",
		levels:    plugin(dirPlugin),
		replies:   []string{"install-directory-unreachable", "install-ok"},
		calls:     []string{install(dirPlugin), install(dirPlugin)},
		installed: true,
	}, {
		name:    "two connection failures",
		levels:  plugin(dirPlugin),
		replies: []string{"install-directory-unreachable", "install-directory-unreachable"},
		calls:   []string{install(dirPlugin), install(dirPlugin)},
		problem: "Plugin " + dirPlugin + " could not be installed: could not connect to the network (tried twice): " + unreachable,
	}, {
		name:      "the directory busy, then the install",
		levels:    plugin(dirPlugin),
		replies:   []string{"install-directory-busy", "install-ok"},
		calls:     []string{install(dirPlugin), install(dirPlugin)},
		installed: true,
	}, {
		name:    "the directory busy twice: its own message",
		levels:  plugin(dirPlugin),
		replies: []string{"install-directory-busy", "install-directory-busy"},
		calls:   []string{install(dirPlugin), install(dirPlugin)},
		problem: "Plugin " + dirPlugin + " could not be installed: " + busy,
	}, {
		name:    "not found: no second try",
		levels:  plugin(missing),
		replies: []string{"install-not-found"},
		calls:   []string{install(missing)},
		problem: `Plugin ` + missing + ` could not be installed: Plugin "no-such-plugin-col18-xyz" not found in marketplace "anthropic-plugin-directory"`,
	}, {
		name:    "a connection failure, then not found",
		levels:  plugin(missing),
		replies: []string{"install-directory-unreachable", "install-not-found"},
		calls:   []string{install(missing), install(missing)},
		problem: `Plugin ` + missing + ` could not be installed: Plugin "no-such-plugin-col18-xyz" not found in marketplace "anthropic-plugin-directory"`,
	}, {
		name:    "a marketplace GitHub couldn't be reached for, twice",
		levels:  fromGitHub("x@cc", "cc", "anthropics/claude-code"),
		replies: []string{"marketplace-github-refused", "marketplace-github-refused"},
		calls:   []string{"marketplace add anthropics/claude-code", "marketplace add anthropics/claude-code"},
		problem: "Marketplace cc could not be added: could not connect to github.com (tried twice): Fetching the marketplace from GitHub failed on both attempts.",
	}, {
		name:    "a marketplace off the allowlist: no second try",
		levels:  fromGitHub("x@cc", "cc", "anthropics/claude-code"),
		replies: []string{"marketplace-github-proxy-403"},
		calls:   []string{"marketplace add anthropics/claude-code"},
		problem: "Marketplace cc could not be added: Fetching the marketplace from GitHub failed on both attempts.",
	}} {
		t.Run(c.name, func(t *testing.T) {
			shortRetryWait(t, 50*time.Millisecond)
			m := newTestManager(t)
			if err := os.MkdirAll(filepath.Join(m.HomeDir("p1", "u1"), ".claude"), 0o700); err != nil {
				t.Fatal(err)
			}
			fake := newPluginFake(t, m, c.replies...)
			var notices []string
			start := time.Now()
			err := m.SyncPlugins(model.Project{ID: "p1"}, "u1", c.levels, func(s string) { notices = append(notices, s) })
			took := time.Since(start)
			if got := fake.calls(); strings.Join(got, "\n") != strings.Join(c.calls, "\n") {
				t.Fatalf("steps run:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(c.calls, "\n"))
			}
			if len(c.calls) > 1 && took < pluginRetryWait {
				t.Errorf("tried again after %v, before the wait (%v) was over", took, pluginRetryWait)
			}
			last := notices[len(notices)-1]
			switch {
			case c.problem == "" && (err != nil || len(notices) != 1):
				t.Fatalf("err %v, notices %q", err, notices)
			case c.problem != "" && (err == nil || !strings.HasPrefix(last, c.problem)):
				t.Fatalf("err %v, last notice:\n%s\nwant it to start with:\n%s", err, last, c.problem)
			}
			root, err := os.OpenRoot(m.HomeDir("p1", "u1"))
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			if got := len(readHomePlugins(root).managed) == 1; got != c.installed {
				t.Errorf("installed by Collie: %v, want %v", got, c.installed)
			}
		})
	}
}

// A step that runs out of time isn't tried again, and the wait before a
// second try ends with the step's time.
func TestPluginStepKeepsToItsTime(t *testing.T) {
	m := newTestManager(t)
	shortRetryWait(t, 10*time.Millisecond)
	fake := newPluginFake(t, m, "sleep", "install-ok")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := m.pluginStep(ctx, "p1", "u1", "install", "x@m", "--scope", "user"); !errors.Is(err, errStepTimedOut) {
		t.Fatalf("err %v, want it timed out", err)
	}
	if n := len(fake.calls()); n > 1 {
		t.Fatalf("%d tries of a step that timed out", n)
	}

	// (Another manager: the kill of the step above may still be reading
	// its podman.)
	m = newTestManager(t)
	shortRetryWait(t, time.Minute)
	fake = newPluginFake(t, m, "install-directory-unreachable", "install-ok")
	ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	_, err := m.pluginStep(ctx, "p1", "u1", "install", "x@m", "--scope", "user")
	if why, _ := whyFailed(err); why != failedConnect || time.Since(start) > 30*time.Second {
		t.Fatalf("err %v after %v, want the first failure when the step's time ran out", err, time.Since(start))
	}
	if n := len(fake.calls()); n != 1 {
		t.Fatalf("%d tries, want 1: the step's time ended during the wait", n)
	}
}

// Installs a plugin from Anthropic's directory for real, in a container on
// an allowlist whose proxy is down at first, as if it came up late: the
// first try fails, the second one installs it.
// COLLIE_INTEGRATION=1 go test ./internal/sandbox -run IntegrationPluginRetry
func TestIntegrationPluginRetry(t *testing.T) {
	if os.Getenv("COLLIE_INTEGRATION") == "" {
		t.Skip("set COLLIE_INTEGRATION=1 (needs podman, the agent image, go and the internet)")
	}
	sb := New(Config{Podman: "podman", DataDir: t.TempDir()})
	if !sb.Available() || !sb.Status().Ready {
		t.Skip("podman or the agent image is not available")
	}
	bin := filepath.Join(t.TempDir(), "collie")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/tattsun/collie").CombinedOutput(); err != nil {
		t.Fatalf("build collie: %v\n%s", err, out)
	}
	p := model.Project{ID: "plugint" + strconv.Itoa(os.Getpid()), Name: "plugint", Path: t.TempDir(), Runtime: "container",
		Network: model.NetAllowlist, NetAllow: []string{"github.com", "*.githubusercontent.com"}} // the plugin's source
	sb.SetNetRules(func(id string) (model.Project, bool) { return p, id == p.ID })
	uid := "pluginintegration"
	t.Cleanup(func() { sb.Remove(p.ID) })
	if err := sb.Ensure(Spec{Project: p, UserID: uid, CollieBin: bin}, true); err != nil {
		t.Fatal(err)
	}

	sb.egress.Close(p.ID, uid)
	sock := filepath.Join(sb.netDir(p.ID, uid), proxySock)
	var back atomic.Bool
	log.SetOutput(io.MultiWriter(os.Stderr, writerFunc(func(b []byte) {
		if strings.Contains(string(b), "(trying again)") && !back.Swap(true) {
			if err := sb.egress.Listen(sock, p.ID, uid); err != nil {
				t.Error(err)
			}
		}
	})))
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	const id = "frontend-design@" + BuiltinMarketplace
	levels := []Level{{Name: LevelProject, Set: PluginSet{EnabledPlugins: map[string]bool{id: true}}}}
	var notices []string
	err := sb.SyncPlugins(p, uid, levels, func(s string) { notices = append(notices, s) })
	t.Logf("notices: %q", notices)
	for _, e := range sb.NetworkLog(p.ID) {
		t.Logf("proxy: %+v", e)
	}
	if err != nil || !back.Load() || !sb.InstalledByCollie(p.ID, uid)[id] {
		t.Fatalf("err %v, tried again %v, installed %v", err, back.Load(), sb.InstalledByCollie(p.ID, uid))
	}
}

type writerFunc func([]byte)

func (f writerFunc) Write(b []byte) (int, error) { f(b); return len(b), nil }
