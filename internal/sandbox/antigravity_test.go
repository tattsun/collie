package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func readHome(t *testing.T, m *Manager, projectID, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(m.HomeDir(projectID, "u1"), name))
	if err != nil {
		return ""
	}
	return string(b)
}

func writeHome(t *testing.T, m *Manager, projectID, name, data string) {
	t.Helper()
	p := filepath.Join(m.HomeDir(projectID, "u1"), name)
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAntigravityGoogleSignIn(t *testing.T) {
	m := newTestManager(t)
	if _, ok := m.AntigravityLoginOf("u1"); ok {
		t.Fatal("signed in from the start")
	}
	// `agy acp --login` in the Home container wrote a sign-in there.
	since := time.Now()
	if err := m.AdoptAntigravitySignIn("home", "u1", since); err == nil {
		t.Fatal("adopted a sign-in Antigravity never wrote")
	}
	writeHome(t, m, "home", antigravityToken, "TOKEN-1")
	writeHome(t, m, "home", antigravityScope, "SCOPE")
	if err := m.AdoptAntigravitySignIn("home", "u1", since); err != nil {
		t.Fatal(err)
	}
	l, ok := m.AntigravityLoginOf("u1")
	if !ok || l.Kind != "google" || l.At == 0 {
		t.Fatalf("login = %+v, %v", l, ok)
	}

	// Another project gets it, with the method to use.
	st, err := m.PrepareAntigravity("pb", "u1")
	if err != nil {
		t.Fatal(err)
	}
	if st.AuthMethod != "" || len(st.EnvFiles) != 0 || st.At != l.At {
		t.Fatalf("start = %+v", st)
	}
	if got := readHome(t, m, "pb", antigravityToken); got != "TOKEN-1" {
		t.Fatalf("token in pb = %q", got)
	}
	if got := readHome(t, m, "pb", antigravityScope); got != "SCOPE" {
		t.Fatalf("scope in pb = %q", got)
	}
	if got := readHome(t, m, "pb", antigravityState); !strings.Contains(got, AntigravityMethodGoogle) {
		t.Fatalf("state in pb = %q", got)
	}
	// Antigravity renews the token there: the next start leaves it.
	writeHome(t, m, "pb", antigravityToken, "TOKEN-1-renewed")
	if _, err := m.PrepareAntigravity("pb", "u1"); err != nil {
		t.Fatal(err)
	}
	if got := readHome(t, m, "pb", antigravityToken); got != "TOKEN-1-renewed" {
		t.Fatalf("token in pb = %q, want the renewed one kept", got)
	}

	// Signing out removes it everywhere, a terminal's sign-in too.
	writeHome(t, m, "pc", antigravityToken, "TERMINAL")
	if err := m.AntigravityLogout("u1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.AntigravityLoginOf("u1"); ok {
		t.Fatal("still signed in")
	}
	for _, p := range []string{"home", "pb", "pc"} {
		for _, f := range []string{antigravityToken, antigravityScope, antigravityState} {
			if got := readHome(t, m, p, f); got != "" {
				t.Fatalf("%s/%s is still there: %q", p, f, got)
			}
		}
		if got := readHome(t, m, p, antigravityMarker); !strings.HasPrefix(got, antigravitySignedOut) {
			t.Fatalf("%s: marker = %q", p, got)
		}
	}

	// An Antigravity still running in pb then renews its token there: it
	// doesn't sign the user in again.
	writeHome(t, m, "pb", antigravityToken, "TOKEN-1-renewed-again")
	if st, err := m.PrepareAntigravity("pb", "u1"); err != nil || st.Adopted {
		t.Fatalf("start = %+v, %v", st, err)
	}
	if _, ok := m.AntigravityLoginOf("u1"); ok {
		t.Fatal("signed in again by a renewed token")
	}
	if got := readHome(t, m, "pb", antigravityToken); got != "" {
		t.Fatalf("renewed token in pb = %q", got)
	}
	// A sign-in made in a terminal there later does.
	writeHome(t, m, "pb", antigravityToken, "TERMINAL-2")
	later := time.Now().Add(2 * antigravityLeftover)
	os.Chtimes(filepath.Join(m.HomeDir("pb", "u1"), antigravityToken), later, later)
	if st, err := m.PrepareAntigravity("pb", "u1"); err != nil || !st.Adopted {
		t.Fatalf("start = %+v, %v", st, err)
	}
	// Homes that never had one aren't touched.
	os.MkdirAll(m.HomeDir("pd", "u1"), 0o700)
	if err := m.AntigravityLogout("u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(m.HomeDir("pd", "u1"), ".gemini")); err == nil {
		t.Fatal("signing out wrote into a home without Antigravity")
	}
}

// Sign-ins written at once: one of them holds, whole.
func TestAntigravityWritesAtOnce(t *testing.T) {
	m := newTestManager(t)
	errs := make(chan error, 8)
	for i := range 8 {
		go func() { errs <- m.SaveAntigravityKey("u1", fmt.Sprintf("AIza-%d", i)) }()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if l, ok := m.AntigravityLoginOf("u1"); !ok || l.Kind != "apiKey" {
		t.Fatalf("login = %+v, %v", l, ok)
	}
	left, _ := filepath.Glob(filepath.Join(m.UserDir("u1"), "antigravity-auth.*"))
	if len(left) != 0 {
		t.Fatalf("left over: %v", left)
	}
}

// A sign-in made in a terminal while the user has none becomes theirs.
func TestAntigravityTerminalSignIn(t *testing.T) {
	m := newTestManager(t)
	writeHome(t, m, "pa", antigravityToken, "TERMINAL")
	writeHome(t, m, "pa", antigravityState, `{"methodId":"gemini-api-key"}`)
	if _, err := m.PrepareAntigravity("pa", "u1"); err != nil {
		t.Fatal(err)
	}
	if l, ok := m.AntigravityLoginOf("u1"); !ok || l.Kind != "google" {
		t.Fatalf("login = %+v, %v", l, ok)
	}
	if got := readHome(t, m, "pa", antigravityState); !strings.Contains(got, AntigravityMethodGoogle) {
		t.Fatalf("state in pa = %q, want Google's", got)
	}
	if _, err := m.PrepareAntigravity("pb", "u1"); err != nil {
		t.Fatal(err)
	}
	if got := readHome(t, m, "pb", antigravityToken); got != "TERMINAL" {
		t.Fatalf("token in pb = %q", got)
	}
}

// Where the users' sign-ins are copies of another server's, one made in a
// terminal stays with its home.
func TestAntigravityTerminalSignInOnCopies(t *testing.T) {
	m := newTestManager(t)
	m.SignInsAreCopies()
	writeHome(t, m, "pa", antigravityToken, "TERMINAL")
	if st, err := m.PrepareAntigravity("pa", "u1"); err != nil || st.Adopted {
		t.Fatalf("start = %+v, %v", st, err)
	}
	if _, ok := m.AntigravityLoginOf("u1"); ok {
		t.Fatal("adopted")
	}
	if got := readHome(t, m, "pa", antigravityToken); got != "TERMINAL" {
		t.Fatalf("token in pa = %q", got)
	}
	if _, err := m.PrepareAntigravity("pb", "u1"); err != nil {
		t.Fatal(err)
	}
	if got := readHome(t, m, "pb", antigravityToken); got != "" {
		t.Fatalf("token in pb = %q", got)
	}
}

func TestAntigravityAPIKey(t *testing.T) {
	m := newTestManager(t)
	// No key anywhere: nothing to ask for.
	if st, err := m.PrepareAntigravity("pa", "u1"); err != nil || st.AuthMethod != "" {
		t.Fatalf("start = %+v, %v", st, err)
	}
	// One in their own environment.
	os.MkdirAll(m.UserDir("u1"), 0o700)
	os.WriteFile(m.UserEnvPath("u1"), []byte("GEMINI_API_KEY=AIza-env\n"), 0o600)
	if !m.AntigravityElsewise("u1") {
		t.Fatal("elsewise = false with GEMINI_API_KEY")
	}
	if st, _ := m.PrepareAntigravity("pa", "u1"); st.AuthMethod != AntigravityMethodKey || len(st.EnvFiles) != 0 {
		t.Fatalf("start = %+v", st)
	}

	writeHome(t, m, "pa", antigravityToken, "OLD")
	writeHome(t, m, "pa", antigravityMarker, "google-1")
	if err := m.SaveAntigravityKey("u1", "bad key"); err == nil {
		t.Fatal("took a key with a space")
	}
	if err := m.SaveAntigravityKey("u1", "AIza-saved"); err != nil {
		t.Fatal(err)
	}
	if l, ok := m.AntigravityLoginOf("u1"); !ok || l.Kind != "apiKey" {
		t.Fatalf("login = %+v, %v", l, ok)
	}
	st, err := m.PrepareAntigravity("pa", "u1")
	if err != nil {
		t.Fatal(err)
	}
	if st.AuthMethod != AntigravityMethodKey || !slices.Equal(st.EnvFiles, []string{m.antigravityEnvFile("u1")}) {
		t.Fatalf("start = %+v", st)
	}
	if b, _ := os.ReadFile(st.EnvFiles[0]); string(b) != "GEMINI_API_KEY=AIza-saved\n" {
		t.Fatalf("env file = %q", b)
	}
	if got := readHome(t, m, "pa", antigravityToken); got != "" {
		t.Fatalf("Google's token is still there with a key: %q", got)
	}
	if got := readHome(t, m, "pa", antigravityState); !strings.Contains(got, AntigravityMethodKey) {
		t.Fatalf("state = %q", got)
	}
	if sec := m.AntigravitySecrets("u1"); len(sec) != 1 || sec[0][1] != "AIza-saved" {
		t.Fatalf("secrets = %v", sec)
	}

	// The env file goes to the agent's exec only, after the user's own.
	m.cfg.Podman = "podman"
	argv, _ := m.ExecWith("pa", "u1", "/w", "x", st.EnvFiles, []string{"agy", "acp"})
	files := []string{}
	for i, a := range argv {
		if a == "--env-file" {
			files = append(files, argv[i+1])
		}
		if strings.Contains(a, "AIza-saved") {
			t.Fatalf("the key is on the command line: %v", argv)
		}
	}
	if len(files) < 2 || files[len(files)-1] != st.EnvFiles[0] || !slices.Contains(files, m.UserEnvPath("u1")) {
		t.Fatalf("env files = %v", files)
	}
	argv, _ = m.Exec("pa", "u1", "/w", "y", false, nil, []string{"bash"})
	if slices.Contains(argv, st.EnvFiles[0]) {
		t.Fatal("a plain exec gets Antigravity's key")
	}
}

// A sealed session's own home gets the user's sign-in too, keeps the token
// Antigravity renews there, and loses it when they sign out. What its
// agent put in its folder doesn't lead signing out elsewhere.
func TestSealedAntigravity(t *testing.T) {
	m := newTestManager(t)
	sealed := sealedDir + "/s1/home/"
	open := func(t *testing.T) *os.Root {
		t.Helper()
		dir := filepath.Join(m.HomeDir("pa", "u1"), sealed)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		r, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Close() })
		return r
	}
	// Not signed in: nothing there.
	if err := m.prepareAntigravityIn(open(t), "u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(m.HomeDir("pa", "u1"), sealed, ".gemini")); err == nil {
		t.Fatal("wrote into a sealed home without a sign-in")
	}

	writeHome(t, m, "home", antigravityToken, "TOKEN-1")
	if err := m.AdoptAntigravitySignIn("home", "u1", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := m.prepareAntigravityIn(open(t), "u1"); err != nil {
		t.Fatal(err)
	}
	if got := readHome(t, m, "pa", sealed+antigravityToken); got != "TOKEN-1" {
		t.Fatalf("token = %q", got)
	}
	if got := readHome(t, m, "pa", sealed+antigravityState); !strings.Contains(got, AntigravityMethodGoogle) {
		t.Fatalf("state = %q", got)
	}
	// Not the container's own home.
	if got := readHome(t, m, "pa", antigravityToken); got != "" {
		t.Fatalf("token in the container's home = %q", got)
	}
	writeHome(t, m, "pa", sealed+antigravityToken, "TOKEN-1-renewed")
	if err := m.prepareAntigravityIn(open(t), "u1"); err != nil {
		t.Fatal(err)
	}
	if got := readHome(t, m, "pa", sealed+antigravityToken); got != "TOKEN-1-renewed" {
		t.Fatalf("token = %q, want the renewed one kept", got)
	}

	// A folder linked in among the sealed sessions' is passed over.
	other := t.TempDir()
	if err := os.MkdirAll(filepath.Join(other, "home", filepath.Dir(antigravityToken)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "home", antigravityToken), []byte("OTHER"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(m.HomeDir("pa", "u1"), sealedDir, "s2")); err != nil {
		t.Fatal(err)
	}
	if err := m.AntigravityLogout("u1"); err != nil {
		t.Fatal(err)
	}
	if got := readHome(t, m, "pa", sealed+antigravityToken); got != "" {
		t.Fatalf("token after signing out = %q", got)
	}
	if got := readHome(t, m, "pa", sealed+antigravityMarker); !strings.HasPrefix(got, antigravitySignedOut) {
		t.Fatalf("marker = %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(other, "home", antigravityToken)); string(b) != "OTHER" {
		t.Fatalf("followed the link: %q", b)
	}

	// Signed out, a token there (an Antigravity still running) goes at
	// the next start, and doesn't sign the user in.
	writeHome(t, m, "pa", sealed+antigravityToken, "LEFT")
	if err := m.prepareAntigravityIn(open(t), "u1"); err != nil {
		t.Fatal(err)
	}
	if got := readHome(t, m, "pa", sealed+antigravityToken); got != "" {
		t.Fatalf("token = %q", got)
	}
	if _, ok := m.AntigravityLoginOf("u1"); ok {
		t.Fatal("signed in from a sealed home")
	}

	// A Gemini API key: the method for it, no token.
	if err := m.SaveAntigravityKey("u1", "AIza-1"); err != nil {
		t.Fatal(err)
	}
	if err := m.prepareAntigravityIn(open(t), "u1"); err != nil {
		t.Fatal(err)
	}
	if got := readHome(t, m, "pa", sealed+antigravityState); !strings.Contains(got, AntigravityMethodKey) {
		t.Fatalf("state = %q", got)
	}
	if got := readHome(t, m, "pa", sealed+antigravityToken); got != "" {
		t.Fatalf("token = %q", got)
	}
}
