package agent

import (
	"errors"
	"strings"
	"sync"
	"time"
)

// AntigravityLogin drives `agy acp --login`, Antigravity's sign-in with
// Google: it prints the Google page to open, reads the code that the page
// Google sends the person on to shows, and writes the sign-in into its
// home. Collie runs it in the user's Home container (cfg.Wrap).
type AntigravityLogin struct {
	p   *proc
	url chan string

	mu   sync.Mutex
	last string // the last line it printed: why it failed
}

// StartAntigravityLogin starts the sign-in.
func StartAntigravityLogin(cfg Config) (*AntigravityLogin, error) {
	l := &AntigravityLogin{url: make(chan string, 1)}
	p, err := startProc(cfg, cfg.Bin, []string{"acp", "--login"}, l.onLine)
	if err != nil {
		return nil, err
	}
	l.p = p
	return l, nil
}

func (l *AntigravityLogin) onLine(line []byte) {
	s := strings.TrimSpace(string(line))
	if s == "" {
		return
	}
	if strings.HasPrefix(s, "https://") && !strings.ContainsAny(s, " \t") {
		select {
		case l.url <- s:
		default:
		}
		return
	}
	l.mu.Lock()
	l.last = clipLine(s, 300)
	l.mu.Unlock()
}

func clipLine(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// URL waits for the page to open.
func (l *AntigravityLogin) URL(timeout time.Duration) (string, error) {
	select {
	case u := <-l.url:
		return u, nil
	case <-l.p.done:
		select {
		case u := <-l.url:
			return u, nil
		default:
		}
		if err := l.Result(); err != nil {
			return "", err
		}
		return "", errors.New("Antigravity stopped before it offered a sign-in page")
	case <-time.After(timeout):
		return "", errors.New("Antigravity offered no sign-in page in time")
	}
}

// Code gives it the code (or the address of the page Google sent the
// person on to), as typed in.
func (l *AntigravityLogin) Code(code string) error {
	l.p.wmu.Lock()
	defer l.p.wmu.Unlock()
	select {
	case <-l.p.done:
		return errors.New("Antigravity has stopped")
	default:
	}
	_, err := l.p.stdin.Write([]byte(code + "\n"))
	return err
}

// Exited is closed once it has exited.
func (l *AntigravityLogin) Exited() <-chan struct{} { return l.p.done }

// Result is how it ended, once it has exited: nil if it signed in.
func (l *AntigravityLogin) Result() error {
	if l.p.err == nil && l.p.fault == nil {
		return nil
	}
	l.mu.Lock()
	last := l.last
	l.mu.Unlock()
	if last != "" {
		return errors.New(last)
	}
	if e := l.p.exitError(); e != nil {
		return e
	}
	return errors.New("Antigravity didn't sign in")
}

// Close stops it (waiting a few seconds for it at most).
func (l *AntigravityLogin) Close() { l.p.close() }
