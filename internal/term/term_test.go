package term

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/testguard"
)

func TestMain(m *testing.M) { os.Exit(testguard.Run(m)) }

// A shell that prints a query (the background color, OSC 11) whenever it
// reads a line, with the line's text.
func queryShell(t *testing.T) (*Manager, *Term) {
	t.Helper()
	m := NewManager()
	tt, err := m.Create(Spec{Cwd: t.TempDir(), Cols: 80, Rows: 24,
		Argv: []string{"sh", "-c", `stty -echo; printf 'start\033]11;?\007\n'; while read l; do printf '%s\033]11;?\007\n' "$l"; done`}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tt.Close)
	return m, tt
}

// printed is all of what queryShell's shell prints for a line it reads. Wait
// for all of it before attaching or detaching: the terminal can get its end
// separately, and that would count as printed after.
func printed(text string) string { return text + "\x1b]11;?\a\r\n" }

// waitFor reads ch until what it got holds want.
func waitFor(t *testing.T, ch chan []byte, want string) {
	t.Helper()
	got := ""
	deadline := time.After(10 * time.Second)
	for !strings.Contains(got, want) {
		select {
		case b, ok := <-ch:
			if !ok {
				t.Fatalf("closed before %q; got %q", want, got)
			}
			got += string(b)
		case <-deadline:
			t.Fatalf("no %q; got %q", want, got)
		}
	}
}

// waitBuf waits until the scrollback holds want.
func waitBuf(t *testing.T, tt *Term, want string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		tt.mu.Lock()
		got := string(tt.buf)
		tt.mu.Unlock()
		if strings.Contains(got, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %q in %q", want, got)
		}
	}
}

func TestAttachSplitsWhatATerminalHasSeen(t *testing.T) {
	_, tt := queryShell(t)
	waitBuf(t, tt, printed("start"))

	// Nothing was attached when the shell started: no terminal has answered
	// its query, so all of it comes as new output.
	seen, unseen, ch, detach := tt.Attach()
	if len(seen) != 0 || !strings.Contains(string(unseen), "start\x1b]11;?") {
		t.Fatalf("first attach: seen %q, unseen %q", seen, unseen)
	}
	// Printed while attached: shown to that terminal.
	if err := tt.Write([]byte("shown\n")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ch, printed("shown"))
	detach()

	// Printed after it left: nobody has seen it.
	if err := tt.Write([]byte("missed\n")); err != nil {
		t.Fatal(err)
	}
	waitBuf(t, tt, printed("missed"))
	seen, unseen, _, detach = tt.Attach()
	if s := string(seen); !strings.Contains(s, "start") || !strings.Contains(s, "shown") || strings.Contains(s, "missed") {
		t.Fatalf("second attach: seen %q", s)
	}
	if u := string(unseen); !strings.HasPrefix(u, "missed\x1b]11;?") {
		t.Fatalf("second attach: unseen %q", u)
	}
	detach()

	// That attach was given it: the next one has seen everything.
	seen, unseen, _, detach = tt.Attach()
	defer detach()
	if !strings.Contains(string(seen), "missed") || len(unseen) != 0 {
		t.Fatalf("third attach: seen %q, unseen %q", seen, unseen)
	}
}

func TestWatchIsNotATerminal(t *testing.T) {
	_, tt := queryShell(t)
	waitBuf(t, tt, "start")

	// The sign-in's watcher reads everything but answers nothing.
	all, ch, unwatch := tt.Watch()
	defer unwatch()
	if !strings.Contains(string(all), "start") {
		t.Fatalf("watch: %q", all)
	}
	if err := tt.Write([]byte("watched\n")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ch, "watched")

	// So a terminal attaching after it still gets all of it as new output.
	seen, unseen, _, detach := tt.Attach()
	defer detach()
	if len(seen) != 0 || !strings.Contains(string(unseen), "start") || !strings.Contains(string(unseen), "watched") {
		t.Fatalf("attach after watch: seen %q, unseen %q", seen, unseen)
	}
}

func TestUnseenStaysWithinTheScrollback(t *testing.T) {
	_, tt := queryShell(t)
	waitBuf(t, tt, "start")
	// Far more than the scrollback keeps, with nothing attached.
	line := strings.Repeat("x", 1000)
	for i := 0; i < scrollback/1000+100; i++ {
		if err := tt.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Write([]byte("end\n")); err != nil {
		t.Fatal(err)
	}
	waitBuf(t, tt, "end")
	seen, unseen, _, detach := tt.Attach()
	defer detach()
	if len(seen) != 0 || len(unseen) > scrollback || !strings.Contains(string(unseen), "end") {
		t.Fatalf("seen %d bytes, unseen %d", len(seen), len(unseen))
	}
}
