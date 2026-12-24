package server

import (
	"testing"
	"testing/fstest"

	"github.com/tattsun/collie/internal/help"
)

// Help's pages, a build's ones included, are for signed-in users only.
func TestHelpNeedsSignIn(t *testing.T) {
	docs := help.New(fstest.MapFS{"manual/README.md": {Data: []byte("# Manual\n")}},
		help.Pages{Dir: "more", FS: fstest.MapFS{"README.ja.md": {Data: []byte("# 追加\n")}}})
	s := newTestServer(t, Options{Help: docs})
	for _, p := range []string{"/api/help", "/api/help/manual/README.md", "/api/help/more/README.ja.md"} {
		if w := s.do("GET", p, ""); w.Code != 401 {
			t.Errorf("%s without signing in: %d", p, w.Code)
		}
		if w := s.do("GET", p, "", header("Authorization", "Bearer the-setup-token")); w.Code != 200 {
			t.Errorf("%s signed in: %d %s", p, w.Code, w.Body)
		}
	}
	if w := s.do("GET", "/api/help/more/README.ja.md", "", header("Authorization", "Bearer the-setup-token"), header("Origin", "https://evil.example")); w.Code != 403 {
		t.Errorf("cross-origin: %d", w.Code)
	}
}
