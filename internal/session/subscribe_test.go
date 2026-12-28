package session

import (
	"errors"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// losing is access that ends once it has been looked at n times.
type losing struct {
	fakeAccess
	n int
}

func (l *losing) Role(gid, uid string) string {
	if uid == "bob" {
		if l.n == 0 {
			return ""
		}
		l.n--
	}
	return l.fakeAccess.Role(gid, uid)
}

// Whoever loses access while their page asks for a session's timeline
// doesn't get it, nor what comes after.
func TestSubscribeWhileLosingAccess(t *testing.T) {
	m, acc := newTestManager(t)
	m.st.PutProject(model.Project{ID: "pt", Name: "team", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container"})
	m.st.PutSession(model.Session{ID: "s", ProjectID: "pt", Owner: "alice", Agent: "claude", Shared: true, Status: model.StatusIdle})
	_, sk := driverSink(t, m, "s")
	subscribe := func(looks int) (*Client, error) {
		m.SetAccess(&losing{acc, looks})
		c := NewClient("bob", "", func() {})
		m.hub.Add(c)
		return c, m.Subscribe(c, "s")
	}
	c, err := subscribe(1)
	sk.Put(&model.Item{ID: "x", Kind: model.KindText, Text: "later"})
	if !errors.Is(err, ErrNotFound) || c.subs["s"] || len(c.Send) != 0 {
		t.Errorf("access lost on the way: %v, subscribed %v, sent %d", err, c.subs["s"], len(c.Send))
	}
	c, err = subscribe(100)
	if err != nil || !c.subs["s"] || len(c.Send) == 0 {
		t.Errorf("with access: %v, subscribed %v, sent %d", err, c.subs["s"], len(c.Send))
	}
}
