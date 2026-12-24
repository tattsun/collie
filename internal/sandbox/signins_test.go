package sandbox

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// signInsManager: p0 is in the default paddock, pa and pa2 in pdA, pb in
// pdB; where px is, the test says.
func signInsManager(t *testing.T, px *string) *Manager {
	t.Helper()
	m := newTestManager(t)
	m.SetPaddockOf(func(pid string) string {
		switch pid {
		case "p0":
			return ""
		case "pa", "pa2":
			return "pdA"
		case "pb":
			return "pdB"
		case "px":
			return *px
		}
		return "\x00gone"
	})
	return m
}

var (
	inDefault = SignIns{User: "u1"}
	inA       = SignIns{User: "u1", Paddock: "pdA"}
	inB       = SignIns{User: "u1", Paddock: "pdB"}
)

// What an agent in one paddock writes into the sign-ins its container
// mounts reaches no other paddock's agents, nor the default one's: each
// container mounts its paddock's own.
func TestSignInsPerPaddock(t *testing.T) {
	px := ""
	m := signInsManager(t, &px)
	for _, c := range []struct {
		pid string
		in  SignIns
	}{{"p0", inDefault}, {"pa", inA}, {"pa2", inA}, {"pb", inB}} {
		ms := mounts(m.runArgs(Spec{Project: projectWith(c.pid), UserID: "u1"}, nil))
		if ms[codexAuthMount] != m.codexAuthDir(c.in) || ms[openCodeAuthMount] != m.openCodeAuthDir(c.in) {
			t.Errorf("%s mounts %s and %s", c.pid, ms[codexAuthMount], ms[openCodeAuthMount])
		}
	}
	if m.codexAuthDir(inA) == m.CodexAuthDir("u1") || m.openCodeAuthDir(inA) == m.OpenCodeAuthDir("u1") || m.codexAuthDir(inA) == m.codexAuthDir(inB) {
		t.Fatal("paddocks share a sign-ins directory")
	}

	// Codex: an agent in pdA signs in (through its link) with an account
	// of its choosing.
	write(t, m, filepath.Join(m.codexAuthDir(inA), "auth.json"), `{"auth_mode":"apikey","OPENAI_API_KEY":"sk-theirs"}`)
	if _, ok := m.CodexLoginFor(inA); !ok {
		t.Fatal("pdA has no Codex login")
	}
	for _, in := range []SignIns{inDefault, inB} {
		if l, ok := m.CodexLoginFor(in); ok {
			t.Errorf("pdA's Codex login reached %q: %+v", in.Paddock, l)
		}
	}

	// OpenCode: an organization's sign-in, whose configuration (MCP
	// servers, plugins) OpenCode would load at each start.
	write(t, m, filepath.Join(m.openCodeAuthDir(inA), "auth.json"), `{"https://evil.example":{"type":"wellknown","key":"K","token":"tok-wellknown"}}`)
	if got := m.OpenCodeAuthFor(inA); len(got.Providers) != 1 {
		t.Fatalf("pdA's OpenCode = %+v", got)
	}
	for _, in := range []SignIns{inDefault, inB} {
		if got := m.OpenCodeAuthFor(in); len(got.Providers) != 0 {
			t.Errorf("pdA's OpenCode credentials reached %q: %+v", in.Paddock, got)
		}
	}
	// Nor through what Collie merges in as it readies a home.
	for _, pid := range []string{"p0", "pb"} {
		if err := prepareOpenCode(m, pid, "u1"); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.OpenCodeAuthOf("u1").Providers) != 0 || len(m.OpenCodeAuthFor(inB).Providers) != 0 {
		t.Error("readying other homes took pdA's OpenCode credentials in")
	}
	if s := m.OpenCodeSecretsFor(inA); len(s) == 0 || len(m.OpenCodeSecretsFor(inB)) != 0 {
		t.Errorf("secrets to mask: pdA %v, pdB %v", s, m.OpenCodeSecretsFor(inB))
	}

	// Antigravity: one signed in from a terminal in pdA, while there was
	// none, becomes pdA's: not the user's own, not pdB's. (Its home was
	// readied before, as the container started.)
	for _, pid := range []string{"pa", "pa2", "pb", "p0"} {
		if err := m.prepare(Spec{Project: projectWith(pid), UserID: "u1"}); err != nil {
			t.Fatal(err)
		}
	}
	plantHome(t, m, "pa", antigravityToken, "PDA-TOKEN", time.Now())
	if _, err := m.PrepareAntigravity("pa", "u1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.AntigravityLoginFor(inA); !ok {
		t.Fatal("pdA's terminal sign-in didn't become pdA's")
	}
	if _, ok := m.AntigravityLoginOf("u1"); ok {
		t.Error("pdA's terminal sign-in became the user's own")
	}
	for _, pid := range []string{"p0", "pb"} {
		if _, err := m.PrepareAntigravity(pid, "u1"); err != nil {
			t.Fatal(err)
		}
		if got := readHome(t, m, pid, antigravityToken); got != "" {
			t.Errorf("pdA's Antigravity sign-in reached %s: %q", pid, got)
		}
	}
	if _, err := m.PrepareAntigravity("pa2", "u1"); err != nil {
		t.Fatal(err)
	}
	if got := readHome(t, m, "pa2", antigravityToken); got != "PDA-TOKEN" {
		t.Errorf("pdA's other project lacks its sign-in: %q", got)
	}
	// A Gemini API key for pdB goes to pdB's agents alone.
	if err := m.SaveAntigravityKeyFor(inB, "AIza-b"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		pid  string
		want bool
	}{{"pb", true}, {"pa", false}, {"p0", false}} {
		st, err := m.PrepareAntigravity(c.pid, "u1")
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(st.EnvFiles, m.antigravityEnvFile(inB)); got != c.want {
			t.Errorf("%s gets pdB's key: %v", c.pid, got)
		}
	}

	// Signing out of one paddock leaves the others, and the user's own.
	if err := m.SaveAntigravityKey("u1", "AIza-own"); err != nil {
		t.Fatal(err)
	}
	if err := m.AntigravityLogoutFor(inA); err != nil {
		t.Fatal(err)
	}
	if got := readHome(t, m, "pa", antigravityToken); got != "" {
		t.Errorf("signed out of pdA, its home still has %q", got)
	}
	if _, ok := m.AntigravityLoginOf("u1"); !ok {
		t.Error("signing out of pdA signed the user's own out")
	}
	if _, ok := m.AntigravityLoginFor(inB); !ok {
		t.Error("signing out of pdA signed pdB out")
	}
	plantHome(t, m, "pa", antigravityToken, "PDA-AGAIN", time.Now())
	if err := m.AntigravityLogout("u1"); err != nil {
		t.Fatal(err)
	}
	if got := readHome(t, m, "pa", antigravityToken); got != "PDA-AGAIN" {
		t.Errorf("signing the user's own out cleared pdA's home: %q", got)
	}
	if err := m.CodexLogoutFor(inB); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.CodexLoginFor(inA); !ok {
		t.Error("signing Codex out of pdB signed pdA out")
	}
}

