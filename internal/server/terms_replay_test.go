package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/term"
)

// A terminal's socket starts with the scrollback some terminal has seen,
// always (empty or not), as its own message: the page reads it without
// answering the queries in it again. What no terminal has seen comes after
// it, as new output, so a program still waiting for its answers gets them.
func TestTermSocketSendsSeenScrollbackFirst(t *testing.T) {
	s := newTestServer(t, Options{})
	if err := s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c1")}, ""); err != nil {
		t.Fatal(err)
	}
	p := model.Project{ID: "tp", Name: "p", Path: t.TempDir(), OwnerUser: s.owner}
	s.m.Store().PutProject(p)
	// Prints a query (the background color) with each line it reads.
	tt, err := s.terms.Create(term.Spec{Cols: 80, Rows: 24, User: s.owner, Project: p.ID, Owner: p.ID, Cwd: p.Path,
		Argv: []string{"sh", "-c", `stty -echo; printf 'start\033]11;?\007\n'; while read l; do printf '%s\033]11;?\007\n' "$l"; done`}})
	if err != nil {
		t.Fatal(err)
	}
	defer tt.Close()
	// printed is all of what it prints for a line it reads.
	printed := func(text string) string { return text + "\x1b]11;?\a\r\n" }
	// left gets one for each socket whose handler returned, having let go of
	// the terminal. The client's Close returns before that, and what's
	// printed in between still counts as shown.
	left := make(chan struct{}, 2)
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.ServeHTTP(w, r)
		left <- struct{}{}
	}))
	defer hs.Close()
	secret, _ := s.users.NewSession(s.owner, "laptop", "")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	dial := func() *websocket.Conn {
		t.Helper()
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http")+"/api/terms/"+tt.ID+"/ws",
			&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {sessionCookie + "=" + secret}, "Origin": {hs.URL}}})
		if err != nil {
			t.Fatal(err)
		}
		return ws
	}
	read := func(ws *websocket.Conn) string {
		t.Helper()
		_, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// readUntil reads messages (after the first) until they hold want.
	readUntil := func(ws *websocket.Conn, want string) string {
		t.Helper()
		got := ""
		for !strings.Contains(got, want) {
			got += read(ws)
		}
		return got
	}

	// No terminal was attached yet: an empty first message, then all of it.
	ws := dial()
	if m := read(ws); m != "" {
		t.Fatalf("first socket's first message: %q", m)
	}
	readUntil(ws, printed("start"))
	if err := ws.Write(ctx, websocket.MessageText, []byte(`{"t":"in","d":"shown\n"}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(ws, printed("shown"))
	ws.Close(websocket.StatusNormalClosure, "")
	select {
	case <-left:
	case <-ctx.Done():
		t.Fatal("the server didn't let go of the terminal")
	}

	// Printed with no terminal attached.
	all, ch, unwatch := tt.Watch()
	defer unwatch()
	if err := tt.Write([]byte("missed\n")); err != nil {
		t.Fatal(err)
	}
	for got := string(all); !strings.Contains(got, printed("missed")); {
		select {
		case b := <-ch:
			got += string(b)
		case <-ctx.Done():
			t.Fatal("no output")
		}
	}

	ws = dial()
	defer ws.Close(websocket.StatusNormalClosure, "")
	m := read(ws)
	if !strings.Contains(m, "start\x1b]11;?") || !strings.Contains(m, "shown\x1b]11;?") || strings.Contains(m, "missed") {
		t.Fatalf("second socket's first message: %q", m)
	}
	if m := read(ws); !strings.HasPrefix(m, "missed\x1b]11;?") {
		t.Fatalf("second socket's second message: %q", m)
	}
}
