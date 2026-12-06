package server

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/term"
)

// Terminals open on another server, in projects shown from there, are
// listed with this server's: in the state, in GET /api/terms, and in
// every "terms" message, so a change here doesn't drop them from the
// user's pages. Each user gets only their own.
func TestTermsElsewhere(t *testing.T) {
	var s *testServer
	far := func(uid string) []term.Info {
		return []term.Info{
			{ID: "far1", Project: "p-far", Owner: "p-far", User: s.owner, Title: "far"},
			{ID: "far2", Project: "p-far", Owner: "p-far", User: "someone-else"},
		}
	}
	s = newTestServer(t, Options{TermsElsewhere: far})
	token := header("Authorization", "Bearer the-setup-token")

	ids := func(ts []term.Info) []string {
		out := []string{}
		for _, x := range ts {
			out = append(out, x.ID)
		}
		return out
	}
	var listed []term.Info
	if w := s.do("GET", "/api/terms", "", token); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &listed) != nil {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if got := ids(listed); len(got) != 1 || got[0] != "far1" {
		t.Fatalf("listed %v", got)
	}
	var st struct{ Terms []term.Info }
	if w := s.do("GET", "/api/state", "", token); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil {
		t.Fatalf("state: %d", w.Code)
	}
	if got := ids(st.Terms); len(got) != 1 || got[0] != "far1" {
		t.Fatalf("in the state %v", got)
	}

	mine := session.NewClient(s.owner, "", func() {})
	theirs := session.NewClient("someone-else", "", func() {})
	s.m.Hub().Add(mine)
	s.m.Hub().Add(theirs)
	defer s.m.Hub().Remove(mine)
	defer s.m.Hub().Remove(theirs)
	next := func(c *session.Client) []string {
		t.Helper()
		select {
		case b := <-c.Send:
			var m struct {
				T     string
				Terms []term.Info
			}
			if json.Unmarshal(b, &m) != nil || m.T != "terms" {
				t.Fatalf("sent %s", b)
			}
			return ids(m.Terms)
		case <-time.After(5 * time.Second):
			t.Fatal("nothing sent")
		}
		return nil
	}
	quiet := func(c *session.Client) {
		t.Helper()
		select {
		case b := <-c.Send:
			t.Fatalf("sent %s", b)
		default:
		}
	}

	// Changed there: the user's pages are told, nobody else's.
	s.PushTerms(s.owner)
	if got := next(mine); len(got) != 1 || got[0] != "far1" {
		t.Fatalf("pushed %v", got)
	}
	quiet(theirs)

	// Changed here: everyone's list still has theirs from elsewhere.
	s.pushTerms()
	if got := next(mine); len(got) != 1 || got[0] != "far1" {
		t.Fatalf("pushed after a change here %v", got)
	}
	if got := next(theirs); len(got) != 1 || got[0] != "far2" {
		t.Fatalf("someone else got %v", got)
	}
}