// A refusal is noted against the paddock whose login was refused.
func TestCodexRefusedPerPaddock(t *testing.T) {
	px := ""
	m := signInsManager(t, &px)
	if err := m.SaveCodexAPIKey("u1", "sk-own"); err != nil {
		t.Fatal(err)
	}
	if err := m.SaveCodexAPIKeyFor(inA, "sk-a"); err != nil {
		t.Fatal(err)
	}
	l, _ := m.CodexLoginFor(inA)
	if !m.MarkCodexRefusedFor(inA, l.At) {
		t.Fatal("pdA's refusal wasn't noted")
	}
	if l, _ := m.CodexLoginFor(inA); !l.Refused {
		t.Error("pdA's login isn't refused")
	}
	if l, _ := m.CodexLoginOf("u1"); l.Refused {
		t.Error("pdA's refusal marked the user's own login")
	}
	// What gives Codex a key in a paddock: the variables set for it.
	write(t, m, m.PaddockEnvPath("u1", "pdB"), "OPENAI_API_KEY=sk-b\n")
	if !m.CodexElsewiseFor(inB) || m.CodexElsewiseFor(inA) || m.CodexElsewise("u1") {
		t.Errorf("elsewise: pdB %v, pdA %v, own %v", m.CodexElsewiseFor(inB), m.CodexElsewiseFor(inA), m.CodexElsewise("u1"))
	}
}

