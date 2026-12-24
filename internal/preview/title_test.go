package preview

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
)

func TestTitle(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<!doctype html><html><head><TITLE lang=en>\n  Todo &amp; notes\n  app </title></head></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	_, ps, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(ps)
	var d net.Dialer
	u := newUpstream(func(ctx context.Context, p int) (net.Conn, error) {
		return d.DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}, nil, nil)

	if got := u.Title(context.Background(), port); got != "Todo & notes app" {
		t.Fatalf("title = %q", got)
	}
	// Kept for a while: no second request.
	if got := u.Title(context.Background(), port); got != "Todo & notes app" || hits.Load() != 1 {
		t.Fatalf("cached title = %q after %d requests", got, hits.Load())
	}
	// A port the upstream won't open has none.
	u.check = func(p int) error { return ErrNotListening }
	if got := u.Title(context.Background(), port+1); got != "" {
		t.Fatalf("closed port: %q", got)
	}
}

func TestPageTitle(t *testing.T) {
	for page, want := range map[string]string{
		"<title></title>":             "",
		"<p>no title</p>":             "",
		"<title>unclosed":             "",
		"<title>a\n\tb</title>":       "a b",
		"<svg><title>x</title></svg>": "x",
	} {
		if got := pageTitle(page); got != want {
			t.Errorf("%q: %q, want %q", page, got, want)
		}
	}
	long := "<title>"
	for range 100 {
		long += "あ"
	}
	if got := []rune(pageTitle(long + "</title>")); len(got) != titleMaxLen || got[len(got)-1] != '…' {
		t.Errorf("long title: %d runes", len(got))
	}
}

func TestTitleOnlyFromHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"title":"<title>nope</title>"}`))
		}
	}))
	defer srv.Close()
	var d net.Dialer
	u := newUpstream(func(ctx context.Context, p int) (net.Conn, error) {
		return d.DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}, nil, nil)
	if got := u.Title(context.Background(), 3000); got != "" {
		t.Fatalf("title from JSON: %q", got)
	}
	redirect := httptest.NewServer(http.RedirectHandler("/login", http.StatusFound))
	defer redirect.Close()
	u = newUpstream(func(ctx context.Context, p int) (net.Conn, error) {
		return d.DialContext(ctx, "tcp", redirect.Listener.Addr().String())
	}, nil, nil)
	if got := u.Title(context.Background(), 3000); got != "" {
		t.Fatalf("title through a redirect: %q", got)
	}
}
