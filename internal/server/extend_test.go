package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/store"
	"github.com/tattsun/collie/internal/term"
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

// Intercept sees signed-in API requests first; ServeAs serves a request as
// the user its caller vouches for.
func TestInterceptAndServeAs(t *testing.T) {
	var seen []string
	s := newTestServer(t, Options{
		Intercept: func(w http.ResponseWriter, r *http.Request) bool {
			seen = append(seen, r.URL.Path+" by "+Current(r).Name)
			if r.URL.Path == "/api/elsewhere/x" {
				fmt.Fprint(w, "intercepted")
				return true
			}
			return false
		},
		Routes: []Route{{Pattern: "GET /api/added/who", Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, "%s admin=%v verified=%v cookie=%q origin=%q", Current(r).Name, Current(r).Admin, Verified(r), r.Header.Get("Cookie"), r.Header.Get("Origin"))
		})}},
	})
	token := header("Authorization", "Bearer the-setup-token")
	if w := s.do("GET", "/api/elsewhere/x", "", token); w.Code != 200 || w.Body.String() != "intercepted" {
		t.Fatalf("intercepted: %d %q", w.Code, w.Body.String())
	}
	if w := s.do("GET", "/api/added/who", "", token); w.Code != 200 || !strings.HasPrefix(w.Body.String(), "admin ") {
		t.Fatalf("passed on: %d %q", w.Code, w.Body.String())
	}
	// Not signed in, or from another site: never seen.
	if w := s.do("GET", "/api/elsewhere/x", ""); w.Code != 401 {
		t.Fatalf("not signed in: %d", w.Code)
	}
	if w := s.do("GET", "/api/elsewhere/x", "", token, header("Origin", "https://elsewhere.example")); w.Code != 403 {
		t.Fatalf("other site: %d", w.Code)
	}
	if want := "/api/elsewhere/x by admin,/api/added/who by admin"; strings.Join(seen, ",") != want {
		t.Fatalf("intercept saw %q, want %q", strings.Join(seen, ","), want)
	}

	// ServeAs: no cookie, no same-origin check; the user as given.
	r := httptest.NewRequest("GET", "/api/added/who", nil)
	r.Header.Set("Origin", "https://main.example")
	r.Header.Set("Cookie", "collie_sess=x")
	w := httptest.NewRecorder()
	s.ServeAs(w, r, auth.User{ID: "u-remote", Name: "remote"}, false)
	if w.Code != 200 || w.Body.String() != `remote admin=false verified=false cookie="" origin=""` {
		t.Fatalf("ServeAs: %d %q", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	s.ServeAs(w, httptest.NewRequest("GET", "/api/added/who", nil), auth.User{ID: "u-remote", Name: "remote", Admin: true}, true)
	if w.Body.String() != `remote admin=true verified=true cookie="" origin=""` {
		t.Fatalf("ServeAs, confirmed: %q", w.Body.String())
	}
	if !s.signInCheck(r.WithContext(context.WithValue(context.WithValue(r.Context(), userKey, auth.User{ID: "u-remote"}), vouchedKey, true)))() {
		t.Fatal("a vouched-for connection was signed out")
	}
	if s.signInCheck(r.WithContext(context.WithValue(r.Context(), userKey, auth.User{ID: "u-remote"})))() {
		t.Fatal("a connection without sign-in passed the check")
	}
}

// A build's own UserActive stays; without one, the server's applies.
func TestBuildHooksKept(t *testing.T) {
	s := newTestServer(t, Options{})
	if !s.m.UserActive(s.owner) || s.m.UserActive("nobody") {
		t.Fatal("default UserActive")
	}
	data := t.TempDir()
	st, _ := store.Open(data)
	users, _ := auth.Open(data)
	mgr := session.NewManager(session.Config{ClaudeBin: "/nonexistent/claude", CodexBin: "/nonexistent/codex", ProjectRoot: t.TempDir()}, st, session.NewHub(), nil)
	t.Cleanup(mgr.Close)
	mgr.UserActive = func(uid string) bool { return uid == "from-elsewhere" }
	var told []string
	mgr.Notify = func(s model.Session, ev string) { told = append(told, ev) }
	mgr.NotifyComment = func(s model.Session, by string, to map[string]string) { told = append(told, "comment") }
	mgr.NotifySchedule = func(sc model.Schedule, ev string) { told = append(told, "schedule "+ev) }
	choices := fakeChoices{}
	mgr.SetGitHub(choices)
	gh := github.New(github.Config{DataDir: t.TempDir(), UserDir: func(uid string) string { return t.TempDir() }})
	New(mgr, term.NewManager(), users, Options{Token: "x", GitHub: gh})
	if mgr.GitHubChoices() != choices {
		t.Fatal("the build's GitHub choices were replaced")
	}
	if !mgr.UserActive("from-elsewhere") {
		t.Fatal("the build's UserActive was replaced")
	}
	mgr.Notify(model.Session{}, "done")
	mgr.NotifyComment(model.Session{}, "", nil)
	mgr.NotifySchedule(model.Schedule{}, "failed")
	if strings.Join(told, ",") != "done,comment,schedule failed" {
		t.Fatalf("the build's Notify / NotifyComment / NotifySchedule were replaced: %v", told)
	}
}

type fakeChoices struct{}

func (fakeChoices) CheckChoice(uid, id string) error           { return nil }
func (fakeChoices) SetProject(uid, projectID, id string) error { return nil }
