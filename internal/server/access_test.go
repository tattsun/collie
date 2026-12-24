package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/tattsun/collie/internal/cfaccess"
	"github.com/tattsun/collie/internal/cfaccess/cfaccesstest"
	"github.com/tattsun/collie/internal/preview"
)

// Behind Cloudflare Access, Collie refuses whatever comes without a valid
// Access token, on every path, and the token never signs anyone in.

func accessServer(t *testing.T, opt Options) (*testServer, *cfaccesstest.Team) {
	t.Helper()
	team, err := cfaccesstest.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(team.Close)
	opt.Access = team.Verifier()
	if opt.PublicURL == "" {
		opt.PublicURL = "https://collie.example.com"
	}
	return newTestServer(t, opt), team
}

func jwt(tok string) reqOpt { return header(cfaccess.Header, tok) }

func refusedByAccess(w *httptest.ResponseRecorder) bool {
	return w.Code == http.StatusForbidden && strings.Contains(w.Body.String(), "Cloudflare Access")
}

func TestAccessGuardsEveryPath(t *testing.T) {
	s, team := accessServer(t, Options{PreviewURL: "https://*.preview.example.com"})
	good := team.Token("alice@example.com", time.Hour, nil)
	ws := []reqOpt{header("Connection", "Upgrade"), header("Upgrade", "websocket"), header("Sec-WebSocket-Version", "13"),
		header("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ=="), header("Origin", "https://collie.example.com")}
	paths := []struct {
		method, path string
		opts         []reqOpt
	}{
		{"GET", "/", nil},
		{"GET", "/assets/index.js", nil},
		{"GET", "/manifest.webmanifest", nil},
		{"GET", "/api/auth/status", nil},
		{"POST", "/api/auth/login/begin", nil},
		{"GET", "/api/state", []reqOpt{header("Authorization", "Bearer the-setup-token")}},
		{"GET", "/api/ws", ws},
		{"GET", "/api/terms/x/ws", ws},
		{"PUT", "/api/sessions/s1/files/file?path=a", nil},
		{"POST", "/api/files", nil},
	}
	bad := map[string]string{
		"no token": "",
		"wrong application": team.Token("alice@example.com", time.Hour, func(c map[string]any) {
			c["aud"] = []string{"another-app"}
		}),
		"another team": team.Token("alice@example.com", time.Hour, func(c map[string]any) {
			c["iss"] = "https://other.cloudflareaccess.com"
		}),
		"expired": team.Token("alice@example.com", -time.Minute, nil),
	}
	for name, tok := range bad {
		for _, p := range paths {
			if w := s.do(p.method, p.path, "", append([]reqOpt{jwt(tok)}, p.opts...)...); !refusedByAccess(w) {
				t.Errorf("%s: %s %s answered %d %q", name, p.method, p.path, w.Code, w.Body.String())
			}
		}
		// Previews, on their own names (and the link that opens one).
		for _, path := range []string{"/", preview.OpenPath + "?t=x", "/ws"} {
			r := httptest.NewRequest("GET", path, nil)
			r.RemoteAddr, r.Host = "127.0.0.1:50000", previewLabel("host:"+s.owner)+".preview.example.com"
			if tok != "" {
				r.Header.Set(cfaccess.Header, tok)
			}
			w := httptest.NewRecorder()
			s.PreviewHandler(0).ServeHTTP(w, r)
			if !refusedByAccess(w) {
				t.Errorf("%s: preview %s answered %d", name, path, w.Code)
			}
		}
	}
	// With a valid token, Collie answers as it would otherwise.
	if w := s.do("GET", "/api/auth/status", "", jwt(good)); w.Code != http.StatusOK {
		t.Errorf("valid token: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("GET", "/api/state", "", jwt(good), header("Authorization", "Bearer the-setup-token")); w.Code != http.StatusOK {
		t.Errorf("valid token and the setup token: %d", w.Code)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr, r.Host = "127.0.0.1:50000", previewLabel("host:"+s.owner)+".preview.example.com"
	r.Header.Set(cfaccess.Header, good)
	w := httptest.NewRecorder()
	s.PreviewHandler(0).ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || refusedByAccess(w) {
		t.Errorf("preview with a valid token but no preview cookie: %d", w.Code)
	}
}

func TestAccessKeysUnavailable(t *testing.T) {
	s, team := accessServer(t, Options{})
	tok := team.Token("alice@example.com", time.Hour, nil)
	team.Close()
	if w := s.do("GET", "/api/auth/status", "", jwt(tok)); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("keys unreachable: %d %s", w.Code, w.Body.String())
	}
}

// The Access token, and every identity header that may come with it (or
// that a client may add, which Cloudflare passes on), sign nobody in, not
// even before the first passkey exists.
func TestAccessSignsNobodyIn(t *testing.T) {
	s, team := accessServer(t, Options{})
	tok := team.Token("admin@example.com", time.Hour, nil)
	ids := []reqOpt{jwt(tok),
		header("Cf-Access-Authenticated-User-Email", "admin@example.com"),
		header("Tailscale-User-Login", "admin@example.com"),
		header("Tailscale-User-Name", "admin"),
		header("Remote-User", "admin"),
		header("X-Forwarded-User", "admin"),
		header("X-Forwarded-Email", "admin@example.com"),
		cookie("CF_Authorization", tok),
	}
	if signedIn(t, s.do("GET", "/api/auth/status", "", ids...)) {
		t.Fatal("signed in by identity headers")
	}
	if w := s.do("GET", "/api/state", "", ids...); w.Code != http.StatusUnauthorized {
		t.Fatalf("/api/state with identity headers: %d", w.Code)
	}
	// The setup token still is the only way in before the first passkey.
	if !signedIn(t, s.do("GET", "/api/auth/status", "", jwt(tok), header("Authorization", "Bearer the-setup-token"))) {
		t.Fatal("the setup token didn't sign in behind Access")
	}
}

// Cloudflare passes on forwarding headers a client sends: behind Access,
// Collie's address is --public-url and the client's address is the one
// Cloudflare saw.
func TestAccessIgnoresClientsForwardingHeaders(t *testing.T) {
	s, team := accessServer(t, Options{})
	tok := team.Token("alice@example.com", time.Hour, nil)
	w := s.do("GET", "/api/auth/status", "", jwt(tok),
		header("X-Forwarded-Host", "evil.example"), header("Origin", "https://evil.example"))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "cross-origin") {
		t.Errorf("a client's X-Forwarded-Host made another origin Collie's: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("GET", "/api/auth/status", "", jwt(tok), header("Origin", "https://collie.example.com")); w.Code != http.StatusOK {
		t.Errorf("Collie's own origin: %d", w.Code)
	}
	ip := func(remote string) string {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		r.Header.Set(cfaccess.Header, tok)
		r.Header.Set("X-Forwarded-For", "203.0.113.1")
		r.Header.Set("Cf-Connecting-Ip", "198.51.100.7")
		r2, done, ok := s.throughAccess(httptest.NewRecorder(), r)
		if !ok {
			t.Fatal("refused")
		}
		defer done()
		return clientIP(r2)
	}
	if got := ip("127.0.0.1:5000"); got != "198.51.100.7" {
		t.Errorf("client address through cloudflared: %s", got)
	}
	if got := ip("192.0.2.10:5000"); got != "192.0.2.10" {
		t.Errorf("Cf-Connecting-Ip believed from a remote address: %s", got)
	}
}

// Long-lived connections end when the Access token they came with
// expires: Collie's own WebSocket, and a preview's (passed on by a reverse
// proxy, as previews are).
func TestAccessEndsWebSocketsWithTheToken(t *testing.T) {
	s, team := accessServer(t, Options{})
	s.opt.Access.Leeway = 0
	hs := httptest.NewServer(s)
	defer hs.Close()
	dial := func(t *testing.T, u string, ttl time.Duration, extra http.Header) *websocket.Conn {
		t.Helper()
		h := http.Header{"Origin": {"https://collie.example.com"}}
		h.Set(cfaccess.Header, team.Token("alice@example.com", ttl, nil))
		for k, v := range extra {
			h[k] = v
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: h})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	closesWithin := func(t *testing.T, c *websocket.Conn, d time.Duration) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), d)
		defer cancel()
		for {
			if _, _, err := c.Read(ctx); err != nil {
				if ctx.Err() != nil {
					t.Fatal("still open after the token expired")
				}
				return
			}
		}
	}

	t.Run("collie", func(t *testing.T) {
		c := dial(t, "ws"+strings.TrimPrefix(hs.URL, "http")+"/api/ws", 2*time.Second,
			http.Header{"Authorization": {"Bearer the-setup-token"}})
		defer c.CloseNow()
		closesWithin(t, c, 6*time.Second)
	})

	t.Run("preview", func(t *testing.T) {
		dev := newDevServer(t)
		up, _ := url.Parse("http://127.0.0.1:" + strconv.Itoa(dev.port))
		ps := httptest.NewServer(s.accessGate(httputil.NewSingleHostReverseProxy(up)))
		defer ps.Close()
		c := dial(t, "ws"+strings.TrimPrefix(ps.URL, "http")+"/ws", 2*time.Second, nil)
		defer c.CloseNow()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := c.Write(ctx, websocket.MessageText, []byte("hi")); err != nil {
			t.Fatal(err)
		}
		if _, b, err := c.Read(ctx); err != nil || string(b) != "echo hi" {
			t.Fatalf("echo: %q %v", b, err)
		}
		closesWithin(t, c, 6*time.Second)
	})
}