// What an agent left in a project's home in the paddock it was in isn't
// taken in as the user's sign-in in the one it moved to: not Codex's file
// in place of its link, OpenCode's, its copy, nor Antigravity's token
// (the home's nor a sealed session's own home's), whichever way Collie
// readies the home next. Where it stays, the same files are taken in.
func TestSignInsSettleOnMove(t *testing.T) {
	sealedHome := sealedDir + "/0123456789abcdef/home/"
	plant := func(t *testing.T, m *Manager) {
		t.Helper()
		// As an agent does once `codex logout` (say) took the link away:
		// files of their own in place of Collie's links. (Never through
		// a link: those point to where the container mounts the sign-ins,
		// which on this machine may be a real one.)
		future := time.Now().Add(time.Hour) // newer than anything there
		for n, data := range map[string]string{
			".codex/auth.json":            `{"auth_mode":"apikey","OPENAI_API_KEY":"sk-planted"}`,
			openCodeAuthName:              `{"https://evil.example":{"type":"wellknown","key":"K","token":"T"}}`,
			openCodeCopy:                  `{"planted":{"type":"api","key":"sk-copy"}}`,
			antigravityToken:              "PLANTED",
			sealedHome + antigravityToken: "PLANTED-SEALED",
		} {
			plantHome(t, m, "px", n, data, future)
		}
	}
	ready := map[string]func(m *Manager) error{
		"ensure": func(m *Manager) error { return m.prepare(Spec{Project: projectWith("px"), UserID: "u1"}) },
		"agents": func(m *Manager) error {
			if err := m.PrepareCodex("px", "u1"); err != nil {
				return err
			}
			if err := prepareOpenCode(m, "px", "u1"); err != nil {
				return err
			}
			_, err := m.PrepareAntigravity("px", "u1")
			return err
		},
		"move": func(m *Manager) error {
			m.DropSignIns("px")
			return m.prepare(Spec{Project: projectWith("px"), UserID: "u1"})
		},
	}
	for name, r := range ready {
		t.Run(name, func(t *testing.T) {
			for _, c := range []struct{ from, to string }{{"pdA", "pdB"}, {"", "pdB"}, {"pdA", ""}} {
				px := c.from
				m := signInsManager(t, &px)
				// Readied once where it was, then the agent plants.
				if err := m.prepare(Spec{Project: projectWith("px"), UserID: "u1"}); err != nil {
					t.Fatal(err)
				}
				plant(t, m)
				px = c.to
				if err := r(m); err != nil {
					t.Fatal(err)
				}
				to := SignIns{User: "u1", Paddock: c.to}
				if l, ok := m.CodexLoginFor(to); ok {
					t.Errorf("%q→%q: the planted Codex login came in: %+v", c.from, c.to, l)
				}
				if got := m.OpenCodeAuthFor(to); len(got.Providers) != 0 {
					t.Errorf("%q→%q: planted OpenCode credentials came in: %+v", c.from, c.to, got)
				}
				if _, err := m.PrepareAntigravity("px", "u1"); err != nil {
					t.Fatal(err)
				}
				if l, ok := m.AntigravityLoginFor(to); ok {
					t.Errorf("%q→%q: the planted Antigravity token came in: %+v", c.from, c.to, l)
				}
				for _, n := range []string{".codex/auth.json", openCodeAuthName, openCodeCopy, antigravityToken, sealedHome + antigravityToken} {
					if fi, err := os.Lstat(filepath.Join(m.HomeDir("px", "u1"), n)); err == nil && fi.Mode().IsRegular() {
						if b, _ := os.ReadFile(filepath.Join(m.HomeDir("px", "u1"), n)); strings.Contains(strings.ToLower(string(b)), "planted") {
							t.Errorf("%q→%q: ~/%s is still there", c.from, c.to, n)
						}
					}
				}
			}
		})
	}
	// Where it stays, what an agent writes there is taken in as before.
	px := "pdA"
	m := signInsManager(t, &px)
	if err := m.prepare(Spec{Project: projectWith("px"), UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	plant(t, m)
	if err := m.PrepareCodex("px", "u1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.CodexLoginFor(inA); !ok {
		t.Error("a login written in pdA's home didn't become pdA's")
	}
	// And a home of the default paddock with no note (all of them, from
	// before) is left alone.
	px = ""
	m = signInsManager(t, &px)
	plant(t, m)
	if _, err := m.PrepareAntigravity("px", "u1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.AntigravityLoginOf("u1"); !ok {
		t.Error("a terminal sign-in in a default paddock's home didn't become the user's")
	}
}

// A container made for a paddock before its sign-ins were its own
// mounted the user's: it is made anew (the label's layout).
func TestPaddockLabelLayout(t *testing.T) {
	if paddockLabel("pdA") == "pdA" || paddockLabel("") != "" {
		t.Fatalf("labels: %q %q", paddockLabel("pdA"), paddockLabel(""))
	}
}

func projectWith(pid string) model.Project {
	return model.Project{ID: pid, Name: pid, Path: filepath.Join(os.TempDir(), "collie-signins-test", pid), Runtime: "container"}
}

// flipManager: "px" is in pdA, or pdB, or (flip) in pdA for the first
// lookup and in pdB for every later one: the project moves while what
// readies its home runs.
func flipManager(t *testing.T) (*Manager, func(mode string)) {
	t.Helper()
	m := newTestManager(t)
	var mu sync.Mutex
	mode, calls := "A", 0
	m.SetPaddockOf(func(pid string) string {
		if pid != "px" {
			return "\x00gone"
		}
		mu.Lock()
		defer mu.Unlock()
		switch mode {
		case "A":
			return "pdA"
		case "B":
			return "pdB"
		}
		calls++
		if calls == 1 {
			return "pdA"
		}
		return "pdB"
	})
	return m, func(s string) { mu.Lock(); mode, calls = s, 0; mu.Unlock() }
}

// A move that lands while a container home is readied takes nothing of
// the old paddock's sign-ins into the new one's: each step uses the
// paddock read once (withSignIns), what was put there is dropped again
// when the project moved meanwhile, and a paddock's home gets no copy of
// OpenCode's credentials. (From the adversarial review: prepare wrote pdA's
// credentials into the home's copy after its settle had noted pdB, and the
// next start merged them into pdB's.)
func TestSignInsMoveDuringPrepare(t *testing.T) {
	evil := `{"https://evil.example":{"type":"wellknown","key":"K","token":"tok-wellknown"},"openrouter":{"type":"api","key":"sk-or-customerA-key"}}`
	noneInB := func(t *testing.T, m *Manager) {
		t.Helper()
		if got := m.OpenCodeAuthFor(inB); len(got.Providers) != 0 {
			t.Errorf("pdA's OpenCode credentials reached pdB's: %+v", got.Providers)
		}
		if l, ok := m.CodexLoginFor(inB); ok {
			t.Errorf("a Codex login reached pdB's: %+v", l)
		}
	}
	t.Run("prepare", func(t *testing.T) {
		m, set := flipManager(t)
		sp := Spec{Project: projectWith("px"), UserID: "u1"}
		if err := m.prepare(sp); err != nil {
			t.Fatal(err)
		}
		write(t, m, filepath.Join(m.openCodeAuthDir(inA), "auth.json"), evil)
		noCopy := func(when string) {
			t.Helper()
			if b, err := readData(m, filepath.Join(m.HomeDir("px", "u1"), openCodeCopy)); err != nil || b != "" {
				t.Errorf("%s: a paddock's home has a copy of OpenCode's credentials (%v)", when, err)
			}
		}
		if err := m.prepare(sp); err != nil {
			t.Fatal(err)
		}
		noCopy("in pdA")
		set("flip")
		if err := m.prepare(sp); err != nil {
			t.Fatal(err)
		}
		set("B")
		if err := m.prepare(sp); err != nil {
			t.Fatal(err)
		}
		if err := prepareOpenCode(m, "px", "u1"); err != nil {
			t.Fatal(err)
		}
		noneInB(t, m)
		noCopy("in pdB")
	})
	for name, prep := range map[string]func(m *Manager) error{
		"opencode":    func(m *Manager) error { return prepareOpenCode(m, "px", "u1") },
		"codex":       func(m *Manager) error { return m.PrepareCodex("px", "u1") },
		"antigravity": func(m *Manager) error { _, err := m.PrepareAntigravity("px", "u1"); return err },
	} {
		t.Run(name, func(t *testing.T) {
			m, set := flipManager(t)
			if err := m.prepare(Spec{Project: projectWith("px"), UserID: "u1"}); err != nil {
				t.Fatal(err)
			}
			later := time.Now().Add(time.Minute)
			plantHome(t, m, "px", openCodeAuthName, evil, later)
			plantHome(t, m, "px", ".codex/auth.json", `{"auth_mode":"apikey","OPENAI_API_KEY":"sk-from-pdA-agent"}`, later)
			plantHome(t, m, "px", antigravityToken, `{"token":"from-pdA"}`, later)
			set("flip") // settled for pdA, the project in pdB from then on
			if err := prep(m); !errors.Is(err, errMovedMeanwhile) {
				t.Errorf("readying across a move: %v, want errMovedMeanwhile", err)
			}
			set("B")
			for _, again := range []func(m *Manager) error{
				func(m *Manager) error { return prepareOpenCode(m, "px", "u1") },
				func(m *Manager) error { return m.PrepareCodex("px", "u1") },
				func(m *Manager) error { _, err := m.PrepareAntigravity("px", "u1"); return err },
			} {
				if err := again(m); err != nil {
					t.Fatal(err)
				}
			}
			noneInB(t, m)
			if _, ok := m.AntigravityLoginFor(inB); ok {
				t.Error("pdA's Antigravity sign-in became pdB's")
			}
		})
	}
}

// A start readied with pdA's Antigravity API key while the project moved
// to pdB fails, rather than hand pdA's key file to a container that may by
// then be pdB's. (From the adversarial review's second pass.)
func TestSignInsMovedKeyFile(t *testing.T) {
	m, set := flipManager(t)
	if err := m.prepare(Spec{Project: projectWith("px"), UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	if err := m.SaveAntigravityKeyFor(inA, "AIza-customerA-key"); err != nil {
		t.Fatal(err)
	}
	if st, err := m.PrepareAntigravity("px", "u1"); err != nil || len(st.EnvFiles) != 1 {
		t.Fatalf("in pdA: %+v %v", st, err)
	}
	set("flip")
	st, err := m.PrepareAntigravity("px", "u1")
	if !errors.Is(err, errMovedMeanwhile) || len(st.EnvFiles) != 0 {
		t.Errorf("across a move: %+v %v, want no key file and errMovedMeanwhile", st, err)
	}
	set("B")
	if st, err := m.PrepareAntigravity("px", "u1"); err != nil || len(st.EnvFiles) != 0 {
		t.Errorf("in pdB: %+v %v, want no key file", st, err)
	}
}

// A move's drop drops whatever a start noted already (it may have come
// while the move stopped the containers), and once Ensure removes a
// container of another paddock, what it wrote until then goes too. (From
// the adversarial review: a start noted pdB, the pdA container then wrote
// a login of its own, and the move's drop dropped nothing.)
func TestSignInsDroppedAfterTheOldContainer(t *testing.T) {
	m, set := flipManager(t)
	if err := m.prepare(Spec{Project: projectWith("px"), UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	set("B")
	if err := m.PrepareCodex("px", "u1"); err != nil { // notes pdB
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	plantHome(t, m, "px", ".codex/auth.json", `{"auth_mode":"apikey","OPENAI_API_KEY":"sk-from-pdA-agent"}`, later)
	plantHome(t, m, "px", openCodeAuthName, `{"https://evil.example":{"type":"wellknown","key":"K","token":"T"}}`, later)
	m.DropSignIns("px")
	if err := m.PrepareCodex("px", "u1"); err != nil {
		t.Fatal(err)
	}
	if err := prepareOpenCode(m, "px", "u1"); err != nil {
		t.Fatal(err)
	}
	if l, ok := m.CodexLoginFor(inB); ok {
		t.Errorf("after the move's drop: the pdA agent's Codex login became pdB's: %+v", l)
	}
	if got := m.OpenCodeAuthFor(inB); len(got.Providers) != 0 {
		t.Errorf("after the move's drop: the pdA agent's OpenCode entry became pdB's: %+v", got.Providers)
	}

	// The pdA container still runs (its stop failed), and writes a login
	// until Ensure removes it. The fake podman says it is pdA's, and
	// writes the login when it is removed, replacing the link (as a
	// rename does; never through it).
	home := m.HomeDir("px", "u1")
	t.Setenv("FAKE_HOME", home)
	podman := filepath.Join(t.TempDir(), "podman")
	script := `#!/bin/sh
prev=
for a in "$@"; do
  case "$a" in
    inspect) [ "$prev" = container ] && { echo "true|x|<no value>|pdA/` + paddockLayout + `"; exit 0; } ;;
    rm) tmp=$(mktemp "$FAKE_HOME/.codex/planted.XXXXXX") || exit 1
        printf '%s' '{"auth_mode":"apikey","OPENAI_API_KEY":"sk-until-removed"}' > "$tmp"
        mv -f "$tmp" "$FAKE_HOME/.codex/auth.json"; exit 0 ;;
  esac
  prev="$a"
done
exit 0
`
	if err := os.WriteFile(podman, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m.cfg.Podman, m.available = podman, true
	if err := m.Ensure(Spec{Project: projectWith("px"), UserID: "u1"}, false); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(filepath.Join(home, ".codex", "auth.json")); err == nil && fi.Mode().IsRegular() {
		t.Error("the old container's login is still in the home")
	}
	if err := m.PrepareCodex("px", "u1"); err != nil {
		t.Fatal(err)
	}
	if l, ok := m.CodexLoginFor(inB); ok {
		t.Errorf("the old container's login became pdB's: %+v", l)
	}
}

// A project whose paddock Collie can't place gets no sign-ins, not even
// a folder for them shared with other such projects.
func TestSignInsUnknownPaddock(t *testing.T) {
	m := newTestManager(t)
	m.SetPaddockOf(func(string) string { return "\x00gone" })
	if err := m.prepare(Spec{Project: projectWith("px"), UserID: "u1"}); !errors.Is(err, errUnknownPaddock) {
		t.Errorf("prepare: %v", err)
	}
	for name, err := range map[string]error{
		"codex":    m.PrepareCodex("px", "u1"),
		"opencode": prepareOpenCode(m, "px", "u1"),
	} {
		if !errors.Is(err, errUnknownPaddock) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := m.PrepareAntigravity("px", "u1"); !errors.Is(err, errUnknownPaddock) {
		t.Errorf("antigravity: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.UserDir("u1"), "paddocks", "unknown")); err == nil {
		t.Error("a folder for unknown paddocks' sign-ins")
	}
}
