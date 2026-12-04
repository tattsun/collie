package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/tattsun/collie/internal/auth"
)

// Routes and state another build adds get Collie's own sign-in rules.
func TestAddedRoutesAndState(t *testing.T) {
	who := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s/%s", Current(r).Name, Actor(r).ID)
	})
	s := newTestServer(t, Options{
		Routes: []Route{
			{Pattern: "GET /api/added/who", Handler: who},
			{Pattern: "GET /m/", Handler: who, SignedIn: true},
			{Pattern: "GET /open", Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, "open:", Current(r).Name)
			})},
		},
		State: func(u auth.User) map[string]any {
			return map[string]any{"added": "for " + u.Name, "me": "replaced", "none": nil}
		},
	})
	token := header("Authorization", "Bearer the-setup-token")
	cases := []struct {
		name string
		path string
		opts []reqOpt
		code int
		body string
	}{
		{"API, signed in", "/api/added/who", []reqOpt{token}, 200, "admin/" + s.owner},
		{"API, not signed in", "/api/added/who", nil, 401, ""},
		{"API, other site", "/api/added/who", []reqOpt{token, header("Origin", "https://elsewhere.example")}, 403, ""},
		{"signed-in route, signed in", "/m/x.js", []reqOpt{token}, 200, "admin/" + s.owner},
		{"signed-in route, not signed in", "/m/x.js", nil, 401, ""},
		{"signed-in route, other site", "/m/x.js", []reqOpt{token, header("Sec-Fetch-Site", "cross-site")}, 403, ""},
		{"public route", "/open", nil, 200, "open:"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := s.do("GET", c.path, "", c.opts...)
			if w.Code != c.code || (c.body != "" && w.Body.String() != c.body) {
				t.Fatalf("%d %q, want %d %q", w.Code, w.Body.String(), c.code, c.body)
			}
			if c.path == "/m/x.js" && c.code == 200 && w.Header().Get("Cache-Control") != "private, no-cache" {
				t.Errorf("Cache-Control %q", w.Header().Get("Cache-Control"))
			}
		})
	}

	w := s.do("GET", "/api/state", "", token)
	var st map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatalf("state: %v (%s)", err, w.Body.String())
	}
	if string(st["added"]) != `"for admin"` {
		t.Errorf("added = %s", st["added"])
	}
	var me userInfo
	if err := json.Unmarshal(st["me"], &me); err != nil || me.ID != s.owner {
		t.Errorf("Collie's own field was replaced: me = %s", st["me"])
	}
	if _, ok := st["none"]; ok {
		t.Error("a nil field was sent")
	}
}

func TestPatternPath(t *testing.T) {
	for p, want := range map[string]string{
		"/m/":                   "/m/",
		"GET /api/x":            "/api/x",
		"POST  /api/x/{id}":     "/api/x/{id}",
		"example.com/api/x":     "example.com/api/x",
		"GET example.com/m/":    "example.com/m/",
		"DELETE /api/y/{id...}": "/api/y/{id...}",
	} {
		if got := patternPath(p); got != want {
			t.Errorf("patternPath(%q) = %q, want %q", p, got, want)
		}
	}
}
