package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/tattsun/collie/internal/model"
)

// A page starts with the issues in brief, if it asks for them so: without
// their descriptions and histories, which it gets as an issue is opened.
// One from before that (or a node's main server) gets them whole, as ever.
func TestIssuesInBrief(t *testing.T) {
	s := newTestServer(t, Options{})
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	st := s.m.Store()
	st.PutProject(model.Project{ID: "api", Name: "api-server", Path: t.TempDir(), OwnerUser: bob.ID})
	as := func(uid string) (string, reqOpt) {
		secret, err := s.users.NewSession(uid, "test", "")
		if err != nil {
			t.Fatal(err)
		}
		return secret, cookie(sessionCookie, secret)
	}
	secret, asBob := as(bob.ID)
	_, asCarol := as(carol.ID)

	type issue struct {
		model.Issue
		Brief bool `json:"brief"`
	}
	read := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	w := s.do("POST", "/api/issues", `{"projectId":"api","title":"Slow search","description":"It takes *ten* seconds.","labels":["search"],"checklist":[{"text":"an index","done":true},{"text":"a test"}]}`, asBob)
	var made issue
	if read(w.Body.Bytes(), &made); w.Code != 200 || made.Description == "" || len(made.Events) == 0 || made.Brief {
		t.Fatalf("created: %d %s", w.Code, w.Body)
	}

	whole := func(what string, l []issue) {
		t.Helper()
		if len(l) != 1 || l[0].Brief || l[0].Description != made.Description || len(l[0].Events) != len(made.Events) {
			t.Errorf("%s: not the whole issue: %+v", what, l)
		}
	}
	// In brief: what the lists, the board and the search go by is there.
	brief := func(what string, l []issue) {
		t.Helper()
		if len(l) != 1 || !l[0].Brief || l[0].Description != "" || l[0].Events != nil {
			t.Fatalf("%s: not in brief: %+v", what, l)
		}
		x := l[0]
		x.Brief, x.Description, x.Events = false, made.Description, made.Events
		if a, b := mustJSON(x), mustJSON(made); string(a) != string(b) {
			t.Errorf("%s: more is left out than that:\n%s\n%s", what, a, b)
		}
	}
	state := func(query string) []issue {
		t.Helper()
		var v struct{ Issues []issue }
		w := s.do("GET", "/api/state"+query, "", asBob)
		if read(w.Body.Bytes(), &v); w.Code != 200 {
			t.Fatalf("state: %d %s", w.Code, w.Body)
		}
		return v.Issues
	}
	whole("a page from before", state(""))
	brief("a page that asks for it", state("?issues=brief"))

	// The issue, once it is opened; only for those who see it.
	var one issue
	if w := s.do("GET", "/api/issues/"+made.ID, "", asBob); w.Code != 200 {
		t.Fatalf("one issue: %d %s", w.Code, w.Body)
	} else {
		read(w.Body.Bytes(), &one)
	}
	whole("the issue itself", []issue{one})
	if w := s.do("GET", "/api/issues/"+made.ID, "", asCarol); w.Code != http.StatusNotFound {
		t.Errorf("another person's issue: %d %s", w.Code, w.Body)
	}
	if w := s.do("GET", "/api/issues/nosuch", "", asBob); w.Code != http.StatusNotFound {
		t.Errorf("no such issue: %d %s", w.Code, w.Body)
	}

	// Over the socket: as it connects, and when everybody's state is sent
	// again. An issue that changes comes whole to all.
	hs := httptest.NewServer(s)
	defer hs.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	type msg struct {
		T      string  `json:"t"`
		Issues []issue `json:"issues"`
		Issue  issue   `json:"issue"`
	}
	dial := func(query string) func(kind string) msg {
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http")+"/api/ws"+query, &websocket.DialOptions{HTTPHeader: http.Header{
			"Cookie": {sessionCookie + "=" + secret}, "Origin": {hs.URL}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ws.CloseNow() })
		ws.SetReadLimit(1 << 20)
		return func(kind string) (m msg) {
			t.Helper()
			for m.T != kind {
				_, b, err := ws.Read(ctx)
				if err != nil {
					t.Fatalf("waiting for %s: %v", kind, err)
				}
				m = msg{}
				read(b, &m)
			}
			return m
		}
	}
	old, page := dial(""), dial("?issues=brief")
	whole("a page from before connects", old("init").Issues)
	brief("a page connects", page("init").Issues)
	s.m.Revalidate(s.stateForID)
	whole("a page from before, again", old("state").Issues)
	brief("a page, again", page("state").Issues)

	w = s.do("PATCH", "/api/issues/"+made.ID, `{"comment":"An index helps."}`, asBob)
	if read(w.Body.Bytes(), &made); w.Code != 200 {
		t.Fatalf("comment: %d %s", w.Code, w.Body)
	}
	whole("a change, to a page from before", []issue{old("issue").Issue})
	whole("a change", []issue{page("issue").Issue})
}

// What has nothing to leave out isn't called brief: the page has it all.
func TestIssueWithNothingToLeaveOut(t *testing.T) {
	s := newTestServer(t, Options{})
	st := s.m.Store()
	st.PutProject(model.Project{ID: "api", Name: "api-server", Path: t.TempDir(), OwnerUser: s.owner})
	st.AddIssue(model.Issue{ID: "i1", ProjectID: "api", Title: "Old one", Status: model.IssueTodo})
	l := s.m.ClientBriefIssues(s.owner)
	if len(l) != 1 || l[0].Brief {
		t.Fatalf("%+v", l)
	}
}
