package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/preview"
	"github.com/tattsun/collie/internal/session"
)

// fakeElsewhere stands in for a build that runs some sessions on another
// server: "r1" is the owner's there; dialing any of its ports reaches the
// dev server.
type fakeElsewhere struct {
	owner   string
	up      *preview.Upstream
	running bool

	mu    sync.Mutex
	asked []string
	dials int
}

func newFakeElsewhere(owner string, devPort int) *fakeElsewhere {
	f := &fakeElsewhere{owner: owner, running: true}
	var d net.Dialer
	f.up = preview.NewUpstream(func(ctx context.Context, port int) (net.Conn, error) {
		f.mu.Lock()
		f.dials++
		f.mu.Unlock()
		return d.DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", devPort))
	}, func(context.Context) ([]preview.Port, error) {
		return nil, errors.New("the other server lists them")
	}, nil, nil)
	return f
}

func (f *fakeElsewhere) Preview(uid, sid string) (RemotePreview, bool, error) {
	f.mu.Lock()
	f.asked = append(f.asked, sid)
	f.mu.Unlock()
	ports := func(context.Context) ([]PortInfo, bool, error) {
		return []PortInfo{{Port: 5173, Addr: "0.0.0.0", Sessions: []string{sid}, Title: "Remote app"}}, f.running, nil
	}
	switch sid {
	case "r1":
		if uid != f.owner {
			return RemotePreview{}, true, session.ErrNotFound
		}
		return RemotePreview{Target: preview.Target{Key: "elsewhere:r1/" + uid, Upstream: f.up}, Ports: ports}, true, nil
	case "posing":
		// A key of this server's own kind: refused.
		return RemotePreview{Target: preview.Target{Key: "c:p1/" + uid, Upstream: f.up}, Ports: ports}, true, nil
	}
	return RemotePreview{}, false, nil
}

func (f *fakeElsewhere) Keys() []string {
	return []string{"elsewhere:r1/" + f.owner, "c:p1/" + f.owner}
}

// Previews of sessions another server runs go through this server's
// links, origins and sign-in checks; only the connections are the other
// server's.
func TestPreviewElsewhere(t *testing.T) {
	f := newPreviewFixture(t)
	fe := newFakeElsewhere(f.owner, f.dev.port)
	f.opt.PreviewElsewhere = fe
	owner := cookie(hostSessionCookie, f.ownerSess)

	w := f.do("GET", "/api/sessions/r1/ports", "", owner)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"port":5173`) || !strings.Contains(w.Body.String(), `"enabled":true`) ||
		!strings.Contains(w.Body.String(), `"title":"Remote app"`) {
		t.Fatalf("ports: %d %s", w.Code, w.Body)
	}
	fe.running = false
	if w := f.do("GET", "/api/sessions/r1/ports", "", owner); !strings.Contains(w.Body.String(), `"running":false`) {
		t.Fatalf("stopped there: %s", w.Body)
	}
	fe.running = true
	bob := cookie(hostSessionCookie, f.bobSess)
	if w := f.do("GET", "/api/sessions/r1/ports", "", bob); w.Code != http.StatusNotFound {
		t.Fatalf("bob listed the owner's ports there: %d", w.Code)
	}
	if w, _ := f.mint(t, f.bobSess, "r1", 5173); w.Code != http.StatusNotFound {
		t.Fatalf("bob minted a link there: %d", w.Code)
	}
	if w := f.do("GET", "/api/sessions/posing/ports", "", owner); w.Code != http.StatusBadRequest {
		t.Fatalf("a target posing as this server's own: %d %s", w.Code, w.Body)
	}

	// The owner opens it: on this server's preview origin, through the
	// other server's connection.
	_, tok := f.mint(t, f.ownerSess, "r1", 5173)
	if tok == "" {
		t.Fatal("no link")
	}
	c := f.open(t, tok, f.ownerSess)
	w = f.onPreview("GET", "/page", inBrowser(c, f.ownerSess))
	if w.Code != http.StatusOK || w.Body.String() != "hello from /page" {
		t.Fatalf("preview: %d %q", w.Code, w.Body)
	}
	if r := f.dev.lastRequest(); r == nil || r.Header.Get("Cookie") != "" {
		t.Fatal("the request didn't reach the server, or Collie's cookies went along")
	}
	// This server's own sessions are never asked about.
	f.do("GET", "/api/sessions/"+f.sessionID+"/ports", "", owner)
	f.mint(t, f.ownerSess, f.sessionID, f.dev.port)
	fe.mu.Lock()
	dials, asked := fe.dials, slices.Clone(fe.asked)
	fe.mu.Unlock()
	if dials == 0 {
		t.Fatal("not dialed the other server's way")
	}
	if slices.Contains(asked, f.sessionID) {
		t.Fatal("asked about this server's own session")
	}

	// Per-container names: only the other server's real targets.
	f.opt.PreviewURL = "https://*.preview.example.com"
	if !f.PreviewHost(previewLabel("elsewhere:r1/"+f.owner) + ".preview.example.com") {
		t.Fatal("no certificate for a target elsewhere")
	}
	if f.PreviewHost(previewLabel("c:p1/"+f.owner) + ".preview.example.com") {
		t.Fatal("a certificate for a key posing as this server's own")
	}
	f.opt.PreviewURL = previewOrigin
}

// The other side: a server whose sessions another one previews connects
// to their servers for the session's owner only.
func TestPreviewDial(t *testing.T) {
	f := newPreviewFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := f.PreviewDial(ctx, f.owner, f.sessionID, f.dev.port)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "GET /x HTTP/1.0\r\nHost: localhost\r\n\r\n")
	b, _ := io.ReadAll(conn)
	conn.Close()
	if !strings.HasSuffix(string(b), "hello from /x") {
		t.Fatalf("got %q", b)
	}
	bob, _ := f.users.UserByName("bob")
	if _, err := f.PreviewDial(ctx, bob.ID, f.sessionID, f.dev.port); err == nil {
		t.Fatal("bob connected to the owner's server")
	}
	if _, err := f.PreviewDial(ctx, f.owner, f.sessionID, 0); err == nil {
		t.Fatal("port 0")
	}
	if err := f.PreviewTouch(f.owner, f.sessionID); err != nil {
		t.Fatal(err)
	}
	if err := f.PreviewTouch(bob.ID, f.sessionID); err == nil {
		t.Fatal("bob touched the owner's session")
	}
}