// The pages GitHub sends the browser back to (#55) and the theme's head
// script (#59) are Collie's own files: served through Access like the
// rest, and refused without it. GitHub's return address is --public-url,
// whatever the request's host or forwarding headers say.
func TestAccessGitHubPagesAndThemeScript(t *testing.T) {
	web := fstest.MapFS{
		"index.html":    {Data: []byte(`<!doctype html><script src="/theme-init.js"></script>`)},
		"theme-init.js": {Data: []byte(`document.documentElement.dataset.theme = "dark"`)},
	}
	s, team := accessServer(t, Options{Web: web})
	tok := team.Token("alice@example.com", time.Hour, nil)
	for _, path := range []string{"/github/callback?code=c&state=s", "/github/app?code=c&state=s", "/github/installed?installation_id=1", "/theme-init.js"} {
		if w := s.do("GET", path, ""); !refusedByAccess(w) {
			t.Errorf("%s without Access: %d", path, w.Code)
		}
		w := s.do("GET", path, "", jwt(tok), host("127.0.0.1:7878"), header("X-Forwarded-Host", "evil.example"))
		if w.Code != http.StatusOK {
			t.Errorf("%s through Access: %d", path, w.Code)
		}
		if path == "/theme-init.js" && (!strings.Contains(w.Header().Get("Content-Type"), "javascript") || !strings.Contains(w.Body.String(), "dataset.theme")) {
			t.Errorf("theme script: %q %q", w.Header().Get("Content-Type"), w.Body.String())
		} else if path != "/theme-init.js" && !strings.Contains(w.Body.String(), "theme-init.js") {
			t.Errorf("%s: not the app's page: %q", path, w.Body.String())
		}
	}
	r := httptest.NewRequest("GET", "/api/me/github", nil)
	r.RemoteAddr, r.Host = "127.0.0.1:50000", "127.0.0.1:7878"
	r.Header.Set(cfaccess.Header, tok)
	r.Header.Set("X-Forwarded-Host", "evil.example")
	r.Header.Set("Origin", "https://evil.example")
	r2, done, ok := s.throughAccess(httptest.NewRecorder(), r)
	if !ok {
		t.Fatal("refused")
	}
	defer done()
	if got := s.origin(r2); got != "https://collie.example.com" {
		t.Errorf("GitHub's return address: %q", got)
	}
}
